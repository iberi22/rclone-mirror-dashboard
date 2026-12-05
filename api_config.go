package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---- /api/config ----

type configResponse struct {
	Config Config `json:"config"`
	Path   string `json:"path"`
}

func handleGetConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(configResponse{Config: currentConfig(), Path: configPath()})
}

func handlePostConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", 405)
		return
	}
	var next Config
	if err := json.NewDecoder(r.Body).Decode(&next); err != nil {
		http.Error(w, "bad json", 400)
		return
	}
	for i := range next.Mirrors {
		m := &next.Mirrors[i]
		if m.ID == "" {
			m.ID = fmt.Sprintf("m%d", time.Now().UnixNano())
		}
		if m.Name == "" {
			m.Name = m.ID
		}
		if m.TTL <= 0 {
			m.TTL = 900
		}
	}
	if err := saveConfig(next); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(configResponse{Config: currentConfig(), Path: configPath()})
}

// ---- /api/remotes ----

type remoteInfo struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	HasToken  bool   `json:"hasToken"`
	QuotaUsed int64  `json:"quotaUsed"`
	QuotaTotal int64 `json:"quotaTotal"`
	Error     string `json:"error,omitempty"`
}

var (
	remotesMu    sync.Mutex
	remotesCache []remoteInfo
	remotesAt    time.Time
)

// rcloneRemotes parses ~/.config/rclone/rclone.conf section names and types.
func rcloneRemotes() []struct{ Name, Type string } {
	b, err := os.ReadFile(filepath.Join(home(), ".config/rclone/rclone.conf"))
	if err != nil {
		return nil
	}
	var out []struct{ Name, Type string }
	section, typ := "", ""
	flush := func() {
		if section != "" && typ != "" {
			out = append(out, struct{ Name, Type string }{section, typ})
		}
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			flush()
			section, typ = strings.Trim(line, "[]"), ""
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok && strings.TrimSpace(k) == "type" {
			typ = strings.TrimSpace(v)
		}
	}
	flush()
	return out
}

func handleRemotes(w http.ResponseWriter, r *http.Request) {
	remotesMu.Lock()
	if time.Since(remotesAt) < 5*time.Minute && remotesCache != nil {
		out := remotesCache
		remotesMu.Unlock()
		w.Header().Set("content-type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"remotes": out})
		return
	}
	remotesMu.Unlock()

	var infos []remoteInfo
	for _, rr := range rcloneRemotes() {
		info := remoteInfo{Name: rr.Name, Type: rr.Type, HasToken: rr.Type != "crypt"}
		if rr.Type == "drive" {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			out, err := exec.CommandContext(ctx, "rclone", "about", rr.Name+":", "--json").Output()
			cancel()
			if err == nil {
				var about struct {
					Used  int64 `json:"used"`
					Total int64 `json:"total"`
					Free  int64 `json:"free"`
				}
				if json.Unmarshal(out, &about) == nil {
					info.QuotaUsed, info.QuotaTotal = about.Used, about.Total
				}
			} else {
				info.Error = strings.TrimSpace(err.Error())
			}
		}
		infos = append(infos, info)
	}
	sort.Slice(infos, func(i, j int) bool { return infos[i].Name < infos[j].Name })
	remotesMu.Lock()
	remotesCache, remotesAt = infos, time.Now()
	remotesMu.Unlock()

	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"remotes": infos})
}

// ---- /api/detect?path=... ----

func handleDetect(w http.ResponseWriter, r *http.Request) {
	root := r.URL.Query().Get("path")
	if root == "" {
		root = currentMirror().Root
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			dirs = append(dirs, e.Name())
		}
	}
	sort.Strings(dirs)
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"folders": dirs})
}
