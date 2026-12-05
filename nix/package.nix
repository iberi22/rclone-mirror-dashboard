{ lib, buildGoModule }:

buildGoModule {
  pname = "swal-sync-dashboard";
  version = "1.0.0";

  # dist/ is committed so the Go embed works without a node toolchain.
  src = lib.cleanSource ./..;

  vendorHash = null;
  subPackages = [ "." ];

  meta = {
    description = "Floating, agent-first dashboard for an rclone push mirror (Drive)";
    homepage = "https://github.com/iberi22/swal-sync-dashboard";
    license = lib.licenses.mit;
    mainProgram = "swal-sync-dashboard";
    platforms = lib.platforms.linux;
  };
}
