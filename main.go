package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed dist
var distFS embed.FS

type folder struct {
	Name       string `json:"name"`
	Local      int64  `json:"local"`
	Remote     int64  `json:"remote"`
	Pct        int    `json:"pct"`
	Missing    int64  `json:"missing"`
	Extra      int64  `json:"extra"`
	Unmeasured bool   `json:"unmeasured,omitempty"`
	// Truth the byte totals miss (see syncstate.go). LastSync is the start of
	// the last successful pass (0 = never stamped); Pending means local files
	// changed after it; Stale means the sizes were measured before that pass.
	LastSync    int64 `json:"lastSync"`
	Pending     bool  `json:"pending"`
	PendingKnow bool  `json:"pendingKnown"`
	Measured    int64 `json:"measured"`
	Stale       bool  `json:"stale"`
}

type account struct {
	Email      string `json:"email"`
	QuotaUsed  int64  `json:"quotaUsed"`
	QuotaTotal int64  `json:"quotaTotal"`
	QuotaFree  int64  `json:"quotaFree"`
	Error      string `json:"error,omitempty"`
}

type status struct {
	Overall    int      `json:"overall"`
	Folders    []folder `json:"folders"`
	Running    bool     `json:"running"`
	Paused     bool     `json:"paused"`
	PID        int      `json:"pid"`
	Updated    int64    `json:"updated"`
	Log        []string `json:"log"`
	Errors     int      `json:"errors"`
	Pending    int64    `json:"pending"`
	Account    account  `json:"account"`
	MirrorID   string   `json:"mirrorId"`
	MirrorName string   `json:"mirrorName"`
	Syncs      int      `json:"syncs"`
	// Folders with local changes not yet uploaded, and the sync loop state.
	PendingFolders []string   `json:"pendingFolders"`
	Loop           *loopState `json:"loop,omitempty"`
}

func home() string { h, _ := os.UserHomeDir(); return h }
func cachePath() string {
	if v := currentMirror().Cache; v != "" {
		return v
	}
	return filepath.Join(home(), ".cache", "rclone-mirror-pct.json")
}
func logPath() string {
	if v := currentMirror().Log; v != "" {
		return v
	}
	return filepath.Join(home(), ".cache", "rclone-mirror.log")
}

func rcloneSyncPIDs(root string) []int {
	entries, _ := os.ReadDir("/proc")
	var out []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil {
			continue
		}
		args := strings.Split(string(b), "\x00")
		if !isRcloneSync(args) {
			continue
		}
		if root == "" || strings.Contains(strings.Join(args, " "), root) {
			out = append(out, pid)
		}
	}
	return out
}

// isRcloneSync reports whether argv is an actual `rclone sync`. The dashboard
// binary and `rclone size` also carry "rclone" in argv[0], which used to make
// the panel report a phantom "sync running".
func isRcloneSync(args []string) bool {
	if len(args) < 2 {
		return false
	}
	base := filepath.Base(args[0])
	if base != "rclone" && !strings.HasPrefix(base, ".rclone") {
		return false
	}
	for _, a := range args[1:] {
		if a == "" || strings.HasPrefix(a, "-") {
			continue
		}
		return a == "sync"
	}
	return false
}

func rcloneSyncPID(root string) int {
	entries, _ := os.ReadDir("/proc")
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil {
			continue
		}
		args := strings.Split(string(b), "\x00")
		if !isRcloneSync(args) {
			continue
		}
		if root == "" || strings.Contains(strings.Join(args, " "), root) {
			return pid
		}
	}
	return 0
}

func isPaused(pid int) bool {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	s := string(b)
	if i := strings.LastIndexByte(s, ')'); i >= 0 && i+2 < len(s) {
		return s[i+2] == 'T'
	}
	return false
}

// ---- Drive account & quota (rclone token -> Drive API about) ----

var (
	accMu    sync.Mutex
	accCache account
	accAt    time.Time
)

type rcloneRemote struct {
	Token        string
	ClientID     string
	ClientSecret string
}

func readGdrive(remoteName string) (rcloneRemote, error) {
	var out rcloneRemote
	b, err := os.ReadFile(filepath.Join(home(), ".config/rclone/rclone.conf"))
	if err != nil {
		return out, err
	}
	section := ""
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.Trim(line, "[]")
			continue
		}
		if section != remoteName {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "token":
			out.Token = v
		case "client_id":
			out.ClientID = v
		case "client_secret":
			out.ClientSecret = v
		}
	}
	if out.Token == "" {
		return out, fmt.Errorf("no token in rclone.conf")
	}
	return out, nil
}

func accessToken(r rcloneRemote) (string, error) {
	var tok struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		Expiry       string `json:"expiry"`
	}
	if err := json.Unmarshal([]byte(r.Token), &tok); err != nil {
		return "", err
	}
	if tok.AccessToken != "" {
		return tok.AccessToken, nil
	}
	if tok.RefreshToken == "" || r.ClientID == "" {
		return "", fmt.Errorf("token has no access/refresh token")
	}
	form := url.Values{
		"client_id":     {r.ClientID},
		"client_secret": {r.ClientSecret},
		"refresh_token": {tok.RefreshToken},
		"grant_type":    {"refresh_token"},
	}
	resp, err := http.PostForm("https://oauth2.googleapis.com/token", form)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	if out.AccessToken == "" {
		return "", fmt.Errorf("refresh failed")
	}
	return out.AccessToken, nil
}

func driveAccount(remoteName string) account {
	if os.Getenv("SYNC_NO_ACCOUNT") != "" {
		return account{}
	}
	accMu.Lock()
	defer accMu.Unlock()
	if time.Since(accAt) < 10*time.Minute && accCache.Email != "" {
		return accCache
	}
	_ = remoteName
	acc := account{}
	r, err := readGdrive(remoteName)
	if err != nil {
		acc.Error = err.Error()
		return acc
	}
	at, err := accessToken(r)
	if err != nil {
		acc.Error = err.Error()
		return acc
	}
	req, _ := http.NewRequest("GET",
		"https://www.googleapis.com/drive/v3/about?fields=user(emailAddress,displayName),storageQuota(limit,usage)",
		nil)
	req.Header.Set("Authorization", "Bearer "+at)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		acc.Error = err.Error()
		return acc
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 {
		acc.Error = fmt.Sprintf("drive api %d: %.120s", resp.StatusCode, string(body))
		return acc
	}
	var out struct {
		User struct {
			EmailAddress string `json:"emailAddress"`
			DisplayName  string `json:"displayName"`
		} `json:"user"`
		StorageQuota struct {
			Limit string `json:"limit"`
			Usage string `json:"usage"`
		} `json:"storageQuota"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		acc.Error = err.Error()
		return acc
	}
	acc.Email = out.User.EmailAddress
	acc.QuotaUsed, _ = strconv.ParseInt(out.StorageQuota.Usage, 10, 64)
	acc.QuotaTotal, _ = strconv.ParseInt(out.StorageQuota.Limit, 10, 64)
	if acc.QuotaTotal > 0 {
		acc.QuotaFree = acc.QuotaTotal - acc.QuotaUsed
	}
	accCache, accAt = acc, time.Now()
	return acc
}

// panelWindow returns the address and pid of the floating panel window.
//
// It must never match by title alone: any window whose title mentions
// "rclone" (an editor, a chat thread, a browser tab) would be closed and,
// if unresponsive, SIGKILLed. A window is the panel only when it is a Chrome
// app window for 127.0.0.1 AND its process runs with the panel's own
// --user-data-dir profile.
func panelWindow() (string, int) {
	out, err := exec.Command("hyprctl", "clients", "-j").Output()
	if err != nil {
		return "", 0
	}
	var wins []hyprWindow
	if json.Unmarshal(out, &wins) != nil {
		return "", 0
	}
	for _, w := range wins {
		if isPanelWindow(w, procCmdline(w.PID)) {
			return w.Address, w.PID
		}
	}
	return "", 0
}

type hyprWindow struct {
	Address      string `json:"address"`
	Class        string `json:"class"`
	InitialClass string `json:"initialClass"`
	Title        string `json:"title"`
	PID          int    `json:"pid"`
}

// panelProfile is the Chrome --user-data-dir the launcher uses for the panel.
const panelProfile = "rclone-mirror-chrome"

func isPanelWindow(w hyprWindow, cmdline string) bool {
	class := strings.ToLower(w.Class + " " + w.InitialClass)
	if !strings.Contains(class, "chrome-127.0.0.1") {
		return false
	}
	return strings.Contains(cmdline, panelProfile)
}

func procCmdline(pid int) string {
	if pid <= 0 {
		return ""
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return ""
	}
	return strings.ReplaceAll(string(b), "\x00", " ")
}

// closePanel closes the panel, escalating when the renderer is unresponsive.
func closePanel() error {
	addr, pid := panelWindow()
	if addr == "" {
		return fmt.Errorf("panel window not found")
	}
	_ = exec.Command("hyprctl", "dispatch", "closewindow", "address:"+addr).Run()
	for i := 0; i < 15; i++ {
		time.Sleep(100 * time.Millisecond)
		if a, _ := panelWindow(); a == "" {
			return nil
		}
	}
	if pid > 0 {
		_ = syscall.Kill(pid, syscall.SIGTERM)
		time.Sleep(1 * time.Second)
		if a, _ := panelWindow(); a == "" {
			return nil
		}
		_ = syscall.Kill(pid, syscall.SIGKILL)
		time.Sleep(500 * time.Millisecond)
	}
	if a, _ := panelWindow(); a == "" {
		return nil
	}
	return fmt.Errorf("panel window is not responding")
}

func buildStatus() status {
	m := currentMirror()
	st := status{Updated: time.Now().Unix(), MirrorID: m.ID, MirrorName: m.Name}

	if raw, err := os.ReadFile(cachePath()); err == nil {
		// Pointers so a failed measurement (JSON null) is not mistaken for 0
		// bytes. Pct -1 + Unmeasured tells the UI to show "?" instead of 100%.
		var cacheMtime int64
		if fi, err := os.Stat(cachePath()); err == nil {
			cacheMtime = fi.ModTime().Unix()
		}
		var mm map[string]struct{ Local, Remote, Measured *int64 }
		if json.Unmarshal(raw, &mm) == nil {
			for name, v := range mm {
				f := folder{Name: name}
				f.LastSync, f.Pending, f.PendingKnow = folderSyncInfo(m.Root, name)
				f.Measured = cacheMtime
				if v.Measured != nil {
					f.Measured = *v.Measured
				}
				f.Stale = f.LastSync > 0 && f.Measured > 0 && f.Measured < f.LastSync
				if f.Pending {
					st.PendingFolders = append(st.PendingFolders, name)
				}
				if v.Local == nil || v.Remote == nil {
					f.Pct = -1
					f.Unmeasured = true
					st.Folders = append(st.Folders, f)
					continue
				}
				f.Local, f.Remote = *v.Local, *v.Remote
				// "Mirrored" = how much of the union (local + Drive-only) is
				// identical. Orphans in Drive lower it; they are not progress.
				hi, lo := max64(f.Local, f.Remote), min64(f.Local, f.Remote)
				if hi == 0 {
					f.Pct = 100
				} else {
					f.Pct = int((100*lo + hi/2) / hi)
				}
				if f.Local > f.Remote {
					f.Missing = f.Local - f.Remote
				} else {
					f.Extra = f.Remote - f.Local
				}
				st.Folders = append(st.Folders, f)
			}
			sort.Slice(st.Folders, func(i, j int) bool {
				if st.Folders[i].Unmeasured != st.Folders[j].Unmeasured {
					return !st.Folders[i].Unmeasured
				}
				return st.Folders[i].Pct < st.Folders[j].Pct
			})
			var lo, hi, tm int64
			for _, f := range st.Folders {
				if f.Unmeasured {
					continue
				}
				lo += min64(f.Remote, f.Local)
				hi += max64(f.Remote, f.Local)
				tm += f.Missing
			}
			if hi > 0 {
				st.Overall = int((100*lo + hi/2) / hi)
			}
			st.Pending = tm
		}
		if fi, err := os.Stat(cachePath()); err == nil {
			st.Updated = fi.ModTime().Unix()
		}
	}

	sort.Strings(st.PendingFolders)
	st.Loop = readLoopState()

	if pids := rcloneSyncPIDs(m.Root); len(pids) > 0 {
		st.Running = true
		st.PID = pids[0]
		st.Paused = isPaused(pids[0])
		st.Syncs = len(pids)
	}

	if b, err := os.ReadFile(logPath()); err == nil {
		lines := strings.Split(string(b), "\n")
		start := len(lines) - 400
		if start < 0 {
			start = 0
		}
		var tail []string
		for _, l := range lines[start:] {
			l = strings.TrimSpace(l)
			if l == "" {
				continue
			}
			st.Errors = countError(st.Errors, l)
			tail = append(tail, trimLog(l))
		}
		if len(tail) > 40 {
			tail = tail[len(tail)-40:]
		}
		st.Log = tail
	}

	st.Account = driveAccount(m.RemoteName)
	return st
}

// countError lleva la cuenta de errores NO recuperados. rclone reintenta la
// pasada entera y anuncia el exito como "ERROR : Attempt 2/5 succeeded": ese
// aviso no es un fallo y anula los errores de los intentos previos.
func countError(n int, l string) int {
	if !strings.Contains(l, "ERROR") {
		return n
	}
	if strings.Contains(l, "Attempt ") && strings.HasSuffix(l, " succeeded") {
		return 0
	}
	return n + 1
}

func trimLog(l string) string {
	if len(l) > 20 && l[4] == '/' && l[7] == '/' {
		l = l[11:]
	}
	l = strings.Replace(l, " INFO  : ", " ", 1)
	l = strings.Replace(l, " ERROR : ", " ! ", 1)
	return l
}

func act(action string) error {
	switch action {
	case "refresh":
		m := currentMirror()
		cmd := exec.Command(env("SYNC_PCT_BIN", filepath.Join(home(), ".local/bin/rclone-mirror-pct")), "--refresh")
		cmd.Env = append(os.Environ(), m.env()...)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		return cmd.Start()
	case "sync":
		m := currentMirror()
		if m.Script == "" {
			return fmt.Errorf("no sync script configured for this mirror")
		}
		if pid := rcloneSyncPID(m.Root); pid > 0 {
			return fmt.Errorf("a sync is already running for this mirror (pid %d)", pid)
		}
		cmd := exec.Command("bash", m.Script)
		cmd.Env = append(os.Environ(), m.env()...)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		return cmd.Start()
	case "close":
		return closePanel()
	case "stop":
		m := currentMirror()
		if m.Root == "" {
			return fmt.Errorf("mirror root not set")
		}
		pids := rcloneSyncPIDs(m.Root)
		for _, pid := range pids {
			_ = syscall.Kill(pid, syscall.SIGTERM)
		}
		return nil
	case "pause", "resume":
		m := currentMirror()
		if m.Root == "" {
			return fmt.Errorf("mirror root not set: refusing to signal an arbitrary rclone process")
		}
		pids := rcloneSyncPIDs(m.Root)
		if len(pids) == 0 {
			return fmt.Errorf("no sync running")
		}
		sig := syscall.SIGSTOP
		if action == "resume" {
			sig = syscall.SIGCONT
		}
		for _, pid := range pids {
			_ = syscall.Kill(pid, sig)
		}
		return nil
	}
	return fmt.Errorf("unknown action %q", action)
}

func newMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		json.NewEncoder(w).Encode(buildStatus())
	})
	mux.HandleFunc("/api/action", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var body struct {
			Action string `json:"action"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad json", 400)
			return
		}
		if err := act(body.Action); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("content-type", "application/json")
		fmt.Fprint(w, `{"ok":true}`)
	})
	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			handlePostConfig(w, r)
			return
		}
		handleGetConfig(w, r)
	})
	mux.HandleFunc("/api/remotes", handleRemotes)
	mux.HandleFunc("/api/connect", handleConnectStart)
	mux.HandleFunc("/api/connect/status", handleConnectStatus)
	mux.HandleFunc("/api/connect/cancel", handleConnectCancel)
	mux.HandleFunc("/api/detect", handleDetect)
	sub, _ := fs.Sub(distFS, "dist")
	mux.Handle("/", http.FileServer(http.FS(sub)))
	return mux
}

func main() {
	loadConfig()
	args := os.Args[1:]
	if len(args) > 0 {
		switch args[0] {
		case "mcp", "--mcp":
			os.Exit(runMCP(os.Stdin, os.Stdout))
		case "serve":
			// fall through to the web server
		case "status":
			cliStatus(len(args) > 1 && args[1] == "--json")
			return
		case "folders":
			cliFolders()
			return
		case "folder":
			if len(args) < 2 {
				fmt.Fprintln(os.Stderr, "usage: rclone-mirror-dashboard folder <name>")
				os.Exit(2)
			}
			cliFolder(args[1])
			return
		case "refresh", "sync", "pause", "resume", "close":
			cliAction(args[0])
			return
		default:
			usage()
			return
		}
	}
	startWarmer(15 * time.Second)
	mux := newMux()
	addr := "127.0.0.1:8788"
	if v := os.Getenv("SYNC_DASH_ADDR"); v != "" {
		addr = v
	}
	log.Printf("sync dashboard on http://%s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}
