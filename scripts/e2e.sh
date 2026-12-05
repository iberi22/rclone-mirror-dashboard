#!/usr/bin/env bash
# End-to-end checks for rclone-mirror-dashboard: HTTP API, actions, MCP.
set -euo pipefail
cd "$(dirname "$0")/.."

BIN_DIR=$(mktemp -d)
BIN="$BIN_DIR/rclone-mirror-dashboard"
TMP=$(mktemp -d)
trap 'kill "${SRV_PID:-0}" 2>/dev/null || true; rm -rf "$BIN_DIR" "$TMP"' EXIT

echo "==> build"
go build -o "$BIN" .

cat > "$TMP/cache.json" <<'JSON'
{"docs":{"local":100,"remote":40},"apps":{"local":200,"remote":220}}
JSON
: > "$TMP/log"

PORT=8799
SYNC_NO_ACCOUNT=1 \
SYNC_CONFIG="$TMP/no-config.json" \
SYNC_ROOT="$TMP/root" \
SYNC_CACHE="$TMP/cache.json" \
SYNC_LOG="$TMP/log" \
SYNC_PCT_BIN=/bin/true \
SYNC_SCRIPT=/bin/true \
SYNC_DASH_ADDR="127.0.0.1:$PORT" \
"$BIN" >"$TMP/server.log" 2>&1 &
SRV_PID=$!

for _ in $(seq 1 50); do
  curl -sf "http://127.0.0.1:$PORT/api/status" >/dev/null && break
  sleep 0.1
done
export SYNC_DASH_URL="http://127.0.0.1:$PORT"

echo "==> HTTP API"
python3 - "$PORT" <<'PY'
import json, sys, urllib.request, urllib.error
port = sys.argv[1]
base = f"http://127.0.0.1:{port}"

def get(path):
    return json.load(urllib.request.urlopen(base + path))

def post(action):
    req = urllib.request.Request(base + "/api/action", method="POST",
                                 data=json.dumps({"action": action}).encode(),
                                 headers={"content-type": "application/json"})
    try:
        with urllib.request.urlopen(req) as r:
            return r.status, r.read().decode()
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode()

st = get("/api/status")
assert st["overall"] == 80, st          # (40+200)/(100+200)
assert st["pending"] == 60, st          # 100-40
assert st["folders"][0]["name"] == "docs", st["folders"]
assert st["folders"][0]["pct"] == 40
assert any(f["name"] == "apps" and f["extra"] == 20 for f in st["folders"])

code, _ = post("refresh")
assert code == 200, code
code, body = post("nope")
assert code == 500 and "unknown action" in body, (code, body)
# close is not asserted here: it targets the real desktop window by title.
code, body = post("pause")
assert code == 500, (code, body)
print("HTTP OK")
PY

echo "==> CLI"
OUT=$("$BIN" status 2>&1 || true)
case "$OUT" in *"mirror"*) ;; *) echo "CLI status failed: $OUT"; exit 1;; esac
echo "CLI OK"

echo "==> MCP"
python3 - "$BIN" <<'PY'
import json, subprocess, sys, select
p = subprocess.Popen([sys.argv[1], "mcp"], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                     stderr=subprocess.DEVNULL, text=True, bufsize=1)
def send(o): p.stdin.write(json.dumps(o) + "\n"); p.stdin.flush()
def recv(t=8):
    r, _, _ = select.select([p.stdout], [], [], t)
    return json.loads(p.stdout.readline()) if r else None
send({"jsonrpc":"2.0","id":1,"method":"initialize","params":{}})
assert recv()["result"]["serverInfo"]["name"] == "rclone-mirror"
send({"jsonrpc":"2.0","method":"notifications/initialized"})
send({"jsonrpc":"2.0","id":2,"method":"tools/list"})
assert len(recv()["result"]["tools"]) == 8
send({"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"sync_folders","arguments":{}}})
text = recv()["result"]["content"][0]["text"]
assert "docs" in text and "40%" in text, text
p.terminate()
print("MCP OK")
PY

echo "==> scripts"
bash -n scripts/rclone-mirror-pct && bash -n install.sh
echo "scripts OK"

echo "E2E OK"
