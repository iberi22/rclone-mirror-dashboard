# Installation manual — SWAL Sync dashboard

A single-binary, agent-first monitoring panel for an `rclone` push mirror
(local tree → Google Drive). It shows per-folder mirrored %, pending bytes,
activity, Drive account and quota, and exposes the same operations through a
**web panel**, a **CLI** and an **MCP server** for agents.

---

## 1. What it needs

| Requirement | Why | Notes |
|---|---|---|
| **rclone** (≥ 1.60) | does the actual sync; the panel reads its config and log | a remote named `gdrive` must exist |
| **Google Drive OAuth client** | Drive API `about` (account + quota) and rclone auth | own client_id recommended (rclone's shared one is being retired) |
| **Go ≥ 1.22** | build the backend | no third-party Go deps |
| **node + pnpm** | build the UI (Vite/React/Tailwind) | only at build time |
| **Google Chrome / Chromium** | hosts the floating panel window | any recent version |
| **Hyprland + Waybar** | floating window rules + bar widget | optional; the web panel works standalone |
| **systemd --user** | autostart | optional |

The binary embeds the UI: no runtime server, no database, no external services.

## 2. Prepare rclone

```bash
rclone config create gdrive drive scope=drive
# or: rclone config   (interactive)
rclone lsd gdrive:            # must list your Drive
```

Recommended: create your own OAuth client (Google Cloud Console → Drive API →
OAuth client ID, type *Desktop app*) and add `client_id` / `client_secret` to
the `gdrive` remote, then `rclone config reconnect gdrive:`.

The mirror layout assumed by default:

```
local:  ~/proyectosSWAL
remote: gdrive:SWAL/tree
filter: ~/proyectosSWAL/drive-ignore.txt   (rclone filter file)
script: ~/proyectosSWAL/scripts/sync-drive-full.sh
log:    ~/.cache/rclone-swal-full.log
cache:  ~/.cache/swal-sync-pct.json
```

Everything is configurable (see §6). The filter file must exist; it is the
list of excludes used by both the sync script and the size calculation.

## 3. Install

```bash
git clone https://github.com/<you>/swal-sync-dashboard.git
cd swal-sync-dashboard
./install.sh
```

`install.sh` builds the UI and the Go binary and installs:

- `~/.local/opt/swal-sync-dashboard/swal-sync-dashboard`
- `~/.local/bin/swal-sync-pct` (Waybar widget data)
- `~/.local/bin/swal-sync-open` / `swal-sync-toggle` (floating window)
- `~/.config/systemd/user/swal-sync-dashboard.service` (enabled + started)

Then open <http://127.0.0.1:8788>.

## 4. Wire the desktop (optional)

### Waybar

Inside the bar object of `~/.config/waybar/config`:

```json
"modules-right": [ ..., "custom/syncpct", ... ],
"custom/syncpct": {
  "exec": "~/.local/bin/swal-sync-pct",
  "return-type": "json",
  "interval": 30,
  "tooltip": true,
  "format": "{}",
  "on-click": "~/.local/bin/swal-sync-toggle",
  "on-click-right": "~/.local/bin/swal-sync-pct --refresh"
}
```

`⇅ 92%` = overall mirrored bytes; hover = per-folder breakdown; click = open
the floating panel; right-click = recompute.

### Hyprland

```conf
windowrulev2 = float,class:^(chrome-127\.0\.0\.1__-Default)$
windowrulev2 = pin,class:^(chrome-127\.0\.0\.1__-Default)$
windowrulev2 = size 440 1000,class:^(chrome-127\.0\.0\.1__-Default)$
windowrulev2 = move 1460 40,class:^(chrome-127\.0\.0\.1__-Default)$
windowrulev2 = noborder,class:^(chrome-127\.0\.0\.1__-Default)$
exec-once = sleep 6 && ~/.local/bin/swal-sync-open
```

The class belongs to the isolated Chrome profile used by the panel; it does
not affect your normal browser windows. `hyprctl reload` after editing.

### Agent (MCP)

`opencode.json`:

```json
"mcp": {
  "swal-sync": {
    "type": "local",
    "command": ["~/.local/opt/swal-sync-dashboard/swal-sync-dashboard", "mcp"],
    "enabled": true
  }
}
```

Tools: `sync_status`, `sync_folders`, `sync_folder`, `sync_refresh`,
`sync_now`, `sync_pause`, `sync_resume`, `sync_close_panel`.

## 5. CLI

```bash
swal-sync-dashboard status [--json]
swal-sync-dashboard folders
swal-sync-dashboard folder docs
swal-sync-dashboard refresh | sync | pause | resume | close
swal-sync-dashboard mcp        # stdio MCP
swal-sync-dashboard [serve]    # web panel (systemd runs this)
```

The CLI talks to the running service over `127.0.0.1:8788`.

## 6. Configuration (env)

| Variable | Default | Meaning |
|---|---|---|
| `SYNC_DASH_ADDR` | `127.0.0.1:8788` | panel bind address |
| `SYNC_DASH_URL` | `http://127.0.0.1:8788` | API used by CLI/MCP |
| `SYNC_ROOT` | `~/proyectosSWAL` | local tree |
| `SYNC_SCRIPT` | `$SYNC_ROOT/scripts/sync-drive-full.sh` | sync command |
| `SYNC_LOG` | `~/.cache/rclone-swal-full.log` | rclone log tailed by the panel |
| `SYNC_CACHE` | `~/.cache/swal-sync-pct.json` | size cache |
| `SYNC_FILTER` | `$SYNC_ROOT/drive-ignore.txt` | rclone filter file |
| `SYNC_FOLDERS` | `apps archivo synapse docs "otras apps" clientes cores periferia reviews externos tools` | folders to measure |
| `SYNC_PCT_BIN` | `~/.local/bin/swal-sync-pct` | size refresher |
| `SYNC_PORT` | `8788` | used by install.sh |
| `CHROME_BIN` | auto-detected | browser for the panel |

Put them in the systemd unit (`Environment=...`) or export them.

## 7. Operations

- **Refresh**: recomputes `rclone size` per folder (local filtered vs remote).
  Cached 15 min; the panel shows the cache timestamp.
- **Pause/Resume**: `SIGSTOP`/`SIGCONT` on the running `rclone sync` process.
- **Sync**: starts `SYNC_SCRIPT` detached.
- **Close panel**: closes the floating window; the bar reopens it.

Numbers: overall = Σmin(remote, local) / Σlocal. Remote bytes above local are
shown as `+extra in Drive` (stale files pending deletion) and never count as
progress.

## 8. Upgrade / uninstall

```bash
git pull && ./install.sh            # upgrade
systemctl --user disable --now swal-sync-dashboard.service
rm -rf ~/.local/opt/swal-sync-dashboard ~/.local/bin/swal-sync-*
rm -f ~/.config/systemd/user/swal-sync-dashboard.service
# optional: remove the Waybar module and Hyprland rules
```

## 9. Troubleshooting

| Symptom | Fix |
|---|---|
| colors washed out | Chrome 156 + Wayland color bug: the launcher already passes `--disable-features=WaylandWpColorManagerV1 --force-color-profile=srgb` |
| Chrome offers translation | serve the page with `<html lang="es">` (already) and keep `Translate` disabled |
| window tiled | reload Hyprland; class rules must match `chrome-127.0.0.1__-Default` |
| 100% with missing bytes | update to the current version (old formula summed remote/local) |
| account shows an error | `rclone.conf` token expired → `rclone config reconnect gdrive:` |
| port in use | set `SYNC_DASH_ADDR`/`SYNC_PORT` to another port |
| panel empty | `swal-sync-dashboard refresh` or wait for the 15-min refresh |

## 10. Share

`tar czf swal-sync-dashboard.tgz swal-sync-dashboard` (exclude `node_modules`).
The receiver runs `./install.sh`; they need their own `rclone.conf` (`gdrive`
remote), their `drive-ignore.txt` and their `SYNC_FOLDERS` list.
