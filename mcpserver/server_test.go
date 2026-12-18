package mcpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"

	"github.com/saitejan/pagecheck/check"
)

func call(t *testing.T, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	ctx := context.Background()
	c, err := client.NewInProcessClient(New(check.New(check.Options{})))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	if err := c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	init := mcp.InitializeRequest{}
	init.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	init.Params.ClientInfo = mcp.Implementation{Name: "test", Version: "0"}
	if _, err := c.Initialize(ctx, init); err != nil {
		t.Fatal(err)
	}

	tools, err := c.ListTools(ctx, mcp.ListToolsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 1 || tools.Tools[0].Name != "check_page" {
		t.Fatalf("tools = %+v", tools.Tools)
	}

	req := mcp.CallToolRequest{}
	req.Params.Name = "check_page"
	req.Params.Arguments = args
	res, err := c.CallTool(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func text(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func TestCheckPageTool(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><head><script src="/a.js"></script></head><body>` + strings.Repeat("hello ", 400) + `</body></html>`))
	}))
	defer srv.Close()

	res := call(t, map[string]any{"url": srv.URL})
	if res.IsError {
		t.Fatalf("tool error: %s", text(res))
	}
	out := text(res)
	for _, want := range []string{"# Page speed check", "### What to fix", "without compression", "from showing"} {
		if !strings.Contains(out, want) {
			t.Errorf("report is missing %q:\n%s", want, out)
		}
	}
}

func TestCheckPageToolErrors(t *testing.T) {
	if res := call(t, map[string]any{}); !res.IsError {
		t.Errorf("missing url: want a tool error, got %s", text(res))
	}
	if res := call(t, map[string]any{"url": "file:///etc/passwd"}); !res.IsError {
		t.Errorf("file URL: want a tool error, got %s", text(res))
	}
}
