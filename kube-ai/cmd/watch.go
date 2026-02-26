package cmd

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"
	kubecontext "github.com/thakurpr/kube-ai/internal/context"
	"github.com/thakurpr/kube-ai/internal/llm"
	"github.com/thakurpr/kube-ai/internal/render"
	"github.com/thakurpr/kube-ai/pkg/kube"
)

var watchFlags struct {
	interval     time.Duration
	untilHealthy bool
	noLogs       bool
}

var watchCmd = &cobra.Command{
	Use:   "watch <resource>/<name>",
	Short: "Continuously monitor a resource and re-analyze at each interval",
	Long: `Watch re-analyzes a resource at a configurable interval and clears the
screen between runs. Press Ctrl+C to stop.

Examples:
  kube-ai watch pod/my-app-xyz -n production --interval 30s
  kube-ai watch deployment/my-app --until-healthy`,
	Args: cobra.ExactArgs(1),
	RunE: runWatch,
}

func init() {
	watchCmd.Flags().DurationVar(&watchFlags.interval, "interval", 30*time.Second, "re-analyze interval")
	watchCmd.Flags().BoolVar(&watchFlags.untilHealthy, "until-healthy", false, "stop watching once health score is 🟢 Healthy")
	watchCmd.Flags().BoolVar(&watchFlags.noLogs, "no-logs", false, "skip log collection")
}

func runWatch(cmd *cobra.Command, args []string) error {
	cfg, err := loadConfig()
	if err != nil {
		render.PrintError(err, "Run 'kube-ai configure' to set up your config.")
		return nil
	}

	kind, name, err := parseResourceArg(args[0])
	if err != nil {
		return err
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

	for {
		render.ClearScreen()
		fmt.Printf("kube-ai watch — %s/%s @ %s\n", kind, name, time.Now().Format("15:04:05"))
		fmt.Println(strings.Repeat("─", 60))

		response := runWatchIteration(cfg.MaxLogLines, clients, llmClient, kind, name, namespace)

		if watchFlags.untilHealthy && isHealthy(response) {
			fmt.Println("\n✓ Resource is healthy. Stopping watch.")
			break
		}

		fmt.Printf("\n\nNext check in %s (Ctrl+C to stop)...\n", watchFlags.interval)
		time.Sleep(watchFlags.interval)
	}

	return nil
}

// runWatchIteration performs one collect+analyze cycle and returns the response text.
func runWatchIteration(maxLogLines int, clients *kube.KubeClients, llmClient llm.LLMClient, kind, name, namespace string) string {
	ctx, cancel := context.WithTimeout(context.Background(), globals.timeout)
	defer cancel()

	stopSpinner := render.Spinner("Collecting cluster data...")
	snap, err := collectResource(ctx, clients, kind, name, namespace, maxLogLines, watchFlags.noLogs)
	stopSpinner()

	if err != nil {
		render.PrintError(err, "")
		return ""
	}

	truncated := kubecontext.Truncate(snap)
	contextText := kubecontext.Build(truncated)
	userPrompt := llm.UserPromptTemplate(contextText, snap.Kind, snap.Name, snap.Namespace)

	stopLLMSpinner := render.Spinner("Analyzing...")
	var responseStarted bool

	response, err := llmClient.Complete(ctx, llm.SystemPrompt, userPrompt, func(chunk string) {
		if !responseStarted {
			stopLLMSpinner()
			responseStarted = true
		}
		if globals.raw {
			fmt.Print(chunk)
		}
	})

	if !responseStarted {
		stopLLMSpinner()
	}

	if err != nil {
		render.PrintError(err, "Check your API key and network connection.")
		return ""
	}

	if !globals.raw {
		render.PrintResponse(response, false)
	}

	return response
}

// isHealthy returns true if the LLM response indicates a green health score.
func isHealthy(response string) bool {
	return strings.Contains(response, "🟢") || strings.Contains(strings.ToLower(response), "health: healthy")
}
