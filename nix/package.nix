{ lib, buildGoModule }:

buildGoModule {
  pname = "rclone-mirror-dashboard";
  version = "1.0.0";

  # dist/ is committed so the Go embed works without a node toolchain.
  src = lib.cleanSource ./..;

  vendorHash = null;
  subPackages = [ "." ];

  meta = {
    description = "Floating, agent-first dashboard for an rclone push mirror (Drive)";
    homepage = "https://github.com/iberi22/rclone-mirror-dashboard";
    license = lib.licenses.mit;
    mainProgram = "rclone-mirror-dashboard";
    platforms = lib.platforms.linux;
  };
}
