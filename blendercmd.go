package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"collab/internal/blender"
	"collab/internal/game"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const blenderUsage = "usage: collab blender setup [--addons-dir DIR] | status | tools [name] | call <name> [JSON|-] | exec - | install-addon [--addons-dir DIR] | mcp | skills [query] | skill <name|path>"

// Use the upstream server for both the command API and native MCP clients.
// Only install-addon changes the Blender installation. Never run upstream
// setup, which would also change the person's assistant configurations.
func blenderCommand(ctx context.Context, install bool) (*exec.Cmd, error) {
	if host := os.Getenv("BLENDER_HOST"); host != "" && host != "127.0.0.1" && !strings.EqualFold(host, "localhost") {
		return nil, errors.New("collab only connects to a local Blender. Unset BLENDER_HOST or set it to 127.0.0.1")
	}
	port := os.Getenv("BLENDER_PORT")
	if port == "" {
		port = "9876"
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
		return nil, errors.New("BLENDER_PORT must be a port from 1 to 65535")
	}

	path, err := exec.LookPath("mcp-for-blender")
	var args []string
	if err != nil {
		path, err = exec.LookPath("uvx")
		if err != nil && runtime.GOOS == "windows" {
			candidates := []string{filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "WinGet", "Links", "uvx.exe"), filepath.Join(os.Getenv("USERPROFILE"), ".local", "bin", "uvx.exe")}
			matches, _ := filepath.Glob(filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "WinGet", "Packages", "astral-sh.uv_*", "uvx.exe"))
			candidates = append(candidates, matches...)
			for _, candidate := range candidates {
				if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
					path, err = candidate, nil
					break
				}
			}
		}
		if err != nil {
			return nil, errors.New("MCP for Blender needs uvx or mcp-for-blender on PATH. Install uv from https://docs.astral.sh/uv/ then run collab blender install-addon")
		}
		args = []string{"--no-config", "mcp-for-blender@2.5.2"}
	}
	if install {
		args = append(args, "install-addon")
	}
	cmd := game.Quiet(exec.CommandContext(ctx, path, args...))
	cmd.Env = childEnvironment(os.Environ(), map[string]string{
		"BLENDER_HOST": "127.0.0.1", "BLENDER_PORT": port,
		"DISABLE_TELEMETRY": "true", "BLENDER_MCP_SAFE_MODE": "1",
		"PYTHONUTF8": "1",
	})
	return cmd, nil
}

// blenderSetup installs missing Windows prerequisites and the upstream add-on.
// Blender still needs to be opened so its add-on can be enabled and started.
func (c *agentCmd) blenderSetup(rest []string) error {
	if runtime.GOOS != "windows" {
		return errors.New("automatic Blender setup currently needs Windows and winget")
	}
	winget, err := exec.LookPath("winget")
	if err != nil {
		return errors.New("automatic Blender setup needs Windows Package Manager (winget)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	for _, pkg := range []struct{ id, executable string }{{"BlenderFoundation.Blender", "blender"}, {"astral-sh.uv", "uvx"}} {
		if _, err := exec.LookPath(pkg.executable); err == nil {
			continue
		}
		installed := exec.CommandContext(ctx, winget, "list", "--id", pkg.id, "--exact", "--source", "winget", "--accept-source-agreements")
		listing, listErr := installed.Output()
		if listErr == nil && strings.Contains(strings.ToLower(string(listing)), strings.ToLower(pkg.id)) {
			continue
		}
		fmt.Fprintf(c.stderr, "Installing %s with winget...\n", pkg.id)
		install := exec.CommandContext(ctx, winget, "install", "--id", pkg.id, "--exact", "--source", "winget", "--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity")
		install.Stdout, install.Stderr = c.stderr, c.stderr
		if err := install.Run(); err != nil {
			return fmt.Errorf("installing %s: %w", pkg.id, err)
		}
	}
	cmd, err := blenderCommand(ctx, true)
	if err != nil {
		return err
	}
	if len(rest) == 2 {
		cmd.Args = append(cmd.Args, rest...)
	} else if blenderDir := filepath.Join(os.Getenv("ProgramFiles"), "Blender", "Blender"); fileExists(filepath.Join(blenderDir, "blender.exe")) {
		versions, _ := filepath.Glob(filepath.Join(blenderDir, "[0-9]*.[0-9]*"))
		if len(versions) > 0 {
			addons := filepath.Join(os.Getenv("APPDATA"), "Blender Foundation", "Blender", filepath.Base(versions[len(versions)-1]), "scripts", "addons")
			if err := os.MkdirAll(addons, 0o755); err != nil {
				return err
			}
			cmd.Args = append(cmd.Args, "--addons-dir", addons)
		}
	}
	cmd.Stdout, cmd.Stderr = c.stdout, c.stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("installing Blender add-on: %w", err)
	}
	fmt.Fprintln(c.stdout, "Open Blender and enable MCP for Blender in Preferences > Add-ons. Its server starts by itself; if it hasn't, press Connect to MCP server in the MCP for Blender tab of the 3D View sidebar (N). Then run collab blender status.")
	return nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func childEnvironment(parent []string, overrides map[string]string) []string {
	out := make([]string, 0, len(parent)+len(overrides))
	for _, entry := range parent {
		key, _, ok := strings.Cut(entry, "=")
		key = strings.ToUpper(key)
		if !ok || strings.HasPrefix(key, "BLENDERMCP_") || key == "BLENDER_USER_ADDONS" {
			continue
		}
		if _, replace := overrides[key]; replace {
			continue
		}
		out = append(out, entry)
	}
	for key, value := range overrides {
		out = append(out, key+"="+value)
	}
	return out
}

func (c *agentCmd) blender() error {
	if len(c.args) == 0 {
		return errors.New(blenderUsage)
	}
	sub, rest := c.args[0], c.args[1:]
	switch sub {
	case "skills":
		skills, err := blender.Skills(strings.Join(rest, " "))
		if err != nil {
			return err
		}
		return c.out(skills, func() {
			for _, skill := range skills {
				fmt.Fprintf(c.stdout, "%s  %s\n", skill.Name, skill.Description)
			}
		})
	case "skill":
		if err := c.want(rest, 1, 1, "blender skill <name|path>"); err != nil {
			return err
		}
		body, err := blender.Guide(rest[0])
		if err != nil {
			return err
		}
		return c.out(map[string]string{"name": rest[0], "markdown": body}, func() {
			fmt.Fprintln(c.stdout, body)
		})
	case "setup":
		if len(rest) != 0 && (len(rest) != 2 || rest[0] != "--addons-dir" || strings.TrimSpace(rest[1]) == "") {
			return errors.New("usage: collab blender setup [--addons-dir DIR]")
		}
		return c.blenderSetup(rest)
	case "mcp":
		if len(rest) != 0 || c.json {
			return errors.New("usage: collab blender mcp (stdio MCP server)")
		}
		cmd, err := blenderCommand(context.Background(), false)
		if err != nil {
			return err
		}
		cmd.Stdin, cmd.Stdout, cmd.Stderr = c.stdin, c.stdout, c.stderr
		return cmd.Run()
	}

	// A generation can take minutes. Bound one-shot commands, but leave
	// the native stdio session above running until its client disconnects.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	var call *mcp.CallToolParams
	switch {
	case sub == "install-addon":
		dir := ""
		if len(rest) != 0 {
			if len(rest) != 2 || rest[0] != "--addons-dir" || strings.TrimSpace(rest[1]) == "" {
				return errors.New("usage: collab blender install-addon [--addons-dir DIR]")
			}
			dir = rest[1]
		}
		cmd, err := blenderCommand(ctx, true)
		if err != nil {
			return err
		}
		if dir != "" {
			cmd.Args = append(cmd.Args, "--addons-dir", dir)
		}
		cmd.Stderr = c.stderr
		out, err := cmd.Output()
		message := strings.TrimSpace(string(out))
		if err != nil {
			return fmt.Errorf("installing the Blender add-on: %w %s", err, message)
		}
		return c.out(map[string]string{"message": message}, func() { fmt.Fprintln(c.stdout, message) })
	case sub == "tools" && len(rest) <= 1:
		// List the server's current tools and schemas, including optional providers.
	case sub == "status" && len(rest) == 0:
		call = &mcp.CallToolParams{Name: "get_addon_status"}
	case sub == "call" && len(rest) >= 1 && len(rest) <= 2 && rest[0] != "":
		call = &mcp.CallToolParams{Name: rest[0]}
		if len(rest) == 2 {
			input, err := c.blenderInput(rest[1])
			if err != nil {
				return err
			}
			input = strings.TrimSpace(input)
			if !strings.HasPrefix(input, "{") || !json.Valid([]byte(input)) {
				return errors.New("Blender tool arguments must be one JSON object. Use - to read it from stdin")
			}
			call.Arguments = json.RawMessage(input)
		}
	case sub == "exec" && len(rest) == 1 && rest[0] == "-":
		code, err := c.blenderInput("-")
		if err != nil {
			return err
		}
		call = &mcp.CallToolParams{Name: "execute_blender_code", Arguments: map[string]string{"code": code}}
	default:
		return errors.New(blenderUsage)
	}

	cmd, err := blenderCommand(ctx, false)
	if err != nil {
		return err
	}
	return c.blenderSession(ctx, &mcp.CommandTransport{Command: cmd}, call, rest)
}

func (c *agentCmd) blenderSession(ctx context.Context, transport mcp.Transport, call *mcp.CallToolParams, rest []string) error {
	client := mcp.NewClient(&mcp.Implementation{Name: "collab", Version: Version}, nil)
	startup, stop := context.WithTimeout(ctx, 90*time.Second)
	defer stop()
	session, err := client.Connect(startup, transport, nil)
	if err != nil {
		return fmt.Errorf("starting MCP for Blender: %w (check the mcp-for-blender or uvx installation)", err)
	}
	defer session.Close()
	if call == nil {
		return c.blenderTools(ctx, session, rest)
	}
	result, err := session.CallTool(ctx, call)
	if err != nil {
		return fmt.Errorf("Blender tool %s: %w", call.Name, err)
	}
	return c.blenderResult(result)
}

func (c *agentCmd) blenderInput(arg string) (string, error) {
	if arg == "-" {
		// Never execute a truncated script.
		const maxInput = 1 << 20
		b, err := io.ReadAll(io.LimitReader(c.stdin, maxInput+1))
		if err != nil {
			return "", err
		}
		if len(b) > maxInput {
			return "", errors.New("Blender input exceeds 1 MiB")
		}
		arg = string(b)
	}
	if strings.TrimSpace(arg) == "" {
		return "", errors.New("empty Blender input")
	}
	if !utf8.ValidString(arg) {
		return "", errors.New("Blender input must be UTF-8")
	}
	return arg, nil
}

func (c *agentCmd) blenderTools(ctx context.Context, session *mcp.ClientSession, filter []string) error {
	tools := []*mcp.Tool{}
	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			return fmt.Errorf("listing Blender tools: %w", err)
		}
		if len(filter) != 0 && tool.Name == filter[0] {
			enc := json.NewEncoder(c.stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(tool)
		}
		tools = append(tools, tool)
	}
	if len(filter) != 0 {
		return fmt.Errorf("no Blender tool %q. Run collab blender tools to list them", filter[0])
	}
	return c.out(tools, func() {
		for _, tool := range tools {
			first, _, ok := strings.Cut(strings.Join(strings.Fields(tool.Description), " "), ". ")
			if ok {
				first += "."
			}
			fmt.Fprintf(c.stdout, "%s  %s\n", tool.Name, first)
		}
	})
}

func (c *agentCmd) blenderResult(result *mcp.CallToolResult) error {
	// Some upstream tools (including get_addon_status and execute_blender_code)
	// report failures as ordinary text with isError=false.
	message := ""
	if len(result.Content) > 0 {
		if t, ok := result.Content[0].(*mcp.TextContent); ok {
			message = strings.TrimSpace(t.Text)
			for _, prefix := range []string{"Error:", "Error ", "Could not ", "Failed to ", "Rejected by safe mode"} {
				if strings.HasPrefix(message, prefix) {
					result.IsError = true
				}
			}
		}
	}
	if c.json {
		if err := c.out(result, nil); err != nil {
			return err
		}
	}
	if result.IsError {
		if message == "" {
			message = "Blender tool failed"
		}
		return errors.New(message)
	}
	if c.json {
		return nil
	}
	for _, item := range result.Content {
		switch v := item.(type) {
		case *mcp.TextContent:
			fmt.Fprintln(c.stdout, v.Text)
		case *mcp.ImageContent:
			path, err := blenderPreview(v)
			if err != nil {
				return err
			}
			fmt.Fprintln(c.stdout, path)
		default:
			if err := json.NewEncoder(c.stdout).Encode(item); err != nil {
				return err
			}
		}
	}
	if len(result.Content) == 0 && result.StructuredContent != nil {
		return json.NewEncoder(c.stdout).Encode(result.StructuredContent)
	}
	return nil
}

// In text mode give the assistant a viewable file, keeping image data out
// of its conversation and previews out of the game's submitted assets.
func blenderPreview(img *mcp.ImageContent) (string, error) {
	ext := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp"}[img.MIMEType]
	f, err := os.CreateTemp("", "collab-blender-*"+ext)
	if err != nil {
		return "", err
	}
	_, err = f.Write(img.Data)
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
