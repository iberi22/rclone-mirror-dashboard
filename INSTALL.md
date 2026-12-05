# Installation manual — rclone mirror dashboard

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

## 2. Google Cloud setup (Drive OAuth)

Do this once per Google account.

1. **Create a project** — <https://console.cloud.google.com/projectcreate>
   (e.g. `rclone-mirror`).
2. **Enable the Google Drive API** — APIs & Services → Library → *Google Drive
   API* → **Enable**.
3. **OAuth consent screen** (Google Auth Platform → Get started):
   - App name: `rclone mirror`, support email: your address.
   - Audience: **External**.
   - Contact email: your address.
4. **Create the OAuth client** — Google Auth Platform → Clients → Create client:
   - Application type: **Desktop app**.
   - Copy the **client ID** and **client secret** (shown once).
5. **Register your account as a test user** — Auth Platform → Audience → *Test
   users* → add the Google account whose Drive you will mirror. Without this,
   Google blocks the consent with `Error 403: access_denied`.
6. **Wire it into rclone**:

   ```bash
   rclone config update gdrive client_id "<ID>" client_secret "<SECRET>"
   rclone config reconnect gdrive:
   ```

   The browser opens; sign in with the **same account** added as test user and
   allow access. Verify:

   ```bash
   rclone about gdrive:      # quota
   rclone lsd gdrive:        # files
   ```

> **Testing mode expiry**: while the app stays in *Testing*, refresh tokens can
> expire every 7 days (repeat `rclone config reconnect gdrive:`). For
> long-lived use, publish the app (Auth Platform → Publish) — Drive scopes may
> require verification, but personal use usually works with the testing flow.

## 3. Prepare rclone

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
cache:  ~/.cache/rclone-mirror-pct.json
```

Everything is configurable (see §6). The filter file must exist; it is the
list of excludes used by both the sync script and the size calculation.

## Settings tab (runtime config)

Everything is editable from the panel's **Settings** tab and persisted to
`~/.config/rclone-mirror-dashboard/config.json` (env vars are defaults):

- **Mirrors** — add, delete, select. Each mirror has its own rclone account
  (remote), local root, remote dir, filter, sync script, log, cache, refresh TTL
  and folder list (`detect` reads the local tree).
- **Accounts** — lists every remote in `rclone.conf` with type and quota. New
  accounts: `rclone config` → new remote → `drive` → authorize, then *reload*.
- The dashboard, Waybar widget, CLI and MCP follow the **active mirror**.

## 4. Install

```bash
git clone https://github.com/<you>/rclone-mirror-dashboard.git
cd rclone-mirror-dashboard
./install.sh
```

`install.sh` builds the UI and the Go binary and installs:

- `~/.local/opt/rclone-mirror-dashboard/rclone-mirror-dashboard`
- `~/.local/bin/rclone-mirror-pct` (Waybar widget data)
- `~/.local/bin/rclone-mirror-open` / `rclone-mirror-toggle` (floating window)
- `~/.config/systemd/user/rclone-mirror-dashboard.service` (enabled + started)

Then open <http://127.0.0.1:8788>.

## 5. Wire the desktop (optional)

### Waybar

Inside the bar object of `~/.config/waybar/config`:

```json
"modules-right": [ ..., "custom/syncpct", ... ],
"custom/syncpct": {
  "exec": "~/.local/bin/rclone-mirror-pct",
  "return-type": "json",
  "interval": 30,
  "tooltip": true,
  "format": "{}",
  "on-click": "~/.local/bin/rclone-mirror-toggle",
  "on-click-right": "~/.local/bin/rclone-mirror-pct --refresh"
}
```

`⇅ 87% ·+549M` = % of the whole tree (local + Drive-only) that is identical,
followed by bytes that exist only in Drive (amber above 100 MB); `?N` = folders rclone could not
measure; hover = per-folder breakdown with "faltan X"; click = open the
floating panel; right-click = recompute.

### Hyprland

```conf
windowrulev2 = float,class:^(chrome-127\.0\.0\.1__-Default)$
windowrulev2 = pin,class:^(chrome-127\.0\.0\.1__-Default)$
windowrulev2 = size 440 1000,class:^(chrome-127\.0\.0\.1__-Default)$
windowrulev2 = move 1460 40,class:^(chrome-127\.0\.0\.1__-Default)$
windowrulev2 = noborder,class:^(chrome-127\.0\.0\.1__-Default)$
exec-once = sleep 6 && ~/.local/bin/rclone-mirror-open
```

The class belongs to the isolated Chrome profile used by the panel; it does
not affect your normal browser windows. `hyprctl reload` after editing.

### Agent (MCP)

`opencode.json`:

```json
"mcp": {
  "rclone-mirror": {
    "type": "local",
    "command": ["~/.local/opt/rclone-mirror-dashboard/rclone-mirror-dashboard", "mcp"],
    "enabled": true
  }
}
```

Tools: `sync_status`, `sync_folders`, `sync_folder`, `sync_refresh`,
`sync_now`, `sync_pause`, `sync_resume`, `sync_close_panel`.

## 6. CLI

```bash
rclone-mirror-dashboard status [--json]
rclone-mirror-dashboard folders
rclone-mirror-dashboard folder docs
rclone-mirror-dashboard refresh | sync | pause | resume | close
rclone-mirror-dashboard mcp        # stdio MCP
rclone-mirror-dashboard [serve]    # web panel (systemd runs this)
```

The CLI talks to the running service over `127.0.0.1:8788`.

## 7. Configuration (env)

| Variable | Default | Meaning |
|---|---|---|
| `SYNC_DASH_ADDR` | `127.0.0.1:8788` | panel bind address |
| `SYNC_DASH_URL` | `http://127.0.0.1:8788` | API used by CLI/MCP |
| `SYNC_ROOT` | `~/proyectosSWAL` | local tree |
| `SYNC_SCRIPT` | `$SYNC_ROOT/scripts/sync-drive-full.sh` | sync command |
| `SYNC_LOG` | `~/.cache/rclone-swal-full.log` | rclone log tailed by the panel |
| `SYNC_CACHE` | `~/.cache/rclone-mirror-pct.json` | size cache |
| `SYNC_FILTER` | `$SYNC_ROOT/drive-ignore.txt` | rclone filter file |
| `SYNC_FOLDERS` | `apps archivo synapse docs "otras apps" clientes cores periferia reviews externos tools` | folders to measure |
| `SYNC_PCT_BIN` | `~/.local/bin/rclone-mirror-pct` | size refresher |
| `SYNC_PORT` | `8788` | used by install.sh |
| `CHROME_BIN` | auto-detected | browser for the panel |

Put them in the systemd unit (`Environment=...`) or export them.

## 8. Operations

- **Refresh**: recomputes `rclone size` per folder (local filtered vs remote).
  Cached 15 min; the panel shows the cache timestamp.
- **Pause/Resume**: `SIGSTOP`/`SIGCONT` on the running `rclone sync` process.
- **Sync**: starts `SYNC_SCRIPT` detached.
- **Close panel**: × in the panel, `rclone-mirror-dashboard close`, or middle-click the Waybar widget (works with a frozen renderer: closewindow → SIGTERM → SIGKILL). The bar reopens it.

Numbers: overall = Σmin(remote, local) / Σlocal. Remote bytes above local are
shown as `+extra in Drive` (stale files pending deletion) and never count as
progress.

## 9. Upgrade / uninstall

```bash
git pull && ./install.sh            # upgrade
systemctl --user disable --now rclone-mirror-dashboard.service
rm -rf ~/.local/opt/rclone-mirror-dashboard ~/.local/bin/rclone-mirror-*
rm -f ~/.config/systemd/user/rclone-mirror-dashboard.service
# optional: remove the Waybar module and Hyprland rules
```

## 10. Troubleshooting

| Symptom | Fix |
|---|---|
| colors washed out | Chrome 156 + Wayland color bug: the launcher already passes `--disable-features=WaylandWpColorManagerV1 --force-color-profile=srgb` |
| Chrome offers translation | serve the page with `<html lang="es">` (already) and keep `Translate` disabled |
| window tiled | reload Hyprland; class rules must match `chrome-127.0.0.1__-Default` |
| `?` instead of a % | rclone could not measure that folder (permissions, network, timeout); run `rclone size <folder>` with the same `--filter-from` |
| `·+XXXM` in amber | bytes that exist only in Drive (excluded paths); delete them in Drive if you want a 0-drift mirror |
| account shows an error | `rclone.conf` token expired → `rclone config reconnect gdrive:` |
| port in use | set `SYNC_DASH_ADDR`/`SYNC_PORT` to another port |
| panel empty | `rclone-mirror-dashboard refresh` or wait for the 15-min refresh |

## 11. Share

`tar czf rclone-mirror-dashboard.tgz rclone-mirror-dashboard` (exclude `node_modules`).
The receiver runs `./install.sh`; they need their own `rclone.conf` (`gdrive`
remote), their `drive-ignore.txt` and their `SYNC_FOLDERS` list.
