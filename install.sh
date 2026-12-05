#!/usr/bin/env bash
# SWAL Sync dashboard — idempotent installer
set -euo pipefail

SRC="$(cd "$(dirname "$0")" && pwd)"
OPT="${SYNC_PREFIX:-$HOME/.local/opt/swal-sync-dashboard}"
BIN="$OPT/swal-sync-dashboard"
UNIT="$HOME/.config/systemd/user/swal-sync-dashboard.service"
PORT="${SYNC_PORT:-8788}"
CHROME="${CHROME_BIN:-$(command -v google-chrome-stable || command -v google-chrome || command -v chromium || true)}"

[ -n "$CHROME" ] || { echo "Chrome/Chromium not found; set CHROME_BIN"; exit 1; }
command -v go >/dev/null || { echo "go is required"; exit 1; }
command -v pnpm >/dev/null || { echo "pnpm is required"; exit 1; }

echo "==> building UI"
cd "$SRC"
pnpm install --silent
pnpm build

echo "==> building Go binary"
go build -o swal-sync-dashboard .

echo "==> installing to $OPT"
mkdir -p "$OPT" "$HOME/.local/bin"
install -m 755 swal-sync-dashboard "$BIN"
install -m 755 scripts/swal-sync-pct "$HOME/.local/bin/swal-sync-pct"

echo "==> launchers"
cat > "$HOME/.local/bin/swal-sync-open" <<EOF
#!/usr/bin/env bash
exec "$CHROME" \\
  --user-data-dir="\$HOME/.cache/swal-sync-chrome" \\
  --app="http://127.0.0.1:$PORT" \\
  --window-size=440,1000 \\
  --window-position=1460,40 \\
  --disable-features=WaylandWpColorManagerV1,Translate,TranslateUI \\
  --force-color-profile=srgb \\
  --remote-debugging-port=9223 \\
  --no-first-run --no-default-browser-check
EOF
cat > "$HOME/.local/bin/swal-sync-toggle" <<'EOF'
#!/usr/bin/env bash
set -u
ADDR=$(hyprctl clients -j 2>/dev/null | python3 -c '
import json, sys
try:
    for c in json.load(sys.stdin):
        if "SWAL" in c.get("title", ""):
            print(c["address"]); break
except Exception:
    pass')
if [ -n "${ADDR:-}" ]; then
  hyprctl dispatch focuswindow "address:$ADDR" >/dev/null
else
  exec "$HOME/.local/bin/swal-sync-open"
fi
EOF
chmod +x "$HOME/.local/bin/swal-sync-open" "$HOME/.local/bin/swal-sync-toggle"

echo "==> systemd user service"
mkdir -p "$(dirname "$UNIT")"
cat > "$UNIT" <<EOF
[Unit]
Description=SWAL Sync dashboard (rclone mirror status)
After=graphical-session.target
PartOf=graphical-session.target

[Service]
Type=simple
ExecStart=$BIN
Environment=SYNC_DASH_ADDR=127.0.0.1:$PORT
Restart=always
RestartSec=2

[Install]
WantedBy=graphical-session.target
EOF
systemctl --user daemon-reload
systemctl --user enable swal-sync-dashboard.service
systemctl --user restart swal-sync-dashboard.service

cat <<EOF

Done.
  panel      http://127.0.0.1:$PORT
  CLI        $BIN status | folders | folder <name> | refresh | sync | pause | resume | close
  MCP        $BIN mcp   (stdio)

Waybar module (inside the bar object):

  "modules-right": [ ..., "custom/syncpct", ... ],
  "custom/syncpct": {
    "exec": "$HOME/.local/bin/swal-sync-pct",
    "return-type": "json",
    "interval": 30,
    "tooltip": true,
    "format": "{}",
    "on-click": "$HOME/.local/bin/swal-sync-toggle",
    "on-click-right": "$HOME/.local/bin/swal-sync-pct --refresh"
  }

Hyprland rules (match the isolated Chrome profile class):

  windowrulev2 = float,class:^(chrome-127\\.0\\.0\\.1__-Default)\$
  windowrulev2 = pin,class:^(chrome-127\\.0\\.0\\.1__-Default)\$
  windowrulev2 = size 440 1000,class:^(chrome-127\\.0\\.0\\.1__-Default)\$
  windowrulev2 = move 1460 40,class:^(chrome-127\\.0\\.0\\.1__-Default)\$
  windowrulev2 = noborder,class:^(chrome-127\\.0\\.0\\.1__-Default)\$
  exec-once = sleep 6 && $HOME/.local/bin/swal-sync-open

OpenCode MCP entry:

  "mcp": { "swal-sync": {
    "type": "local",
    "command": ["$BIN", "mcp"],
    "enabled": true
  } }

Reload: systemctl --user restart waybar && hyprctl reload
EOF
