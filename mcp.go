package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

// Minimal MCP server (stdio, newline-delimited JSON-RPC) exposing the
// dashboard API as tools. Run: rclone-mirror-dashboard --mcp

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func apiURL() string {
	if v := os.Getenv("SYNC_DASH_URL"); v != "" {
		return v
	}
	return "http://127.0.0.1:8788"
}

func apiGet(path string) ([]byte, error) {
	resp, err := http.Get(apiURL() + path)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

func apiAction(action string) (string, error) {
	body := strings.NewReader(fmt.Sprintf(`{"action":%q}`, action))
	resp, err := http.Post(apiURL()+"/api/action", "application/json", body)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("api %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return strings.TrimSpace(string(b)), nil
}

func tool(name, desc string, props map[string]any) map[string]any {
	schema := map[string]any{"type": "object", "properties": map[string]any{}}
	if len(props) > 0 {
		schema["properties"] = props
	}
	return map[string]any{"name": name, "description": desc, "inputSchema": schema}
}

func mcpTools() []any {
	return []any{
		tool("sync_status", "Full mirror status: overall %, pending bytes, per-folder %, process state, Drive account and quota.", nil),
		tool("sync_folders", "Per-folder mirrored % and missing bytes, sorted worst first.", nil),
		tool("sync_folder", "Details for one folder.", map[string]any{
			"name": map[string]any{"type": "string", "description": "folder name, e.g. docs"},
		}),
		tool("sync_refresh", "Recompute per-folder sizes now (blocking refresh in background; returns immediately).", nil),
		tool("sync_now", "Start the proyectosSWAL -> gdrive mirror script.", nil),
		tool("sync_pause", "Pause the running rclone sync (SIGSTOP).", nil),
		tool("sync_resume", "Resume a paused rclone sync (SIGCONT).", nil),
		tool("sync_close_panel", "Close the floating dashboard window (Waybar click reopens it).", nil),
	}
}

func mcpText(s string) map[string]any {
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": s}}}
}

func mcpCall(name string, args json.RawMessage) (any, error) {
	var a struct{ Name string `json:"name"` }
	_ = json.Unmarshal(args, &a)
	switch name {
	case "sync_status":
		b, err := apiGet("/api/status")
		if err != nil {
			return nil, err
		}
		return mcpText(string(b)), nil
	case "sync_folders":
		b, err := apiGet("/api/status")
		if err != nil {
			return nil, err
		}
		var st struct {
			Folders []struct {
				Name    string `json:"name"`
				Pct     int    `json:"pct"`
				Missing int64  `json:"missing"`
			} `json:"folders"`
		}
		if err := json.Unmarshal(b, &st); err != nil {
			return nil, err
		}
		var sb strings.Builder
		for _, f := range st.Folders {
			fmt.Fprintf(&sb, "%-12s %3d%%  missing %.1f MB\n", f.Name, f.Pct, float64(f.Missing)/1048576)
		}
		return mcpText(sb.String()), nil
	case "sync_folder":
		b, err := apiGet("/api/status")
		if err != nil {
			return nil, err
		}
		var st struct {
			Folders []struct {
				Name    string `json:"name"`
				Pct     int    `json:"pct"`
				Local   int64  `json:"local"`
				Remote  int64  `json:"remote"`
				Missing int64  `json:"missing"`
				Extra   int64  `json:"extra"`
			} `json:"folders"`
		}
		if err := json.Unmarshal(b, &st); err != nil {
			return nil, err
		}
		for _, f := range st.Folders {
			if f.Name == a.Name {
				return mcpText(fmt.Sprintf("%s: %d%% mirrored · local %.1f MB · drive %.1f MB · missing %.1f MB · extra %.1f MB",
					f.Name, f.Pct, float64(f.Local)/1048576, float64(f.Remote)/1048576,
					float64(f.Missing)/1048576, float64(f.Extra)/1048576)), nil
			}
		}
		return nil, fmt.Errorf("folder %q not found", a.Name)
	case "sync_refresh":
		out, err := apiAction("refresh")
		if err != nil {
			return nil, err
		}
		return mcpText("refresh started " + out), nil
	case "sync_now":
		out, err := apiAction("sync")
		if err != nil {
			return nil, err
		}
		return mcpText("sync started " + out), nil
	case "sync_pause":
		out, err := apiAction("pause")
		if err != nil {
			return nil, err
		}
		return mcpText("paused " + out), nil
	case "sync_resume":
		out, err := apiAction("resume")
		if err != nil {
			return nil, err
		}
		return mcpText("resumed " + out), nil
	case "sync_close_panel":
		out, err := apiAction("close")
		if err != nil {
			return nil, err
		}
		return mcpText("panel closed " + out), nil
	}
	return nil, fmt.Errorf("unknown tool %q", name)
}

func runMCP(r io.Reader, w io.Writer) int {
	in := bufio.NewScanner(r)
	in.Buffer(make([]byte, 0, 1<<20), 8<<20)
	out := json.NewEncoder(w)
	reply := func(id json.RawMessage, result any, e *rpcError) {
		_ = out.Encode(rpcResponse{JSONRPC: "2.0", ID: id, Result: result, Error: e})
	}
	for in.Scan() {
		line := strings.TrimSpace(in.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			continue
		}
		switch req.Method {
		case "initialize":
			reply(req.ID, map[string]any{
				"protocolVersion": "2025-06-18",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "rclone-mirror", "version": "1.0.0"},
			}, nil)
		case "notifications/initialized":
			// no response
		case "ping":
			reply(req.ID, map[string]any{}, nil)
		case "tools/list":
			reply(req.ID, map[string]any{"tools": mcpTools()}, nil)
		case "tools/call":
			var p struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}
			_ = json.Unmarshal(req.Params, &p)
			res, err := mcpCall(p.Name, p.Arguments)
			if err != nil {
				reply(req.ID, mcpText("error: "+err.Error()), nil)
			} else {
				reply(req.ID, res, nil)
			}
		default:
			reply(req.ID, nil, &rpcError{Code: -32601, Message: "method not found"})
		}
	}
	return 0
}
