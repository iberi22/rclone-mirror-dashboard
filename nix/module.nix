{ config, lib, pkgs, ... }:

let
  cfg = config.services.swal-sync;
  home = config.home.homeDirectory;
in {
  options.services.swal-sync = {
    enable = lib.mkEnableOption "SWAL Sync dashboard (rclone mirror monitor)";

    package = lib.mkOption {
      type = lib.types.package;
      default = pkgs.callPackage ./package.nix { };
      description = "swal-sync-dashboard package";
    };

    port = lib.mkOption {
      type = lib.types.port;
      default = 8788;
    };

    root = lib.mkOption {
      type = lib.types.str;
      default = "${home}/proyectosSWAL";
      description = "local tree mirrored to Drive";
    };

    folders = lib.mkOption {
      type = lib.types.listOf lib.types.str;
      default = [ "apps" "archivo" "synapse" "docs" "otras apps" "clientes" "cores" "periferia" "reviews" "externos" "tools" ];
    };

    chromeBin = lib.mkOption {
      type = lib.types.str;
      default = "${pkgs.google-chrome}/bin/google-chrome-stable";
    };

    openAtLogin = lib.mkOption {
      type = lib.types.bool;
      default = true;
      description = "launch the floating panel at session start";
    };
  };

  config = lib.mkIf cfg.enable {
    home.packages = [ cfg.package ];

    home.file.".local/bin/swal-sync-pct" = {
      source = ../scripts/swal-sync-pct;
      executable = true;
    };

    home.file.".local/bin/swal-sync-open".text = ''
      #!/usr/bin/env bash
      exec ${cfg.chromeBin} \
        --user-data-dir="$HOME/.cache/swal-sync-chrome" \
        --app="http://127.0.0.1:${toString cfg.port}" \
        --window-size=440,1000 --window-position=1460,40 \
        --disable-features=WaylandWpColorManagerV1,Translate,TranslateUI \
        --force-color-profile=srgb --remote-debugging-port=9223 \
        --no-first-run --no-default-browser-check
    '';

    home.file.".local/bin/swal-sync-toggle".text = ''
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
      if [ -n "''${ADDR:-}" ]; then
        hyprctl dispatch focuswindow "address:$ADDR" >/dev/null
      else
        exec "$HOME/.local/bin/swal-sync-open"
      fi
    '';

    systemd.user.services.swal-sync-dashboard = {
      Unit = {
        Description = "SWAL Sync dashboard (rclone mirror status)";
        After = [ "graphical-session.target" ];
        PartOf = [ "graphical-session.target" ];
      };
      Service = {
        ExecStart = "${cfg.package}/bin/swal-sync-dashboard";
        Environment = [
          "SYNC_DASH_ADDR=127.0.0.1:${toString cfg.port}"
          "SYNC_ROOT=${cfg.root}"
          "SYNC_FOLDERS=${lib.concatStringsSep " " cfg.folders}"
        ];
        Restart = "always";
        RestartSec = 2;
      };
      Install.WantedBy = [ "graphical-session.target" ];
    };
  };
}
