# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Build & Test

```bash
make build          # go build → bin/rca-agent
make test           # go test -race ./...
make vet            # go vet ./...
make lint           # staticcheck ./... (requires staticcheck installed)
make all            # vet + test + build
make docker         # docker build -t rca-agent:dev .
make clean          # rm -rf bin/
```

Run a single test:
```bash
go test -run TestFunctionName ./internal/gather/
```

## Architecture

Go CLI (Cobra) that generates Root Cause Analysis documents for Kubernetes incidents using an LLM. Four subcommands share a common pipeline:

**Pipeline flow:** Context Gathering → Prompt Building → LLM Generation → Git Publishing

| Subcommand | Trigger | Description |
|---|---|---|
| `generate` | Manual, operator-invoked | One-shot RCA from a fix description |
| `serve` | MCP stdio server | Exposes RCA archive to AI assistants (search/get/list) |
| `poll` | Argo Events Job (scheduled) | Polls GitLab for `fix` commits, auto-generates + publishes RCAs |
| `watch` | Long-lived K8s informer | Detects workload recovery from Warning events, auto-generates RCAs |

### Key interfaces

- **`llm.Client`** (`internal/llm/client.go`) — single `Generate(ctx, prompt) (string, error)` method. Two implementations: `AzureClient` (recommended) and `OllamaClient`.
- **`gather.Gatherer`** (`internal/gather/gather.go`) — single `Gather(ctx) (*Result, error)` method. Three implementations: `K8sGatherer` (client-go events), `ArgoCDGatherer` (REST API), `GitGatherer` (os/exec git log). `GatherAll` runs all gatherers, skipping failures with warnings.
- **`rca.Generator`** (`internal/rca/generator.go`) — combines prompt building (`BuildPrompt`) with `llm.Client.Generate`. Prompt includes platform auto-detection from cluster name and context data.
- **`publisher.GitPublisher`** (`internal/publisher/git.go`) — creates branch, commits RCA markdown, pushes. Branch name format: `{prefix}{date}-{slug}-{sha}`.
- **`watcher.Watcher`** (`internal/watcher/watcher.go`) — uses client-go informers on Warning events, groups by workload, fires `IncidentCallback` after recovery delay. Has cooldown dedup per workload.
- **MCP Server** (`internal/mcpserver/`) — uses `mark3labs/mcp-go`, exposes `search_rcas`, `get_rca`, `list_rcas` tools over stdio. `RCAIndex` (`search.go`) parses RCA markdown metadata.

### Shared helpers

`cmd/generate.go` exports `newLLMClient()` and `cloneRepo()` — reused by `poll` and `watch` commands. Flag variables are package-level in each `cmd/*.go` file (not shared across commands).

## Environment Variables

| Variable | Used by |
|---|---|
| `AZURE_OPENAI_API_KEY` | Azure LLM backend |
| `GITLAB_TOKEN` | `poll` and `watch` commands (git clone auth) |
| `ARGOCD_AUTH_TOKEN` | ArgoCD context gatherer |

## Module

`github.com/farhaan-shamsee/rca-agent` — Go 1.25, Cobra CLI, client-go for K8s, `mark3labs/mcp-go` for MCP server.
