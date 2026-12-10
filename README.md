# gamepad-osk

Gamepad-controlled on-screen keyboard for Linux. Designed for couch gaming, Sunshine/Moonlight streaming, and any setup where you need to type with a controller.

No Steam dependency. Works on X11 and Wayland (key injection via uinput).

![gamepad-osk](assets/matrix-hero.png)

## Table of Contents

- [Features](#features)
- [Controls](#controls)
- [Usage](#usage)
- [Installation](#installation)
  - [AUR (Arch Linux)](#aur-arch-linux)
  - [Pre-built binary (x86_64)](#pre-built-binary-x86_64)
  - [From source](#from-source)
  - [Bazzite / Immutable Fedora](#bazzite--immutable-fedora)
  - [Other packages](#other-packages)
  - [Promptfont](#promptfont)
- [Permissions](#permissions)
- [Systemd User Service](#systemd-user-service)
- [Configuration](#configuration)
- [Themes](#themes)
  - [Key style](#key-style)
  - [Gallery](#gallery)
- [Show & Hide](#show--hide)
- [X11](#x11)
- [Wayland](#wayland)
- [License](#license)

## Features

- Full QWERTY keyboard with shortcuts row (Undo, Redo, Cut, Select All, Alt+Tab, etc.)
- Native Wayland overlay via wlr-layer-shell (Sway, Hyprland, KDE, COSMIC - no compositor rules needed)
- Evdev gamepad input (works with any controller)
- Corrects drivers that report face buttons swapped (Xbox X and Y: `swap_xy`; Switch 2 Pro A and B: `swap_ab`), decided again for each pad that connects
- DInput pads such as 8BitDo over Bluetooth: right stick on Z/RZ and digital triggers are detected automatically
- Color themes (cycle live with the Theme key, or set via config/flag)
- Square or rounded keys, with an optional shadow
- Promptfont controller-agnostic button glyphs on mapped keys
- Mouse cursor on either stick (`mouse_stick`), with its stick click or RB as left click (hold to drag); `[mouse] enabled = false` turns off the cursor and the clicks, and frees their buttons and the mouse stick click for other actions
- Live mouse sensitivity adjustment (Shift + up/down arrow keys, saved to config)
- Auto-reconnect on controller disconnect (timeout, power-off, unplug)
- Key repeat on hold (configurable delay and rate)
- Shift layer, Caps Lock, accent popup (Shift + hold on vowels)
- Ctrl, Alt and Super keys: press one or more, then the key (Ctrl+Alt+T, Ctrl+Shift+Left, Ctrl+Home, Alt+F4); the next key press uses them up. Undo, Copy and the other fixed shortcuts ignore them. Hold the press button on Super to send Super alone (the app launcher).
- Paste/Copy key, media keys (Play/Pause, Mute)
- Always-on-top, no focus stealing (types into whatever app has focus)
- Multi-monitor aware (positions on primary monitor)
- Configurable: buttons, sticks, theme, scale, position, opacity, deadzone
- Fine stick control (`[mouse] curve`, `[gamepad] nav_curve`, 0-100, off by default): a small tilt moves the pointer or repeats slower, full tilt unchanged
- IPC toggle via Unix socket (`gamepad-osk --toggle`) for evsieve/hotkey integration
- Built-in configurable toggle combo (e.g. `guide+a`, `l3+r3`) for zero-dependency show/hide
- Daemon mode for systemd user service (close button hides instead of exiting)
- Single static binary, ~5MB

## Controls

| Input | Action |
|-------|--------|
| Left stick / D-pad | Navigate keyboard |
| Right stick | Move mouse cursor |
| A | Press highlighted key (hold to repeat) |
| B | Close keyboard (in the accent popup: cancel) |
| X | Backspace (hold to repeat) |
| Y | Space (hold to repeat) |
| LT (hold) | Shift |
| RT | Enter (hold to repeat) |
| RB | Left mouse click (hold to drag) |
| LB | Right mouse click |
| Mouse stick click (R3) | Left mouse click |
| Nav stick click (L3) | Caps Lock (letters only, as on a PC keyboard) |
| Start | Toggle keyboard top/bottom |
| Shift (LT) + hold A (on vowel) | Accent popup (é, ñ, ü, etc.; with Caps on: É, Ñ, Ü): left/right to choose, release A to type |
| Shift (LT) + up/down arrow | Adjust mouse sensitivity (saved to config) |
| Shift (LT) + left/right arrow | Select text (with Ctrl pressed first: by word) |
| Theme key | Cycle themes (Shift+Theme = reverse) |
| Toggle combo (configurable) | Show/hide keyboard |

A few Ctrl+Alt combos are blocked, because from the couch you'd have no way back. The status bar shows "Blocked Risky Combo" when you hit one:

- Ctrl+Alt+F1 to F12: switches to a text console, where this keyboard can't appear.
- Ctrl+Alt+Esc: on KDE, the next click kills whatever window it lands on.
- Ctrl+Alt+Backspace: ends the whole X session on systems that have it turned on.

The keyboard's Caps is its own. Caps Lock on a physical keyboard applies to every keyboard in the session, this one too. So while it is shown, gamepad-osk reads the Caps Lock light of your physical keyboards four times a second and sends letters so they come out as shown. It reads only the light, never the keys, and needs the same `/dev/input` access as the pad; a keyboard it cannot read is named in the log. Shortcuts with Ctrl, Alt or Super go out as they are. When the lock changes, "Keyboard Caps Lock On" or "Off" shows in the status bar for 10 s.

gamepad-osk cannot see Sway's keyboard groups. On Sway, a keyboard with its own input settings (an `input "<identifier>"` block with xkb options), or any keyboard with `keyboard_grouping none`, has a Caps Lock of its own: its light comes on, but this keyboard's letters do not change. Set `follow_caps_lock = false` under `[keys]` there, and letters are sent as shown, as in older versions.

A keyboard disabled while Caps Lock is on (`xinput disable`, or `events disabled` on Sway) can keep a light that no longer matches the lock. Turn Caps Lock off before you disable it.

## Usage

```
gamepad-osk                          # start (auto-detect gamepad)
gamepad-osk --device /dev/input/X    # use specific device
gamepad-osk --theme synthwave        # start with theme
gamepad-osk --config /path/to/config  # use specific config file
gamepad-osk --toggle                 # toggle running instance
gamepad-osk --daemon                 # start hidden, close (B by default) hides instead of exiting
gamepad-osk --help                   # show all options
```

## Installation

**Runtime dependencies:** SDL3, SDL3_ttf, wayland, libX11, [promptfont](https://codeberg.org/shinmera/promptfont)

**Build dependencies:** Go, SDL3 (dev), SDL3_ttf (dev), libX11 (dev), wayland (dev), wayland-protocols (dev)

Package names vary by distro. Find yours below:

| Distro | Base | Instructions |
|--------|------|--------------|
| Manjaro, EndeavourOS | Arch | [AUR / Arch](#aur-arch-linux) |
| CachyOS, Garuda, ChimeraOS | Arch | [AUR / Arch](#aur-arch-linux) |
| Nobara | Fedora | [Fedora](#from-source) |
| Bazzite, Bluefin | Fedora Atomic | [Immutable Fedora](#bazzite--immutable-fedora) |
| Pop!_OS, Linux Mint | Ubuntu | [Debian / Ubuntu](#from-source) |

### AUR (Arch Linux)

The fastest way to install on Arch:

```bash
yay -S gamepad-osk-bin   # pre-built binary from GitHub release
yay -S gamepad-osk-git   # build from latest source
```

AUR packages install all dependencies, the systemd service, udev rules, and promptfont automatically.

To auto-update `-git` packages when upstream changes, enable devel checking:

```bash
yay --devel --save
```

### Pre-built binary (x86_64)

Download the binary and support files from the [releases page](https://github.com/0x90shell/gamepad-osk/releases). This is the fastest option for non-Arch distros.

Install runtime dependencies for your distro first (see [Promptfont](#promptfont) and the dep commands in [From source](#from-source)), then:

```bash
chmod +x gamepad-osk
sudo install -Dm755 gamepad-osk /usr/local/bin/gamepad-osk
sudo /usr/local/bin/gamepad-osk --setup --install
```

As root, `--setup --install` puts the udev rule and the systemd user service in `/etc`, the place for files you add by hand, so a later package install never conflicts with them. A default config is created in `~/.config/gamepad-osk/` on first run.

### From source

Clone and build:

```bash
git clone https://github.com/0x90shell/gamepad-osk.git
cd gamepad-osk
go build -o gamepad-osk .
sudo install -Dm755 gamepad-osk /usr/local/bin/gamepad-osk
sudo /usr/local/bin/gamepad-osk --setup --install
```

AUR packages install a reference copy of the config at `/usr/share/gamepad-osk/config`. The app does not read it; it creates `~/.config/gamepad-osk/config` on first run.

Install build dependencies for your distro before building:

**Arch:**

```bash
sudo pacman -S go sdl3 sdl3_ttf libx11 wayland wlr-protocols
yay -S ttf-promptfont
```

**Fedora / Nobara:**

```bash
sudo dnf install golang SDL3-devel SDL3_ttf-devel libX11-devel wayland-devel wayland-protocols-devel
```

**Debian 13+ / Ubuntu 25.04+:**

```bash
sudo apt install golang-go libsdl3-dev libsdl3-ttf-dev libx11-dev libwayland-dev wayland-protocols
```

SDL3 is not available on Ubuntu 24.04 or Debian 12. Use a newer release or build SDL3 from source.

### Bazzite / Immutable Fedora

gamepad-osk needs raw access to `/dev/input` and `/dev/uinput` for gamepad reading and key injection. This rules out Flatpak. On immutable Fedora-based systems (Bazzite, Bluefin, Fedora Atomic), layer the runtime dependencies and reboot:

```bash
rpm-ostree install SDL3 SDL3_ttf
systemctl reboot
```

The udev rule goes in `/etc` which is writable:

```bash
sudo cp gamepad-osk.udev /etc/udev/rules.d/80-gamepad-osk.rules
sudo udevadm control --reload-rules
```

**Option 1: Pre-built binary (recommended).** Download from the [releases page](https://github.com/0x90shell/gamepad-osk/releases) and copy to `~/.local/bin/`:

```bash
chmod +x gamepad-osk
mkdir -p ~/.local/bin
cp gamepad-osk ~/.local/bin/
```

**Option 2: Build in a distrobox.**

```bash
distrobox create --name build --image fedora:$(rpm -E %fedora)   # same Fedora release as the host
distrobox enter build
sudo dnf install golang SDL3-devel SDL3_ttf-devel libX11-devel wayland-devel wayland-protocols-devel
git clone https://github.com/0x90shell/gamepad-osk.git
cd gamepad-osk
go build -o gamepad-osk .
cp gamepad-osk ~/.local/bin/
exit
```

Make sure `~/.local/bin` is in your `$PATH`.

### Other packages

- NixOS: [gamepad-osk-flake](https://github.com/Furrociuos/gamepad-osk-flake), an unofficial flake with a NixOS module. Community maintained; this project does not review or test it.

Packagers: set the Promptfont path at build time with `go build -ldflags "-X main.promptFontPath=/path/to/promptfont.ttf"`. If that file is missing, the usual [font search](#promptfont) runs. Release notes mention any change to the default path.

### Promptfont

[Promptfont](https://codeberg.org/shinmera/promptfont) displays controller button glyphs on mapped keys. Without it, those keys and the accent popup hint show button names (such as X or LT) instead.

**Arch:**

```bash
yay -S ttf-promptfont
```

**All other distros:**

```bash
wget https://codeberg.org/shinmera/promptfont/releases/download/v1.14/promptfont.zip
unzip promptfont.zip promptfont.ttf
mkdir -p ~/.local/share/fonts
mv promptfont.ttf ~/.local/share/fonts/
fc-cache
rm promptfont.zip
```

gamepad-osk looks for `promptfont.ttf` (or `.otf`) under `/usr/share/fonts`, `/usr/local/share/fonts`, `~/.local/share/fonts` and `~/.fonts`, including subfolders, then asks fontconfig. The key label font (DejaVu Sans, Liberation Sans or FreeSans) is found the same way, so distro-specific layouts such as Fedora's `/usr/share/fonts/<package>/` work without changes. If none of the three is installed, fontconfig's default sans-serif font is used. Run with `-v` to see which font files were loaded.

## Permissions

gamepad-osk reads directly from `/dev/input` for gamepad input and `/dev/uinput` for key injection. Your user must be in the `input` group:

```bash
sudo usermod -aG input $USER
```

Log out and back in for the group change to take effect. Verify with `groups`.

gamepad-osk does not need sudo to run. Only the udev rule is a system file: AUR packages and the manual install above put it in place, or run `sudo gamepad-osk --setup --install` (as root it installs only the udev rule and the system-wide service, never your config). `gamepad-osk --setup` checks device access, the rule and the input group.

If you still run the app with sudo, it reads your own config, and any file it creates in your home stays owned by you.

## Systemd User Service

AUR packages install the service file automatically. To enable:

```bash
systemctl --user enable --now gamepad-osk
```

Toggle visibility (bind to evsieve or hotkey):

```bash
gamepad-osk --toggle
```

## Configuration

Config is loaded from (first found):
1. `--config` flag
2. `~/.config/gamepad-osk/config`
3. `/etc/gamepad-osk/config`
4. `config` next to binary

Without `--config`, the first run creates `~/.config/gamepad-osk/config`: a copy of `/etc/gamepad-osk/config` or of the `config` next to the binary if one exists, else the built-in defaults (the same as `config.example`).

With `--config`, that file is the only one read and written. Nothing else is searched or created, and changes made on the keyboard are saved to it. A missing `--config` file is an error. This also makes the binary portable: keep a `config` next to it and run `./gamepad-osk -c config`.

Changes made on the keyboard (Theme key, Shift + up/down, Start) are saved by editing only that one line, so your comments and other lines stay as you wrote them.

Problems are reported, never fixed silently. A value the app cannot read, an unknown key or section, or a key set twice prints a warning with its line number at start and in `gamepad-osk --setup`. The app then uses the default for that setting and starts. A button used for two actions (including a stick click, which already has Caps Lock or left click; with the mouse off, the click buttons and the mouse stick click are free) puts every button back to its default, with a warning that names the clash; the keys on the keyboard then show the default buttons. The file is not changed, so the warning comes back at every start until you fix the line. `gamepad-osk --help` shows which config file is in use.

See `config.example` for all options including button remapping, toggle combo, mouse stick, theme, scale, opacity, and deadzone.

## Themes

Built-in themes (`--help` lists them). Cycle live with the Theme key on the keyboard (Shift+Theme = reverse).

`ayu_dark` `candy` `catppuccin` `catppuccin_frappe` `cga` `chalk` `cobalt` `copper` `coral` `cyberpunk` `dark` `dracula` `ember` `everforest` `fjord` `forest` `gameboy` `gold` `gotham` `gruvbox` `high_contrast` `horizon` `ice` `kanagawa` `lavender` `light` `material` `matrix` `mellow` `midnight` `monokai` `moss` `navy` `neon` `night` `nightfox` `nord` `ocean` `olive` `onedark` `oxocarbon` `palenight` `paper` `plum` `retro` `rose_pine` `sakura` `sand` `slate` `solarized` `solarized_light` `steam_green` `sunset` `synthwave` `teal` `terminal` `tokyo_night` `tokyo_storm` `vapor` `virtualboy` `wine` `zx_spectrum`

### Key style

```ini
[theme]
key_style = square   # or rounded
key_shadow = true    # false for flat keys
key_hints = pad      # the button hints on Backspace, Space, Enter, Shift and Caps
legend = false       # true: lines under the keys saying what the other buttons do
```

`key_hints` picks what those keys show for their buttons:

- `pad`: the pad's own icons (✕ and □ on PlayStation, LB and RT on Xbox), in the theme's colours.
- `pad_color`: the same icons in the pad's colours, where it has them.
- `generic`: plain icons that show only the button's place, the same on every pad.
- `text`: the names the pad prints, written on the key.
- `off`: nothing.

Older Xbox and PlayStation pads show the Select and Start they print: Back and Start on a 360, Share on a PS4, Select and Start on a PS3. A pad that is not recognised gets the generic icons; `controller` in `[gamepad]` sets the pad by hand. Without Promptfont, `pad` and `pad_color` write the names instead.

`legend = true` adds lines under the keys for the buttons no key shows: type, choose a key, close, the mouse and its clicks, top/bottom and the toggle combo. They look like the key hints; with `key_hints = off` they use `pad` and also list Backspace, Space, Enter, Shift and Caps. The window keeps room for the pad that needs the most lines, so plugging in another pad never resizes it.

Themes where a dark shadow would not show use a colored glow instead.

### Gallery

Each image shows the theme with its default look: square keys with a shadow, Shift held. Click an image to see the theme without a shadow, with rounded keys, and with the accent popup open.

| | | |
|:---:|:---:|:---:|
| [![ayu_dark](assets/ayu_dark.png)](assets/showcase/ayu_dark.png)<br><sub>ayu_dark</sub> | [![candy](assets/candy.png)](assets/showcase/candy.png)<br><sub>candy</sub> | [![catppuccin](assets/catppuccin.png)](assets/showcase/catppuccin.png)<br><sub>catppuccin</sub> |
| [![catppuccin_frappe](assets/catppuccin_frappe.png)](assets/showcase/catppuccin_frappe.png)<br><sub>catppuccin_frappe</sub> | [![cga](assets/cga.png)](assets/showcase/cga.png)<br><sub>cga</sub> | [![chalk](assets/chalk.png)](assets/showcase/chalk.png)<br><sub>chalk</sub> |
| [![cobalt](assets/cobalt.png)](assets/showcase/cobalt.png)<br><sub>cobalt</sub> | [![copper](assets/copper.png)](assets/showcase/copper.png)<br><sub>copper</sub> | [![coral](assets/coral.png)](assets/showcase/coral.png)<br><sub>coral</sub> |
| [![cyberpunk](assets/cyberpunk.png)](assets/showcase/cyberpunk.png)<br><sub>cyberpunk</sub> | [![dark](assets/dark.png)](assets/showcase/dark.png)<br><sub>dark</sub> | [![dracula](assets/dracula.png)](assets/showcase/dracula.png)<br><sub>dracula</sub> |
| [![ember](assets/ember.png)](assets/showcase/ember.png)<br><sub>ember</sub> | [![everforest](assets/everforest.png)](assets/showcase/everforest.png)<br><sub>everforest</sub> | [![fjord](assets/fjord.png)](assets/showcase/fjord.png)<br><sub>fjord</sub> |
| [![forest](assets/forest.png)](assets/showcase/forest.png)<br><sub>forest</sub> | [![gameboy](assets/gameboy.png)](assets/showcase/gameboy.png)<br><sub>gameboy</sub> | [![gold](assets/gold.png)](assets/showcase/gold.png)<br><sub>gold</sub> |
| [![gotham](assets/gotham.png)](assets/showcase/gotham.png)<br><sub>gotham</sub> | [![gruvbox](assets/gruvbox.png)](assets/showcase/gruvbox.png)<br><sub>gruvbox</sub> | [![high_contrast](assets/high_contrast.png)](assets/showcase/high_contrast.png)<br><sub>high_contrast</sub> |
| [![horizon](assets/horizon.png)](assets/showcase/horizon.png)<br><sub>horizon</sub> | [![ice](assets/ice.png)](assets/showcase/ice.png)<br><sub>ice</sub> | [![kanagawa](assets/kanagawa.png)](assets/showcase/kanagawa.png)<br><sub>kanagawa</sub> |
| [![lavender](assets/lavender.png)](assets/showcase/lavender.png)<br><sub>lavender</sub> | [![light](assets/light.png)](assets/showcase/light.png)<br><sub>light</sub> | [![material](assets/material.png)](assets/showcase/material.png)<br><sub>material</sub> |
| [![matrix](assets/matrix.png)](assets/showcase/matrix.png)<br><sub>matrix</sub> | [![mellow](assets/mellow.png)](assets/showcase/mellow.png)<br><sub>mellow</sub> | [![midnight](assets/midnight.png)](assets/showcase/midnight.png)<br><sub>midnight</sub> |
| [![monokai](assets/monokai.png)](assets/showcase/monokai.png)<br><sub>monokai</sub> | [![moss](assets/moss.png)](assets/showcase/moss.png)<br><sub>moss</sub> | [![navy](assets/navy.png)](assets/showcase/navy.png)<br><sub>navy</sub> |
| [![neon](assets/neon.png)](assets/showcase/neon.png)<br><sub>neon</sub> | [![night](assets/night.png)](assets/showcase/night.png)<br><sub>night</sub> | [![nightfox](assets/nightfox.png)](assets/showcase/nightfox.png)<br><sub>nightfox</sub> |
| [![nord](assets/nord.png)](assets/showcase/nord.png)<br><sub>nord</sub> | [![ocean](assets/ocean.png)](assets/showcase/ocean.png)<br><sub>ocean</sub> | [![olive](assets/olive.png)](assets/showcase/olive.png)<br><sub>olive</sub> |
| [![onedark](assets/onedark.png)](assets/showcase/onedark.png)<br><sub>onedark</sub> | [![oxocarbon](assets/oxocarbon.png)](assets/showcase/oxocarbon.png)<br><sub>oxocarbon</sub> | [![palenight](assets/palenight.png)](assets/showcase/palenight.png)<br><sub>palenight</sub> |
| [![paper](assets/paper.png)](assets/showcase/paper.png)<br><sub>paper</sub> | [![plum](assets/plum.png)](assets/showcase/plum.png)<br><sub>plum</sub> | [![retro](assets/retro.png)](assets/showcase/retro.png)<br><sub>retro</sub> |
| [![rose_pine](assets/rose_pine.png)](assets/showcase/rose_pine.png)<br><sub>rose_pine</sub> | [![sakura](assets/sakura.png)](assets/showcase/sakura.png)<br><sub>sakura</sub> | [![sand](assets/sand.png)](assets/showcase/sand.png)<br><sub>sand</sub> |
| [![slate](assets/slate.png)](assets/showcase/slate.png)<br><sub>slate</sub> | [![solarized](assets/solarized.png)](assets/showcase/solarized.png)<br><sub>solarized</sub> | [![solarized_light](assets/solarized_light.png)](assets/showcase/solarized_light.png)<br><sub>solarized_light</sub> |
| [![steam_green](assets/steam_green.png)](assets/showcase/steam_green.png)<br><sub>steam_green</sub> | [![sunset](assets/sunset.png)](assets/showcase/sunset.png)<br><sub>sunset</sub> | [![synthwave](assets/synthwave.png)](assets/showcase/synthwave.png)<br><sub>synthwave</sub> |
| [![teal](assets/teal.png)](assets/showcase/teal.png)<br><sub>teal</sub> | [![terminal](assets/terminal.png)](assets/showcase/terminal.png)<br><sub>terminal</sub> | [![tokyo_night](assets/tokyo_night.png)](assets/showcase/tokyo_night.png)<br><sub>tokyo_night</sub> |
| [![tokyo_storm](assets/tokyo_storm.png)](assets/showcase/tokyo_storm.png)<br><sub>tokyo_storm</sub> | [![vapor](assets/vapor.png)](assets/showcase/vapor.png)<br><sub>vapor</sub> | [![virtualboy](assets/virtualboy.png)](assets/showcase/virtualboy.png)<br><sub>virtualboy</sub> |
| [![wine](assets/wine.png)](assets/showcase/wine.png)<br><sub>wine</sub> | [![zx_spectrum](assets/zx_spectrum.png)](assets/showcase/zx_spectrum.png)<br><sub>zx_spectrum</sub> |  |

## Show & Hide

### Toggle Combo (recommended)

Set `toggle_combo` in config to show/hide the keyboard with a button combo, no external tools needed:

```ini
[gamepad]
toggle_combo = guide+a       # or l3+r3, select+start, etc.
combo_period_ms = 200        # timing window (ms)
```

Available buttons: `a`, `b`, `x`, `y`, `lb`, `rb`, `lt`, `rt`, `l3`, `r3`, `start`, `select`, `guide`, `dpad_up`, `dpad_down`, `dpad_left`, `dpad_right`. Requires 2-4 buttons. `a`, `b`, `x` and `y` are places: bottom, right, left and top, named as on an Xbox pad. Where a driver reports two of them swapped (X and Y on Xbox pads, A and B on the Switch 2 Pro Controller), the app corrects the codes (`swap_xy` and `swap_ab`), and combos follow the same correction. For confirm on the right button (Nintendo style), set `press = b` and `close = a` in `[gamepad.buttons]`; combos keep naming places.

Works in both normal and daemon mode. Pair with `--daemon` to keep the OSK running as a service (the close button, B by default, hides instead of exiting). The internal combo handler runs in the same process that performs the grab, so there is no event-state race with other readers. Prefer this over evsieve hooks when it suffices.

`--toggle` / evsieve works independently of this setting. Leave `toggle_combo` empty to rely on those methods alone (default).

### Evsieve Integration

If you already use [evsieve](https://github.com/KarsMulder/evsieve) for gamepad hotkeys, add a single hook to toggle the OSK alongside your existing combos:

```bash
evsieve \
  --input /dev/input/gamepad0 \
  --hook btn:select btn:start period=200 exec-shell="gamepad-osk --toggle"
```

Run `gamepad-osk --daemon` in the background so `--toggle` has something to signal. When the OSK is hidden, both evsieve and the daemon read the device nonexclusively, so games still see input. When shown, gamepad-osk takes an exclusive grab so typing doesn't leak into the game; press **B** to hide and release the grab.

gamepad-osk defers its grab until any trigger buttons are released (or 500 ms, whichever comes first), so evsieve hook trackers see the release events for the launching combo and don't end up with stuck per-button state. Earlier versions could leave evsieve hotkeys (e.g., select-prefixed combos) misfiring after each OSK toggle; this is no longer the case. The built-in `toggle_combo` is still preferred when you don't already need evsieve, since it has zero dependencies.

### Coexistence with other gamepad readers

When the OSK becomes visible, gamepad-osk waits until no buttons are physically held before calling `EVIOCGRAB`. This means: any other process reading the same evdev node (evsieve, antimicroX, Steam Input, custom scripts) will observe the release events for the buttons that triggered the OSK before gamepad-osk takes over the device. The deferral is bounded at 500 ms. If the user holds the trigger combo longer than that, gamepad-osk grabs anyway. This mirrors evsieve's own `grab=auto` startup discipline.

### Device Grab

When `grab = true` (default), the gamepad is exclusively grabbed while the keyboard is visible. This prevents controller input from bleeding into the game while you're typing. The grab is released when the keyboard hides.

Note: `EVIOCGRAB` is per-evdev-node. If a consumer of gamepad input (e.g., an emulator, ES-DE, Moonlight) reads from `/dev/input/jsX` (legacy joydev) or from a sibling `event*` node belonging to the same physical controller, it will not be affected by the grab on the primary node. If you observe input bleeding through despite `grab = true`, check what fds the consumer has open (`ls -la /proc/<pid>/fd/ | grep input`) and either disable joydev fallback in that consumer (e.g., `SDL_JOYSTICK_LINUX_CLASSIC=0`) or tighten the device path to a single specific event node.

## X11

Works on any EWMH-compliant window manager. The keyboard renders always-on-top without stealing focus from the active window.

**Fullscreen games (Bottles/Wine):** Toggling the OSK will not cause fullscreen games to minimize. On X11, the keyboard detects fullscreen windows and positions at the screen edge (ignoring panel/taskbar offsets). On hide, the pointer is returned to the game window center to restore input focus. On Wayland, set `panel_avoid = false` in config to position at the screen edge regardless of panels.

**Toggle combo tip:** Avoid using joystick clicks (L3/R3) in your toggle combo if they are mapped to mouse click or other actions. A combo like `guide+a` or `select+start` avoids conflicts. If the combo includes a button with an action, the first button pressed fires its action before the combo is detected.

If the OSK appears behind the game window, run the game in windowed or borderless mode.

## Wayland

Uses wlr-layer-shell for native overlay support - no compositor rules needed. The keyboard renders as a non-focusable overlay that stays above all windows. Position toggle (Start) works natively.

**Supported compositors:**
- **wlroots-based** (Sway, wayfire, river, labwc, dwl) - native
- **Hyprland** - native
- **KDE Plasma 6** - native (via Layer Shell Qt)
- **COSMIC (Pop!_OS)** - native (via Smithay)
- **GNOME (Mutter)** - through XWayland. Mutter has no layer-shell, so the keyboard runs as an X11 overlay window under XWayland: bottom or top centre, on top, never takes focus, opacity works. Without XWayland it falls back to a normal window that GNOME places itself. Tested on Fedora 45 (GNOME 51).

**Wayland limitations:**
- Pointer warp on hide is not available (Wayland does not allow clients to move the cursor). If you move the mouse to another monitor with the right stick, you need to move it back before hiding.

**Opacity:** `opacity` works on layer-shell compositors. When the compositor supports `wp_alpha_modifier_v1` (tested: Sway 1.12, KWin 6.8), the compositor blends the keyboard. On others (tested: Sway 1.9) the keyboard draws itself see-through. The default is 0.95, so the keyboard is slightly see-through unless you set `opacity = 1.0`. Values under 0.2 are raised to 0.2.

## License

MIT

PromptFont by Shinmera (Yukari Hafner), available at https://shinmera.com/promptfont
