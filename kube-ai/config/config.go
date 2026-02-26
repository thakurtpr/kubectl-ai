// Package config manages kube-ai configuration stored in ~/.kube-ai/config.yaml.
package config

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

const (
	DefaultProvider    = "anthropic"
	DefaultModel       = "claude-sonnet-4-20250514"
	DefaultOllamaURL   = "http://localhost:11434"
	DefaultOllamaModel = "llama3"
	DefaultMaxLogLines = 150
	DefaultMaxTokens   = 4096
)

// Config holds all kube-ai settings. Fields map directly to ~/.kube-ai/config.yaml keys.
type Config struct {
	Provider    string `yaml:"provider"`      // "anthropic" | "openai" | "ollama"
	APIKey      string `yaml:"api_key"`       // overridden by ANTHROPIC_API_KEY / OPENAI_API_KEY at runtime
	Model       string `yaml:"model"`         // default: "claude-sonnet-4-20250514"
	OllamaURL   string `yaml:"ollama_url"`    // default: "http://localhost:11434"
	OllamaModel string `yaml:"ollama_model"`  // default: "llama3"
	MaxLogLines int    `yaml:"max_log_lines"` // default: 150
	MaxTokens   int    `yaml:"max_tokens"`    // default: 4096
	Kubeconfig  string `yaml:"kubeconfig"`    // default: "" (uses KUBECONFIG env or ~/.kube/config)
	Namespace   string `yaml:"namespace"`     // default: "" (uses current context namespace)
}

// Default returns a Config with all default values applied.
func Default() *Config {
	return &Config{
		Provider:    DefaultProvider,
		Model:       DefaultModel,
		OllamaURL:   DefaultOllamaURL,
		OllamaModel: DefaultOllamaModel,
		MaxLogLines: DefaultMaxLogLines,
		MaxTokens:   DefaultMaxTokens,
	}
}

// configDir returns the path to ~/.kube-ai/.
func configDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("getting home directory: %w", err)
	}
	return filepath.Join(home, ".kube-ai"), nil
}

// configPath returns the full path to the config file.
func configPath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.yaml"), nil
}

// Load reads the config from disk. If the file does not exist, returns defaults.
// Environment variables always override file values.
func Load() (*Config, error) {
	cfg := Default()

	path, err := configPath()
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			applyEnvOverrides(cfg)
			return cfg, nil
		}
		return nil, fmt.Errorf("reading config file %s: %w", path, err)
	}

	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parsing config file %s: %w", path, err)
	}

	// Apply defaults for zero values
	if cfg.Provider == "" {
		cfg.Provider = DefaultProvider
	}
	if cfg.Model == "" {
		cfg.Model = DefaultModel
	}
	if cfg.OllamaURL == "" {
		cfg.OllamaURL = DefaultOllamaURL
	}
	if cfg.OllamaModel == "" {
		cfg.OllamaModel = DefaultOllamaModel
	}
	if cfg.MaxLogLines == 0 {
		cfg.MaxLogLines = DefaultMaxLogLines
	}
	if cfg.MaxTokens == 0 {
		cfg.MaxTokens = DefaultMaxTokens
	}

	applyEnvOverrides(cfg)
	return cfg, nil
}

// applyEnvOverrides replaces API keys from environment variables (env takes precedence over file).
func applyEnvOverrides(cfg *Config) {
	if key := os.Getenv("ANTHROPIC_API_KEY"); key != "" && (cfg.Provider == "anthropic" || cfg.Provider == "") {
		cfg.APIKey = key
	}
	if key := os.Getenv("OPENAI_API_KEY"); key != "" && cfg.Provider == "openai" {
		cfg.APIKey = key
	}
	// Also allow a generic KUBE_AI_API_KEY override
	if key := os.Getenv("KUBE_AI_API_KEY"); key != "" {
		cfg.APIKey = key
	}
}

// Save writes the config to ~/.kube-ai/config.yaml, creating the directory if needed.
func Save(cfg *Config) error {
	dir, err := configDir()
	if err != nil {
		return err
	}

	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("creating config directory %s: %w", dir, err)
	}

	path := filepath.Join(dir, "config.yaml")

	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshaling config: %w", err)
	}

	if err := os.WriteFile(path, data, 0600); err != nil {
		return fmt.Errorf("writing config file %s: %w", path, err)
	}

	return nil
}

// Path returns the filesystem path of the config file.
func Path() (string, error) {
	return configPath()
}
