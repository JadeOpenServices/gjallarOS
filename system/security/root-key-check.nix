# system/default.nix applies this to ../generated/root-key-check.json; the
# check in tests/nix/root-key-check.nix applies it to test files.
file:
{ lib, ... }:
let
  # The installer writes the fixate-volume-key= value for the root it just
  # created (internal/installer/app/root_key_check.go, L212). At boot
  # systemd-cryptsetup compares it with the volume key the disk opened with
  # and stops when they differ, so a disk with another key never takes the
  # place of this one. Installs from before 2026-11-30 have no file and boot
  # as before. Changing the volume key (cryptsetup reencrypt) needs a new
  # value here first, or the next boot stops at this check.
  check = builtins.fromJSON (builtins.readFile file);
  keyCheck =
    assert lib.assertMsg (
      builtins.isAttrs check
      && builtins.attrNames check == [ "keyCheck" ]
      && builtins.isString check.keyCheck
      && builtins.match "[0-9a-f]{64}" check.keyCheck != null
    ) "generated/root-key-check.json must hold only a keyCheck of 64 lowercase hex digits";
    check.keyCheck;
in
{
  config = lib.mkIf (builtins.pathExists file) {
    boot.initrd.luks.devices.cryptroot.crypttabExtraOpts = [ "fixate-volume-key=${keyCheck}" ];
  };
}
