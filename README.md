<div align="center">

<img src="docs/branding/gjallaros-logo.svg" alt="gjallarOS logo: Gjallarhorn held in a fist" width="128">

# gjallarOS

**A secure, modular NixOS workstation on Hyprland**

NixOS · Hyprland · Noctalia · ODDC hardware policy · TPM2 disk encryption · reviewable installer

[Quick start](#quick-start) · [Screenshots](#screenshots) · [Features](#features) · [Keybindings](#keybindings) · [Daily use](#daily-use) · [Security](#security) · [Docs](docs/README.md)

<br>

<img src="docs/screenshots/desktop.webp" alt="gjallarOS desktop with the Noctalia bar" width="100%">

</div>

<br>

## Quick start

Before you start:

- A 64-bit Intel or AMD machine (x86_64) that starts in UEFI mode;
  legacy BIOS (CSM) and ARM boards are not supported
- Internet for the whole install (a network cable is easiest)
- Somewhere safe off this machine for the recovery key the installer
  shows, such as a password manager on another device

Run this command on the machine that gets gjallarOS:

```bash
curl -fsSL https://raw.githubusercontent.com/JadeOpenServices/gjallarOS/stable/scripts/installation/install.sh | bash
```

> [!TIP]
> To read the script before it runs, download it first:
>
> ```bash
> curl -fsSLO https://raw.githubusercontent.com/JadeOpenServices/gjallarOS/stable/scripts/installation/install.sh
> less install.sh
> bash install.sh
> ```

<details>
<summary><b>Where the checkout goes</b></summary>
<br>

The script clones the repository with its submodules into
`~/Documents/gjallarOS` and starts the installer from there. `GJALLAR_DIR`
sets another folder, and `GJALLAR_CLONE_ONLY=1` stops after the clone.
Running it again reuses the checkout and first updates it to the latest
commit of its channel (`dev`, `staging` or `stable`), so a fix released since
the last run is always included. A checkout on any other branch, or with local
changes, stops with a message and stays as it is. In an existing checkout,
`./scripts/installation/install.sh` uses that checkout as it is;
`--channel stable` (or `staging`, `dev`) updates it first.

</details>

It installs from a USB stick or on an existing NixOS. The main differences:

| What differs | From a USB stick | On an existing NixOS |
| --- | --- | --- |
| The disk | Erased; gjallarOS takes the whole disk | Kept as it is, home folder included |
| USB stick | 2 GB or more | Not needed |
| NixOS first | Not needed | Needed; another release is upgraded or downgraded to the pinned one |

### From a USB stick

This installs gjallarOS on a whole disk. Everything on that disk is
replaced, and nothing from the stick stays on the machine.

1. Make the stick with the gjallarOS maker. On Linux:

   ```bash
   curl -fsSL https://github.com/JadeOpenServices/gjallarOS/releases/latest/download/make-stick.sh | bash
   ```

   On Windows, in PowerShell:

   ```powershell
   irm https://github.com/JadeOpenServices/gjallarOS/releases/latest/download/make-stick.ps1 | iex
   ```

   The maker first shows its release key fingerprint. Type `yes` only if
   it matches the one under [Release key fingerprint](#release-key-fingerprint).
   It then downloads the stick image, checks its signature, asks which
   stick to erase, writes the image and reads it back
2. Keep the stick plugged in until the maker says it is done
3. Start the machine from the stick. The boot menu key is often F12,
   F10 or Esc. Keep only this one gjallarOS stick plugged in; with two,
   the stick stops and asks you to take one out
4. With Secure Boot on, the first start from a new stick shows a blue
   "Verification failed" box once. Press Enter on OK, then press any key
   within 10 seconds to open the key screen (MokManager). If you miss
   it, start from the stick again. Pick Enroll hash from disk, then
   EFIBOOT and `gjallarOS-enroll.efi`, Continue, Yes and Reboot.
   The stick starts after that. The installer removes this entry again
   at the end. The full walk-through, also for machines whose firmware
   setup you cannot open, is under
   [Locked BIOS? No problem](#locked-bios-no-problem)
5. The stick asks for the keyboard layout and checks the network: a
   cable connects by itself, Wi-Fi is picked from a list
6. Pick Install gjallarOS and answer the questions. The installer asks
   twice before it erases the disk you pick
7. Save the recovery key it shows somewhere off this machine. It opens
   the disk if the PIN or the security chip ever fails
8. Restart when the installer asks. The machine starts the new system
   even with the stick still in; take the stick out now. With Secure
   Boot on, the blue screen comes once more: follow the steps the
   installer showed, with the one-time password you chose there

#### Locked BIOS? No problem

A used laptop or one from work often has a firmware setup (BIOS) password
nobody knows, with Secure Boot on and only Microsoft's keys. You can still
install gjallarOS with Secure Boot on. You confirm two things on a blue key
screen (MokManager), once on the first start from the stick and once after
the install. You never need the firmware password and never turn Secure
Boot off.

You need:

- the gjallarOS stick from step 1 above
- a boot menu that still opens (often F12, F10 or Esc). If the password
  also locks the boot menu, the machine cannot start from a stick; ask
  whoever set the password
- a keyboard: MokManager has no touch or mouse support

First start from the stick:

1. Start the machine from the stick through the boot menu
2. A blue box says "Verification failed". Press Enter on OK

   <img src="docs/screenshots/mok-1-verification-failed.webp" alt="MokManager: Verification failed, OK button" width="480">

3. The screen says "Press any key to perform MOK management". Press a key
   within 10 seconds. If you miss it, the machine restarts; start from the
   stick again

   <img src="docs/screenshots/mok-2-press-any-key.webp" alt="MokManager: Press any key to perform MOK management, booting in 9 seconds" width="480">

4. Pick Enroll hash from disk

   <img src="docs/screenshots/mok-3-enroll-hash.webp" alt="MokManager menu with Enroll hash from disk selected" width="480">

5. Pick EFIBOOT (the stick), then `gjallarOS-enroll.efi` (the line below
   `EFI/`). It is the stick's own start file; you trust this one file,
   nothing else

   <img src="docs/screenshots/mok-4-efiboot.webp" alt="Select Binary: EFIBOOT" width="480">

   <img src="docs/screenshots/mok-5-enroll-file.webp" alt="Select Binary: gjallarOS-enroll.efi selected below EFI/" width="480">

6. Pick Continue (below View key 0), then Yes at "Enroll the key(s)?"

   <img src="docs/screenshots/mok-6-continue.webp" alt="Enroll MOK: Continue selected" width="480">

   <img src="docs/screenshots/mok-7-yes.webp" alt="Enroll the key(s)? Yes selected" width="480">

7. Pick Reboot. The stick now starts without the blue box and asks for
   the keyboard layout

   <img src="docs/screenshots/mok-8-reboot.webp" alt="MokManager menu with Reboot selected" width="480">

Install:

8. Pick Install gjallarOS and answer the questions as usual. When it asks
   whether the firmware setup (BIOS) is locked with a password you do not
   know, answer `y`; it then installs through shim
9. Some firmware does not keep a factory copy of its owner key (the
   ThinkPad T480s, for example). What happens then depends on what ODDC
   knows about the model:
   - ODDC knows its factory key, the key matches and the shim path is
     tested on the model: no question
   - the key matches, but the shim path is not tested on the model yet:
     the installer says so and asks "Continue with the gjallarOS shim
     now?"
   - ODDC knows the factory keys and this one is not among them: the
     installer says the key is NOT the factory key and asks the same
     question. If the computer belongs to a company or you did not set the
     keys yourself, say no
   - ODDC does not know the model: the installer says the owner is
     unknown and asks the same question

   `y` goes on. `N` (the default) stops before anything is written. An
   unattended install takes no answer, so it stops at any of these
   questions
10. At the end the installer asks for a one-time password and lists what
    to pick on the blue screen after the restart. Write the list down

After the install:

11. Restart and take the stick out. The blue key screen comes once more:
    pick Enroll MOK, View key 0, Continue, Yes, and type the one-time
    password. Pick Delete MOK the same way if the installer listed it;
    that removes the stick's entry from step 5. Then Reboot
12. gjallarOS starts with Secure Boot on. If you missed the blue screen,
    start the stick again and pick Queue the key again in its menu

What this path does not have yet:

- The recovery partition is not tested through shim yet. The installer
  asks before it adds one (default no); without it, repairs start from the
  USB stick. An unattended install or an answers file never adds it
- An unattended install (preset answers, nobody at the keyboard) stops at
  step 9 on such firmware until ODDC knows the model
- Repairing an existing gjallarOS from recovery media (keeping the system
  on the disk) stops on such firmware. A fresh install from the stick works
- The firmware keys stay as they are. `gjallarctl secure-boot setup
  --own-keys` needs the firmware setup and an ODDC Secure Boot setup for
  the model

#### Release key fingerprint

The maker checks the stick image against the gjallarOS release key. Before
it downloads anything, it shows the fingerprint of that key:

```text
Release key fingerprint (SHA-256):
  4842 E541 75E8 F9F0 0D3D 37B0 0DC2 8CC6
  B1D8 ACDB A690 5A22 4C40 AB76 40A7 8A86
```

If the maker shows other numbers, type nothing but Enter and get the maker
again from this page. This check finds an old copy of the maker or one
built with another key. It cannot find a maker that someone changed: a
changed maker can show the right fingerprint and skip every check after
it. To rule that out, download the maker first, compare its SHA-256 with
the value below, and only then run it.

| Maker | SHA-256 of the current release |
| --- | --- |
| `make-stick.sh` | dba705f0110e3056235168f5fb2069be90317eaa14f590571b0bdcca682df7b5 |
| `make-stick.ps1` | 616ef343cc1b5c9293abb29ff999a24f0d1468cbb699b8755f8ab94617931e11 |

On Linux:

```bash
curl -fsSLO https://github.com/JadeOpenServices/gjallarOS/releases/latest/download/make-stick.sh
sha256sum make-stick.sh
bash make-stick.sh
```

On Windows, in PowerShell:

```powershell
Invoke-WebRequest https://github.com/JadeOpenServices/gjallarOS/releases/latest/download/make-stick.ps1 -OutFile make-stick.ps1
Get-FileHash make-stick.ps1
powershell -ExecutionPolicy Bypass -File make-stick.ps1
```

Run the last line only when the hash matches the table.

The makers take the newest release. `--release vYYYY.MM.N` (Linux) or
`-Release vYYYY.MM.N` (Windows) picks an older one. A maker never writes
a release older than the oldest one still safe to use, which each release
names and the computer remembers. An image more than 90 days old asks
before it is written.

### On an existing NixOS

Run the command on the machine itself. The installer shows the tools it
would add to `/etc/nixos/configuration.nix` and asks once before it adds
them and rebuilds. It keeps a copy of the file as
`configuration.nix.gjallar-backup.<time>` and puts it back if the rebuild
fails. The disk layout stays as it is, so your home folder stays too.

On another NixOS release, it upgrades or downgrades to the release
gjallarOS pins at the next start and
leaves the running desktop alone. After the restart, it carries on where
it stopped. On a machine that already runs gjallarOS, it offers to update
it, install it again from scratch, or leave it as it is.

### What the installer asks

Each question shows its default, and Enter keeps it. In a desktop
session the questions open as dialogs, otherwise they appear in the
terminal.

| Topic | Questions |
| --- | --- |
| Region | Timezone, language and keyboard layout, picked from lists; a new install starts from what the live session uses |
| You | Username, password, hostname |
| Management | Whether JODS manages this machine (only offered with TPM2 and Secure Boot) |
| Disk (USB stick) | Which disk to erase (at least 40 GiB) |
| Printing | Printers and scanners: off, plugged into this computer, or also on the local network |
| Security | Secure Boot, how the disk unlocks (TPM2 alone or with a PIN, both add a recovery key), recovery (boot entry and partition, boot entry only, or none; the partition needs Secure Boot), USB devices (off, review new devices, or review and block unknown devices; a new install offers review) |

On a running system, the installer offers to check for firmware updates
before the region questions and installs them right away. The USB stick
skips this step; on the installed system `fwupdmgr update` installs them. USB device approvals expire after 30
days without use; Settings changes that. A managed machine always gets recovery. At the end the installer
shows every answer once and asks "Install now?"; Enter means no, and
nothing is written or installed.

A new install needs a disk of at least 40 GiB. The recovery partition
takes another 12 GiB, so it needs a disk of at least 52 GiB. On a smaller
disk the installer does not offer it, says why, and offers recovery as a
boot entry only. A managed machine always gets the partition, so it needs
the 52 GiB disk; on a smaller one the install stops before any disk is
changed. A preset that asks for the partition on a smaller disk loses it,
with the same reason shown.

The installer does not ask about apps. A new install gets the default
apps from the catalogue, Tailscale with no home network set, and Firefox
with uBlock Origin locked on. Optional apps, AI, web apps, Nextcloud, a
smart card for mail keys and the other Firefox add-ons come later, in the
first-boot guide or with `gjallarctl`. Installing again over gjallarOS
keeps the apps and add-ons the running system has.

A new install ships zsh, VSCodium and Firefox, turns on touchpad
workspace swipes, and keeps a laptop running with the lid closed on a
dock. The weather city comes from the timezone, and the bar asks once
whether it is right. Git commits need your name and email, which the
installer does not ask; set them with `gjallarctl settings set name="Alex Example"
email=alex@example.com`. Settings changes the rest.

[Install details](docs/install.md) covers release channels, preset answers
and where the installed system keeps its checkout.

> [!TIP]
> After the install, apply changes with `gjallarctl rebuild`. A plain
> `sudo nixos-rebuild switch --flake` cannot see the untracked
> `generated/` folder, see [Rebuilds](docs/configuration.md#rebuilds).

<div align="right"><a href="#gjallaros">Back to top</a></div>

## Screenshots

<table>
  <tr>
    <td colspan="2"><img src="docs/screenshots/tiling.webp" alt="Tiled Ghostty with fastfetch, Dolphin and btop"></td>
  </tr>
  <tr>
    <td width="50%"><img src="docs/screenshots/launcher.webp" alt="Application launcher"></td>
    <td width="50%"><img src="docs/screenshots/control-center.webp" alt="Noctalia control center"></td>
  </tr>
  <tr>
    <td width="50%"><img src="docs/screenshots/greeter.webp" alt="Login greeter"></td>
    <td width="50%"><img src="docs/screenshots/lock-screen.webp" alt="Lock screen"></td>
  </tr>
  <tr>
    <td colspan="2" align="center"><img src="docs/screenshots/boot-unlock.webp" alt="Boot splash at disk unlock" width="50%"></td>
  </tr>
</table>

<sub>Tiling · launcher · control center · greeter · lock screen · disk unlock at boot<br>
Taken in a QEMU test VM at 1920×1080.</sub>

<div align="right"><a href="#gjallaros">Back to top</a></div>

## Features

What a fresh install brings:

| Area | What it does |
| --- | --- |
| Desktop | Hyprland with the Noctalia shell; Stylix themes the system apps as well |
| Disk encryption | LUKS2 opened by the security chip (TPM2), an optional PIN and a recovery key |
| Hardware | [ODDC](https://github.com/JadeOpenServices/oddc) knows each model's graphics, Wi-Fi, firmware and battery |
| USB trust | New USB devices wait for review; lasting trust is signed by the security chip |
| VPN and network trust | Tailscale with a trust level per network and an automatic exit node |
| Apps | One list picks them: VSCodium, Thunderbird, web apps, Wine apps in their own sandbox and more |
| Local AI | Optional Ollama on this machine, or a central HTTPS server with a sealed token |
| Snapshots | Hourly `/home` snapshots and daily ones of the settings, restored one file at a time |
| Recovery | A trusted recovery boot entry, a recovery ISO and rollback that keeps newer generations |
| Maintenance | `gjallarctl` for rebuilds, updates, cleanup and thermal status |

<details>
<summary><b>Local AI details</b></summary>
<br>

AI is optional and localhost-only, with hardware-aware model selection. On AMD
integrated graphics it runs on Vulkan instead of ROCm, and it is confined
below the desktop (memory capped at 65% of RAM, low CPU/IO priority, killed
first under memory pressure) so a model load cannot take Hyprland down. Below
8 GiB RAM no local model fits, so local AI then runs only a model you
name. The installer does not set up AI. From 8 GiB it picks a 7b
model, from 24 GiB a 14b one, and with 32 GiB plus a 12 GiB graphics card a
30b one.

To turn local AI on after the install, run `gjallarctl ai enable`; the
rebuild then picks the model the same way. A changed `overrideModelWith`
takes effect with the next rebuild too.

Instead of a local model, AI can use a central server: set `aiEndpoint`
(`https://host[:port]` only), `aiRemoteModel` and `aiRemoteContextTokens`.
The server must sit behind HTTPS and check a bearer token (Ollama itself has
no login); http endpoints and missing tokens are refused. Set the token
with `gjallarctl ai set-token`, which asks for it hidden.
The token never enters the Nix store or `user.config.json`: it is encrypted
with `systemd-creds` (TPM2-bound when present) into
`/var/lib/gjallarOS/ai/endpoint-token.cred`.

</details>

<div align="right"><a href="#gjallaros">Back to top</a></div>

## Keybindings

<kbd>Super</kbd> + <kbd>F1</kbd> shows every shortcut and gesture of the
running session, searchable. The launcher has the same list as "Keyboard
shortcuts", and `gjallar-keybinds --print` prints it in a terminal.

### Apps

| Keys | Action |
| --- | --- |
| <kbd>Super</kbd> + <kbd>D</kbd> | Application launcher |
| <kbd>Super</kbd> + <kbd>T</kbd> | Terminal (Ghostty) |
| <kbd>Super</kbd> + <kbd>F</kbd> | File manager (Dolphin) |
| <kbd>Super</kbd> + <kbd>E</kbd> | Editor |
| <kbd>Super</kbd> + <kbd>B</kbd> | Browser |
| <kbd>Super</kbd> + <kbd>N</kbd> | LibreOffice (when installed) |

### Windows

| Keys | Action |
| --- | --- |
| <kbd>Super</kbd> + <kbd>Q</kbd> | Close window |
| <kbd>Super</kbd> + <kbd>W</kbd> | Fullscreen |
| <kbd>Super</kbd> + <kbd>H</kbd> <kbd>J</kbd> <kbd>K</kbd> <kbd>L</kbd> | Move focus |
| <kbd>Super</kbd> + <kbd>Shift</kbd> + <kbd>H</kbd> <kbd>J</kbd> <kbd>K</kbd> <kbd>L</kbd> | Move window |
| <kbd>Super</kbd> + left-drag | Move window |
| <kbd>Super</kbd> + <kbd>Ctrl</kbd> + arrow keys | Resize window (hold to repeat) |
| <kbd>Super</kbd> + right-drag | Resize window |
| <kbd>Super</kbd> + <kbd>Shift</kbd> + left-drag | Resize window (easier on a touchpad) |
| Drag the gap between windows | Resize window |

### Workspaces and system

| Keys | Action |
| --- | --- |
| <kbd>Super</kbd> + <kbd>1</kbd> to <kbd>0</kbd> | Switch workspace |
| <kbd>Super</kbd> + <kbd>Shift</kbd> + <kbd>1</kbd> to <kbd>0</kbd> | Move window to workspace |
| <kbd>Super</kbd> + <kbd>S</kbd> | Scratchpad workspace |
| <kbd>Super</kbd> + <kbd>Shift</kbd> + <kbd>Z</kbd> | Screenshot region |
| <kbd>Print</kbd> | Screenshot region |
| <kbd>Super</kbd> + <kbd>Escape</kbd> | Lock screen |
| <kbd>Super</kbd> + <kbd>F1</kbd> | Show all shortcuts |
| <kbd>Super</kbd> + <kbd>Ctrl</kbd> + <kbd>K</kbd> | On-screen keyboard (touch devices) |

The binds live in
[`user/wm/hyprland/keybinds.json`](user/wm/hyprland/keybinds.json), where
`$mod` is the Super key. Each one needs a `desc`, which is what the list
shows.

### On-screen keyboard

On touch devices the on-screen keyboard also opens when the device folds
into tablet mode and on the keyboard key some convertibles have. With no
keyboard attached, the login screen and the lock screen show their own
touch keyboard; with one attached, touch the password field to open it, and
a key on the keyboard closes it again. The disk unlock prompt shows its
touch keyboard on every touch device. These keyboards have letters, numbers
and symbols only: no clipboard, emoji or word suggestions.

### HP ZBook x2 Quick Keys

The bezel Quick Keys have three presets, switched with the third key from
the top. gjallarOS maps none of them: every key sends a macro key
(`XF86Macro1` to `15`) that no other key sends, so you can bind it in
Hyprland, a drawing app or any other program. The bar shows the active
preset number next to the network widget after the first key press.

<div align="right"><a href="#gjallaros">Back to top</a></div>

## Daily use

### Changing settings

Your settings live in `user.config.json`, which root owns. Change them with
`gjallarctl settings`, as your user:

```sh
gjallarctl settings list
gjallarctl settings set touchpadWorkspaceSwipe=false timezone=Europe/Berlin
gjallarctl settings pending
gjallarctl settings apply
```

Each value is JSON; a key that holds text takes plain text. Each key has a
tier, and the tier decides how long a change waits before it can be written:

| Tier | Covers | Wait |
| --- | --- | --- |
| `everyday` | Looks, input, apps | None |
| `security` | Network, services, add-ons, hostname, user name | One hour, or 10 s while your tailnet router proves you are home |
| `critical` | Disk unlock, recovery, firmware | One hour, and the password is asked at `set` and again at `apply` |
| `installer` | Set by the installer | Changes only with a new install |

The password dialog lists every key with its old and new value. Apply
writes the file and starts the rebuild, and `set` follows it until the
change is live. A waiting change lives only in your login session, so
logging out or rebooting drops it.

[Configuration](docs/configuration.md) covers saving settings to a file,
pairing two devices, signing with an OpenSSH key and how a new hostname is
checked.

### Updates

To bring the system up to date with its release channel, run:

```bash
gjallarctl rebuild --update
```

The channel is `releaseChannel`: `stable` (the default), `staging` or
`dev`. Local commits or edits in the system checkout stop the update, and
nothing is rebuilt. `gjallarctl rebuild --hardware-update` moves the
hardware catalogue to its newest release. [Rebuilds](docs/configuration.md#rebuilds)
explains channel moves and every option.

### Apps

`gjallarctl apps list` shows the catalogue and what is installed;
`gjallarctl apps add <id>` and `gjallarctl apps remove <id>` change the list
and rebuild. `gjallarctl apps change +<id> -<id> ...` makes several changes
with one password and one rebuild (`+` installs, `-` removes). The Apps page of
the settings window does the same. [App catalogue](docs/configuration.md#app-catalogue)
explains how an app is built, and [Web apps](docs/configuration.md#web-apps)
how Teams, Plane and other web apps are listed.

### Settings window and gjallarHorn

gjallarOS Settings (`gjallar-settings`) has two pages, also in the launcher on
their own: Apps and gjallarHorn. gjallarHorn shows the security checks of this
device (disk encryption, Secure Boot, USB devices, firewall, virus scan,
updates, developer mode) and a fix button where one helps.
`gjallarctl security status` prints the same checks. The window has no
rights of its own; every change goes through `gjallarctl settings` and asks
for the password.

Each row says its state in words and has one button: Install or Remove, Turn
on or Turn off. A click only marks the change; the button turns into Undo and
a bar at the bottom counts the marked changes, with Discard and Apply. Apply
installs and removes all marked apps with one password and one rebuild, then
sets the marked Wine networks and protections. Closing the window with marked
changes asks first.

A click on an app opens its page: what it is, what it can reach, its licence
and homepage, and the same button as its row. A Wine app's page also picks
its program and removes it, with or without its files in `~/WineApps`. The
licence and homepage come from the `package` in `meta.json` when the window
is built; the window fetches nothing, and Open only goes to an https
homepage.

Some protections can be turned off, for people who run their own:

| Key | Default | What it controls |
| --- | --- | --- |
| `usbguardEnable` | Asked at install | USB device review |
| `usbTrustEnforce` | Asked at install | Blocking unknown USB devices |
| `firewallEnable` | `true` | Firewall |
| `virusScanEnable` | `true` | Virus scan |

These change security-tier keys, so turning one off waits an hour away
from home, as above. Until then the card says when the change is ready and
offers Apply now and Keep it on. Turning a protection back on is stricter, so
it applies at once after the password. A protection that is off shows "Off
(your choice)" and does not ask again. The recovery system always has the
firewall on.

The virus scan is ClamAV, on demand only: no scanner daemon and no scanning of
files as they open. freshclam fetches the signatures about once an hour (the
first download is roughly 230 MB). Scan Downloads or Choose folder on the
gjallarHorn page, or `gjallarctl security scan PATH`, runs `clamscan` as you
in a sandbox without network that sees the system and your home read-only.

### Firefox add-ons

Add-ons come in collections, listed in `apps/firefox-addons.json`: Privacy,
Password managers, Comfort and Cookie banners. New installs start with uBlock
Origin locked on and everything else off. Each add-on has one of three modes:

| Mode | What it means |
| --- | --- |
| `off` | Not installed; if gjallarOS installed it earlier, it is removed |
| `on` | Installed, and you can turn it off in about:addons |
| `locked` | Installed and always on |

The installer does not ask about add-ons; `gjallarctl addons` changes them.
It works only while `firefox` is one of your `browsers`, and `gjallarctl
settings` refuses add-on changes without it, since they would change
nothing:

```sh
gjallarctl addons list
gjallarctl addons set privacy.clearurls on
gjallarctl addons set comfort off
gjallarctl rebuild
```

In `user.config.json` this looks like:

```json
"firefoxAddons": {
  "privacy": { "enable": true, "addons": { "ublock-origin": "on", "clearurls": "locked" } }
}
```

Add-ons of a collection are only installed while its `enable` is `true`.
Missing add-ons count as `off`.

Add-ons from addons.mozilla.org are pinned to one reviewed file.
`gjallarctl addons pin ID` downloads the newest version, shows its name and
permissions and asks before it saves the URL and SHA-256 to
`firefoxStoreAddons`. The build fetches exactly that file, so a changed file
on addons.mozilla.org breaks the build instead of reaching Firefox.
`gjallarctl addons update` moves pins to the newest version and lists the
permissions the new version adds. About:support shows the ID of each
installed add-on.

Firefox installs all of these through its enterprise policy, from the Nix
store, and does not update them by itself; new versions arrive with
`gjallarctl rebuild`. The rebuild, or the next login if Firefox was open,
removes add-ons that left the list, but only those Firefox itself installed
from the policy. gjallarOS keeps a list of them in
`~/.local/state/gjallaros/managed/`. Add-ons you installed by hand stay
untouched. JODS and unattended installs set `firefoxAddons` and
`firefoxStoreAddons` in the same way. Coming from an older version?
[Firefox add-ons from older versions](docs/upgrading.md#firefox-add-ons-from-older-versions)
says what to do.

### Nextcloud files

The Nextcloud client is in the default apps. To connect it, set the server in
`user.config.json` and rebuild:

```json
"nextcloudEnable": true,
"nextcloudHost": "https://cloud.example.org"
```

Only `https` addresses are accepted. Start Nextcloud from the app menu, or run
`nextcloud-enroll`, and log in. Files appear in `~/Nextcloud` and in Dolphin.

Everything starts as a placeholder: you see every file, but nothing is
downloaded until you open it. Right after the login a "Keep on this device"
window lists your top-level folders with nothing ticked. Tick the folders you
want offline; they download and stay. "Not now" or closing the window keeps
everything online-only. New top-level folders that show up later are
placeholders too.

Change it later in Dolphin: right-click a file or folder and pick "Make always
available locally" or "Free up local space". The folder settings in the
Nextcloud window have the same two actions. Your picks stay on this device
only; another device of yours starts with everything online-only again.

If the client crashes, it starts again after ten seconds. After five starts in
five minutes it stays off, and Quit in the tray stops it as well; open
Nextcloud from the app menu or log in again to bring it back.

### Thunderbird

Thunderbird (latest release) is in the default apps, so a new install has
it. You set up every account yourself. On the first start a
local page walks through the account, the Primary Password, your OpenPGP key
and its backup, and Nextcloud calendar and contacts.

gjallarOS sets these through Thunderbird's enterprise policy:

- A Primary Password is asked before the first saved password, and it cannot
  be removed. It protects saved passwords, login tokens and OpenPGP keys
- Remote content in mail stays blocked; you allow it per sender. Scam
  warnings stay on. Account autoconfig uses HTTPS only, and connections need
  TLS 1.2 or newer
- Mail shows as simple HTML (View, Message Body As changes it). Chat,
  telemetry, donation and survey messages are off
- Only dictionaries, languages and themes can be added, no add-ons with code
- Key servers are searched only when you ask for a key

Every `mailto` link opens Thunderbird, Firefox ones included.

Smart cards are off by default. Turn them on after the install (security
tier):

```sh
gjallarctl settings set thunderbirdSmartCard=true
gjallarctl settings apply
```

This starts `pcscd` and `gpg-agent`, lets Thunderbird use a card key through
GnuPG, and adds OpenSC for S/MIME cards. Approve the card reader when
gjallarOS asks about the new USB device.

### Snapshots

Installs made with the subvolume layout keep read-only Btrfs snapshots of
`/home` (hourly) and of the system settings in `/etc/gjallar/system` (daily,
and before and after each rebuild). `/`, `/nix` and `/var/lib` never get
snapshots: generations bring the system back, and the machine keys in
`/var/lib` must not live on in old copies. Older installs get no snapshots
until they are reinstalled.

Three keys control them:

| Key | Default | Meaning |
| --- | --- | --- |
| `snapshotsEnable` | `true` | Turns the snapshot timers on or off |
| `snapshotsKeepHours` | `24` | Hours of hourly `/home` snapshots to keep (0 to 168) |
| `snapshotsKeepDays` | `7` | Days of daily snapshots to keep (1 to 365) |

Only root can reach the snapshots; they are mounted nowhere on the running
system. When the disk is nearly full, no new snapshot is made and the
journal says so (`journalctl -u gjallar-snapshot-home`).

To get an older version of one of your files back:

```bash
gjallarctl snapshots list
gjallarctl snapshots restore ~/Documents/notes.txt
```

`restore` asks your password and takes the newest snapshot that has the
file, or the one you name with `--from SNAPSHOT`. The copy goes next to the
file, as `notes.restored-20261021T030000.txt`; your current file is never
touched. If the folder is gone too, add `--to FOLDER`. Only plain files in
your home can be restored, one at a time.

To put all of `/home` or the settings back, start the trusted recovery boot
entry and run the lines below. From the recovery partition, unlock with
`gjallar-recover open-root DEVICE` first and use `/mnt` instead of `/`.

```bash
sudo gjallar-recover snapshots /
sudo gjallar-recover snapshot-rollback / home.20261021T030000+0200
```

It asks you to type `ROLLBACK-HOME` (or `ROLLBACK-CONFIG` for a `config.`
snapshot). The snapshot itself stays as it was; the current `/home` is kept
as a read-only copy in the list under "replaced by a rollback". When `/home`
is in use, the change takes effect at the next start. After a settings
rollback, run `gjallarctl rebuild` once the system is up so the system
matches the settings again. `sudo gjallar-recover snapshot-drop / NAME`
deletes a kept copy once you no longer need it.

> [!WARNING]
> A file you delete from `/home` stays in older snapshots until they age
> out. Snapshots live on the same disk, so they are not a backup.

### Recovery and rollback

With `recoveryEnable`, the boot menu lists only the newest generation and its
recovery entries. To boot an older generation, start trusted recovery (or the
recovery ISO, with the root mounted at `/mnt`) and run:

```bash
sudo gjallar-recover generations /
sudo gjallar-recover rollback / N
```

This adds a new generation with that system; nothing newer is deleted.

The recovery partition shows up in the same menu as "gjallarOS recovery
(partition)". It has no firmware boot entry of its own and no loader at the
removable-media path, so firmware that ignores the boot order still starts
gjallarOS. If the ESP itself is broken, boot the recovery ISO from USB.

The recovery partition is not encrypted, so it holds no answers from the
install: no names, host, email or network settings, only the keyboard
layout. A reinstall from recovery reads the answers from
`/etc/gjallar/system/user.config.json` on the installed disk after you
unlock it, and asks for them when that file is missing.

Only root can read the ESP (`/boot`) and the recovery partition. vfat
has no file owners, so the installer mounts both with
`fmask=0077,dmask=0077` and the installed system keeps those options.
Installs made with v2026.10.69 or older still mount the recovery
partition readable for every local user. It holds only the signed
recovery images, and only root can write to it. `/boot` is root-only on
every install through `system/hardware/boot.nix`.

> [!NOTE]
> The installed system does not carry the installer. `gjallar-installer` and
> `gjallar-recovery-maintenance` (package `pkgs/gjallar-installer`) can
> repartition and reinstall a disk, so they exist only in the trusted-recovery
> boot entry, the recovery-maintenance initrd and the recovery ISO. A reinstall
> or reset therefore needs a deliberate boot into recovery.

<div align="right"><a href="#gjallaros">Back to top</a></div>

## Security

The gjallarHorn page of the settings window shows how each of these stands
on this device.

### Secure Boot

The installer asks about Secure Boot before the recovery questions, since the
recovery partition is signed with this machine's Secure Boot key. What it
offers depends on the machine:

| Your machine | What the installer offers | Default |
| --- | --- | --- |
| Model with an ODDC Secure Boot setup | Secure Boot | Yes |
| Model without one, Secure Boot off | Shim (below) as an untested try, checked against this firmware before the final question | No |
| Model without one, Secure Boot already on | Shim, only when shim already starts the running system | No |
| Secure Boot on, firmware setup locked with a password you do not know | Shim, only when shim already starts the running system; otherwise the install stops | Yes |

Saying no, or a model without an ODDC Secure Boot setup, shows what the
install goes without: nothing checks the startup files, the disk passphrase
is typed at every startup (on an encrypted disk), repairs start from a USB
stick, and JODS cannot manage the machine. Without Secure Boot there is no recovery partition and
the disk is not shrunk for one. A system installed without it gets it with:

```bash
gjallarctl secure-boot setup
```

On a machine that still has its maker's keys, `setup` goes through shim and
leaves the firmware keys alone. The firmware starts shim, which is signed by
Microsoft, and shim checks gjallarOS's own key, which you confirm once in
MokManager. This works on any model whose firmware trusts the pinned shim,
also without an ODDC entry. The command checks that first: db must hold the
certificate that signed shim, and dbx and shim's SBAT level must not revoke
it. Each run does one step and says which restart comes next:

1. Create the key, turn on `secureBootEnable` and `secureBootShim`, rebuild
   and restart
2. Queue the key for MokManager (`mokutil --import`, with a one-time
   password), restart and confirm it on the blue MokManager screen
3. Turn on Secure Boot in the firmware setup. The first Secure Boot start
   records the switch and verifies it

That check refuses unsigned files in the gjallarOS folders of the EFI system
partition (`EFI/nixos`, `EFI/BOOT`, `EFI/systemd`, `EFI/Linux`). Unsigned files
in other folders, such as another system's boot loader, only give a warning:
they stay where they are, and the firmware and shim decide whether they start.

The gjallarOS installer stick also starts through shim; shim's list holds
the hash of its boot file. A new install from the stick with Secure Boot on
does steps 1 and 2 in one go: right before the restart it queues the
gjallarOS key and the removal of the stick's entry, both with the same
one-time password. MokManager then offers Enroll MOK and Delete MOK, and
the installer lists what to pick. After that visit the stick no longer
starts under Secure Boot on this machine. If the visit is missed, start the
stick again and pick Queue the key again in its menu. With own keys or Secure Boot off, the
installer queues only the removal and says so in its summary.

Some firmware does not say which Secure Boot owner key it shipped with (no
factory copy to compare against), so the installer cannot tell the maker's
keys from keys someone else set, such as a company. Unless ODDC knows the
model's factory key, the installer asks once, before anything is written:
continue with the gjallarOS shim now, or stop and wait until ODDC knows
this model. The default is no. An unattended install has nobody to answer,
so on such firmware it stops before the disk is touched; it goes through
once ODDC knows the model.

The gjallarOS shim carries two Microsoft signatures: the UEFI CA 2011 one
first, then the UEFI CA 2023 one. Firmware that trusts only the 2023 CA
starts it when it checks every signature, as EDK2-based firmware does.
Firmware that reads only the first signature refuses it. The installer stick
starts through the same shim, so on such a machine the stick does not start
and nothing is written. Many Secured-core PCs ship with the Microsoft
third-party CA switched off and refuse the shim as well: switch on "Allow
Microsoft 3rd Party UEFI CA" (the name differs by maker) in the firmware
setup first.

`gjallarctl secure-boot setup --own-keys` replaces the firmware keys with
gjallarOS keys instead. It needs an ODDC Secure Boot setup for the model. The
command also takes this path on its own when the firmware is already in Setup
Mode, or when db or dbx would stop shim.

The own-keys path takes the installer's steps: it checks the firmware state,
creates the keys and shows their recovery archive, turns on
`secureBootEnable`, rebuilds and offers to restart into firmware setup. After
the restart the boot services enrol the keys and verify them. On both paths,
run the command again after a step was interrupted; it picks up where it
stopped. `gjallarctl secure-boot status` shows the current state.

Some firmware empties its revocation list (dbx) along with its keys. When the
ODDC setup wants dbx kept, the firmware's own default list is written back
before enrolling, and enrolment stops if that fails. Firmware that only knows
Microsoft's 2011 KEK (expired June 2026) also gets the 2023 one, so revocation
updates signed with it still apply once gjallarOS owns the keys.

Revocation updates do not arrive on their own. Once Secure Boot is on, `setup`
offers one, and you can check any time with:

```bash
gjallarctl secure-boot update-dbx
```

The new list takes effect at the next restart. With TPM disk unlock, the TPM
accepts the current and the new state until then, so a rebuild in between
still unlocks.

### Disk unlock by the security chip

Chip unlock binds the disk key to a startup policy that `systemd-pcrlock`
keeps in the TPM. That policy needs the TPM command `PolicyAuthorizeNV`.
Some older chips lack it, such as the one in a ThinkPad T480s; there
`systemd-pcrlock is-supported` answers `obsolete`. The installer asks the
chip before the disk is touched. When the answer is anything but `yes`, it
says why, keeps the disk encrypted and leaves chip unlock and the PIN off:
every start asks for the disk passphrase, and the recovery key works as
well. Secure Boot, shim included, is not affected. A managed install, or
an unattended one whose answers ask for chip unlock, stops instead.

A firmware update from the maker may add the command. For the T480s,
Lenovo ships firmware 7.85.4555.0 for its Infineon chip through the
Microsoft Update Catalog ("ThinkPad T480S IFX TPM Firmware"). Version 7.85
follows TPM specification 1.38, which has the command; the 7.63 line does
not. The update runs only from Windows, and the move from 7.63 to 7.85
clears the chip, so everything stored in it is lost, BitLocker keys
included. gjallarOS does not install chip firmware. The system checks the
chip at every start, and `gjallarctl luks chip` switches chip unlock on once
the chip passes; it refuses while the check still fails. Until then the
security status does not offer chip unlock for the disk, and
`gjallarctl luks status` prints the reason from the start-up check.

On a new install, the firmware boot entry for the new disk is written only
after the chip step has worked. If the install fails after the disk was
partitioned, the installer removes the firmware boot entries that point at
the new EFI system partition and clears that partition, so the next start
does not land in a half-installed system. The rest of the disk keeps what
was written until the next install.

### Disk key check at start

A new install records a check value for the encrypted system disk in
`generated/root-key-check.json`. At every start, once the disk is open,
systemd checks the disk's key against that value. If they differ, the start
stops there and nothing on the disk runs. The value is not the key and
cannot open the disk. It stays on the machine.

The PIN, the security chip and the recovery key all open the same key, so
they all pass the check. Installs made before this check have no value and
start as before; installing again adds it.

Changing the disk's key itself, for example with `cryptsetup reencrypt`,
makes the stored value wrong, and the next start stops. gjallarOS has no
command that changes the key or writes a new value. If you change the key
by hand anyway, first remove `generated/root-key-check.json` from
`/etc/gjallar/system` and rebuild with `gjallarctl rebuild`. The check is
then off until the next install.

### USB trust

On machines with an ODDC model the installer asks about USB devices as one
choice: off, review new devices, or review and block unknown devices. A new
install offers review; installing again keeps what the machine runs.
Blocking is offered only with TPM2, an encrypted root and a system disk that
is not on USB. On a machine with TPM2 the installer sets the signing handle (`usbTrustTpmHandle`, default
`0x81000042`), and the broker creates the TPM signing key on its first start.
A key left at that handle by an earlier install on the same TPM is reused; any
other object there is never overwritten, and permanent trust stays off until
you pick a free handle. `sudo gjallarctl usb provision-key` does the same step
by hand. Creating the key trusts no devices; inspect `gjallarctl usb status`
and review devices first.

Do not pick blocking on a desktop with a USB keyboard: it is not built in,
so it stays blocked until approved. Enforcement can be turned on
later with `"usbTrustEnforce": true` in `user.config.json` and a
`gjallarctl rebuild`. To turn it off, run `sudo gjallarctl usb disarm` first
and enter the disk encryption passphrase, then set it back to `false` and
`gjallarctl rebuild`. Disarm alone is temporary: the broker re-arms from the
config on its next restart, or right away with `sudo gjallarctl usb arm`. The
other order is refused by `gjallarctl settings`; done by hand, USBGuard keeps
blocking unknown devices at boot while the stored state still says armed.

Turning USB trust off altogether (`"usbguardEnable": false`) takes effect for
new USB devices at the next reboot. Until then a newly plugged device stays
off: USBGuard does not hand the ports back to the kernel's default when it
stops, because anything that stops it would then let every device in.

On a machine with TPM2, approved USB devices expire when unused: an approved
external device that was not connected for `usbTrustLapseDays` days (30 when
the installer turns USB trust on, any number from 1, `0` for never) asks for
approval again. Installing again keeps the expiry the machine has. The days count from the last connection, and from the
moment the setting was turned on, so old devices do not all ask at once. Three
days before a device expires, a notice offers to renew it. Built-in devices
never expire. Without a built-in USB keyboard, the keyboard and mouse used last
never expire either. `gjallarctl settings` turns it on or shortens it at once;
turning it off (`0`) or lengthening it waits out the security delay.

With enforcement on, USB devices you approved stay connected when USBGuard is
slow to answer, for example while the system disk stalls. New devices stay
blocked meanwhile. Removing an approval and expiry wait until USBGuard answers
again. If USBGuard restarts, or the signed trust data fails its check, every
USB device is blocked until the broker has checked again.

With enforcement on, approving a USB device does not open its storage. Every
stick, memory card, disc and disk, a disk in a dock or enclosure included,
stays closed until you open it from its notice. A disk in a dock is named by
the disk inside, then the dock. Storage closes again when the medium is
swapped, when the device is unplugged, and when the USB trust service
restarts. A rebuild can restart it, so unmount USB disks before a rebuild.

The review dialog opens in a simple view. "Techy view" shows IDs, ports and
interfaces for that dialog only. The "Always techy view" box writes
`"usbReviewTechnicalView": true` or `false` into `user.config.json`, so the
choice stays until someone unticks it. Someone debugging the laptop can tick
it, work, and untick it to give the user the simple view back. Editing the key
by hand does the same.

A USB disk with no file system offers to format it as exFAT. Cancel leaves
it as it is. A disk that already has partitions or a known file system is
never offered. gjallarOS cannot tell whether an unformatted disk holds data,
so check first.

### Tailscale VPN and network trust

Tailscale is on by default and can use a tailnet exit node as VPN.
`gjallar-vpn-trust` then decides on every network change, tailnet change, and
every five minutes how far to trust the current network:

| Network | Local network reachable | Exit node |
| --- | --- | --- |
| `home` | Home subnets, or this LAN when a router proved it | Off |
| `site` | This LAN | Off |
| `trusted-wifi` | This LAN | Off, or the one set for that Wi-Fi |
| `untrusted` | None | The `exitNode` setting |
| `offline` | None | Unchanged |

How each one is recognised:

- `home` is a home subnet, proven by a trusted Wi-Fi name or your tailnet
  router answering on it
- `home` with `routerHome` is any LAN where a subnet router of your tailnet
  answers, yours or a friend's
- `site` is a LAN with a tailnet subnet router that reaches every listed site
  host
- `trusted-wifi` is a trusted Wi-Fi name on a network that needs a key
- `untrusted` is anything else
- `offline` means no default route

The keys behind it: `routerHome` turns on the router case of `home`,
`siteRouterTrust` and `siteRouterTargets` set up `site`, `trustedWifis` lists
the trusted Wi-Fi names and `wifiExitNodes` their exit nodes.

> [!WARNING]
> A trusted name on an open network only produces a warning, since anyone can
> clone it.

> [!WARNING]
> With `routerHome`, every LAN behind a router of your tailnet is home. A travel
> router in a hotel is one too, so the hotel network sees your traffic unless
> that router sends it through its own VPN.

Router proof is a signed Tailscale ping answered from this LAN or by its
gateway, so copying a subnet or a Wi-Fi name is not enough. Every member of the
tailnet counts, tagged routers too, because the tailnet admin approves each
subnet route. A node shared in from another tailnet never counts as a router:
Tailscale does not pass on its subnet routes. It can still be your exit node
when its owner allows that, so a friend's exit node works too.

`exitNode` is a tailnet host name or 100.x address; `auto` picks an
online exit node, preferring one that routes a home subnet; `off` keeps it off
everywhere; empty leaves the exit node to you unless `wifiExitNodes` is set.
On an untrusted network the VPN fails closed: when the exit node is offline,
none can be set or Tailscale is not running, the internet is blocked outside
the tunnel instead of going around it. The local network and DHCP still work;
DNS does not, so the network cannot see what you look up. A notice says which
side failed, and the shield in the bar shows the block.

To get online anyway, for example to sign in to a captive portal or to
Tailscale again, pause the VPN on that network from the notice, the bar or
`gjallarctl vpn pause`. It asks for an administrator's password every time and
ends after one hour, on a network change, before sleep or on a restart, or
when you click the shield again (`gjallarctl vpn resume`). While paused, the
network sees where apps connect. `gjallarctl vpn status` shows the block or
the pause.

On an untrusted network the local network is not reachable while the exit
node is on: everything goes through the tunnel, printers and the Wi-Fi's own
sign-in page included. For a sign-in page, pause the VPN as above or use
another network such as a phone hotspot. On a trusted network only private
subnets stay outside the tunnel: IPv4 inside 10.0.0.0/8, 172.16.0.0/12 or
192.168.0.0/16 at /16 or narrower, and IPv6 unique local addresses at /48 or
narrower. Any other subnet the network hands out gets no bypass, so it goes
through the tunnel whenever an exit node is on; `gjallarctl vpn status` names
it in a warning. DNS goes to the exit node, so
a home router's filtering also applies away from home unless the tailnet's
admin console overrides DNS. `gjallarctl vpn status` shows the current
decision.

<details>
<summary><b>Change trust at runtime</b></summary>
<br>

These commands run as root. In the examples, `Home` is a Wi-Fi name and
`router` an exit node of your tailnet:

| Command | What it does |
| --- | --- |
| `gjallarctl vpn trust-wifi` | Trusts the current Wi-Fi |
| `gjallarctl vpn trust-wifi Home --exit-node router` | Trusts that LAN and sends the internet through `router` |
| `gjallarctl vpn trust-wifi Home --exit-node default` | Trusts that LAN with the exit node off |
| `gjallarctl vpn untrust-wifi Home` | Takes the trust back |
| `gjallarctl vpn exit-node auto` | Sets the exit node; also takes `off`, a name or `default` |

Changes apply at once and are kept in `/var/lib/gjallar/vpn-trust-override.json`,
layered over the built-in policy in `/etc/gjallar/vpn-trust.json`, so they
survive rebuilds. To make them permanent, replace the `tailscale = { ... };`
line in `generated/state.nix` with the output of `gjallarctl vpn export`,
rebuild, then delete the override file.

</details>

### Time

The clock is set only over NTS, which signs the time so nobody on the
network can change it: Cloudflare, Netnod, PTB and time.nl, one server each.
At least two of them have to agree before chrony moves the clock. Plain NTP,
the NixOS pool and time servers handed out by DHCP are not used, on any
network. When no NTS server answers, for example on a network that blocks
TCP port 4460, the clock keeps running from where it was.
`gjallarctl system status` shows `Time: confirmed by NTS at ...`, or
`Time: not confirmed since ...` when no server has confirmed it in the last
two hours. While the time is not confirmed, a clock shows in the bar; click
it for details, or run `gjallarctl system time`. When it stays unconfirmed
for 24 hours while you are online, a card says so once. The design and the
next steps are in section 18 of
[ROADMAP.md](ROADMAP.md).

<div align="right"><a href="#gjallaros">Back to top</a></div>

## Credits

gjallarOS builds on the ideas and groundwork of
[AlfheimOS](https://github.com/Serpentian/AlfheimOS) and the
[hyprdots](https://github.com/prasanthrangan/hyprdots) project.
[v3rm1n's dotfiles](https://codeberg.org/v3rm1n/dotfiles) inspired it
and got me started on this idea in the first place, together with my
loving hate for Windows and what it has become, as an ex-Windows user
since 2021. Please send some love their way as well.

The desktop shell, greeter and default owl wallpaper come from
[Noctalia](https://github.com/noctalia-dev/noctalia). The README layout
takes inspiration from [HyDE](https://github.com/HyDE-Project/HyDE).

## Licence

gjallarOS is licensed under the GNU Affero General Public License v3.0 or
later; see [LICENSE](LICENSE). Bundled parts keep their own licences:

- [`pkgs/monique`](https://github.com/vardstein/monique): GPL-3.0
- [`apps/nemu/module.nix`](apps/nemu/module.nix): nemu's upstream NixOS
  module, BSD-2-Clause, licence text in the file header
- [`themes/brand/openjade`](themes/brand/openjade/README.md): the OpenJade
  logo is a trademark and not covered by the AGPL

<div align="right"><a href="#gjallaros">Back to top</a></div>

---

<sub><img src="docs/branding/openjade-stone.svg" alt="" width="16" height="16" align="top">&nbsp;<b>openJade</b> · gjallarOS</sub>
