# RCA Agent

Go CLI and Kubernetes-native agent that generates structured Root Cause Analysis documents for cluster incidents using an LLM. It gathers context from K8s events, ArgoCD sync history, and git commits, then produces domain-specific RCAs and pushes them to a knowledge-base repository.

Supports two LLM backends: **Azure OpenAI** (recommended) and **Ollama** (local/self-hosted).

## Subcommands

| Command | Mode | Description |
|---------|------|-------------|
| `generate` | Manual (Phase 1) | Operator runs once after a fix; produces a single RCA from a description |
| `serve` | MCP server (Phase 1.6) | Exposes the RCA archive as searchable knowledge over the Model Context Protocol |
| `poll` | Event-driven (Phase 2) | Polls GitLab for `fix` commits on a schedule and auto-publishes RCAs (driven by Argo Events) |
| `watch` | Autonomous (Phase 3) | Long-lived process; watches K8s Warning events with informers and auto-generates RCAs on workload recovery |

All four subcommands share the same context gathering, prompt builder, LLM client, and git publisher.

## Prerequisites

- Go 1.25+
- One of the following LLM backends:
  - **Azure OpenAI** — endpoint URL, API key, and deployment name
  - **Ollama** — running locally with a model pulled (e.g., `ollama pull llama3.1`)

## Build

```bash
make build
```

## Quick Start

### With Azure OpenAI (recommended)

```bash
export AZURE_OPENAI_API_KEY="your-key-here"

./bin/rca-agent generate \
  --backend azure \
  --endpoint "https://your-azure-openai-resource.openai.azure.com" \
  --model "your-deployment-name" \
  -d "fixed broken deployment image tag" \
  -c my-cluster \
  -s high
```

### With Ollama (local)

```bash
./bin/rca-agent generate \
  -d "fixed broken deployment image tag" \
  -c my-cluster \
  -s high
```

## Automated Polling (`poll` — Phase 2)

Designed to run as a Kubernetes Job triggered by Argo Events on a schedule (default cadence: every 2 min via a Calendar EventSource). Each tick:

1. Calls the GitLab REST API (`/api/v4/projects/{id}/repository/commits`) and filters for commits whose messages contain a keyword (default: `fix`) within the `--since` window.
2. Gathers cluster context (K8s warning events, ArgoCD sync history) for each matching commit.
3. Generates an RCA via the configured LLM backend.
4. Clones the target RCA repo, commits the markdown under `rca/<date>-<slug>-<sha>.md`, and pushes a dedicated branch.
5. Exits cleanly (zero output) if there are no matching commits.

```bash
rca-agent poll \
  --gitlab-url https://gitlab.example.com \
  --project-id 12345 \
  --branch main \
  --keyword fix \
  --since 5m \
  --backend azure \
  --endpoint https://your-resource.openai.azure.com \
  --model gpt-5.4 \
  -c my-cluster \
  -n demo \
  --rca-repo https://gitlab.example.com/your-group/rca-docs.git
```

Required env: `GITLAB_TOKEN` (or `--gitlab-token`), `AZURE_OPENAI_API_KEY` for Azure backend.

Ready-to-apply Kubernetes manifests live in [manifests/](manifests/):

- `eventsource.yaml` — Calendar EventSource (no webhooks required)
- `sensor.yaml` — Sensor that creates a `rca-agent poll` Job per tick
- `rbac.yaml` — ServiceAccount, Role (Job creation), ClusterRole (cluster-wide read of events/pods/nodes)
- `secrets.yaml` — Template for Azure key, GitLab PAT, ArgoCD token
- `argo-events-install.yaml` — Argo Events controller install

## Autonomous Watcher (`watch` — Phase 3)

A long-lived process that watches Kubernetes Warning events using client-go informers and detects "workload recovered" patterns — no commit-message trigger required.

1. Starts informers on `core/v1/Event`, filtered to `type=Warning` (cluster-wide or scoped via `-n`).
2. Groups warnings by workload (Deployment, StatefulSet, etc.).
3. When a workload has had warnings and then sees no new ones for `--recovery-delay` (default `3m`), it declares recovery and emits an `Incident`.
4. A per-workload cooldown (`--cooldown`, default `10m`) suppresses duplicate RCAs.
5. On each incident: gathers context → calls the LLM → clones the RCA repo → commits and pushes a branch.

```bash
rca-agent watch \
  --backend azure \
  --endpoint https://your-resource.openai.azure.com \
  --model gpt-5.4 \
  -c my-cluster \
  -n demo \
  --recovery-delay 3m \
  --cooldown 10m \
  --rca-repo https://gitlab.example.com/your-group/rca-docs.git
```

Use `--dry-run` to print detected incidents and the assembled prompt without calling the LLM or pushing. Required env when not in dry-run: `GITLAB_TOKEN`, `AZURE_OPENAI_API_KEY` (for Azure).

## MCP Server (AI Assistant Integration)

The RCA Agent can run as an MCP (Model Context Protocol) server, exposing accumulated RCA documents as searchable knowledge to AI assistants like GitHub Copilot, Claude, and Cursor.

### Start the Server

```bash
./bin/rca-agent serve --rca-dir ./rca
```

### MCP Tools

| Tool | Description |
|------|-------------|
| `search_rcas` | Full-text search across RCA documents |
| `get_rca` | Retrieve a specific RCA by filename |
| `list_rcas` | List available RCAs with metadata |

### VS Code Configuration

Add to `.vscode/mcp.json` in your workspace:

```json
{
  "servers": {
    "rca-knowledge-base": {
      "command": "/path/to/rca-agent",
      "args": ["serve", "--rca-dir", "/path/to/rca-docs"]
    }
  }
}
```

### Claude Desktop Configuration

Add to `claude_desktop_config.json`:

```json
{
  "mcpServers": {
    "rca-knowledge-base": {
      "command": "/path/to/rca-agent",
      "args": ["serve", "--rca-dir", "/path/to/rca-docs"]
    }
  }
}
```

Once configured, AI assistants can automatically search past RCAs when you ask for help debugging issues.

## Usage

```bash
./bin/rca-agent generate \
  --backend azure \
  --endpoint "https://your-resource.openai.azure.com" \
  --model "gpt-5.4" \
  -d "Fixed broken-app deployment - image tag was invalid, corrected to nginx:latest" \
  -c my-cluster \
  -s high \
  -n demo \
  --kubeconfig ~/.kube/config \
  --since 10m
```

### LLM Backend Flags

| Flag | Short | Default | Description |
|------|-------|---------|-------------|
| `--backend` | | `ollama` | LLM backend: `ollama` or `azure` |
| `--endpoint` | `-e` | `http://localhost:11434` (ollama) | LLM API endpoint URL |
| `--model` | `-m` | `llama3.1` (ollama) | Model or deployment name |
| `--azure-key` | | `$AZURE_OPENAI_API_KEY` | Azure OpenAI API key |
| `--azure-api-version` | | `2024-12-01-preview` | Azure OpenAI API version |

### RCA Flags

| Flag | Short | Default | Description |
|------|-------|---------|-------------|
| `--description` | `-d` | *(required)* | Summary of the fix applied |
| `--cluster` | `-c` | | Cluster name |
| `--severity` | `-s` | `medium` | `low`, `medium`, `high`, `critical` |

### Context Gathering Flags

| Flag | Short | Default | Description |
|------|-------|---------|-------------|
| `--namespace` | `-n` | all | K8s namespace filter for events |
| `--kubeconfig` | | auto-detect | Path to kubeconfig |
| `--argocd-server` | | | ArgoCD server URL |
| `--argocd-token` | | `$ARGOCD_AUTH_TOKEN` | ArgoCD API token |
| `--argocd-app` | | | ArgoCD application filter |
| `--since` | | `1h` | Time window for context gathering |
| `--no-context` | | `false` | Skip context gathering entirely |
| `--argocd-insecure` | | `false` | Skip TLS verification for ArgoCD server |

### Output & Publishing Flags

| Flag | Short | Default | Description |
|------|-------|---------|-------------|
| `--output` | `-o` | | Save RCA to file (e.g., `rca/2026-04-22-fix.md`) |
| `--publish` | | `false` | Create git branch, commit, and push the RCA file |
| `--repo` | | `.` | Path to git repo for publishing |
| `--branch-prefix` | | `rca/` | Prefix for auto-created branch name |

## Context Gathering

The agent automatically collects context from three sources before calling the LLM. All sources are optional — if a source is unreachable, a warning is printed and the agent continues with whatever context is available.

- **K8s Warning Events** — via client-go, filtered by namespace and time window. Supports both kubeconfig and in-cluster mode.
- **ArgoCD Sync History** — via REST API with bearer token auth (requires `--argocd-server` and token via `--argocd-token` or `$ARGOCD_AUTH_TOKEN`).
- **Git Commits** — recent commits from the current working directory via `git log`.

Use `--no-context` to skip all context gathering and generate an RCA from the description alone.

## Test

```bash
make test    # go test -race ./...
make vet     # go vet
make lint    # staticcheck
make all     # vet + test + build
make docker  # docker build -t rca-agent:dev .
make clean   # rm -rf bin
```

## Docker

```bash
make docker                          # build with default tag rca-agent:dev
make docker IMAGE_TAG=myrepo:v1.0    # build with custom tag
```

The image uses a multi-stage build (Go 1.25.1 alpine builder → `alpine:3.21` runtime with `git`, ~44 MB) and runs as a non-root user.

## Output

Generates a markdown RCA with sections: Summary, Timeline, Root Cause, Fix Applied, and Prevention. The LLM is instructed to never fabricate details — unknown information is marked with `[UNKNOWN — operator to fill in]` and inferred details with `[INFERRED — operator to verify]`.

## Contributing

Contributions are welcome! See [CONTRIBUTING.md](CONTRIBUTING.md) for guidelines.

## License

This project is licensed under the Apache License 2.0 — see the [LICENSE](LICENSE) file for details.
