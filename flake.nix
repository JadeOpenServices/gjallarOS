{
  description = "gjallarOS — a practical Nordic NixOS workstation";

  inputs = {
    nixpkgs.url = "github:nixos/nixpkgs/nixos-26.05";

    home-manager.url = "github:nix-community/home-manager/release-26.05";
    home-manager.inputs.nixpkgs.follows = "nixpkgs";

    lanzaboote = {
      url = "github:nix-community/lanzaboote/v1.1.0";
      inputs.nixpkgs.follows = "nixpkgs";
    };

    sops-nix = {
      url = "github:Mic92/sops-nix";
      inputs.nixpkgs.follows = "nixpkgs";
    };

    nur = {
      url = "github:nix-community/NUR";
      inputs.nixpkgs.follows = "nixpkgs";
    };

    stylix = {
      url = "github:danth/stylix/release-26.05";
      inputs.nixpkgs.follows = "nixpkgs";
    };

    noctalia-greeter = {
      url = "github:noctalia-dev/noctalia-greeter";
      inputs.nixpkgs.follows = "nixpkgs";
    };

    noctalia = {
      url = "github:noctalia-dev/noctalia";
      inputs.nixpkgs.follows = "nixpkgs";
    };

    # Module code only; the machine's own model is the answer in
    # generated/oddc, fetched at the commit this input is locked to.
    oddc = {
      url = "github:JadeOpenServices/oddc";
      inputs.nixpkgs.follows = "nixpkgs";
    };

    jods = {
      url = "git+https://github.com/JadeOpenServices/jods.git?ref=feature/jods-278-edit-locks&rev=cb6e86d4a1c1dd6bca1656fbe0c4a899b1b81c5f&shallow=1";
      flake = false;
    };
  };

  outputs =
    {
      self,
      nixpkgs,
      home-manager,
      ...
    }@inputs:
    let
      system = "x86_64-linux";
      lib = nixpkgs.lib;
      releasePolicy = builtins.fromJSON (builtins.readFile ./deployment/release-policy.json);
      # The release public key (CP-H, Plane 344/350). Without it the stick
      # refuses to install and no release package is built. Only the
      # public key belongs here: a private key would go into the image.
      releaseKeyFile = ./deployment/release-key.pem;
      releaseKey =
        if builtins.pathExists releaseKeyFile then
          let
            key = builtins.readFile releaseKeyFile;
          in
          assert lib.assertMsg (
            !(lib.hasInfix "PRIVATE" key)
          ) "deployment/release-key.pem holds a private key: only the public key belongs in the repository";
          key
        else
          null;
      sourceRevision =
        if self ? rev then
          "git:${self.rev}"
        else if self ? dirtyRev then
          "git:${self.dirtyRev}"
        else if self ? narHash then
          "nar:${self.narHash}"
        else
          throw "gjallarOS source provenance is unavailable";
      # gjallarctl writes this into the staged source it builds.
      buildContext =
        if builtins.pathExists (self.outPath + "/.gjallar-build-context.json") then
          builtins.fromJSON (builtins.readFile (self.outPath + "/.gjallar-build-context.json"))
        else
          null;

      overlays = [
        inputs.nur.overlays.default
      ]
      ++ import ./pkgs/lib/overlays.nix;

      mkPkgs =
        targetSystem:
        import nixpkgs {
          system = targetSystem;
          inherit overlays;
          config.allowUnfree = true;
        };

      basePkgs = mkPkgs system;

      # Firefox replaced LibreWolf. Installs that still list LibreWolf get
      # Firefox as well and open links in it. LibreWolf stays until it is
      # removed from user.config.json, so its profile can be imported.
      stateSettings = import (./. + "/generated/state.nix") {
        pkgs = basePkgs;
        inherit inputs;
      };
      # Modules read management.enable and prebootLock.enable directly, so a
      # state.nix without them stops here, not as an unmanaged build.
      settings =
        assert lib.assertMsg (stateSettings ? management.enable && stateSettings ? prebootLock.enable)
          "generated/state.nix has no management.enable or prebootLock.enable; rebuild with gjallarctl so it writes them from user.config.json";
        stateSettings
        // lib.optionalAttrs (builtins.elem "librewolf" stateSettings.browsers) {
          browsers = [ "firefox" ] ++ builtins.filter (b: b != "firefox") stateSettings.browsers;
          preferredBrowser =
            if stateSettings.preferredBrowser == "librewolf" then "firefox" else stateSettings.preferredBrowser;
        };

      installState = import (./. + "/generated/install-state.nix");

      # The recovery image goes onto an unencrypted partition, so it is built
      # without this machine's settings and without generated/ or
      # user.config.json in its copy of the source. The installer writes the
      # keyboard layout, the only machine value it carries, into
      # generated/recovery-keyboard.json (L78). Without it the image types US.
      recoveryKeyboard =
        let
          file = self.outPath + "/generated/recovery-keyboard.json";
          keyboard =
            if builtins.pathExists file then
              builtins.fromJSON (builtins.readFile file)
            else
              {
                layout = "us";
                variant = "";
              };
        in
        assert lib.assertMsg (
          builtins.isAttrs keyboard
          &&
            builtins.attrNames keyboard == [
              "layout"
              "variant"
            ]
          && builtins.isString keyboard.layout
          && builtins.isString keyboard.variant
          && builtins.match "[a-z][a-z0-9_]{0,31}" keyboard.layout != null
          && builtins.match "[A-Za-z0-9_-]{0,48}" keyboard.variant != null
        ) "generated/recovery-keyboard.json must hold only a valid layout and variant";
        keyboard;

      recoverySource = builtins.path {
        name = "gjallaros-recovery-source";
        path = self.outPath;
        filter =
          path: _type:
          let
            relative = lib.removePrefix (toString self.outPath + "/") (toString path);
          in
          !(
            relative == "generated"
            || relative == "user.config.json"
            || lib.hasPrefix ".user.config.json-" relative
          );
      };

      recoverySystem =
        extraModules:
        nixpkgs.lib.nixosSystem {
          inherit system;
          modules = [ ./system/recovery/image.nix ] ++ extraModules;
          specialArgs = {
            releaseVersion = releasePolicy.release;
            repoSource = recoverySource;
            inherit recoveryKeyboard sourceRevision;
            # live.nix takes it; only the stick carries the ODDC catalog.
            oddcSource = null;
          };
        };

      # Plain let bindings: nixosConfigurations has a key from the settings,
      # and reading any attribute of it would load generated/state.nix.
      recoveryImage = recoverySystem [ ];
      installerLabImage = recoverySystem [ ./system/recovery/installer-lab.nix ];

      # The base system of the two-stage install (Plane 385): the same for
      # everyone, fixed settings, carried in the stick store.
      baseSystem = nixpkgs.lib.nixosSystem {
        inherit system;
        modules = [
          ./system/base
          # Patched lzbt: shim first stage for fixed-key firmware (293).
          { boot.lanzaboote.package = self.packages.${system}.lzbt-shim; }
        ];
        specialArgs = {
          inherit inputs;
          settings = import ./system/base/settings.nix;
        };
      };

      # The installer stick is the same for everyone: no recoveryKeyboard,
      # nothing from generated/. Its installer needs the Monique submodule,
      # which a flake source only holds when built with ?submodules=1.
      stickImage = nixpkgs.lib.nixosSystem {
        inherit system;
        modules = [
          ./system/installer-media/stick.nix
          { gjallar.stick.release.key = releaseKey; }
          { gjallar.stick.base = baseSystem.config.system.build.toplevel; }
          # The installer makes the Secure Boot keys with the stick's sbctl,
          # so the stick needs the Subject Key Identifier patch too.
          { nixpkgs.overlays = [ (import ./pkgs/overlays/sbctl.nix) ]; }
        ];
        specialArgs = {
          releaseVersion = releasePolicy.release;
          repoSource =
            assert lib.assertMsg (builtins.pathExists "${recoverySource}/pkgs/monique/nix/nixos-module.nix")
              "the installer stick needs the Monique submodule: build '.?submodules=1#gjallar-stick-iso'";
            recoverySource;
          inherit sourceRevision;
          # The stick drafts ODDC models and lists known parts for machines
          # ODDC does not match, so its installer needs the catalog.
          oddcSource = inputs.oddc;
        };
      };

      pkgs = basePkgs;

      # One release per v* tag: system/release names it, the floor is the
      # oldest release still safe to write, the date is the commit day.
      release = pkgs.callPackage ./pkgs/gjallar-release { } {
        version = lib.fileContents ./system/release;
        floor = lib.fileContents ./deployment/release-floor;
        date =
          let
            d = self.lastModifiedDate;
          in
          "${builtins.substring 0 4 d}-${builtins.substring 4 2 d}-${builtins.substring 6 2 d}";
        keyFile = releaseKeyFile;
        makeStickSh = ./scripts/installation/make-stick.sh;
        makeStickPs1 = ./scripts/installation/make-stick.ps1;
        readme = ./README.md;
        stickIso = stickImage.config.system.build.gjallarStickIso;
        gjlogs = basePkgs.callPackage ./pkgs/gjallar-gjlogs-image { };
      };
    in
    {
      packages.${system} = rec {
        gjallarctl = pkgs.callPackage ./pkgs/gjallarctl { };
        "gjallar-usbtrustd" = pkgs.callPackage ./pkgs/gjallar-usbtrustd { };
        "gjallar-settingsd" = pkgs.callPackage ./pkgs/gjallar-settingsd { };
        "gjallar-settings" = pkgs.callPackage ./pkgs/gjallar-settings { inherit gjallarctl; };
        "gjallar-recovery-install" = pkgs.callPackage ./pkgs/gjallar-recovery-install { };
        "gjallar-shim" = pkgs.callPackage ./pkgs/gjallar-shim { };
        "lzbt-shim" = pkgs.callPackage ./pkgs/lzbt-shim {
          inherit (inputs.lanzaboote.packages.${system}) lzbt;
        };
        "gjallar-installer" = pkgs.callPackage ./pkgs/gjallar-installer { inherit (inputs) oddc; };
        "gjallar-recovery-iso" = recoveryImage.config.system.build.isoImage;
        "gjallar-installer-lab-iso" = installerLabImage.config.system.build.isoImage;
        "gjallar-stick-iso" = stickImage.config.system.build.gjallarStickIso;
        "gjallar-base" = baseSystem.config.system.build.toplevel;
        "gjallar-gjlogs-image" = pkgs.callPackage ./pkgs/gjallar-gjlogs-image { };

        # Packages that cache.nixos.org does not have because gjallarOS patches
        # them. The modules use the same files with the same pkgs, so a build
        # here has the drvPath the machines need. CI builds `prebuilt` for each
        # release tag and pushes it to the cache in deployment/binary-cache.json.
        noctalia = pkgs.callPackage ./pkgs/noctalia {
          noctalia = inputs.noctalia.packages.${system}.default;
        };
        noctalia-greeter = pkgs.callPackage ./pkgs/noctalia-greeter {
          noctalia-greeter = inputs.noctalia-greeter.packages.${system}.default;
        };
        monique = pkgs.callPackage ./pkgs/monique/nix/package.nix { };
        "nextcloud-client-openvfs" = (import ./apps/nextcloud/package.nix { inherit pkgs; }).client;
        openvfs = (import ./apps/nextcloud/package.nix { inherit pkgs; }).openvfs;
        "gjallar-opencode" = import ./apps/ai/opencode.nix { inherit pkgs; };
        "gjallar-systemd" = import ./system/fixes/systemd/package.nix { inherit pkgs; };
        inherit (pkgs.qt6Packages) qt6ct;
        inherit (pkgs.kdePackages) dolphin;
        inherit (pkgs)
          _nemu
          _wine
          btrbk
          chrony
          ghostty
          hyprland
          libreoffice-fresh
          plymouth
          sbctl
          udiskie
          usbguard
          wvkbd
          xdg-desktop-portal-hyprland
          ;

        prebuilt = pkgs.linkFarmFromDrvs "gjallar-prebuilt" (
          [
            gjallarctl
            gjallar-usbtrustd
            gjallar-settingsd
            gjallar-settings
            noctalia
            noctalia-greeter
            monique
            nextcloud-client-openvfs
            openvfs
            gjallar-opencode
            gjallar-systemd
            lzbt-shim
            qt6ct
            _nemu
            _wine
            # pkgs/overlays patches these, so cache.nixos.org has other builds.
            btrbk
            chrony
            dolphin
            ghostty
            hyprland
            libreoffice-fresh
            plymouth
            sbctl
            udiskie
            usbguard
            wvkbd
            xdg-desktop-portal-hyprland
            # Built against the patched KDE libraries.
            (import ./themes/apps/dolphin/darkly.nix { inherit pkgs; }).package
          ]
          # Cached, they spare every machine the build and the -dev outputs of
          # the patched KDE libraries it needs.
          ++ import ./apps/dolphin/kde-apps.nix pkgs
        );
      }
      // lib.optionalAttrs (releaseKey != null) {
        "gjallar-release-makers" = release.makers;
        "gjallar-release" = release.release;
      };

      checks.${system} = {
        # The stick makes the Secure Boot keys; mokutil prints "Failed to get
        # Subject Key ID" during the install when its sbctl is the stock one.
        stick-sbctl-patched =
          assert lib.assertMsg (stickImage.pkgs.sbctl.drvPath == pkgs.sbctl.drvPath)
            "the installer stick's sbctl differs from the patched one in pkgs/overlays/sbctl.nix";
          pkgs.runCommand "stick-sbctl-patched" { } "touch $out";

        build-entrypoint = import ./tests/nix/build-entrypoint.nix { inherit pkgs; };

        bootstrap-pins = import ./tests/nix/bootstrap-pins.nix { inherit pkgs; };

        boot-first = import ./tests/nix/boot-first.nix {
          inherit pkgs;
          script = ./scripts/recovery/boot-first.sh;
        };

        esp-check = import ./tests/nix/esp-check.nix {
          inherit pkgs;
          script = ./system/security/secure-boot/esp-check.sh;
        };

        local-changes = import ./tests/nix/local-changes.nix { inherit pkgs; };

        legacy-names = import ./tests/nix/legacy-names.nix { inherit pkgs; };

        copies = import ./tests/nix/copies.nix { inherit pkgs; };

        debt = import ./tests/nix/debt.nix { inherit pkgs; };

        nextcloud-client-patches = import ./tests/nix/nextcloud-client-patches.nix { inherit pkgs; };

        qt6ct-kde-style = import ./tests/nix/qt6ct-kde-style.nix { inherit pkgs; };

        theme-palettes = import ./tests/nix/theme-palettes.nix { inherit pkgs; };

        security-baseline = import ./tests/nix/security-baseline.nix {
          inherit nixpkgs system;
          bootModule = ./system/hardware/boot.nix;
          hardeningModule = ./system/security/local-hardening.nix;
        };

        measured-boot-limit = import ./tests/nix/measured-boot-limit.nix {
          inherit nixpkgs system;
          lanzabooteModule = inputs.lanzaboote.nixosModules.lanzaboote;
          secureBootModule = ./system/security/secure-boot/lanzaboote.nix;
          flashReadModule = ./system/security/secure-boot/flash-read.nix;
          tpm2ClearModule = ./system/security/secure-boot/tpm2-clear.nix;
        };

        root-key-check = import ./tests/nix/root-key-check.nix {
          inherit pkgs;
          keyCheckModule = ./system/security/root-key-check.nix;
        };

        snapshots = import ./tests/nix/snapshots.nix {
          inherit nixpkgs system;
          snapshotsModule = ./system/services/snapshots.nix;
        };

        time = import ./tests/nix/time.nix {
          inherit nixpkgs system;
          timeModule = ./system/services/time.nix;
        };

        secure-boot-lifecycle = import ./tests/nix/secure-boot-lifecycle.nix {
          inherit nixpkgs system;
          lifecycleModule = ./system/security/secure-boot/lifecycle.nix;
          measuredBootModule = ./system/security/secure-boot/measured-boot.nix;
          dbxUpdateModule = ./system/security/secure-boot/dbx-update.nix;
        };

        printing-firewall = import ./tests/nix/printing-firewall.nix {
          inherit nixpkgs system;
          printingModule = ./system/services/printing.nix;
        };

        installer-resume = import ./tests/nix/installer-resume.nix {
          inherit nixpkgs system;
          resumeModule = ./system/maintenance/installer-resume.nix;
          wrapperModule = ./tests/nix/installer-resume-wrapper.nix;
        };

        avahi-daemon-fix = import ./tests/nix/avahi-daemon-fix.nix {
          inherit pkgs;
          fixModule = ./system/fixes/avahi-daemon;
        };

        nix-download-retry-fix = import ./tests/nix/nix-download-retry-fix.nix {
          inherit pkgs;
          fixModule = ./system/fixes/nix-download-retry;
        };

        systemd-partition-reread-fix = import ./tests/nix/systemd-partition-reread-fix.nix {
          inherit pkgs;
          fixModule = ./system/fixes/systemd;
        };

        systemd-tpm2-lockout-fix = import ./tests/nix/systemd-tpm2-lockout-fix.nix {
          inherit pkgs;
          fixedSystemd = import ./system/fixes/systemd/package.nix { inherit pkgs; };
        };

        adb-usbguard-allow = import ./tests/nix/adb-usbguard-allow.nix {
          inherit pkgs;
          patchedTools = pkgs.android-tools;
          stockTools = nixpkgs.legacyPackages.${system}.android-tools;
        };

        fprintd-claim-after-close = import ./tests/nix/fprintd-claim-after-close.nix {
          inherit pkgs;
          stockFprintd = nixpkgs.legacyPackages.${system}.fprintd;
        };

        udiskie-new-media-only = import ./tests/nix/udiskie-new-media-only.nix {
          inherit pkgs;
          stockUdiskie = nixpkgs.legacyPackages.${system}.udiskie;
        };

        release = import ./tests/nix/release.nix { inherit pkgs; };

        make-stick = import ./tests/nix/make-stick.nix {
          inherit pkgs;
          script = ./scripts/installation/make-stick.sh;
          gjlogs = self.packages.${system}."gjallar-gjlogs-image";
        };

        foreign-media-readonly = import ./tests/nix/foreign-media-readonly.nix {
          inherit pkgs;
          module = ./system/services/foreign-media-readonly.nix;
        };

        boot-splash-retain = import ./tests/nix/boot-splash-retain.nix {
          inherit pkgs;
          stockPlymouth = nixpkgs.legacyPackages.${system}.plymouth;
        };

        noctalia-notification-app-name = import ./tests/nix/noctalia-notification-app-name.nix {
          inherit pkgs;
          noctalia = self.packages.${system}.noctalia;
        };

        btrbk-onchange = import ./tests/nix/btrbk-onchange.nix {
          inherit pkgs;
          stockBtrbk = nixpkgs.legacyPackages.${system}.btrbk;
        };

        chrony-rtc-no-interrupts = import ./tests/nix/chrony-rtc-no-interrupts.nix {
          inherit pkgs;
          stockChrony = nixpkgs.legacyPackages.${system}.chrony;
        };

        kio-fuse-slow = import ./tests/nix/kio-fuse-slow.nix {
          inherit pkgs;
          stockKio = nixpkgs.legacyPackages.${system}.kdePackages.kio;
        };

        tailscale-trust = import ./tests/nix/tailscale-trust.nix {
          inherit nixpkgs system;
          tailscaleModules = [
            ./apps/tailscale/nixos.nix
            ./apps/nixos-options.nix
          ];
        };

        thunderbird = import ./tests/nix/thunderbird.nix {
          inherit nixpkgs system;
          thunderbirdModules = [
            ./apps/thunderbird/nixos.nix
            ./apps/nixos-options.nix
          ];
        };

        vpn-fail-closed = import ./tests/nix/vpn-fail-closed.nix {
          inherit pkgs;
          tailscaleModules = [
            ./apps/tailscale/nixos.nix
            ./apps/nixos-options.nix
          ];
        };

        oddc-security-flags = import ./tests/nix/oddc-security-flags.nix {
          inherit nixpkgs system;
          inherit (inputs) oddc;
          gjallarctlSource = ./cmd/gjallarctl;
        };

        usbtrust-oddc-devices = import ./tests/nix/usbtrust-oddc-devices.nix {
          inherit nixpkgs system;
          inherit (inputs) oddc;
        };

        recovery-maintenance = import ./tests/nix/recovery-maintenance.nix {
          inherit nixpkgs system;
          recoveryModule = ./system/recovery;
          sources = [
            ./system
            ./scripts
          ];
        };
      }
      # With a release key, README.md has to show it and the makers it signs.
      // lib.optionalAttrs (releaseKey != null) {
        release-readme = release.readmeCheck;
      };

      formatter = {

        x86_64-linux = nixpkgs.legacyPackages.x86_64-linux.nixfmt;

      };

      nixosConfigurations = {
        gjallar-recovery = recoveryImage;
        gjallar-installer-lab = installerLabImage;
        gjallar-stick = stickImage;
        gjallar-base = baseSystem;

        ${settings.hostname} = nixpkgs.lib.nixosSystem {
          modules = [
            (import ./system/security/build-entrypoint.nix { inherit buildContext; })
            ./system/security/secure-boot
            (import ./system/security/local-changes.nix { localDir = ./.gjallar-local; })
            inputs.noctalia-greeter.nixosModules.default
            inputs.stylix.nixosModules.stylix
            inputs.sops-nix.nixosModules.sops
            inputs.home-manager.nixosModules.home-manager
            ./pkgs/monique/nix/nixos-module.nix
            inputs.lanzaboote.nixosModules.lanzaboote

            {
              # Patched lzbt: shim first stage for fixed-key firmware (293).
              boot.lanzaboote.package = self.packages.${system}.lzbt-shim;
              nixpkgs.overlays = [
                inputs.nur.overlays.default
              ];

              home-manager.useGlobalPkgs = true;
              home-manager.useUserPackages = true;
              # The user's profile gets libexec too: gjallarctl wine finds
              # its helper there, where only root writes (Plane 277).
              environment.pathsToLink = [ "/libexec" ];
              home-manager.backupFileExtension = "hm-bak";

              home-manager.extraSpecialArgs = {
                inherit inputs settings installState;
              };

              home-manager.sharedModules = [
                inputs.sops-nix.homeManagerModules.sops
                inputs.noctalia.homeModules.default
              ];

              home-manager.users = {
                ${settings.username} = import ./user/default.nix;
              };

              systemd.services.display-manager.after = [
                "home-manager-${settings.username}.service"
              ];

              systemd.services.display-manager.wants = [
                "home-manager-${settings.username}.service"
              ];

              systemd.services.display-manager.requires = [
                "home-manager-${settings.username}.service"
              ];
            }

            ./system/default.nix
          ]
          ++ nixpkgs.lib.optionals settings.management.enable [
            ./system/management
            "${inputs.jods}/nix/modules/mdm-agent.nix"
          ];

          specialArgs = {
            inherit
              inputs
              settings
              sourceRevision
              installState
              ;
            buildSource = if builtins.isAttrs buildContext then buildContext.source or { } else { };
          };
        };
      };

      homeConfigurations = {
        ${settings.username} = home-manager.lib.homeManagerConfiguration {
          pkgs = mkPkgs settings.system;

          modules = [
            ./user/default.nix
            inputs.stylix.homeModules.stylix
            inputs.sops-nix.homeManagerModules.sops
            inputs.noctalia.homeModules.default
          ];

          extraSpecialArgs = {
            inherit inputs settings installState;
          };
        };
      };
    };
}
