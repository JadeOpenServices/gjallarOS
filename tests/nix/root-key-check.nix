# The installer's key check reaches crypttab only as fixate-volume-key= on
# cryptroot, only when the file is there, and only when it holds nothing but
# 64 lowercase hex digits (L212). A file that is not JSON at all stops the
# build too, but tryEval cannot catch that error, so it is not tried here.
{ pkgs, keyCheckModule }:
let
  inherit (pkgs) lib;
  good = "2d87b51188d34bd68af9140706c0b69b31e41feaababfd7794a3ae51c75ab12e";
  # The options the module sets, as NixOS declares them.
  luksOptions = {
    options.boot.initrd.luks.devices = lib.mkOption {
      type = lib.types.attrsOf (
        lib.types.submodule {
          options.crypttabExtraOpts = lib.mkOption {
            type = lib.types.listOf lib.types.str;
            default = [ ];
          };
        }
      );
      default = { };
    };
  };
  evaluate =
    file:
    (lib.evalModules {
      modules = [
        luksOptions
        (lib.modules.importApply keyCheckModule file)
      ];
    }).config.boot.initrd.luks.devices;
  fileWith = text: builtins.toFile "root-key-check.json" text;
  refused = text: !(builtins.tryEval (builtins.deepSeq (evaluate (fileWith text)) true)).success;
in
# An install from before the check: no file, nothing set.
assert evaluate ./root-key-check-missing.json == { };
assert
  (evaluate (fileWith ''{"keyCheck":"${good}"}'')).cryptroot.crypttabExtraOpts == [
    "fixate-volume-key=${good}"
  ];
assert refused ''{"keyCheck":"${lib.toUpper good}"}'';
assert refused ''{"keyCheck":"${builtins.substring 0 63 good}"}'';
assert refused ''{"keyCheck":"${good}0"}'';
assert refused ''{"keyCheck":"${good},tries=1"}'';
assert refused ''{"keyCheck":"${good}","device":"/dev/sdb2"}'';
assert refused ''{"keyCheck":7}'';
assert refused ''["${good}"]'';
pkgs.runCommand "gjallar-root-key-check" { } "touch $out"
