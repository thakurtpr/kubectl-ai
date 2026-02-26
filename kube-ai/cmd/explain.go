package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/thakurpr/kube-ai/internal/collector"
	kubecontext "github.com/thakurpr/kube-ai/internal/context"
	"github.com/thakurpr/kube-ai/internal/llm"
	"github.com/thakurpr/kube-ai/internal/render"
	"github.com/thakurpr/kube-ai/pkg/kube"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

var explainFlags struct {
	noLogs   bool
	logLines int
	dryRun   bool
}

var explainCmd = &cobra.Command{
	Use:   "explain <resource>/<name>",
	Short: "Analyze a Kubernetes resource and explain what's wrong",
	Long: `Explain collects state, events, and logs for a resource then asks the LLM
to diagnose problems and suggest fixes.

Examples:
  kube-ai explain pod/my-app-7d8f9b-xkp2q -n production
  kube-ai explain deployment/my-app
  kube-ai explain node/ip-10-0-1-42
  kube-ai explain svc/my-service`,
	Args: cobra.ExactArgs(1),
	RunE: runExplain,
}

func init() {
	explainCmd.Flags().BoolVar(&explainFlags.noLogs, "no-logs", false, "skip log collection (faster for non-pod resources)")
	explainCmd.Flags().IntVar(&explainFlags.logLines, "log-lines", 0, "override number of log lines to collect (default from config)")
	explainCmd.Flags().BoolVar(&explainFlags.dryRun, "dry-run", false, "print assembled context without calling the LLM")
}

func runExplain(cmd *cobra.Command, args []string) error {
	cfg, err := loadConfig()
	if err != nil {
		render.PrintError(err, "Run 'kube-ai configure' to set up your config.")
		return nil
	}

	if explainFlags.logLines > 0 {
		cfg.MaxLogLines = explainFlags.logLines
	}

	kind, name, err := parseResourceArg(args[0])
	if err != nil {
		return err
	}

	namespace := cfg.Namespace

	// Build Kubernetes clients
	stopSpinner := render.Spinner("Collecting cluster data...")
	ctx, cancel := newContext()
	defer cancel()

	clients, err := buildKubeClients(cfg)
	if err != nil {
		stopSpinner()
		render.PrintError(err, "Check your kubeconfig and cluster connectivity.")
		return nil
	}

	if namespace == "" {
		namespace = clients.Namespace
	}

	// Collect resource snapshot
	snap, err := collectResource(ctx, clients, kind, name, namespace, cfg.MaxLogLines, explainFlags.noLogs)
	stopSpinner()
	if err != nil {
		render.PrintError(err, fmt.Sprintf("Check that %s/%s exists in namespace %s.", kind, name, namespace))
		return nil
	}

	// Truncate and build context
	truncated := kubecontext.Truncate(snap)
	contextText := kubecontext.Build(truncated)

	if explainFlags.dryRun {
		fmt.Print(contextText)
		return nil
	}

	// Build LLM client
	llmClient, err := buildLLMClient(cfg)
	if err != nil {
		render.PrintError(err, "Run 'kube-ai configure' to set your LLM provider.")
		return nil
	}

	// Call LLM
	stopLLMSpinner := render.Spinner(fmt.Sprintf("Analyzing with %s...", cfg.Provider))
	userPrompt := llm.UserPromptTemplate(contextText, snap.Kind, snap.Name, snap.Namespace)

	var responseStarted bool
	response, err := llmClient.Complete(ctx, llm.SystemPrompt, userPrompt, func(chunk string) {
		if !responseStarted {
			stopLLMSpinner()
			responseStarted = true
		}
		// In raw mode, stream chunks directly
		if globals.raw {
			fmt.Print(chunk)
		}
	})

	if !responseStarted {
		stopLLMSpinner()
	}

	if err != nil {
		render.PrintError(err, "Check your API key and network connection.")
		return nil
	}

	// Print final rendered response (if not raw — raw was already streamed)
	if !globals.raw {
		render.PrintResponse(response, false)
	}

	return nil
}

// parseResourceArg parses "kind/name" or "kinds/name" into normalized (kind, name).
func parseResourceArg(arg string) (string, string, error) {
	parts := strings.SplitN(arg, "/", 2)
	if len(parts) != 2 {
		return "", "", fmt.Errorf("invalid resource format %q — expected <resource>/<name> (e.g. pod/my-pod)", arg)
	}
	kind := normalizeKind(parts[0])
	name := parts[1]
	if name == "" {
		return "", "", fmt.Errorf("resource name cannot be empty")
	}
	return kind, name, nil
}

// normalizeKind maps aliases and plural forms to canonical kind names.
func normalizeKind(raw string) string {
	aliases := map[string]string{
		"pod":          "Pod",
		"pods":         "Pod",
		"po":           "Pod",
		"deployment":   "Deployment",
		"deployments":  "Deployment",
		"deploy":       "Deployment",
		"service":      "Service",
		"services":     "Service",
		"svc":          "Service",
		"node":         "Node",
		"nodes":        "Node",
		"no":           "Node",
		"statefulset":  "StatefulSet",
		"statefulsets": "StatefulSet",
		"sts":          "StatefulSet",
		"daemonset":    "DaemonSet",
		"daemonsets":   "DaemonSet",
		"ds":           "DaemonSet",
		"configmap":    "ConfigMap",
		"configmaps":   "ConfigMap",
		"cm":           "ConfigMap",
		"secret":       "Secret",
		"secrets":      "Secret",
		"ingress":      "Ingress",
		"ingresses":    "Ingress",
		"ing":          "Ingress",
		"job":          "Job",
		"jobs":         "Job",
		"cronjob":      "CronJob",
		"cronjobs":     "CronJob",
		"cj":           "CronJob",
		"pvc":          "PersistentVolumeClaim",
		"pv":           "PersistentVolume",
	}
	if canonical, ok := aliases[strings.ToLower(raw)]; ok {
		return canonical
	}
	// Return as-is with first letter capitalized
	if len(raw) > 0 {
		return strings.ToUpper(raw[:1]) + raw[1:]
	}
	return raw
}

// collectResource dispatches to the appropriate collector based on resource kind.
func collectResource(ctx context.Context, clients *kube.KubeClients, kind, name, namespace string, maxLogLines int, noLogs bool) (*collector.ResourceSnapshot, error) {
	switch kind {
	case "Pod":
		c := collector.NewPodCollector(clients.Typed, maxLogLines)
		if noLogs {
			c = collector.NewPodCollector(clients.Typed, 0)
		}
		return c.Collect(ctx, namespace, name)

	case "Deployment":
		c := collector.NewDeploymentCollector(clients.Typed)
		return c.Collect(ctx, namespace, name)

	case "Node":
		c := collector.NewNodeCollector(clients.Typed, clients.Metrics)
		return c.Collect(ctx, "", name)

	case "Service":
		c := collector.NewServiceCollector(clients.Typed)
		return c.Collect(ctx, namespace, name)

	default:
		// Use the generic dynamic-client collector.
		gvr := kindToGVR(kind)
		c := collector.NewGenericCollector(clients.Typed, clients.Dynamic, gvr)
		return c.Collect(ctx, namespace, name)
	}
}

// kindToGVR returns a best-effort GroupVersionResource for less-common kinds.
func kindToGVR(kind string) schema.GroupVersionResource {
	known := map[string]schema.GroupVersionResource{
		"StatefulSet":             {Group: "apps", Version: "v1", Resource: "statefulsets"},
		"DaemonSet":               {Group: "apps", Version: "v1", Resource: "daemonsets"},
		"ReplicaSet":              {Group: "apps", Version: "v1", Resource: "replicasets"},
		"Job":                     {Group: "batch", Version: "v1", Resource: "jobs"},
		"CronJob":                 {Group: "batch", Version: "v1", Resource: "cronjobs"},
		"ConfigMap":               {Group: "", Version: "v1", Resource: "configmaps"},
		"Secret":                  {Group: "", Version: "v1", Resource: "secrets"},
		"Ingress":                 {Group: "networking.k8s.io", Version: "v1", Resource: "ingresses"},
		"PersistentVolumeClaim":   {Group: "", Version: "v1", Resource: "persistentvolumeclaims"},
		"PersistentVolume":        {Group: "", Version: "v1", Resource: "persistentvolumes"},
		"ServiceAccount":          {Group: "", Version: "v1", Resource: "serviceaccounts"},
		"HorizontalPodAutoscaler": {Group: "autoscaling", Version: "v2", Resource: "horizontalpodautoscalers"},
	}
	if gvr, ok := known[kind]; ok {
		return gvr
	}
	// Best-effort: lowercase plural, core API
	resource := strings.ToLower(kind) + "s"
	return schema.GroupVersionResource{Group: "", Version: "v1", Resource: resource}
}
