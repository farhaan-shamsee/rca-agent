# MCP Server — RCA Knowledge Base for AI Assistants

## Overview

The RCA Agent can run as an **MCP (Model Context Protocol) server**, exposing accumulated RCA documents as searchable knowledge to AI assistants like GitHub Copilot, Claude, and Cursor. When a developer hits a problem, the AI automatically checks past RCAs and surfaces relevant root causes and fixes — without the developer needing to know the RCA repository exists.

MCP is an open standard (by Anthropic) that lets AI assistants connect to external tools and data sources via a standardized JSON-RPC protocol. Think of it as a plugin system for AI.

## How It Works

```
Developer hits a problem in VS Code / IDE
        │
        ▼
AI Assistant (Copilot / Claude / Cursor)
        │
        ▼ (MCP protocol — stdio)
rca-agent serve (MCP Server)
        │
        ▼
Reads & searches RCA markdown files from local directory
        │
        ▼
Returns matching past RCAs to the AI assistant
        │
        ▼
AI uses past RCA knowledge to help the developer debug the issue
```

**Example interaction:**

> **Developer:** "Why is my pod failing with ErrImagePull on my-cluster?"
>
> **Copilot** *(automatically calls `search_rcas`)*: "This issue was seen before on 2026-04-22. The root cause was an invalid image tag. The fix was correcting the tag to `nginx:latest`. See RCA: 2026-04-22-broken-app-image-fix.md"

## Usage

```bash
# Start MCP server (stdio transport, for IDE integration)
./bin/rca-agent serve --rca-dir ./rca
```

### Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--rca-dir` | `./rca` | Directory containing RCA markdown files |

## MCP Tools Exposed

The server registers three tools that AI assistants can call:

| Tool | Arguments | Description |
|------|-----------|-------------|
| `search_rcas` | `query` (string, required), `cluster` (string, optional), `severity` (string, optional) | Full-text search across RCA documents — matches against title, summary, root cause, fix, and prevention sections |
| `get_rca` | `filename` (string, required) | Retrieve a specific RCA document by filename |
| `list_rcas` | `cluster` (string, optional), `severity` (string, optional), `limit` (int, optional) | List available RCAs with metadata, optionally filtered by cluster or severity |

## IDE Configuration

### VS Code (GitHub Copilot)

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

### Claude Desktop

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

## Implementation Plan

### Phase 1.6 — MCP Server (RCA Knowledge Base)

- [x] Add `github.com/mark3labs/mcp-go` dependency
- [x] Create `cmd/serve.go` — new `serve` subcommand that starts an MCP server over stdio
- [x] Create `internal/mcpserver/search.go` — load RCA markdown files from a directory, parse frontmatter (date, cluster, severity), build in-memory index
- [x] Create `internal/mcpserver/server.go` — register MCP tools: `search_rcas`, `get_rca`, `list_rcas`
- [x] Implement `search_rcas` — keyword matching against RCA title, summary, root cause, and fix sections
- [x] Implement `get_rca` — return full RCA markdown content by filename
- [x] Implement `list_rcas` — list all RCAs with metadata, filterable by cluster/severity
- [x] Add `--rca-dir` flag (default: `./rca`) pointing to the directory of RCA markdown files
- [x] Write tests using table-driven tests
- [x] Document MCP server setup in main README

## Planned Project Structure

```
cmd/
  └── serve.go               # MCP server subcommand, flag wiring
internal/
  └── mcpserver/
      ├── server.go           # MCP server setup, tool registration
      ├── server_test.go
      ├── search.go           # RCA file loading, parsing, keyword search
      └── search_test.go
```

## Architecture Decisions

| Decision | Choice | Rationale |
|----------|--------|-----------|
| Transport | stdio | Simplest for IDE integration — Copilot/Claude configure it as a command. No HTTP server to manage. Can add streamable-HTTP later for remote access |
| Search | In-memory keyword matching | RCA volume is small (tens to hundreds of files). No need for a database or vector embeddings initially. Can upgrade to semantic search later |
| SDK | `github.com/mark3labs/mcp-go` | Dominant Go MCP SDK (8.7k+ stars, actively maintained, complete spec implementation) |
| Phase | 1.6 (before Phase 2) | Low-effort, high-value. The read side complements the existing write side immediately |

## Relationship to Existing RCA Agent

The MCP server is the **read side** — the existing CLI (`rca-agent generate`) is the **write side**. They work together:

1. Operators generate RCAs with `rca-agent generate` → markdown files accumulate in a git repo
2. Developers configure `rca-agent serve` as an MCP server in their IDE
3. AI assistants automatically search past RCAs when developers ask for help debugging issues
4. Every new RCA generated makes the system smarter for the next developer
