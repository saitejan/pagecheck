// Package mcpserver exposes pagecheck as an MCP tool, so an AI assistant can run it.
package mcpserver

import (
	"bytes"
	"context"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/saitejan/pagecheck/check"
)

// New returns an MCP server with one tool, check_page.
func New(c *check.Checker) *server.MCPServer {
	s := server.NewMCPServer("pagecheck", check.Version, server.WithToolCapabilities(false))
	tool := mcp.NewTool("check_page",
		mcp.WithDescription("Load a web page and its scripts, stylesheets and images, and report speed problems "+
			"(slow server response, missing compression, render-blocking scripts, large images, short caching) with a fix for each. "+
			"Returns a Markdown report."),
		mcp.WithString("url", mcp.Required(), mcp.Description("Full http or https URL of the page to check.")),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(true),
	)
	s.AddTool(tool, func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		u, err := req.RequireString("url")
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		rep, err := c.Check(ctx, u)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		var buf bytes.Buffer
		check.WriteMarkdown(&buf, []*check.Report{rep})
		return mcp.NewToolResultText(buf.String()), nil
	})
	return s
}
