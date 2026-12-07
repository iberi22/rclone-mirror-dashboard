# rclone · mirror — floating mirror dashboard

Minimal, agent-first monitoring panel for the local tree → remote
rclone push mirror. Informative, not operational: agents drive the sync via
MCP/RC; humans watch the numbers.

![panel](./docs/panel.png)

![settings](./docs/settings.png)

## What it shows

- **Overall %** mirrored (bytes), pending upload, folders complete, worst folder.
- **Per-folder cards**: local vs remote size, %, missing MB (or `+extra in Drive`
  when the remote keeps stale files pending deletion).
- **Health strip** (always on top): rclone process pid / paused state, log
  errors, last measurement.
- **Drive account + quota**: email and storage used/total (Drive API `about`,
  token refreshed from `~/.config/rclone/rclone.conf`).
- **Tabs**: Overview · Folders · Activity (live log tail) · Health.
- Actions: refresh (recompute sizes), sync (start the mirror script),
  pause/resume (SIGSTOP/SIGCONT on the running rclone process).

## Architecture

```
React + Tailwind (shadcn tokens, embedded in the Go binary)
        │  /api/status, /api/action
Go API (stdlib only, ~1 file)  ── reads ──▶ ~/.cache/rclone-mirror-pct.json   (sizes per folder)
        │                                 ~/.cache/rclone-sync-loop.log  (activity)
        │                                 /proc (rclone pid, paused state)
        │                                 rclone.conf → Drive API (account, quota)
        └─ serves dist/ (embedded) on 127.0.0.1:8788
```

Sizes are produced by `rclone-mirror-pct --refresh` (rclone size per folder, both
local and remote measured with `drive-ignore.txt`, so files a newer filter excludes
but `rclone sync` keeps in the remote do not count as drift), cached for 15 min.
After each pass the sync loop re-measures only the folders it synced
(`rclone-mirror-pct --refresh-folder <folder>...`).

Byte totals cannot see edits that barely change a folder's size, so the panel
also reads two exact signals left by the sync loop (`drive-sync-loop.sh`):

- `~/.cache/rclone-sync-stamps/<folder>` (spaces as `_`): mtime = start of the
  last successful pass. Any local file or directory newer than it (outside the
  dirs the filter drops whole: `node_modules`, `.git`, `target`, `dist`, …) is
  flagged as **pending upload** for that folder. Future-dated mtimes are ignored.
- `~/.cache/rclone-sync-loop.state`: loop phase (`idle|full|changes`), next full
  cycle and scan interval. Override paths with `SYNC_STAMPS` / `SYNC_STATE`.

The loop scans for changes every 60 s (`SYNC_TICK`) and syncs only the folders
that changed; a full pass of every folder still runs every 30 min
(`SYNC_INTERVAL`).

## Install (new machine)

Requirements: Go ≥ 1.22, node + pnpm, rclone configured with a `gdrive` remote,
Google Chrome, Hyprland + Waybar.

```bash
git clone <repo> rclone-mirror-dashboard && cd rclone-mirror-dashboard
./install.sh
```

`install.sh` builds the SPA + Go binary, installs:
- `~/.local/opt/rclone-mirror-dashboard/rclone-mirror-dashboard` (binary with embedded UI)
- `~/.config/systemd/user/rclone-mirror-dashboard.service` (autostart, port 8788)
- `~/.local/bin/rclone-mirror-open` (fixed-size floating Chrome window)
- `~/.local/bin/rclone-mirror-toggle` (focus or launch the panel)
- prints the Waybar module and Hyprland rules to add (idempotent markers).

Then add to `~/.config/waybar/config` (inside the bar object):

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

And to `~/.config/hypr/hyprland.conf` (window is identified by the isolated
Chrome profile's class):

```
windowrulev2 = float,class:^(chrome-127\.0\.0\.1__-Default)$
windowrulev2 = pin,class:^(chrome-127\.0\.0\.1__-Default)$
windowrulev2 = size 440 1000,class:^(chrome-127\.0\.0\.1__-Default)$
windowrulev2 = move 1460 40,class:^(chrome-127\.0\.0\.1__-Default)$
windowrulev2 = noborder,class:^(chrome-127\.0\.0\.1__-Default)$
exec-once = sleep 6 && ~/.local/bin/rclone-mirror-open
```

## Use

- **Bar**: `⇅ 92%` — hover for the per-folder breakdown (English), click opens
  the floating panel, right-click recalculates.
- **Panel**: tabs; Pause/Resume and refresh buttons; account and quota at top.
- **Agents**: `GET /api/status`, `POST /api/action {"action":"refresh|sync|pause|resume"}`.
  The dashboard Chrome exposes CDP on `127.0.0.1:9223` for UI automation.

## Share / reinstall

The project is self-contained (UI embedded in the binary). To share:
`tar czf rclone-mirror-dashboard.tgz rclone-mirror-dashboard/` (exclude `node_modules`,
`dist` is regenerated). The receiver runs `./install.sh` and adds the two config
snippets above. Their own `rclone.conf` (`gdrive` remote) and
a filter file (if used) are required; the folder list lives in
`~/.local/bin/rclone-mirror-pct` (`FOLDERS`).

## Troubleshooting

- **Colors washed out / weird**: Chrome 156 + Wayland color-management bug —
  launch with `--disable-features=WaylandWpColorManagerV1 --force-color-profile=srgb`
  (already in `rclone-mirror-open`).
- **Translate bar**: page must be served with `<html lang="es">` or Chrome
  offers translation; the launcher also disables `Translate`.
- **Window tiled instead of floating**: rules match the Chrome class; reload
  Hyprland after editing (`hyprctl reload`). The class is
  `chrome-127.0.0.1__-Default` (isolated profile).
- **`⇅ 87% ·+549M`**: the % is how much of the whole tree (local + Drive-only
  bytes) is identical: Σmin/Σmax. Orphans left by paths the filter excludes
  lower it and are also shown as `·+549M`. `?` means rclone could not measure
  that folder — it is shown as unknown, never as 0 or 100%.
- **Orphans never disappear on their own**: `rclone sync --filter-from` applies
  the filter to *both* sides, so a file excluded *after* it was uploaded becomes
  invisible to rclone and cannot be deleted by sync. Run `rclone-orphans plan`
  to list them (`.wrangler` is kept by default) and `rclone-orphans run` to
  delete them. Never point `SYNC_LOG` at a log the loop does not write to, or
  the Activity tab and the error counter go stale.
- **Port in use**: set `SYNC_DASH_ADDR=127.0.0.1:8789` in the unit.

## Connect a Google account (one button)

Settings → **rclone accounts** → type a name → **Connect Google**:

1. The server runs `rclone authorize drive` (reusing your existing OAuth
   client when present) and opens the Google consent page in your browser.
2. You pick the account and press **Accept** — only the user can authorize.
3. rclone receives the callback and the remote is created in `rclone.conf`.
   The token never leaves the machine and is never shown in the UI.
4. Press *reload* and select the new account in the mirror.

The panel shows the waiting state with an "Open Google consent" link and a
cancel button. No terminal needed.

Each account row has a **reconnect** button that re-runs the same flow and
updates the existing remote's token (useful while the OAuth app is in Testing
mode, where Google expires refresh tokens every ~7 days).

> **Always-on tokens**: publish the OAuth app (Auth Platform → Publish). Google
> requires an authorized domain **verified in Search Console**; a domain you own
> (not github.com). Once published, tokens no longer expire weekly.

## Settings (mirrors & accounts)

The **Settings** tab edits everything at runtime (persisted to
`~/.config/rclone-mirror-dashboard/config.json`, env vars act as defaults):

- **Mirrors**: add/delete/select. Each mirror = name, rclone account (remote),
  local root, remote dir, filter file, sync script, log, cache, refresh TTL and
  the **folder list** (with a *detect* button that reads the local tree).
- **rclone accounts**: every remote in `rclone.conf` with type and quota. To add
  an account run `rclone config` in a terminal (new remote → drive → authorize),
  then press *reload* and pick it in the mirror.
- Per-mirror status: the dashboard, the Waybar widget and the CLI/MCP all follow
  the **active mirror**.

## CLI

```bash
rclone-mirror-dashboard status [--json]
rclone-mirror-dashboard folders
rclone-mirror-dashboard folder docs
rclone-mirror-dashboard refresh | sync | pause | resume | close
rclone-mirror-dashboard mcp        # stdio MCP
```

## Nix / SWAL desktop integration

```nix
# flake.nix
inputs.rclone-mirror.url = "github:iberi22/rclone-mirror-dashboard";

# home-manager
imports = [ inputs.rclone-mirror.homeManagerModules.default ];
services.rclone-mirror = {
  enable = true;
  port = 8788;
  root = "${config.home.homeDirectory}/sync";
  folders = [ "apps" "archivo" "docs" "otras apps" "clientes" "cores" "periferia" ];
};
```

The module installs the package, the widget/launcher scripts and the systemd
user service. Add the Waybar module and Hyprland rules from INSTALL.md.

## Agent integration (MCP)

The binary doubles as an MCP server over stdio:

```bash
rclone-mirror-dashboard --mcp
```

Tools: `sync_status`, `sync_folders`, `sync_folder`, `sync_refresh`, `sync_now`,
`sync_pause`, `sync_resume`, `sync_close_panel`.

OpenCode (`~/.config/opencode/opencode.json`):

```json
"mcp": {
  "rclone-mirror": {
    "type": "local",
    "command": ["~/.local/opt/rclone-mirror-dashboard/rclone-mirror-dashboard", "--mcp"],
    "enabled": true
  }
}
```

## Close / reopen

- **×** in the panel header, or `rclone-mirror-dashboard close`.
- **Middle-click the Waybar widget** = close (works even if the page is frozen;
  it does not depend on the renderer).
- The Waybar widget reopens it (`rclone-mirror-toggle`), preserving size,
  position and pinning.

Closing escalates: `hyprctl closewindow` → `SIGTERM` → `SIGKILL`, so an
unresponsive Chrome renderer (Wayland/GPU freeze) never traps the panel.

## Roadmap

- Optional: publish prebuilt binaries; add screenshots to docs/.
