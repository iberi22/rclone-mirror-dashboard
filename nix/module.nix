{ config, lib, pkgs, ... }:

let
  cfg = config.services.rclone-mirror-dashboard;
  home = config.home.homeDirectory;
in {
  options.services.rclone-mirror-dashboard = {
    enable = lib.mkEnableOption "rclone mirror dashboard";

    package = lib.mkOption {
      type = lib.types.package;
      default = pkgs.callPackage ./package.nix { };
    };

    port = lib.mkOption {
      type = lib.types.port;
      default = 8788;
    };

    root = lib.mkOption {
      type = lib.types.str;
      default = "${home}/sync";
      description = "local tree mirrored to the remote";
    };

    remoteDir = lib.mkOption {
      type = lib.types.str;
      default = "gdrive:";
      description = "remote root (rclone remote + path)";
    };

    filter = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      description = "optional rclone filter file";
    };

    script = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      description = "optional sync script used by the 'sync now' action";
    };

    log = lib.mkOption {
      type = lib.types.str;
      default = "${home}/.cache/rclone-mirror.log";
    };

    cache = lib.mkOption {
      type = lib.types.str;
      default = "${home}/.cache/rclone-mirror-pct.json";
    };

    folders = lib.mkOption {
      type = lib.types.listOf lib.types.str;
      default = [ ];
      description = "folders to measure; empty = auto-detect top-level dirs";
    };

    chromeBin = lib.mkOption {
      type = lib.types.str;
      default = "${pkgs.google-chrome}/bin/google-chrome-stable";
    };

    openAtLogin = lib.mkOption {
      type = lib.types.bool;
      default = true;
    };
  };

  config = lib.mkIf cfg.enable {
    home.packages = [ cfg.package ];

    home.file.".local/bin/rclone-mirror-pct" = {
      source = ../scripts/rclone-mirror-pct;
      executable = true;
    };

    home.file.".local/bin/rclone-mirror-open".text = ''
      #!/usr/bin/env bash
      exec ${cfg.chromeBin} \
        --user-data-dir="$HOME/.cache/rclone-mirror-chrome" \
        --app="http://127.0.0.1:${toString cfg.port}" \
        --window-size=440,1000 --window-position=1460,40 \
        --disable-features=WaylandWpColorManagerV1,Translate,TranslateUI \
        --force-color-profile=srgb --remote-debugging-port=9223 \
        --no-first-run --no-default-browser-check
    '';

    home.file.".local/bin/rclone-mirror-toggle".text = ''
      #!/usr/bin/env bash
      set -u
      ADDR=$(hyprctl clients -j 2>/dev/null | python3 -c '
      import json, sys
      try:
          for c in json.load(sys.stdin):
              if "rclone" in c.get("title", "").lower():
                  print(c["address"]); break
      except Exception:
          pass')
      if [ -n "''${ADDR:-}" ]; then
        hyprctl dispatch focuswindow "address:$ADDR" >/dev/null
      else
        exec "$HOME/.local/bin/rclone-mirror-open"
      fi
    '';

    systemd.user.services.rclone-mirror-dashboard = {
      Unit = {
        Description = "rclone mirror dashboard";
        After = [ "graphical-session.target" ];
        PartOf = [ "graphical-session.target" ];
      };
      Service = {
        ExecStart = "${cfg.package}/bin/rclone-mirror-dashboard";
        Environment = [
          "SYNC_DASH_ADDR=127.0.0.1:${toString cfg.port}"
          "SYNC_ROOT=${cfg.root}"
          "SYNC_REMOTE_DIR=${cfg.remoteDir}"
          "SYNC_LOG=${cfg.log}"
          "SYNC_CACHE=${cfg.cache}"
        ] ++ lib.optionals (cfg.filter != null) [ "SYNC_FILTER=${cfg.filter}" ]
          ++ lib.optionals (cfg.script != null) [ "SYNC_SCRIPT=${cfg.script}" ]
          ++ lib.optionals (cfg.folders != [ ]) [ "SYNC_FOLDERS=${lib.concatStringsSep " " cfg.folders}" ];
        Restart = "always";
        RestartSec = 2;
      };
      Install.WantedBy = [ "graphical-session.target" ];
    };
  };
}
