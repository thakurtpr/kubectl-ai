// Package cmd contains all kube-ai CLI commands built on cobra.
package cmd

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"
	"github.com/thakurpr/kube-ai/config"
	"github.com/thakurpr/kube-ai/internal/llm"
	"github.com/thakurpr/kube-ai/pkg/kube"
)

// globalFlags holds flags shared by all commands.
type globalFlags struct {
	kubeconfig string
	namespace  string
	provider   string
	timeout    time.Duration
	raw        bool
}

var globals globalFlags

var rootCmd = &cobra.Command{
	Use:   "kube-ai",
	Short: "Kubernetes Cluster Copilot — AI-powered cluster diagnostics in your terminal",
	Long: `kube-ai connects to your Kubernetes cluster, collects resource state, events,
and logs, then uses an LLM to provide plain-English diagnoses with actionable fixes.`,
}

// Execute runs the root command. Called from main.
func Execute() {
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func init() {
	rootCmd.PersistentFlags().StringVar(&globals.kubeconfig, "kubeconfig", "", "path to kubeconfig (default: $KUBECONFIG or ~/.kube/config)")
	rootCmd.PersistentFlags().StringVarP(&globals.namespace, "namespace", "n", "", "Kubernetes namespace (default: current context namespace)")
	rootCmd.PersistentFlags().StringVar(&globals.provider, "provider", "", "override LLM provider (anthropic|openai|ollama)")
	rootCmd.PersistentFlags().DurationVar(&globals.timeout, "timeout", 30*time.Second, "timeout for Kubernetes API calls")
	rootCmd.PersistentFlags().BoolVar(&globals.raw, "raw", false, "raw text output, skip markdown rendering")

	rootCmd.AddCommand(explainCmd)
	rootCmd.AddCommand(watchCmd)
	rootCmd.AddCommand(auditCmd)
	rootCmd.AddCommand(configureCmd)
}

// loadConfig loads the config, applies CLI overrides, and returns it.
func loadConfig() (*config.Config, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, fmt.Errorf("loading config: %w", err)
	}
	if globals.provider != "" {
		cfg.Provider = globals.provider
	}
	if globals.namespace != "" {
		cfg.Namespace = globals.namespace
	}
	if globals.kubeconfig != "" {
		cfg.Kubeconfig = globals.kubeconfig
	}
	return cfg, nil
}

// buildKubeClients creates Kubernetes clients from the resolved kubeconfig.
func buildKubeClients(cfg *config.Config) (*kube.KubeClients, error) {
	clients, err := kube.NewKubeClients(cfg.Kubeconfig)
	if err != nil {
		return nil, fmt.Errorf("connecting to cluster: %w", err)
	}
	// If no namespace specified in config or flag, use the context default.
	if cfg.Namespace == "" {
		cfg.Namespace = clients.Namespace
	}
	return clients, nil
}

// buildLLMClient creates the configured LLM client.
func buildLLMClient(cfg *config.Config) (llm.LLMClient, error) {
	switch cfg.Provider {
	case "anthropic", "":
		return llm.NewAnthropicClient(cfg.APIKey, cfg.Model, cfg.MaxTokens), nil
	case "openai":
		return llm.NewOpenAIClient(cfg.APIKey, cfg.Model, cfg.MaxTokens), nil
	case "ollama":
		return llm.NewOllamaClient(cfg.OllamaURL, cfg.OllamaModel), nil
	default:
		return nil, fmt.Errorf("unknown provider %q — use anthropic, openai, or ollama", cfg.Provider)
	}
}

// newContext returns a context with the configured timeout.
func newContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), globals.timeout)
}
