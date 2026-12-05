package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func usage() {
	fmt.Println(`rclone mirror dashboard

Usage:
  rclone-mirror-dashboard [serve]           start the web panel (default)
  rclone-mirror-dashboard mcp               MCP server over stdio (agent tools)
  rclone-mirror-dashboard status [--json]   overall status
  rclone-mirror-dashboard folders           per-folder mirrored % (worst first)
  rclone-mirror-dashboard folder <name>     one folder's details
  rclone-mirror-dashboard refresh           recompute sizes now
  rclone-mirror-dashboard sync              start the mirror script
  rclone-mirror-dashboard pause             SIGSTOP the running rclone
  rclone-mirror-dashboard resume            SIGCONT the running rclone
  rclone-mirror-dashboard close             close the floating panel window

Env: SYNC_DASH_ADDR, SYNC_DASH_URL, SYNC_ROOT, SYNC_LOG, SYNC_CACHE,
     SYNC_SCRIPT, SYNC_FOLDERS`)
}

func cliStatus(asJSON bool) {
	b, err := apiGet("/api/status")
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	if asJSON {
		fmt.Println(string(b))
		return
	}
	var st struct {
		Overall int   `json:"overall"`
		Pending int64 `json:"pending"`
		Running bool  `json:"running"`
		Paused  bool  `json:"paused"`
		PID     int   `json:"pid"`
		Errors  int   `json:"errors"`
		Account struct {
			Email      string `json:"email"`
			QuotaUsed  int64  `json:"quotaUsed"`
			QuotaTotal int64  `json:"quotaTotal"`
		} `json:"account"`
	}
	if err := json.Unmarshal(b, &st); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	state := "idle"
	if st.Running {
		state = "running"
		if st.Paused {
			state = "paused"
		}
	}
	fmt.Printf("mirror      %d%%\n", st.Overall)
	fmt.Printf("pending     %.1f MB\n", float64(st.Pending)/1048576)
	fmt.Printf("process     %s (pid %d)\n", state, st.PID)
	fmt.Printf("errors      %d\n", st.Errors)
	fmt.Printf("account     %s\n", st.Account.Email)
	fmt.Printf("quota       %.1f / %.1f GB\n",
		float64(st.Account.QuotaUsed)/1073741824, float64(st.Account.QuotaTotal)/1073741824)
}

func cliFolders() {
	b, err := apiGet("/api/status")
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	var st struct {
		Folders []struct {
			Name    string `json:"name"`
			Pct     int    `json:"pct"`
			Missing int64  `json:"missing"`
			Extra   int64  `json:"extra"`
		} `json:"folders"`
	}
	if err := json.Unmarshal(b, &st); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	for _, f := range st.Folders {
		note := "up to date"
		if f.Missing > 0 {
			note = fmt.Sprintf("missing %.1f MB", float64(f.Missing)/1048576)
		} else if f.Extra > 0 {
			note = fmt.Sprintf("+%.1f MB extra in Drive", float64(f.Extra)/1048576)
		}
		fmt.Printf("%-12s %3d%%  %s\n", f.Name, f.Pct, note)
	}
}

func cliFolder(name string) {
	b, err := apiGet("/api/status")
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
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
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	for _, f := range st.Folders {
		if f.Name == name {
			fmt.Printf("%s: %d%% mirrored\n", f.Name, f.Pct)
			fmt.Printf("  local  %.1f MB\n", float64(f.Local)/1048576)
			fmt.Printf("  drive  %.1f MB\n", float64(f.Remote)/1048576)
			fmt.Printf("  missing %.1f MB · extra %.1f MB\n",
				float64(f.Missing)/1048576, float64(f.Extra)/1048576)
			return
		}
	}
	fmt.Fprintf(os.Stderr, "folder %q not found\n", name)
	os.Exit(1)
}

func cliAction(action string) {
	out, err := apiAction(action)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	fmt.Println(strings.TrimSpace(out))
}
