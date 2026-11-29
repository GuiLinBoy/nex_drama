package mcpserver

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPListAndPreflightTool(t *testing.T) {
	ts := httptest.NewServer(NewHandler(nil))
	defer ts.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:             ts.URL,
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatalf("connect MCP server: %v", err)
	}
	defer session.Close()

	// Verify tool discovery includes mcp_list and read-only annotations
	toolsRes, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	found := map[string]bool{}
	for _, tl := range toolsRes.Tools {
		found[tl.Name] = true
		if tl.Annotations == nil || !tl.Annotations.ReadOnlyHint {
			t.Fatalf("expected ReadOnlyHint=true on tool %s", tl.Name)
		}
	}
	for _, required := range []string{"mcp_list", "projects_list", "project_get", "clip_preflight"} {
		if !found[required] {
			t.Fatalf("missing required MCP tool %q", required)
		}
	}

	// Verify mcp_list returns v1 contract
	listRes, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "mcp_list",
		Arguments: map[string]any{},
	})
	if err != nil || listRes.IsError || len(listRes.Content) == 0 {
		t.Fatalf("CallTool mcp_list failed: res=%+v err=%v", listRes, err)
	}
	tc, ok := listRes.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("expected TextContent from mcp_list")
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(tc.Text), &doc); err != nil {
		t.Fatalf("invalid JSON from mcp_list: %v", err)
	}
	if doc["rulesVersion"] != "v1" {
		t.Fatalf("expected rulesVersion=v1, got %v", doc["rulesVersion"])
	}

	// Verify clip_preflight offline evaluation works end-to-end
	pfRes, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "clip_preflight",
		Arguments: map[string]any{
			"promptText":  "detailed_description: 0-6秒，中景平稳推近，本镜头全程无人说话，人物始终双唇闭合。\noverall_soundscape: 室内安静底噪。",
			"genre":       "live-action",
			"durationSec": 6,
			"resolution":  "1080P",
		},
	})
	if err != nil || pfRes.IsError || len(pfRes.Content) == 0 {
		t.Fatalf("CallTool clip_preflight failed: res=%+v err=%v", pfRes, err)
	}
	pfText := pfRes.Content[0].(*mcp.TextContent).Text
	var pfOut map[string]any
	if err := json.Unmarshal([]byte(pfText), &pfOut); err != nil {
		t.Fatalf("invalid JSON from clip_preflight: %v", err)
	}
	if passed, _ := pfOut["passed"].(bool); !passed {
		t.Fatalf("expected clean H3 prompt to pass preflight, got: %s", pfText)
	}
}
