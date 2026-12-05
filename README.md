# SWAL · Sync — floating mirror dashboard

Minimal, agent-first monitoring panel for the `proyectosSWAL → gdrive:SWAL/tree`
rclone push mirror. Informative, not operational: agents drive the sync via
MCP/RC; humans watch the numbers.

![panel](./docs/panel.png)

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
Go API (stdlib only, ~1 file)  ── reads ──▶ ~/.cache/swal-sync-pct.json   (sizes per folder)
        │                                 ~/.cache/rclone-swal-full.log  (activity)
        │                                 /proc (rclone pid, paused state)
        │                                 rclone.conf → Drive API (account, quota)
        └─ serves dist/ (embedded) on 127.0.0.1:8788
```

Sizes are produced by `swal-sync-pct --refresh` (rclone size per folder, local
with `drive-ignore.txt`, remote from `gdrive:SWAL/tree/<folder>`), cached for
15 min.

## Install (new machine)

Requirements: Go ≥ 1.22, node + pnpm, rclone configured with a `gdrive` remote,
Google Chrome, Hyprland + Waybar.

```bash
git clone <repo> swal-sync-dashboard && cd swal-sync-dashboard
./install.sh
```

`install.sh` builds the SPA + Go binary, installs:
- `~/.local/opt/swal-sync-dashboard/swal-sync-dashboard` (binary with embedded UI)
- `~/.config/systemd/user/swal-sync-dashboard.service` (autostart, port 8788)
- `~/.local/bin/swal-sync-open` (fixed-size floating Chrome window)
- `~/.local/bin/swal-sync-toggle` (focus or launch the panel)
- prints the Waybar module and Hyprland rules to add (idempotent markers).

Then add to `~/.config/waybar/config` (inside the bar object):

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

And to `~/.config/hypr/hyprland.conf` (window is identified by the isolated
Chrome profile's class):

```
windowrulev2 = float,class:^(chrome-127\.0\.0\.1__-Default)$
windowrulev2 = pin,class:^(chrome-127\.0\.0\.1__-Default)$
windowrulev2 = size 440 1000,class:^(chrome-127\.0\.0\.1__-Default)$
windowrulev2 = move 1460 40,class:^(chrome-127\.0\.0\.1__-Default)$
windowrulev2 = noborder,class:^(chrome-127\.0\.0\.1__-Default)$
exec-once = sleep 6 && ~/.local/bin/swal-sync-open
```

## Use

- **Bar**: `⇅ 92%` — hover for the per-folder breakdown (English), click opens
  the floating panel, right-click recalculates.
- **Panel**: tabs; Pause/Resume and refresh buttons; account and quota at top.
- **Agents**: `GET /api/status`, `POST /api/action {"action":"refresh|sync|pause|resume"}`.
  The dashboard Chrome exposes CDP on `127.0.0.1:9223` for UI automation.

## Share / reinstall

The project is self-contained (UI embedded in the binary). To share:
`tar czf swal-sync-dashboard.tgz swal-sync-dashboard/` (exclude `node_modules`,
`dist` is regenerated). The receiver runs `./install.sh` and adds the two config
snippets above. Their own `rclone.conf` (`gdrive` remote) and
`proyectosSWAL/drive-ignore.txt` are required; folder list lives in
`~/.local/bin/swal-sync-pct` (`FOLDERS`).

## Troubleshooting

- **Colors washed out / weird**: Chrome 156 + Wayland color-management bug —
  launch with `--disable-features=WaylandWpColorManagerV1 --force-color-profile=srgb`
  (already in `swal-sync-open`).
- **Translate bar**: page must be served with `<html lang="es">` or Chrome
  offers translation; the launcher also disables `Translate`.
- **Window tiled instead of floating**: rules match the Chrome class; reload
  Hyprland after editing (`hyprctl reload`). The class is
  `chrome-127.0.0.1__-Default` (isolated profile).
- **100% with missing bytes**: overall = Σmin(remote,local)/Σlocal; extra remote
  files (pending deletion) never count as progress.
- **Port in use**: set `SYNC_DASH_ADDR=127.0.0.1:8789` in the unit.

## CLI

```bash
swal-sync-dashboard status [--json]
swal-sync-dashboard folders
swal-sync-dashboard folder docs
swal-sync-dashboard refresh | sync | pause | resume | close
swal-sync-dashboard mcp        # stdio MCP
```

## Nix / SWAL desktop integration

```nix
# flake.nix
inputs.swal-sync.url = "github:iberi22/swal-sync-dashboard";

# home-manager
imports = [ inputs.swal-sync.homeManagerModules.default ];
services.swal-sync = {
  enable = true;
  port = 8788;
  root = "${config.home.homeDirectory}/proyectosSWAL";
  folders = [ "apps" "archivo" "docs" "otras apps" "clientes" "cores" "periferia" ];
};
```

The module installs the package, the widget/launcher scripts and the systemd
user service. Add the Waybar module and Hyprland rules from INSTALL.md.

## Agent integration (MCP)

The binary doubles as an MCP server over stdio:

```bash
swal-sync-dashboard --mcp
```

Tools: `sync_status`, `sync_folders`, `sync_folder`, `sync_refresh`, `sync_now`,
`sync_pause`, `sync_resume`, `sync_close_panel`.

OpenCode (`~/.config/opencode/opencode.json`):

```json
"mcp": {
  "swal-sync": {
    "type": "local",
    "command": ["~/.local/opt/swal-sync-dashboard/swal-sync-dashboard", "--mcp"],
    "enabled": true
  }
}
```

## Close / reopen

The panel header has an **×** button (closes the window). The Waybar widget
reopens it (`swal-sync-toggle`), preserving size, position and pinning.

## Roadmap

- Optional: publish prebuilt binaries; add screenshots to docs/.
