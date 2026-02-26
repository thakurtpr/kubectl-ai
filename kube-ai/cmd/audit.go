package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	kubecontext "github.com/thakurpr/kube-ai/internal/context"
	"github.com/thakurpr/kube-ai/internal/llm"
	"github.com/thakurpr/kube-ai/internal/render"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var auditCmd = &cobra.Command{
	Use:   "audit [namespace/<name>]",
	Short: "Audit all non-healthy pods in a namespace",
	Long: `Audit scans all pods in the current (or specified) namespace and runs
explain on any that are not Running+Ready. Results are sorted by severity.

Examples:
  kube-ai audit
  kube-ai audit -n production`,
	Args: cobra.MaximumNArgs(1),
	RunE: runAudit,
}

func init() {
	// No additional flags for audit — uses globals (namespace, provider, etc.)
}

// auditResult holds the result for a single pod.
type auditResult struct {
	podName   string
	namespace string
	response  string
	critical  bool
}

func runAudit(cmd *cobra.Command, args []string) error {
	cfg, err := loadConfig()
	if err != nil {
		render.PrintError(err, "Run 'kube-ai configure' to set up your config.")
		return nil
	}

	// Support "audit namespace/<name>" syntax to audit a specific namespace.
	if len(args) == 1 {
		parts := strings.SplitN(args[0], "/", 2)
		if len(parts) == 2 && strings.EqualFold(parts[0], "namespace") {
			cfg.Namespace = parts[1]
		}
	}

	clients, err := buildKubeClients(cfg)
	if err != nil {
		render.PrintError(err, "Check your kubeconfig and cluster connectivity.")
		return nil
	}

	namespace := cfg.Namespace
	if namespace == "" {
		namespace = clients.Namespace
	}

	llmClient, err := buildLLMClient(cfg)
	if err != nil {
		render.PrintError(err, "Run 'kube-ai configure' to set your LLM provider.")
		return nil
	}

	// List all pods in the namespace
	ctx, cancel := context.WithTimeout(context.Background(), globals.timeout*10)
	defer cancel()

	stopSpinner := render.Spinner(fmt.Sprintf("Listing pods in namespace %s...", namespace))
	pods, err := clients.Typed.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{})
	stopSpinner()

	if err != nil {
		render.PrintError(err, fmt.Sprintf("Check that namespace %s exists.", namespace))
		return nil
	}

	// Filter to non-healthy pods
	var unhealthyPods []string
	for _, pod := range pods.Items {
		ready := false
		for _, cond := range pod.Status.Conditions {
			if cond.Type == "Ready" && cond.Status == "True" {
				ready = true
				break
			}
		}
		if string(pod.Status.Phase) != "Running" || !ready {
			unhealthyPods = append(unhealthyPods, pod.Name)
		}
	}

	if len(unhealthyPods) == 0 {
		fmt.Printf("✅ All pods in namespace %s are Running and Ready.\n", namespace)
		return nil
	}

	fmt.Printf("Found %d unhealthy pod(s) in namespace %s. Analyzing...\n\n",
		len(unhealthyPods), namespace)

	// Analyze each unhealthy pod
	var results []auditResult
	for i, podName := range unhealthyPods {
		fmt.Printf("[%d/%d] Analyzing pod/%s...\n", i+1, len(unhealthyPods), podName)

		snapCtx, snapCancel := context.WithTimeout(context.Background(), globals.timeout)
		snap, err := collectResource(snapCtx, clients, "Pod", podName, namespace, cfg.MaxLogLines, false)
		snapCancel()

		if err != nil {
			results = append(results, auditResult{
				podName:   podName,
				namespace: namespace,
				response:  fmt.Sprintf("Error collecting data: %v", err),
				critical:  false,
			})
			continue
		}

		truncated := kubecontext.Truncate(snap)
		contextText := kubecontext.Build(truncated)
		userPrompt := llm.UserPromptTemplate(contextText, "Pod", podName, namespace)

		llmCtx, llmCancel := context.WithTimeout(context.Background(), globals.timeout*2)
		response, err := llmClient.Complete(llmCtx, llm.SystemPrompt, userPrompt, nil)
		llmCancel()

		if err != nil {
			results = append(results, auditResult{
				podName:   podName,
				namespace: namespace,
				response:  fmt.Sprintf("LLM error: %v", err),
				critical:  false,
			})
			continue
		}

		results = append(results, auditResult{
			podName:   podName,
			namespace: namespace,
			response:  response,
			critical:  strings.Contains(response, "🔴"),
		})
	}

	// Sort: critical first
	sortAuditResults(results)

	// Print summary report
	fmt.Printf("\n%s\n", strings.Repeat("═", 60))
	fmt.Printf("AUDIT REPORT — namespace: %s\n", namespace)
	fmt.Printf("%s\n\n", strings.Repeat("═", 60))

	for _, r := range results {
		severity := "🟡"
		if r.critical {
			severity = "🔴"
		}
		fmt.Printf("%s pod/%s\n", severity, r.podName)
		fmt.Println(strings.Repeat("─", 40))
		if globals.raw {
			fmt.Println(r.response)
		} else {
			fmt.Print(render.RenderMarkdown(r.response))
		}
		fmt.Println()
	}

	return nil
}

func sortAuditResults(results []auditResult) {
	// Bubble sort — fine for small slices
	for i := 0; i < len(results); i++ {
		for j := i + 1; j < len(results); j++ {
			if !results[i].critical && results[j].critical {
				results[i], results[j] = results[j], results[i]
			}
		}
	}
}
