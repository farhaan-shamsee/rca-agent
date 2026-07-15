package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/farhaan-shamsee/rca-agent/internal/mcpserver"
)

var (
	rcaDir string
)

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Start MCP server exposing RCA documents as searchable knowledge",
	Long: `Start an MCP (Model Context Protocol) server over stdio that exposes
RCA documents as searchable knowledge to AI assistants like GitHub Copilot,
Claude, and Cursor.

The server provides three tools:
  - search_rcas: Full-text search across RCA documents
  - get_rca: Retrieve a specific RCA document by filename
  - list_rcas: List available RCAs with metadata

Example IDE configuration (VS Code .vscode/mcp.json):
  {
    "servers": {
      "rca-knowledge-base": {
        "command": "/path/to/rca-agent",
        "args": ["serve", "--rca-dir", "/path/to/rca-docs"]
      }
    }
  }`,
	RunE: func(cmd *cobra.Command, args []string) error {
		srv, err := mcpserver.New(rcaDir)
		if err != nil {
			return fmt.Errorf("failed to create MCP server: %w", err)
		}

		return srv.ServeStdio()
	},
}

func init() {
	serveCmd.Flags().StringVar(&rcaDir, "rca-dir", "./rca", "Directory containing RCA markdown files")

	rootCmd.AddCommand(serveCmd)
}
