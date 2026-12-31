# Install

- [Arch](#arch)
- [Pre-built binary](#pre-built-binary-x86_64)
- [From source](#from-source)
- [Bazzite and immutable Fedora](#bazzite-and-immutable-fedora)
- [NixOS and packagers](#nixos-and-packagers)
- [Promptfont](#promptfont)
- [Device access](#device-access)
- [What --setup --install does](#what---setup---install-does)

Manjaro, EndeavourOS, CachyOS, Garuda and ChimeraOS: use the Arch steps. Nobara: Fedora. Pop!_OS and Linux Mint: Debian/Ubuntu.

## Arch

```bash
yay -S gamepad-osk-bin   # pre-built binary from GitHub release
yay -S gamepad-osk-git   # build from latest source
```

This installs everything: dependencies, service, udev rule and Promptfont. `/usr/share/gamepad-osk/config` is only a reference copy; the app does not read it.

## Pre-built binary (x86_64)

Install SDL3, SDL3_ttf, wayland and libX11 from your distro. Download the binary and `gamepad-osk.1` (the man page) from the [releases page](https://github.com/0x90shell/gamepad-osk/releases), then:

```bash
chmod +x gamepad-osk
sudo install -Dm755 gamepad-osk /usr/local/bin/gamepad-osk
sudo install -Dm644 gamepad-osk.1 /usr/local/share/man/man1/gamepad-osk.1
sudo /usr/local/bin/gamepad-osk --setup --install
```

## From source

You need Go 1.26.1 or newer. If your distro has an older one, get it from [go.dev](https://go.dev/dl/).

```bash
# Arch
sudo pacman -S go sdl3 sdl3_ttf libx11 wayland
# Fedora / Nobara
sudo dnf install golang SDL3-devel SDL3_ttf-devel libX11-devel wayland-devel
# Debian / Ubuntu
sudo apt install golang-go libsdl3-dev libsdl3-ttf-dev libx11-dev libwayland-dev
```

```bash
git clone https://github.com/0x90shell/gamepad-osk.git
cd gamepad-osk
go build -o gamepad-osk .
sudo install -Dm755 gamepad-osk /usr/local/bin/gamepad-osk
sudo install -Dm644 gamepad-osk.1 /usr/local/share/man/man1/gamepad-osk.1
sudo /usr/local/bin/gamepad-osk --setup --install
```

## Bazzite and immutable Fedora

Download `gamepad-osk` and `gamepad-osk.1` from the [releases page](https://github.com/0x90shell/gamepad-osk/releases). In the download folder, run:

```bash
install -Dm755 gamepad-osk ~/.local/bin/gamepad-osk
install -Dm644 gamepad-osk.1 ~/.local/share/man/man1/gamepad-osk.1
~/.local/bin/gamepad-osk --setup --install
systemctl --user enable --now gamepad-osk
```

Tested with 3.0.0 on a default install of Bazzite 45 (KDE, desktop mode, build 45.20261228). It needed nothing else, but other versions may differ:

- **An error names `libSDL3` or `libSDL3_ttf`:** run `rpm-ostree install SDL3 SDL3_ttf`, then restart the computer.
- **No keys arrive:** connect your pad and run `~/.local/bin/gamepad-osk --setup`. If it says permission denied, download `gamepad-osk.udev` from the same page, run this, then restart the computer:

```bash
sudo cp gamepad-osk.udev /etc/udev/rules.d/80-gamepad-osk.rules
```

To build it yourself, use a distrobox with the same Fedora release as the host:

```bash
distrobox create --name build --image fedora:$(rpm -E %fedora)
distrobox enter build
```

Install the Fedora build dependencies there, build as in [From source](#from-source), and copy the binary to `~/.local/bin/`.

## NixOS and packagers

NixOS: [gamepad-osk-flake](https://github.com/Furrociuos/gamepad-osk-flake) has a NixOS module. It is community maintained; this project does not review or test it.

Packagers: set the Promptfont path with `go build -ldflags "-X main.promptFontPath=/path/to/promptfont.ttf"`. If the file is missing, the usual [font search](#promptfont) runs. Release notes mention any change to the default path. The man page is `gamepad-osk.1`.

## Promptfont

[Promptfont](https://codeberg.org/shinmera/promptfont) draws the controller buttons on the keys. Without it you see their names, such as X or LT.

Arch: `yay -S ttf-promptfont`. Other distros:

```bash
wget https://codeberg.org/shinmera/promptfont/releases/download/v1.14/promptfont.zip
unzip promptfont.zip promptfont.ttf
mkdir -p ~/.local/share/fonts
mv promptfont.ttf ~/.local/share/fonts/
fc-cache
```

gamepad-osk looks in `/usr/share/fonts`, `/usr/local/share/fonts`, `~/.local/share/fonts` and `~/.fonts`, subfolders included, then asks fontconfig. The label font (DejaVu Sans, Liberation Sans or FreeSans) is found the same way. `--verbose` shows which files loaded.

## Device access

gamepad-osk runs without sudo. It reads the pad from `/dev/input` and types through `/dev/uinput`, and the udev rule gives your user access to both. Restart the computer after the first install. On most systems, typing works only then. If it still does not work, join the `input` group, then log out and in:

```bash
sudo usermod -aG input $USER
```

`gamepad-osk --setup` checks device access, the udev rule, the group, the config, your theme files, the service, and accents on GNOME. It exits 1 if it finds a problem with device access, the config or a theme file. Connect your pad first, or it may report a false permission problem.

## What --setup --install does

- **With sudo:** writes the udev rule and the systemd user service to `/etc`, unless a package installed them, and reloads udev.
- **Without sudo:** creates your config, and a user service in `~/.config/systemd/user/` if there is no system one. On GNOME it also turns on [the setting accents need](desktops.md#gnome-accents).
