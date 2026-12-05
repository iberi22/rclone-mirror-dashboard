package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// OAuth connect flow: runs `rclone authorize drive`, exposes the Google URL,
// opens the user's browser, waits for the user to press Accept, then creates
// the remote from the returned token. The token never leaves the machine.

type ConnectJob struct {
	Mode    string `json:"mode"`
	State   string `json:"state"` // idle | waiting | done | error | cancelled
	Name    string `json:"name"`
	URL     string `json:"url"`
	Message string `json:"message"`
	Started int64  `json:"started"`
}

var (
	connMu  sync.Mutex
	connJob ConnectJob
	connCmd *exec.Cmd
)

func rcloneBin() string {
	if p, err := exec.LookPath("rclone"); err == nil {
		return p
	}
	if p := filepath.Join(home(), ".nix-profile/bin/rclone"); fileExists(p) {
		return p
	}
	return "rclone"
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func currentJob() ConnectJob {
	connMu.Lock()
	defer connMu.Unlock()
	return connJob
}

func setJob(f func(*ConnectJob)) {
	connMu.Lock()
	f(&connJob)
	connMu.Unlock()
}

var validRemote = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

func startConnect(name, mode string) error {
	name = strings.TrimSpace(name)
	if !validRemote.MatchString(name) {
		return fmt.Errorf("invalid remote name (letters, digits, - and _ only)")
	}
	connMu.Lock()
	if connCmd != nil && connCmd.Process != nil {
		connMu.Unlock()
		return fmt.Errorf("a connection is already in progress")
	}
	if mode != "update" { mode = "create" }
	connJob = ConnectJob{Mode: mode, State: "waiting", Name: name, Message: "starting rclone authorize", Started: time.Now().Unix()}
	connMu.Unlock()
	go runConnect(name, mode)
	return nil
}

func runConnect(name, mode string) {
	args := []string{"authorize", "drive"}
	// reuse the existing client id/secret when available (own OAuth client)
	if r, err := readGdrive("gdrive"); err == nil && r.ClientID != "" {
		args = append(args, r.ClientID, r.ClientSecret)
	}
	args = append(args, "--auth-no-open-browser", "--drive-scope", "drive")

	cmd := exec.Command(rcloneBin(), args...)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		setJob(func(j *ConnectJob) { j.State, j.Message = "error", err.Error() })
		return
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		setJob(func(j *ConnectJob) { j.State, j.Message = "error", err.Error() })
		return
	}
	if err := cmd.Start(); err != nil {
		setJob(func(j *ConnectJob) { j.State, j.Message = "error", err.Error() })
		return
	}
	connMu.Lock()
	connCmd = cmd
	connMu.Unlock()

	var out bytes.Buffer
	go func() {
		_, _ = out.ReadFrom(stdout)
	}()
	go func() {
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			line := sc.Text()
			if i := strings.Index(line, "http://127.0.0.1:53682/auth"); i >= 0 {
				url := strings.TrimSpace(line[i:])
				setJob(func(j *ConnectJob) { j.URL = url; j.Message = "waiting for Google authorization" })
				_ = exec.Command("xdg-open", url).Start()
			}
		}
	}()

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var werr error
	select {
	case werr = <-done:
	case <-time.After(10 * time.Minute):
		_ = cmd.Process.Kill()
		setJob(func(j *ConnectJob) { j.State, j.Message = "error", "timed out waiting for authorization" })
		connMu.Lock()
		connCmd = nil
		connMu.Unlock()
		return
	}

	if werr != nil {
		if currentJob().State == "cancelled" {
			connMu.Lock()
			connCmd = nil
			connMu.Unlock()
			return
		}
		setJob(func(j *ConnectJob) { j.State, j.Message = "error", "rclone authorize failed: " + werr.Error() })
		connMu.Lock()
		connCmd = nil
		connMu.Unlock()
		return
	}

	token := extractToken(out.String())
	if token == "" {
		setJob(func(j *ConnectJob) { j.State, j.Message = "error", "no token returned by rclone" })
		connMu.Lock()
		connCmd = nil
		connMu.Unlock()
		return
	}

	verb := "create"
	if mode == "update" {
		verb = "update"
	}
	create := []string{"config", verb, name, "drive", "token", token, "scope", "drive"}
	if r, err := readGdrive("gdrive"); err == nil && r.ClientID != "" {
		create = append(create, "client_id", r.ClientID, "client_secret", r.ClientSecret)
	}
	cb, err := exec.Command(rcloneBin(), create...).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(cb))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		setJob(func(j *ConnectJob) { j.State, j.Message = "error", "creating remote: " + msg })
	} else {
		setJob(func(j *ConnectJob) { j.State = "done"; j.Message = map[bool]string{true: "reconnected " + j.Name, false: "connected " + j.Name}[j.Mode == "update"]; j.URL = "" })
	}
	connMu.Lock()
	connCmd = nil
	connMu.Unlock()
	remotesMu.Lock()
	remotesAt = time.Time{}
	remotesMu.Unlock()
}

var tokenRe = regexp.MustCompile(`\{[^{}]*"access_token"[^{}]*\}`)

func extractToken(out string) string {
	m := tokenRe.FindString(out)
	if m == "" {
		return ""
	}
	var probe map[string]any
	if json.Unmarshal([]byte(m), &probe) != nil {
		return ""
	}
	if _, ok := probe["access_token"]; !ok {
		return ""
	}
	return m
}

func cancelConnect() {
	connMu.Lock()
	cmd := connCmd
	connMu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	setJob(func(j *ConnectJob) {
		if j.State == "waiting" {
			j.State, j.Message, j.URL = "cancelled", "cancelled by user", ""
		}
	})
}

func handleConnectStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", 405)
		return
	}
	var body struct{ Name string `json:"name"`; Mode string `json:"mode"` }
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad json", 400)
		return
	}
	if err := startConnect(body.Name, body.Mode); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(currentJob())
}

func handleConnectStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(currentJob())
}

func handleConnectCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", 405)
		return
	}
	cancelConnect()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(currentJob())
}
