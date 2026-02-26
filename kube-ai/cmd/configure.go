package cmd

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"
	"github.com/thakurpr/kube-ai/config"
	"github.com/thakurpr/kube-ai/internal/llm"
	"github.com/thakurpr/kube-ai/internal/render"
)

var configureCmd = &cobra.Command{
	Use:   "configure",
	Short: "Interactive setup for kube-ai configuration",
	Long: `Configure walks you through setting up your LLM provider, API keys,
and preferences. Settings are saved to ~/.kube-ai/config.yaml.`,
	RunE: runConfigure,
}

func runConfigure(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		// Start fresh on load error
		cfg = config.Default()
	}

	render.PrintInfo("Welcome to kube-ai configuration")
	fmt.Println()

	// Provider selection
	provider := cfg.Provider
	if provider == "" {
		provider = "anthropic"
	}

	apiKey := cfg.APIKey
	model := cfg.Model
	ollamaURL := cfg.OllamaURL
	ollamaModel := cfg.OllamaModel
	maxLogLines := cfg.MaxLogLines
	maxTokens := cfg.MaxTokens

	// Convert int fields to strings for huh input
	maxLogLinesStr := fmt.Sprintf("%d", maxLogLines)
	maxTokensStr := fmt.Sprintf("%d", maxTokens)

	form := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("LLM Provider").
				Description("Choose which AI provider to use for analysis.").
				Options(
					huh.NewOption("Anthropic (Claude) — recommended", "anthropic"),
					huh.NewOption("OpenAI (GPT-4)", "openai"),
					huh.NewOption("Ollama (local, no API key required)", "ollama"),
				).
				Value(&provider),
		),

		huh.NewGroup(
			huh.NewInput().
				Title("API Key").
				Description("Your API key. Leave empty to use ANTHROPIC_API_KEY / OPENAI_API_KEY env var.").
				EchoMode(huh.EchoModePassword).
				Value(&apiKey),

			huh.NewInput().
				Title("Model").
				Description("Model name (e.g. claude-sonnet-4-20250514 for Anthropic, gpt-4o for OpenAI).").
				Value(&model),
		).WithHideFunc(func() bool { return provider == "ollama" }),

		huh.NewGroup(
			huh.NewInput().
				Title("Ollama URL").
				Description("Base URL of your Ollama instance.").
				Value(&ollamaURL),

			huh.NewInput().
				Title("Ollama Model").
				Description("Model to use with Ollama (e.g. llama3, mistral).").
				Value(&ollamaModel),
		).WithHideFunc(func() bool { return provider != "ollama" }),

		huh.NewGroup(
			huh.NewInput().
				Title("Max Log Lines").
				Description("Maximum log lines to collect per container.").
				Value(&maxLogLinesStr),

			huh.NewInput().
				Title("Max Tokens").
				Description("Maximum response tokens from the LLM.").
				Value(&maxTokensStr),
		),
	)

	if err := form.Run(); err != nil {
		if strings.Contains(err.Error(), "user aborted") {
			fmt.Println("Configuration cancelled.")
			return nil
		}
		return fmt.Errorf("configure form: %w", err)
	}

	// Parse int fields back
	fmt.Sscanf(maxLogLinesStr, "%d", &maxLogLines)
	fmt.Sscanf(maxTokensStr, "%d", &maxTokens)
	if maxLogLines <= 0 {
		maxLogLines = config.DefaultMaxLogLines
	}
	if maxTokens <= 0 {
		maxTokens = config.DefaultMaxTokens
	}

	cfg.Provider = provider
	cfg.APIKey = apiKey
	cfg.Model = model
	cfg.OllamaURL = ollamaURL
	cfg.OllamaModel = ollamaModel
	cfg.MaxLogLines = maxLogLines
	cfg.MaxTokens = maxTokens

	// Test LLM connection
	fmt.Println()
	render.PrintInfo("Testing LLM connection...")

	if testErr := testLLMConnection(cfg); testErr != nil {
		render.PrintError(testErr, "Check your API key and provider settings.")
		fmt.Println()

		var proceed bool
		confirm := huh.NewForm(
			huh.NewGroup(
				huh.NewConfirm().
					Title("Save anyway?").
					Description("The connection test failed. Save this config anyway?").
					Value(&proceed),
			),
		)
		if err := confirm.Run(); err != nil || !proceed {
			fmt.Println("Configuration not saved.")
			return nil
		}
	} else {
		fmt.Println("✅ Connection successful!")
	}

	if err := config.Save(cfg); err != nil {
		return fmt.Errorf("saving config: %w", err)
	}

	path, _ := config.Path()
	fmt.Printf("\n✅ Configuration saved to %s\n", path)
	return nil
}

// testLLMConnection sends a minimal prompt to verify the LLM is reachable.
func testLLMConnection(cfg *config.Config) error {
	var llmClient llm.LLMClient
	var err error

	switch cfg.Provider {
	case "anthropic", "":
		llmClient = llm.NewAnthropicClient(cfg.APIKey, cfg.Model, 64)
	case "openai":
		llmClient = llm.NewOpenAIClient(cfg.APIKey, cfg.Model, 64)
	case "ollama":
		llmClient = llm.NewOllamaClient(cfg.OllamaURL, cfg.OllamaModel)
	default:
		return fmt.Errorf("unknown provider: %s", cfg.Provider)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	_, err = llmClient.Complete(ctx, "You are a test assistant.", "Reply with exactly: OK", nil)
	return err
}
