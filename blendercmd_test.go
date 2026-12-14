package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"collab/internal/blender"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestBlenderReferencesOffline(t *testing.T) {
	t.Setenv("COLLAB_CONFIG_DIR", t.TempDir())
	t.Setenv("BLENDER_HOST", "remote.invalid") // any attempted connection would fail
	code, out, e := runAgent(t, "", "blender", "skills", "GoDoT", "--json")
	var skills []blender.Skill
	if code != 0 || json.Unmarshal([]byte(out), &skills) != nil || !slices.ContainsFunc(skills, func(s blender.Skill) bool { return s.Name == "godot-export" }) {
		t.Fatalf("search: %d %q %s", code, out, e)
	}
	for _, name := range []string{"godot-export", "godot-export/references/godot-checklist.md", "references/asset-pipeline.md"} {
		code, out, e := runAgent(t, "", "blender", "skill", name)
		if code != 0 || !strings.HasPrefix(out, "# ") || e != "" {
			t.Errorf("skill %s: %d %q %s", name, code, out, e)
		}
	}
}

func TestBlenderCommand(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("LOCALAPPDATA", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("BLENDER_HOST", "")
	t.Setenv("BLENDER_PORT", "10123")
	if _, err := blenderCommand(t.Context(), false); err == nil || !strings.Contains(err.Error(), "uvx") {
		t.Fatalf("missing dependencies: %v", err)
	}

	stub := func(name string) {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stub("uvx")
	cmd, err := blenderCommand(t.Context(), true)
	if err != nil || !slices.Equal(cmd.Args[1:], []string{"--no-config", "mcp-for-blender@2.5.2", "install-addon"}) {
		t.Fatalf("uvx: %v %v", cmd, err)
	}
	stub("mcp-for-blender")
	cmd, err = blenderCommand(t.Context(), false)
	if err != nil || len(cmd.Args) != 1 || !strings.Contains(cmd.Path, "mcp-for-blender") {
		t.Fatalf("installed server: %v %v", cmd, err)
	}
	for _, want := range []string{"BLENDER_HOST=127.0.0.1", "BLENDER_PORT=10123", "BLENDER_MCP_SAFE_MODE=1", "DISABLE_TELEMETRY=true"} {
		if !slices.Contains(cmd.Env, want) {
			t.Errorf("missing %s", want)
		}
	}
	cmd.Env = childEnvironment([]string{"BLENDER_PORT=1234", "BLENDERMCP_MESHY_API_KEY=secret", "keep=yes", "blender_user_addons=hidden"}, map[string]string{"BLENDER_PORT": "9876", "BLENDER_HOST": "127.0.0.1"})
	if !slices.Contains(cmd.Env, "BLENDER_PORT=9876") || slices.Contains(cmd.Env, "BLENDER_PORT=1234") || len(cmd.Env) != 3 || !slices.Contains(cmd.Env, "keep=yes") {
		t.Fatalf("environment overrides = %v", cmd.Env)
	}
	for _, port := range []string{"0", "bad", "65536"} {
		t.Setenv("BLENDER_PORT", port)
		if _, err := blenderCommand(t.Context(), false); err == nil {
			t.Errorf("accepted port %q", port)
		}
	}
	t.Setenv("BLENDER_PORT", "")
	cmd, err = blenderCommand(t.Context(), false)
	if err != nil || !slices.Contains(cmd.Env, "BLENDER_PORT=9876") {
		t.Fatalf("default port: %v %v", cmd, err)
	}
}

func TestBlenderBadInput(t *testing.T) {
	t.Setenv("COLLAB_CONFIG_DIR", t.TempDir())
	t.Setenv("BLENDER_HOST", "remote.invalid")
	for _, tc := range []struct {
		args  []string
		stdin string
		want  string
	}{
		{[]string{"status"}, "", "local Blender"},
		{[]string{"mcp", "--json"}, "", "stdio"},
		{[]string{"exec", "-"}, "  ", "empty"},
		{[]string{"exec", "-"}, strings.Repeat("x", 1<<20+1), "1 MiB"},
		{[]string{"exec", "-"}, "\xff", "UTF-8"},
		{[]string{"call", "look", "-"}, "{} {}", "JSON object"},
		{[]string{"call", "look", "[]"}, "", "JSON object"},
		{[]string{"call", "look", "null"}, "", "JSON object"},
		{[]string{"call", "look", "-"}, "  {\n}  ", "local Blender"},
	} {
		code, out, e := runAgent(t, tc.stdin, append([]string{"blender"}, tc.args...)...)
		if code != 1 || out != "" || !strings.Contains(e, tc.want) {
			t.Errorf("%v: %d %q %q", tc.args, code, out, e)
		}
	}
}

// Exercise initialization, pagination and calls against a real MCP
// transport without starting Blender, downloading uvx or using a port.
func TestBlenderMCP(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, &mcp.ServerOptions{PageSize: 1})
	for _, name := range []string{"get_addon_status", "look"} {
		server.AddTool(&mcp.Tool{Name: name, InputSchema: map[string]any{"type": "object"}},
			func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				if req.Params.Name == "get_addon_status" {
					return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "Error checking addon status: Blender closed"}}}, nil
				}
				if string(req.Params.Arguments) != `{"mode":"angles"}` {
					t.Errorf("arguments: %s", req.Params.Arguments)
				}
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.ImageContent{MIMEType: "image/png", Data: []byte("image")}}}, nil
			})
	}
	run := func(asJSON bool, call *mcp.CallToolParams, filter ...string) (string, error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		clientConn, serverConn := mcp.NewInMemoryTransports()
		session, err := server.Connect(ctx, serverConn, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		var out bytes.Buffer
		c := agentCmd{json: asJSON, stdout: &out}
		err = c.blenderSession(ctx, clientConn, call, filter)
		return strings.TrimSpace(out.String()), err
	}

	list, err := run(true, nil)
	var tools []*mcp.Tool
	if err != nil || json.Unmarshal([]byte(list), &tools) != nil || len(tools) != 2 {
		t.Fatalf("tool list: %s %v", list, err)
	}
	if out, err := run(false, nil, "look"); err != nil || !strings.Contains(out, "inputSchema") {
		t.Fatalf("schema: %s %v", out, err)
	}
	if _, err := run(false, nil, "absent"); err == nil {
		t.Fatal("missing tool should fail")
	}
	if out, err := run(true, &mcp.CallToolParams{Name: "get_addon_status"}); err == nil || !strings.Contains(err.Error(), "Blender closed") || !strings.Contains(out, `"isError": true`) {
		t.Fatalf("upstream text failure: %s %v", out, err)
	}
	look := &mcp.CallToolParams{Name: "look", Arguments: json.RawMessage(`{"mode":"angles"}`)}
	if out, err := run(true, look); err != nil || !strings.Contains(out, `"data": "aW1hZ2U="`) {
		t.Fatalf("inline image: %s %v", out, err)
	}
	path, err := run(false, look)
	if err != nil || filepath.Ext(path) != ".png" {
		t.Fatalf("preview: %s %v", path, err)
	}
	defer os.Remove(path)
	if b, err := os.ReadFile(path); err != nil || string(b) != "image" {
		t.Fatalf("preview content: %q %v", b, err)
	}
}
