# kube-ai

**AI-powered Kubernetes diagnostics in your terminal.** Connect to your live cluster, collect resource state, events, and logs, and get a plain-English diagnosis with copy-pasteable fixes — powered by Claude, GPT-4, or a local Ollama model.

![demo](./demo.gif)

---

## Features

- **`explain`** — Diagnose any Kubernetes resource (pods, deployments, nodes, services, and more)
- **`watch`** — Continuously monitor a resource and re-analyze at a configurable interval
- **`audit`** — Scan an entire namespace and report on all unhealthy pods, sorted by severity
- **`configure`** — Interactive setup with a test connection step
- Supports **Anthropic Claude**, **OpenAI**, and **Ollama** (local)
- Streaming responses — see the diagnosis as it's generated
- Beautiful terminal rendering with syntax-highlighted markdown

---

## Installation

### Go install (recommended)
```bash
go install github.com/thakurpr/kube-ai@latest
```

### Homebrew (coming soon)
```bash
brew install thakurpr/tap/kube-ai
```

### Binary download
Download the latest release from [GitHub Releases](https://github.com/thakurpr/kube-ai/releases).

---

## Quick Start

```bash
# 1. Set your API key
export ANTHROPIC_API_KEY=sk-ant-...

# 2. Run your first diagnosis
kube-ai explain pod/my-crashing-pod -n production

# 3. (Optional) Save config
kube-ai configure
```

---

## Commands

### `kube-ai explain <resource>/<name>`

Analyze a single Kubernetes resource.

```bash
# Pod
kube-ai explain pod/my-app-7d8f9b-xkp2q -n production

# Deployment
kube-ai explain deploy/my-app -n staging

# Node
kube-ai explain node/ip-10-0-1-42

# Service
kube-ai explain svc/my-service -n default

# Any resource type
kube-ai explain statefulset/postgres -n databases
```

**Flags:**

| Flag | Description |
|------|-------------|
| `-n, --namespace` | Kubernetes namespace |
| `--no-logs` | Skip log collection (faster) |
| `--log-lines N` | Override number of log lines to collect |
| `--dry-run` | Print assembled context without calling the LLM |
| `--raw` | Plain text output, no markdown rendering |
| `--provider` | Override LLM provider (anthropic\|openai\|ollama) |
| `--timeout` | Kubernetes API timeout (default: 30s) |

---

### `kube-ai watch <resource>/<name>`

Continuously monitor and re-analyze a resource.

```bash
kube-ai watch pod/my-app-xyz --interval 30s
kube-ai watch deployment/my-app --until-healthy
```

**Flags:**

| Flag | Description |
|------|-------------|
| `--interval` | Re-analyze interval (default: 30s) |
| `--until-healthy` | Stop when health score is 🟢 |
| `--no-logs` | Skip log collection |

---

### `kube-ai audit [namespace/<name>]`

Scan all non-healthy pods in a namespace.

```bash
# Audit current context namespace
kube-ai audit

# Audit a specific namespace
kube-ai audit -n production
kube-ai audit namespace/staging
```

---

### `kube-ai configure`

Interactive configuration wizard.

```bash
kube-ai configure
```

---

## Configuration

Settings are stored in `~/.kube-ai/config.yaml`.

| Field | Default | Description |
|-------|---------|-------------|
| `provider` | `anthropic` | LLM provider: `anthropic`, `openai`, `ollama` |
| `api_key` | env var | API key (overridden by `ANTHROPIC_API_KEY` / `OPENAI_API_KEY`) |
| `model` | `claude-sonnet-4-20250514` | Model name |
| `ollama_url` | `http://localhost:11434` | Ollama server URL |
| `ollama_model` | `llama3` | Ollama model name |
| `max_log_lines` | `150` | Log lines to collect per container |
| `max_tokens` | `4096` | Max response tokens |
| `kubeconfig` | `~/.kube/config` | Path to kubeconfig |
| `namespace` | context default | Default namespace |

**Example `~/.kube-ai/config.yaml`:**

```yaml
provider: anthropic
model: claude-sonnet-4-20250514
max_log_lines: 200
max_tokens: 8192
```

Environment variables always take precedence over config file values:
- `ANTHROPIC_API_KEY` — Anthropic API key
- `OPENAI_API_KEY` — OpenAI API key
- `KUBECONFIG` — Path to kubeconfig

---

## Supported Resources

| Alias | Kind |
|-------|------|
| `pod`, `pods`, `po` | Pod |
| `deployment`, `deployments`, `deploy` | Deployment |
| `service`, `services`, `svc` | Service |
| `node`, `nodes`, `no` | Node |
| `statefulset`, `sts` | StatefulSet |
| `daemonset`, `ds` | DaemonSet |
| `job` | Job |
| `cronjob`, `cj` | CronJob |
| `configmap`, `cm` | ConfigMap |
| `secret` | Secret |
| `ingress`, `ing` | Ingress |
| `pvc` | PersistentVolumeClaim |
| any other resource | Generic (dynamic client) |

---

## Response Format

Every diagnosis follows this structure:

```
## 🩺 Diagnosis
What is wrong (or confirmation that everything is healthy).

## 🔍 Root Cause
• Specific events, log lines, or metrics that explain why.

## 🔧 Fix
1. kubectl command to apply the fix
2. Additional steps if needed

## ⚠️ Watch Out For
Related issues or preemptive warnings.

## 📊 Health Score
Health: 🟢 Healthy | 🟡 Degraded | 🔴 Critical
```

---

## Contributing

Contributions are welcome! Please:

1. Fork the repository
2. Create a feature branch (`git checkout -b feature/my-feature`)
3. Commit your changes (`git commit -m 'feat: add my feature'`)
4. Push to the branch (`git push origin feature/my-feature`)
5. Open a Pull Request

### Development setup

```bash
git clone https://github.com/thakurpr/kube-ai
cd kube-ai
go mod tidy
go build ./...

# Test against a real cluster
export ANTHROPIC_API_KEY=sk-ant-...
go run . explain pod/my-pod -n default
```

### Running without a cluster (dry run)

```bash
go run . explain pod/my-pod --dry-run
```

---

## License

MIT — see [LICENSE](./LICENSE) for details.
