{
  lib,
  buildGoModule,
}:

buildGoModule {
  pname = "gjallar-usbtrustd";
  version = "0.1.0";

  src = lib.fileset.toSource {
    root = ../..;
    fileset = lib.fileset.unions [
      ../../go.mod
      ../../go.sum
      ../../cmd/gjallar-storage-icon
      ../../cmd/gjallar-usbguard-boot
      ../../cmd/gjallar-usbtrustd
      ../../internal/sysfs
      ../../internal/usbtrust
    ];
  };

  vendorHash = "sha256-MN2ReRzA64XHTzqaCIYwC8Tzb7IZGa+WFd1nP8Idu1M=";
  proxyVendor = true;

  subPackages = [
    "cmd/gjallar-storage-icon"
    "cmd/gjallar-usbguard-boot"
    "cmd/gjallar-usbtrustd"
  ];

  meta = {
    description = "gjallarOS privileged USB trust broker";
    license = lib.licenses.agpl3Plus;
    mainProgram = "gjallar-usbtrustd";
    platforms = lib.platforms.linux;
  };
}
