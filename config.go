package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Mirror is one sync target: an rclone remote + local tree + remote dir.
type Mirror struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	RemoteName string   `json:"remoteName"`
	Root       string   `json:"root"`
	RemoteDir  string   `json:"remoteDir"`
	Filter     string   `json:"filter"`
	Script     string   `json:"script"`
	Log        string   `json:"log"`
	Cache      string   `json:"cache"`
	Folders    []string `json:"folders"`
	TTL        int      `json:"ttlSeconds"`
}

// Config holds every mirror plus the active one.
type Config struct {
	Active  string   `json:"active"`
	Mirrors []Mirror `json:"mirrors"`
}

var (
	cfgMu sync.RWMutex
	cfg   Config
)

func configPath() string {
	if v := os.Getenv("SYNC_CONFIG"); v != "" {
		return v
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "rclone-mirror-dashboard", "config.json")
	}
	return filepath.Join(home(), ".config", "rclone-mirror-dashboard", "config.json")
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func defaultMirror() Mirror {
	m := Mirror{
		ID:         "default",
		Name:       "default",
		RemoteName: envOr("SYNC_REMOTE_NAME", "gdrive"),
		Root:       envOr("SYNC_ROOT", filepath.Join(home(), "sync")),
		RemoteDir:  envOr("SYNC_REMOTE_DIR", "gdrive:"),
		Filter:     os.Getenv("SYNC_FILTER"),
		Script:     os.Getenv("SYNC_SCRIPT"),
		Log:        envOr("SYNC_LOG", filepath.Join(home(), ".cache", "rclone-mirror.log")),
		Cache:      envOr("SYNC_CACHE", filepath.Join(home(), ".cache", "rclone-mirror-pct.json")),
		TTL:        900,
	}
	if f := os.Getenv("SYNC_FOLDERS"); f != "" {
		m.Folders = splitFolders(f)
	}
	return m
}

func loadConfig() Config {
	c := Config{Active: "default", Mirrors: []Mirror{defaultMirror()}}
	if b, err := os.ReadFile(configPath()); err == nil {
		var raw struct {
			Active  string   `json:"active"`
			Mirrors []Mirror `json:"mirrors"`
			// legacy single-mirror fields
			Root       string   `json:"root"`
			RemoteDir  string   `json:"remoteDir"`
			RemoteName string   `json:"remoteName"`
			Filter     string   `json:"filter"`
			Script     string   `json:"script"`
			Log        string   `json:"log"`
			Cache      string   `json:"cache"`
			Folders    []string `json:"folders"`
			TTL        int      `json:"ttlSeconds"`
		}
		if json.Unmarshal(b, &raw) == nil {
			if len(raw.Mirrors) > 0 {
				c.Mirrors = raw.Mirrors
			} else if raw.Root != "" {
				m := defaultMirror()
				m.Root = raw.Root
				if raw.RemoteDir != "" {
					m.RemoteDir = raw.RemoteDir
				}
				if raw.RemoteName != "" {
					m.RemoteName = raw.RemoteName
				}
				m.Filter = raw.Filter
				m.Script = raw.Script
				if raw.Log != "" {
					m.Log = raw.Log
				}
				if raw.Cache != "" {
					m.Cache = raw.Cache
				}
				if len(raw.Folders) > 0 {
					m.Folders = raw.Folders
				}
				if raw.TTL > 0 {
					m.TTL = raw.TTL
				}
				c.Mirrors = []Mirror{m}
			}
			if raw.Active != "" {
				c.Active = raw.Active
			}
		}
	}
	if len(c.Mirrors) == 0 {
		c.Mirrors = []Mirror{defaultMirror()}
	}
	if c.Active == "" || !hasMirror(c.Mirrors, c.Active) {
		c.Active = c.Mirrors[0].ID
	}
	cfgMu.Lock()
	cfg = c
	cfgMu.Unlock()
	return c
}

func splitFolders(s string) []string {
	var out []string
	if strings.Contains(s, ",") {
		for _, p := range strings.Split(s, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	return strings.Fields(s)
}

func hasMirror(ms []Mirror, id string) bool {
	for _, m := range ms {
		if m.ID == id {
			return true
		}
	}
	return false
}

func currentConfig() Config {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	return cfg
}

func currentMirror() Mirror {
	c := currentConfig()
	for _, m := range c.Mirrors {
		if m.ID == c.Active {
			return m
		}
	}
	if len(c.Mirrors) > 0 {
		return c.Mirrors[0]
	}
	return defaultMirror()
}

func saveConfig(next Config) error {
	if len(next.Mirrors) == 0 {
		return os.ErrInvalid
	}
	if next.Active == "" || !hasMirror(next.Mirrors, next.Active) {
		next.Active = next.Mirrors[0].ID
	}
	b, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	p := configPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(p, b, 0o600); err != nil {
		return err
	}
	loadConfig()
	return nil
}

func (m Mirror) env() []string {
	e := []string{
		"SYNC_ROOT=" + m.Root,
		"SYNC_REMOTE_DIR=" + m.RemoteDir,
		"SYNC_REMOTE_NAME=" + m.RemoteName,
		"SYNC_LOG=" + m.Log,
		"SYNC_CACHE=" + m.Cache,
	}
	if m.Filter != "" {
		e = append(e, "SYNC_FILTER="+m.Filter)
	}
	if m.Script != "" {
		e = append(e, "SYNC_SCRIPT="+m.Script)
	}
	if len(m.Folders) > 0 {
		e = append(e, "SYNC_FOLDERS="+strings.Join(m.Folders, ","))
	}
	return e
}
