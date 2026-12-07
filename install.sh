#!/usr/bin/env bash
# rclone mirror dashboard — idempotent installer
set -euo pipefail

SRC="$(cd "$(dirname "$0")" && pwd)"
OPT="${PREFIX:-$HOME/.local/opt/rclone-mirror-dashboard}"
BIN="$OPT/rclone-mirror-dashboard"
UNIT="$HOME/.config/systemd/user/rclone-mirror-dashboard.service"
PORT="${SYNC_PORT:-8788}"
ROOT="${SYNC_ROOT:-$HOME/sync}"
REMOTE_DIR="${SYNC_REMOTE_DIR:-gdrive:}"
SCRIPT="${SYNC_SCRIPT:-}"
LOG="${SYNC_LOG:-$HOME/.cache/rclone-mirror.log}"
CACHE="${SYNC_CACHE:-$HOME/.cache/rclone-mirror-pct.json}"
FILTER="${SYNC_FILTER:-}"
FOLDERS="${SYNC_FOLDERS:-}"
CHROME="${CHROME_BIN:-$(command -v google-chrome-stable || command -v google-chrome || command -v chromium || true)}"

[ -n "$CHROME" ] || { echo "Chrome/Chromium not found; set CHROME_BIN"; exit 1; }
command -v go >/dev/null || { echo "go is required"; exit 1; }
command -v pnpm >/dev/null || { echo "pnpm is required"; exit 1; }

echo "==> building UI"
cd "$SRC"
pnpm install --silent
pnpm build

echo "==> building Go binary"
# -trimpath: no local filesystem paths inside the (committed, public) binary.
go build -trimpath -ldflags="-s -w -buildid=" -o rclone-mirror-dashboard .

echo "==> installing to $OPT"
mkdir -p "$OPT" "$HOME/.local/bin"
install -m 755 rclone-mirror-dashboard "$BIN"
install -m 755 scripts/rclone-mirror-pct "$HOME/.local/bin/rclone-mirror-pct"

echo "==> launchers"
# rclone-mirror-windows prints the panel's window addresses. A window is the
# panel only if it is a Chrome app window for 127.0.0.1 whose process runs
# with the panel's own profile: never match by title (other windows mention
# "rclone" too and would get closed).
cat > "$HOME/.local/bin/rclone-mirror-windows" <<'EOF'
#!/usr/bin/env bash
hyprctl clients -j 2>/dev/null | python3 -c '
import json, sys
try:
    for c in json.load(sys.stdin):
        cls = ((c.get("class") or "") + " " + (c.get("initialClass") or "")).lower()
        if "chrome-127.0.0.1" not in cls:
            continue
        try:
            cmd = open("/proc/%d/cmdline" % c["pid"], "rb").read().decode(errors="replace")
        except Exception:
            continue
        if "rclone-mirror-chrome" in cmd:
            print(c["address"])
except Exception:
    pass'
EOF
cat > "$HOME/.local/bin/rclone-mirror-open" <<EOF
#!/usr/bin/env bash
# Never stack a second panel: if one is already open, do nothing.
if [ -n "\$("\$HOME/.local/bin/rclone-mirror-windows")" ]; then
  exit 0
fi
rm -f "\$HOME/.cache/rclone-mirror-chrome/Singleton"* 2>/dev/null
exec "$CHROME" \\
  --user-data-dir="\$HOME/.cache/rclone-mirror-chrome" \\
  --app="http://127.0.0.1:$PORT" \\
  --window-size=440,1000 \\
  --window-position=1460,40 \\
  --disable-features=WaylandWpColorManagerV1,Translate,TranslateUI \\
  --force-color-profile=srgb \\
  --remote-debugging-port=9223 \\
  --no-first-run --no-default-browser-check
EOF
cat > "$HOME/.local/bin/rclone-mirror-toggle" <<'EOF'
#!/usr/bin/env bash
# Waybar click: close the panel if it is open, otherwise open it.
set -u
mapfile -t ADDRS < <("$HOME/.local/bin/rclone-mirror-windows")
if [ "${#ADDRS[@]}" -gt 0 ]; then
  for a in "${ADDRS[@]}"; do
    hyprctl dispatch closewindow "address:$a" >/dev/null 2>&1
  done
  exit 0
fi
exec "$HOME/.local/bin/rclone-mirror-open"
EOF
chmod +x "$HOME/.local/bin/rclone-mirror-windows" "$HOME/.local/bin/rclone-mirror-open" "$HOME/.local/bin/rclone-mirror-toggle"

echo "==> systemd user service"
mkdir -p "$(dirname "$UNIT")"
cat > "$UNIT" <<EOF
[Unit]
Description=rclone mirror dashboard
After=graphical-session.target
PartOf=graphical-session.target

[Service]
Type=simple
ExecStart=$BIN
Environment=SYNC_DASH_ADDR=127.0.0.1:$PORT
Environment="SYNC_ROOT=$ROOT"
Environment="SYNC_REMOTE_DIR=$REMOTE_DIR"
Environment="SYNC_LOG=$LOG"
Environment="SYNC_CACHE=$CACHE"
Environment="SYNC_SCRIPT=$SCRIPT"
Environment="SYNC_FILTER=$FILTER"
Environment="SYNC_FOLDERS=$FOLDERS"
Restart=always
RestartSec=2

[Install]
WantedBy=graphical-session.target
EOF
systemctl --user daemon-reload
systemctl --user enable rclone-mirror-dashboard.service
systemctl --user restart rclone-mirror-dashboard.service

cat <<EOF

Done.
  panel   http://127.0.0.1:$PORT
  CLI     $BIN status | folders | folder <name> | refresh | sync | pause | resume | close
  MCP     $BIN mcp

Waybar module (inside the bar object):

  "custom/mirror": {
    "exec": "$HOME/.local/bin/rclone-mirror-pct",
    "return-type": "json",
    "interval": 30,
    "tooltip": true,
    "format": "{}",
    "on-click": "$HOME/.local/bin/rclone-mirror-toggle",
    "on-click-middle": "$BIN close",
    "on-click-right": "$HOME/.local/bin/rclone-mirror-pct --refresh"
  }

Hyprland (floating panel):

  windowrulev2 = float,class:^(chrome-127\\\\.0\\\\.0\\\\.1__-Default)\$
  windowrulev2 = pin,class:^(chrome-127\\\\.0\\\\.0\\\\.1__-Default)\$
  windowrulev2 = size 440 1000,class:^(chrome-127\\\\.0\\\\.0\\\\.1__-Default)\$
  windowrulev2 = move 1460 40,class:^(chrome-127\\\\.0\\\\.0\\\\.1__-Default)\$

MCP (opencode.json):

  "mcp": { "rclone-mirror": {
    "type": "local",
    "command": ["$BIN", "mcp"],
    "enabled": true
  } }
EOF
