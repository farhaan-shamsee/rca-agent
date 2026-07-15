# RCA Agent — AI Assistant Instructions

## Key Architecture

- **Language:** Go 1.25, module `github.com/farhaan-shamsee/rca-agent`
- **CLI:** Cobra-based with subcommands: `generate`, `poll`, `serve`, `watch`
- **LLM:** Pluggable `llm.Client` interface — Azure OpenAI (recommended) + Ollama
- **Context Gathering:** K8s events (client-go), ArgoCD sync history (REST API), git commits (os/exec)
- **GitLab Polling:** REST API v4 with redirect detection (no auto-follow for SSO)
- **Publishing:** Git clone + branch + commit + push with SHA-suffixed branch names
- **MCP Server:** `mark3labs/mcp-go` over stdio, exposes `search_rcas`, `get_rca`, `list_rcas`
- **Container:** Multi-stage Dockerfile, alpine:3.21 + git, non-root user
- **Event Trigger:** Argo Events Calendar EventSource → Sensor → K8s Job

## Project Structure

```
rca-agent/
├── cmd/
│   ├── root.go          # CLI entry, signal handling
│   ├── generate.go      # generate subcommand
│   ├── poll.go          # poll subcommand (GitLab polling + auto RCA)
│   ├── serve.go         # MCP server subcommand
│   └── watch.go         # autonomous watcher subcommand
├── internal/
│   ├── gather/          # Context gatherers (K8s, ArgoCD, Git)
│   ├── gitpoll/         # GitLab REST API client
│   ├── llm/             # LLM client interface + Azure/Ollama backends
│   ├── mcpserver/       # MCP server (search, index, tool registration)
│   ├── publisher/       # Git publisher (branch, commit, push)
│   ├── rca/             # RCA generator + prompt builder
│   └── watcher/         # K8s event watcher with recovery detection
├── docs/
│   └── MCP_SERVER.md    # MCP server documentation
├── manifests/           # Argo Events + RBAC manifests
├── rca/                 # Sample generated RCA documents
├── main.go
├── Dockerfile
├── Makefile
└── go.mod
```
