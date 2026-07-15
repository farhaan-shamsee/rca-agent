package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// Server wraps the MCP server with RCA knowledge base capabilities.
type Server struct {
	mcpServer *server.MCPServer
	index     *RCAIndex
}

// New creates a new MCP server for RCA knowledge base.
func New(rcaDir string) (*Server, error) {
	idx, err := NewRCAIndex(rcaDir)
	if err != nil {
		return nil, fmt.Errorf("failed to load RCA index: %w", err)
	}

	s := &Server{index: idx}
	s.mcpServer = server.NewMCPServer(
		"rca-knowledge-base",
		"1.0.0",
		server.WithToolCapabilities(true),
	)

	s.registerTools()
	return s, nil
}

func getArgs(req mcp.CallToolRequest) map[string]any {
	if args, ok := req.Params.Arguments.(map[string]any); ok {
		return args
	}
	return map[string]any{}
}

func (s *Server) registerTools() {
	s.mcpServer.AddTool(
		mcp.NewTool("search_rcas",
			mcp.WithDescription("Full-text search across RCA documents — matches against title, summary, root cause, fix, and prevention sections"),
			mcp.WithString("query", mcp.Required(), mcp.Description("Search query string")),
			mcp.WithString("cluster", mcp.Description("Filter by cluster name")),
			mcp.WithString("severity", mcp.Description("Filter by severity (low, medium, high, critical)")),
		),
		s.handleSearchRCAs,
	)

	s.mcpServer.AddTool(
		mcp.NewTool("get_rca",
			mcp.WithDescription("Retrieve a specific RCA document by filename"),
			mcp.WithString("filename", mcp.Required(), mcp.Description("The RCA filename (e.g., 2026-04-22-broken-app-image-fix.md)")),
		),
		s.handleGetRCA,
	)

	s.mcpServer.AddTool(
		mcp.NewTool("list_rcas",
			mcp.WithDescription("List available RCAs with metadata, optionally filtered by cluster or severity"),
			mcp.WithString("cluster", mcp.Description("Filter by cluster name")),
			mcp.WithString("severity", mcp.Description("Filter by severity (low, medium, high, critical)")),
			mcp.WithNumber("limit", mcp.Description("Maximum number of RCAs to return")),
		),
		s.handleListRCAs,
	)
}

func (s *Server) handleSearchRCAs(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := getArgs(req)
	query, _ := args["query"].(string)
	cluster, _ := args["cluster"].(string)
	severity, _ := args["severity"].(string)

	results := s.index.Search(query, cluster, severity)

	type searchResult struct {
		Filename string `json:"filename"`
		Title    string `json:"title"`
		Date     string `json:"date"`
		Cluster  string `json:"cluster"`
		Severity string `json:"severity"`
	}

	var out []searchResult
	for _, doc := range results {
		out = append(out, searchResult{
			Filename: doc.Filename,
			Title:    doc.Title,
			Date:     doc.Date,
			Cluster:  doc.Cluster,
			Severity: doc.Severity,
		})
	}

	data, _ := json.MarshalIndent(out, "", "  ")
	return mcp.NewToolResultText(string(data)), nil
}

func (s *Server) handleGetRCA(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := getArgs(req)
	filename, _ := args["filename"].(string)
	if filename == "" {
		return mcp.NewToolResultError("filename is required"), nil
	}

	doc, found := s.index.Get(filename)
	if !found {
		return mcp.NewToolResultError(fmt.Sprintf("RCA not found: %s", filename)), nil
	}

	return mcp.NewToolResultText(doc.Content), nil
}

func (s *Server) handleListRCAs(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := getArgs(req)
	cluster, _ := args["cluster"].(string)
	severity, _ := args["severity"].(string)
	limitFloat, _ := args["limit"].(float64)
	limit := int(limitFloat)

	results := s.index.List(cluster, severity, limit)

	type listResult struct {
		Filename string `json:"filename"`
		Title    string `json:"title"`
		Date     string `json:"date"`
		Cluster  string `json:"cluster"`
		Severity string `json:"severity"`
	}

	var out []listResult
	for _, doc := range results {
		out = append(out, listResult{
			Filename: doc.Filename,
			Title:    doc.Title,
			Date:     doc.Date,
			Cluster:  doc.Cluster,
			Severity: doc.Severity,
		})
	}

	data, _ := json.MarshalIndent(out, "", "  ")
	return mcp.NewToolResultText(string(data)), nil
}

// ServeStdio starts the MCP server using stdio transport.
func (s *Server) ServeStdio() error {
	return server.ServeStdio(s.mcpServer)
}
