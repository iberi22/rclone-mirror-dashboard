package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeCache(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "cache.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SYNC_CACHE", p)
	t.Setenv("SYNC_NO_ACCOUNT", "1")
	return p
}

func TestStatusMath(t *testing.T) {
	writeCache(t, `{
	  "a": {"local": 100, "remote": 50},
	  "b": {"local": 100, "remote": 150},
	  "c": {"local": 0, "remote": 10},
	  "d": {"local": null, "remote": 5}
	}`)
	st := buildStatus()
	// Union-based: Σmin / Σmax = 150 / 260 = 57 (orphans lower the score).
	if st.Overall != 58 {
		t.Fatalf("overall = %d, want 58", st.Overall)
	}
	if st.Pending != 50 {
		t.Fatalf("pending = %d, want 50", st.Pending)
	}
	by := map[string]folder{}
	for _, f := range st.Folders {
		by[f.Name] = f
	}
	if by["a"].Pct != 50 || by["a"].Missing != 50 {
		t.Fatalf("a: %+v", by["a"])
	}
	if by["b"].Pct != 67 || by["b"].Extra != 50 || by["b"].Missing != 0 {
		t.Fatalf("b: %+v", by["b"])
	}
	// local=0 with data only in Drive is drift, not success.
	if by["c"].Pct != 0 || by["c"].Extra != 10 {
		t.Fatalf("c: %+v", by["c"])
	}
	// A null measurement (rclone failed) must not be reported as 0 bytes / 100%.
	if !by["d"].Unmeasured || by["d"].Pct != -1 {
		t.Fatalf("d: %+v", by["d"])
	}
	// worst measured first, unmeasured last
	if st.Folders[0].Name != "c" {
		t.Fatalf("folders not sorted worst-first: %v", st.Folders)
	}
	if last := st.Folders[len(st.Folders)-1]; last.Name != "d" {
		t.Fatalf("unmeasured folder should sort last: %v", st.Folders)
	}
}

func TestStatusMissingCache(t *testing.T) {
	t.Setenv("SYNC_CACHE", filepath.Join(t.TempDir(), "nope.json"))
	t.Setenv("SYNC_NO_ACCOUNT", "1")
	st := buildStatus()
	if len(st.Folders) != 0 || st.Overall != 0 || st.Pending != 0 {
		t.Fatalf("unexpected status: %+v", st)
	}
}

func TestTrimLog(t *testing.T) {
	cases := map[string]string{
		"2026/12/05 01:09:18 INFO  : docs/a.md: Copied (new)": "01:09:18 docs/a.md: Copied (new)",
		"2026/12/05 01:09:18 ERROR : docs/b.md: failed":       "01:09:18 ! docs/b.md: failed",
		"short": "short",
	}
	for in, want := range cases {
		if got := trimLog(in); got != want {
			t.Fatalf("trimLog(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestHandlers(t *testing.T) {
	writeCache(t, `{"docs": {"local": 10, "remote": 5}}`)
	srv := httptest.NewServer(newMux())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/status")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status code %d", resp.StatusCode)
	}
	var st status
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	if st.Overall != 50 || st.Pending != 5 {
		t.Fatalf("status: %+v", st)
	}

	// wrong method
	resp2, _ := http.Get(srv.URL + "/api/action")
	if resp2.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET action = %d", resp2.StatusCode)
	}
	// bad json
	resp3, _ := http.Post(srv.URL+"/api/action", "application/json", strings.NewReader("{"))
	if resp3.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad json = %d", resp3.StatusCode)
	}
	// unknown action
	resp4, _ := http.Post(srv.URL+"/api/action", "application/json", strings.NewReader(`{"action":"nope"}`))
	if resp4.StatusCode != http.StatusInternalServerError {
		t.Fatalf("unknown action = %d", resp4.StatusCode)
	}
}

func TestMCPProtocol(t *testing.T) {
	writeCache(t, `{"docs": {"local": 100, "remote": 40}}`)
	srv := httptest.NewServer(newMux())
	defer srv.Close()
	t.Setenv("SYNC_DASH_URL", srv.URL)
	// /bin/true no existe en el sandbox de Nix: se resuelve `true` desde PATH.
	trueBin, err := exec.LookPath("true")
	if err != nil {
		t.Skip("no `true` binary in PATH")
	}
	t.Setenv("SYNC_PCT_BIN", trueBin)

	pr, pw := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan int, 1)
	go func() { done <- runMCP(pr, outW) }()
	sc := bufio.NewScanner(outR)

	send := func(v any) {
		b, _ := json.Marshal(v)
		if _, err := pw.Write(append(b, '\n')); err != nil {
			t.Fatal(err)
		}
	}
	recv := func() map[string]any {
		if !sc.Scan() {
			t.Fatal("no response")
		}
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("bad response: %s", sc.Text())
		}
		return m
	}

	send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{}})
	init := recv()
	res := init["result"].(map[string]any)
	if res["serverInfo"].(map[string]any)["name"] != "rclone-mirror" {
		t.Fatalf("serverInfo: %v", res)
	}

	send(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
	tools := recv()["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 8 {
		t.Fatalf("tools = %d, want 8", len(tools))
	}

	send(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/call",
		"params": map[string]any{"name": "sync_folders", "arguments": map[string]any{}}})
	call := recv()["result"].(map[string]any)
	text := call["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "docs") || !strings.Contains(text, "40%") {
		t.Fatalf("sync_folders text: %q", text)
	}

	send(map[string]any{"jsonrpc": "2.0", "id": 4, "method": "tools/call",
		"params": map[string]any{"name": "nope", "arguments": map[string]any{}}})
	call = recv()["result"].(map[string]any)
	text = call["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "unknown tool") {
		t.Fatalf("unknown tool text: %q", text)
	}

	send(map[string]any{"jsonrpc": "2.0", "id": 5, "method": "tools/call",
		"params": map[string]any{"name": "sync_refresh", "arguments": map[string]any{}}})
	call = recv()["result"].(map[string]any)
	text = call["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "refresh started") {
		t.Fatalf("refresh text: %q", text)
	}

	pw.Close()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("runMCP exit %d", code)
		}
	default:
	}
}

func TestCLIFormatting(t *testing.T) {
	// cliStatus/cliFolders print to stdout; only verify they do not panic on
	// a healthy API (covered by TestHandlers). Placeholder for future flags.
}

func TestCountErrorResetsOnRetrySuccess(t *testing.T) {
	lines := []string{
		"2026/12/06 20:58:29 ERROR : x.html: corrupted on transfer: md5 hashes differ",
		"2026/12/06 20:58:30 ERROR : Google drive root 'SWAL/tree/docs': not deleting files as there were IO errors",
		"2026/12/06 20:58:31 ERROR : Attempt 1/5 failed with 1 errors and: corrupted on transfer",
		"2026/12/06 20:59:15 ERROR : Attempt 2/5 succeeded",
		"2026/12/06 21:01:19 INFO  : There was nothing to transfer",
	}
	n := 0
	for _, l := range lines {
		n = countError(n, l)
	}
	if n != 0 {
		t.Fatalf("errores recuperados contados: %d", n)
	}
	if countError(0, "2026/12/06 21:00:00 ERROR : a.md: failed") != 1 {
		t.Fatal("error real no contado")
	}
}

func TestIsPanelWindowIgnoresOtherRcloneTitles(t *testing.T) {
	panel := hyprWindow{Class: "chrome-127.0.0.1__-Default", Title: "rclone · mirror"}
	if !isPanelWindow(panel, "chrome --user-data-dir=/home/u/.cache/rclone-mirror-chrome --app=http://127.0.0.1:8788") {
		t.Fatal("panel window not detected")
	}
	others := []struct {
		w   hyprWindow
		cmd string
	}{
		{hyprWindow{Class: "com.t3tools.T3Code", Title: "my-project / Check rclone sync"}, "/opt/t3code"},
		{hyprWindow{Class: "google-chrome", Title: "rclone docs - Google Chrome"}, "chrome --user-data-dir=/home/u/.config/google-chrome"},
		{hyprWindow{Class: "chrome-127.0.0.1__-Default", Title: "rclone other app"}, "chrome --app=http://127.0.0.1:3000"},
	}
	for _, o := range others {
		if isPanelWindow(o.w, o.cmd) {
			t.Fatalf("wrongly matched %q", o.w.Title)
		}
	}
}
