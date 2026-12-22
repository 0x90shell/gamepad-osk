# gamepad-osk

An on-screen keyboard for Linux that you drive with a gamepad. Made for the couch and for Sunshine/Moonlight streaming. No Steam needed.

![gamepad-osk](assets/matrix-hero.png)

## Features

- Full QWERTY keyboard with a shortcuts row, Ctrl/Alt/Super chords and media keys.
- Wayland overlay (wlr-layer-shell) and X11. It types into the focused app and never takes focus.
- Works with any evdev pad. It fixes the swapped face buttons of Xbox and Switch 2 pads by itself, and reads the sticks and triggers of DInput pads (8BitDo over Bluetooth).
- Mouse cursor on either stick, with clicks and drag. It can be turned off.
- Mouse mode: hold B and the pad is a mouse, with scroll, back and forward.
- 90 themes, square or rounded keys, Promptfont button glyphs.
- Reconnects when the pad drops.
- Show and hide with a button combo, `--toggle` or daemon mode.
- A settings window (`--settings`, or hold the Theme key) to change the config with the pad.

## Install

**Runtime dependencies:** SDL3, SDL3_ttf, wayland, libX11, and optionally [promptfont](https://codeberg.org/shinmera/promptfont)

**Build dependencies:** Go, SDL3 (dev), SDL3_ttf (dev), libX11 (dev), wayland (dev)

Package names vary by distro. Manjaro, EndeavourOS, CachyOS, Garuda and ChimeraOS: use the Arch steps. Nobara: Fedora. Pop!_OS and Linux Mint: Debian/Ubuntu. Bazzite and Bluefin: see [Bazzite / Immutable Fedora](#bazzite--immutable-fedora).

### AUR (Arch Linux)

```bash
yay -S gamepad-osk-bin   # pre-built binary from GitHub release
yay -S gamepad-osk-git   # build from latest source
```

AUR packages install all dependencies, the systemd service, the udev rule and promptfont, plus a reference copy of the config at `/usr/share/gamepad-osk/config`. The app does not read that copy.

### Pre-built binary (x86_64)

Download the binary and support files from the [releases page](https://github.com/0x90shell/gamepad-osk/releases). Install the runtime dependencies for your distro first (see [Promptfont](#promptfont) and the dependency commands in [From source](#from-source)), then:

```bash
chmod +x gamepad-osk
sudo install -Dm755 gamepad-osk /usr/local/bin/gamepad-osk
sudo /usr/local/bin/gamepad-osk --setup --install
```

As root, `--setup --install` writes the udev rule and the systemd user service to `/etc` (unless a package already installed them), so a later package install does not conflict. It then reloads udev. As a normal user it creates your config and, if no system service exists, a user service in `~/.config/systemd/user/`. It skips the udev rule. On GNOME it also turns on [the IBus setting that accents need](#wayland).

### From source

```bash
git clone https://github.com/0x90shell/gamepad-osk.git
cd gamepad-osk
go build -o gamepad-osk .
sudo install -Dm755 gamepad-osk /usr/local/bin/gamepad-osk
sudo /usr/local/bin/gamepad-osk --setup --install
```

Install build dependencies for your distro before building:

**Arch:**

```bash
sudo pacman -S go sdl3 sdl3_ttf libx11 wayland
yay -S ttf-promptfont
```

**Fedora / Nobara:**

```bash
sudo dnf install golang SDL3-devel SDL3_ttf-devel libX11-devel wayland-devel
```

**Debian 13+ / Ubuntu 25.04+:**

```bash
sudo apt install golang-go libsdl3-dev libsdl3-ttf-dev libx11-dev libwayland-dev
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
sudo dnf install golang SDL3-devel SDL3_ttf-devel libX11-devel wayland-devel
git clone https://github.com/0x90shell/gamepad-osk.git
cd gamepad-osk
go build -o gamepad-osk .
cp gamepad-osk ~/.local/bin/
exit
```

Make sure `~/.local/bin` is in your `$PATH`, then run `gamepad-osk --setup --install` as with the other installs.

### Other packages

- NixOS: [gamepad-osk-flake](https://github.com/Furrociuos/gamepad-osk-flake), a flake with a NixOS module. Community maintained; this project does not review or test it.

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

gamepad-osk looks for `promptfont.ttf` (or `.otf`) in `/usr/share/fonts`, `/usr/local/share/fonts`, `~/.local/share/fonts` and `~/.fonts`, subfolders included, then asks fontconfig. It finds the label font (DejaVu Sans, Liberation Sans or FreeSans) the same way. With none of them, fontconfig's default sans-serif is used. `-v` shows which files loaded.

## Permissions

gamepad-osk reads the pad from `/dev/input` and types through `/dev/uinput`. The udev rule gives your user access on most systems. If it does not, join the `input` group:

```bash
sudo usermod -aG input $USER
```

Log out and back in for the group change to take effect. Verify with `groups`.

gamepad-osk does not need sudo to run. The one system file is the udev rule. AUR packages and the manual install above put it in place. Otherwise run `sudo gamepad-osk --setup --install`. `gamepad-osk --setup` checks device access, the udev rule, the input group, the config and the service, and exits 1 if something is wrong.

## Systemd user service

AUR packages install the service file, and so does `--setup --install`. To enable it:

```bash
systemctl --user enable --now gamepad-osk
```

## First run

Run `gamepad-osk`. The keyboard shows. Press A to type and B to close it. The next sections cover the controls and how to show and hide it.

## Controls

| Input | Action |
|-------|--------|
| Left stick / D-pad | Navigate keyboard |
| Right stick | Move mouse cursor |
| A | Press highlighted key (hold to repeat) |
| B | Tap: close keyboard (in the accent popup: cancel). Hold (2 s, `mode_hold_ms`): [mouse mode](#mouse-mode) |
| X | Backspace (hold to repeat) |
| Y | Space (hold to repeat) |
| LT (hold) | Shift |
| RT | Enter (hold to repeat) |
| RB | Left mouse click (hold to drag) |
| LB | Right mouse click |
| Mouse stick click (R3) | Left mouse click |
| Nav stick click (L3) | Caps Lock (letters only, as on a PC keyboard) |
| Start | Toggle keyboard top/bottom |
| Shift (LT) + hold A (on a vowel, N, C or S) | Accent popup (é, ñ, ß, etc.; with Caps on: É, Ñ, Ü): left/right to choose, release A to type |
| Shift (LT) + up/down arrow | Adjust mouse sensitivity (saved to config). With the mouse off: Shift+Up/Down |
| Shift (LT) + left/right arrow | Select text (with Ctrl pressed first: by word) |
| Theme key | Cycle themes (Shift+Theme = reverse). Hold (2 s, `mode_hold_ms`): open the settings window |
| Toggle combo (configurable) | Show/hide keyboard |

Ctrl, Alt and Super: press one or more, then the key (Ctrl+Alt+T, Ctrl+Shift+Left, Alt+F4). The next key press uses them up. Undo, Copy and the other fixed shortcuts ignore them. Hold the press button on Super to send Super alone (the app launcher). A small clock on the cursor's key shows when holding it does something else, and the status bar says what.

A few Ctrl+Alt combos are blocked, because from the couch you'd have no way back. The status bar shows "Blocked Risky Combo" when you hit one:

- Ctrl+Alt+F1 to F12: switches to a text console, where this keyboard can't appear.
- Ctrl+Alt+Esc: on KDE, the next click kills whatever window it lands on.
- Ctrl+Alt+Backspace: ends the whole X session on systems that have it turned on.

A physical keyboard's Caps Lock is handled too. While the keyboard is shown, gamepad-osk reads the Caps Lock light of your keyboards four times a second (the light only, never keys) and sends letters as shown. The status bar shows "Keyboard Caps Lock On" or "Off" for 10 s when it changes. Turn Caps Lock off before you disable a keyboard.

On Sway, a keyboard with its own `input` block or `keyboard_grouping none` has its own Caps Lock. Set `follow_caps_lock = false` under `[keys]` there.

### Mouse mode

Hold B for 2 s (`mode_hold_ms`) to use the pad as a mouse. A clock in the status bar fills while you hold. The keyboard shrinks to one line of button hints at its screen edge. Clicks pass through it to the window under it.

| Input | In mouse mode |
|-------|---------------|
| Mouse stick | Move the pointer |
| Nav stick | Scroll (up, down, left, right) |
| RB / mouse stick click | Left click (hold to drag) |
| LB | Right click |
| X | Back |
| Y | Forward |
| Nav stick click | Middle click |
| D-pad | Arrow keys |
| Shift (LT) + up/down | Mouse speed |
| Hold B | Back to the keyboard |
| Tap B | Hide (with `--daemon`) or quit |

X and Y are places, like the other buttons, so they follow `swap_xy`. Middle click is the click of the stick that scrolls. If your config puts a click on one of these buttons, the click stays and mouse mode leaves Back, Forward or Middle off.

A hide or a lost pad ends mouse mode, and showing the keyboard always opens the keys. With the mouse on, B acts when you let go of it. With `enabled = false` under `[mouse]` there is no mouse mode, and B closes as soon as you press it.

Clicks pass through the line on X11 and on Wayland desktops with layer shell (Sway, Hyprland, KDE). Without layer shell (GNOME on Wayland) the line still takes clicks.

## Show and hide

### Toggle combo

Set `toggle_combo` in the config to show and hide the keyboard with a button combo. It needs no other tools:

```ini
[gamepad]
toggle_combo = guide+a       # or l3+r3, select+start, etc.
combo_period_ms = 200        # timing window (ms)
```

Available buttons: `a`, `b`, `x`, `y`, `lb`, `rb`, `lt`, `rt`, `l3`, `r3`, `start`, `select`, `guide`, `dpad_up`, `dpad_down`, `dpad_left`, `dpad_right` (or `up`, `down`, `left`, `right`). A combo needs 2-4 buttons. `a`, `b`, `x` and `y` name places (bottom, right, left, top), as on an Xbox pad, so combos do not change when a driver swaps buttons. To confirm on the right (Nintendo style), set `press = b` and `close = a` in `[gamepad.buttons]`.

The combo works in normal and daemon mode. `--toggle` works whether or not a combo is set.

Avoid L3 or R3 in the combo if they are mapped to a mouse click or another action. A combo like `guide+a` or `select+start` avoids conflicts. If a combo button has an action, the first button pressed fires it before the combo is detected.

### Daemon and --toggle

`gamepad-osk --daemon` starts hidden. A tap of the close button (B by default) hides the keyboard instead of exiting. `gamepad-osk --toggle` shows or hides the running instance, and starts one if none runs. Bind it to a hotkey.

### Evsieve integration

If you already use [evsieve](https://github.com/KarsMulder/evsieve) for gamepad hotkeys, add a hook that runs `--toggle`:

```bash
evsieve \
  --input /dev/input/gamepad0 \
  --hook btn:select btn:start period=200 exec-shell="gamepad-osk --toggle"
```

Run `gamepad-osk --daemon` in the background so `--toggle` has something to signal. While the keyboard is hidden, evsieve and the daemon both read the device without a grab, so games still see input (see Device grab).

### Coexistence with other gamepad readers

When the keyboard shows, gamepad-osk waits until no button is held (at most 500 ms) before it grabs the device. Other readers of the same device (evsieve, AntiMicroX, Steam Input) see the buttons of the launching combo released and do not keep stuck state.

### Device grab

With `grab = true` (the default), the gamepad is grabbed while the keyboard is visible, so controller input does not reach the game while you type. The grab is released when the keyboard hides.

## Usage

```
gamepad-osk                          # start (auto-detect gamepad)
gamepad-osk --device /dev/input/X    # use specific device
gamepad-osk --theme synthwave        # start with theme
gamepad-osk --config /path/to/config # use specific config file
gamepad-osk --settings               # open the settings window
gamepad-osk --toggle                 # toggle running instance (starts one if none runs)
gamepad-osk --daemon                 # start hidden
gamepad-osk --help                   # show all options
```

## Configuration

The config is loaded from the first file found:
1. `--config` flag
2. `~/.config/gamepad-osk/config` (or `$XDG_CONFIG_HOME/gamepad-osk/config`)
3. `/etc/gamepad-osk/config`
4. `config` next to the binary

Without `--config`, the first run creates `~/.config/gamepad-osk/config`: a copy of `/etc/gamepad-osk/config` or of the `config` next to the binary if one exists, else the built-in defaults (the same as `config.example`). An old `config.toml` is migrated on first run.

With `--config`, that file is the only one read and written. Nothing else is searched or created, and changes made on the keyboard are saved to it. A missing `--config` file is an error. This also makes the binary portable: keep a `config` next to it and run `./gamepad-osk -c config`.

Changes made on the keyboard (Theme key, Shift + up/down, Start) are saved by editing only that one line, so your comments and other lines stay as you wrote them.

A bad value, an unknown key or section, or a key set twice prints a warning with its line number, at start and in `gamepad-osk --setup`. The app uses the default (or the nearest allowed value) and starts.

Buttons also take their place (`south`, `east`, `west`, `north`) or PlayStation names (`cross`, `circle`, `square`, `triangle`, `l1`, `r1`, `l2`, `r2`, `share` or `create`, `options`). The file keeps the name you wrote.

A button used for two actions puts every button back to its default, with a warning naming the clash. The file is not changed, so the warning returns at each start until you fix the line.

`gamepad-osk --help` shows which config file is in use. `config.example` lists every option.

### Settings window

`gamepad-osk --settings` opens a settings window with four pages: Look, Pad and Typing, Buttons and Pad Test. Use the pad, keys or mouse. The keyboard stays hidden while it is open. The window uses `--config` and `--device` if you give them. It has no title bar and a fixed size, and takes the pad only while it has focus.

- Start or Ctrl+S saves. Only the keys you changed are written; comments and other lines stay. The running keyboard restarts on the new file. With no keyboard running, the changes apply at its next start.
- If the file changed while the window was open, choose Keep Mine or Use File.
- B or Esc closes the window. On the Pad Test page, hold B for 2 s (`mode_hold_ms`) or press LB and RB together to go back to Buttons. With unsaved changes it asks Save, Discard or Back first.
- Pad: stick or D-pad moves; Type (A) confirms; Close (B) goes back (held on Pad Test); LB/RB or Select change page; Start saves; hold X for fine slider steps.
- Keys: arrows, Enter/Space, Esc, Tab / Shift+Tab or PageUp/PageDown, Shift+arrow for fine steps.

`--settings` ignores `--toggle`, `--setup`, `--install`, `--daemon` and `--theme`. The window does not show margin, panel_avoid, unit_size, padding, device, grab, swap_xy, swap_ab, accents or combo_period_ms; edit the file for those. For toggle_combo it offers five presets (off, select+start, guide+start, guide+select, l3+r3); a hand-set value is kept.

## Themes

Built-in themes (`--help` lists them):

`acme` `alucard` `autumn` `ayu_dark` `ayu_light` `candy` `catppuccin` `catppuccin_frappe` `catppuccin_latte` `cga` `chalk` `cobalt` `colorblind_dark` `colorblind_light` `copper` `coral` `cyberpunk` `dark` `dayfox` `dracula` `eink` `eink_warm` `ember` `everforest` `everforest_light` `fjord` `flexoki_dark` `flexoki_light` `forest` `gameboy` `github_dark` `github_light` `gold` `gotham` `gruvbox` `gruvbox_light` `high_contrast` `horizon` `ice` `kanagawa` `kanagawa_lotus` `lagoon` `lavender` `light` `lilac` `material` `matrix` `mellow` `midnight` `mint` `modus_operandi` `modus_vivendi` `monokai` `morning_mist` `morning_sun` `moss` `navy` `neon` `night` `nightfox` `nord` `ocean` `olive` `onedark` `oxocarbon` `palenight` `paper` `plum` `retro` `rose_pine` `rose_pine_dawn` `sakura` `sand` `selenized_dark` `slate` `solarized` `solarized_light` `steam_green` `sunset` `synthwave` `teal` `terminal` `tokyo_night` `tokyo_night_day` `tokyo_storm` `vapor` `virtualboy` `wine` `zenburn` `zx_spectrum`

### Key style

```ini
[theme]
key_style = square   # or rounded
key_shadow = true    # false for flat keys
key_hints = pad      # the button hints on Backspace, Space, Enter, Shift and Caps
legend = false       # true: lines under the keys saying what the other buttons do
```

`key_hints` picks what those keys show for their buttons:

- `pad`: the pad's own icons (✕ and □ on PlayStation, LB and RT on Xbox), in one color per theme that reads on every key.
- `pad_color`: the same icons, with A, B, X and Y (✕ ○ □ △ on PlayStation) in the pad's colors, each on a black or white disc, whichever stands out more on the theme's keys.
- `generic`: plain icons that show only the button's place, the same on every pad.
- `text`: the names the pad prints, written on the key.
- `off`: nothing.

![Each key_hints mode on an Xbox pad and a PlayStation pad](assets/pad-looks.png)

Older Xbox and PlayStation pads show the Select and Start names they print. A pad that is not recognized gets the generic icons; `controller` in `[gamepad]` sets the pad by hand. Without Promptfont, every icon mode (`pad`, `pad_color`, `generic`) writes the names instead.

`legend = true` adds lines under the keys for the buttons no key shows: type, choose a key, close, the mouse and its clicks, top/bottom and the toggle combo. They look like the key hints; with `key_hints = off` they use `pad` and also list Backspace, Space, Enter, Shift and Caps.

Some themes use a colored shadow where a dark one would not show.

### Gallery

Each image shows the theme with its default look: square keys with a shadow, Shift held. Click an image to see the theme without a shadow, with rounded keys, and with the accent popup open.

| | | |
|:---:|:---:|:---:|
| [![acme](assets/acme.png)](assets/showcase/acme.png)<br><sub>acme</sub> | [![alucard](assets/alucard.png)](assets/showcase/alucard.png)<br><sub>alucard</sub> | [![autumn](assets/autumn.png)](assets/showcase/autumn.png)<br><sub>autumn</sub> |
| [![ayu_dark](assets/ayu_dark.png)](assets/showcase/ayu_dark.png)<br><sub>ayu_dark</sub> | [![ayu_light](assets/ayu_light.png)](assets/showcase/ayu_light.png)<br><sub>ayu_light</sub> | [![candy](assets/candy.png)](assets/showcase/candy.png)<br><sub>candy</sub> |
| [![catppuccin](assets/catppuccin.png)](assets/showcase/catppuccin.png)<br><sub>catppuccin</sub> | [![catppuccin_frappe](assets/catppuccin_frappe.png)](assets/showcase/catppuccin_frappe.png)<br><sub>catppuccin_frappe</sub> | [![catppuccin_latte](assets/catppuccin_latte.png)](assets/showcase/catppuccin_latte.png)<br><sub>catppuccin_latte</sub> |
| [![cga](assets/cga.png)](assets/showcase/cga.png)<br><sub>cga</sub> | [![chalk](assets/chalk.png)](assets/showcase/chalk.png)<br><sub>chalk</sub> | [![cobalt](assets/cobalt.png)](assets/showcase/cobalt.png)<br><sub>cobalt</sub> |
| [![colorblind_dark](assets/colorblind_dark.png)](assets/showcase/colorblind_dark.png)<br><sub>colorblind_dark</sub> | [![colorblind_light](assets/colorblind_light.png)](assets/showcase/colorblind_light.png)<br><sub>colorblind_light</sub> | [![copper](assets/copper.png)](assets/showcase/copper.png)<br><sub>copper</sub> |
| [![coral](assets/coral.png)](assets/showcase/coral.png)<br><sub>coral</sub> | [![cyberpunk](assets/cyberpunk.png)](assets/showcase/cyberpunk.png)<br><sub>cyberpunk</sub> | [![dark](assets/dark.png)](assets/showcase/dark.png)<br><sub>dark</sub> |
| [![dayfox](assets/dayfox.png)](assets/showcase/dayfox.png)<br><sub>dayfox</sub> | [![dracula](assets/dracula.png)](assets/showcase/dracula.png)<br><sub>dracula</sub> | [![eink](assets/eink.png)](assets/showcase/eink.png)<br><sub>eink</sub> |
| [![eink_warm](assets/eink_warm.png)](assets/showcase/eink_warm.png)<br><sub>eink_warm</sub> | [![ember](assets/ember.png)](assets/showcase/ember.png)<br><sub>ember</sub> | [![everforest](assets/everforest.png)](assets/showcase/everforest.png)<br><sub>everforest</sub> |
| [![everforest_light](assets/everforest_light.png)](assets/showcase/everforest_light.png)<br><sub>everforest_light</sub> | [![fjord](assets/fjord.png)](assets/showcase/fjord.png)<br><sub>fjord</sub> | [![flexoki_dark](assets/flexoki_dark.png)](assets/showcase/flexoki_dark.png)<br><sub>flexoki_dark</sub> |
| [![flexoki_light](assets/flexoki_light.png)](assets/showcase/flexoki_light.png)<br><sub>flexoki_light</sub> | [![forest](assets/forest.png)](assets/showcase/forest.png)<br><sub>forest</sub> | [![gameboy](assets/gameboy.png)](assets/showcase/gameboy.png)<br><sub>gameboy</sub> |
| [![github_dark](assets/github_dark.png)](assets/showcase/github_dark.png)<br><sub>github_dark</sub> | [![github_light](assets/github_light.png)](assets/showcase/github_light.png)<br><sub>github_light</sub> | [![gold](assets/gold.png)](assets/showcase/gold.png)<br><sub>gold</sub> |
| [![gotham](assets/gotham.png)](assets/showcase/gotham.png)<br><sub>gotham</sub> | [![gruvbox](assets/gruvbox.png)](assets/showcase/gruvbox.png)<br><sub>gruvbox</sub> | [![gruvbox_light](assets/gruvbox_light.png)](assets/showcase/gruvbox_light.png)<br><sub>gruvbox_light</sub> |
| [![high_contrast](assets/high_contrast.png)](assets/showcase/high_contrast.png)<br><sub>high_contrast</sub> | [![horizon](assets/horizon.png)](assets/showcase/horizon.png)<br><sub>horizon</sub> | [![ice](assets/ice.png)](assets/showcase/ice.png)<br><sub>ice</sub> |
| [![kanagawa](assets/kanagawa.png)](assets/showcase/kanagawa.png)<br><sub>kanagawa</sub> | [![kanagawa_lotus](assets/kanagawa_lotus.png)](assets/showcase/kanagawa_lotus.png)<br><sub>kanagawa_lotus</sub> | [![lagoon](assets/lagoon.png)](assets/showcase/lagoon.png)<br><sub>lagoon</sub> |
| [![lavender](assets/lavender.png)](assets/showcase/lavender.png)<br><sub>lavender</sub> | [![light](assets/light.png)](assets/showcase/light.png)<br><sub>light</sub> | [![lilac](assets/lilac.png)](assets/showcase/lilac.png)<br><sub>lilac</sub> |
| [![material](assets/material.png)](assets/showcase/material.png)<br><sub>material</sub> | [![matrix](assets/matrix.png)](assets/showcase/matrix.png)<br><sub>matrix</sub> | [![mellow](assets/mellow.png)](assets/showcase/mellow.png)<br><sub>mellow</sub> |
| [![midnight](assets/midnight.png)](assets/showcase/midnight.png)<br><sub>midnight</sub> | [![mint](assets/mint.png)](assets/showcase/mint.png)<br><sub>mint</sub> | [![modus_operandi](assets/modus_operandi.png)](assets/showcase/modus_operandi.png)<br><sub>modus_operandi</sub> |
| [![modus_vivendi](assets/modus_vivendi.png)](assets/showcase/modus_vivendi.png)<br><sub>modus_vivendi</sub> | [![monokai](assets/monokai.png)](assets/showcase/monokai.png)<br><sub>monokai</sub> | [![morning_mist](assets/morning_mist.png)](assets/showcase/morning_mist.png)<br><sub>morning_mist</sub> |
| [![morning_sun](assets/morning_sun.png)](assets/showcase/morning_sun.png)<br><sub>morning_sun</sub> | [![moss](assets/moss.png)](assets/showcase/moss.png)<br><sub>moss</sub> | [![navy](assets/navy.png)](assets/showcase/navy.png)<br><sub>navy</sub> |
| [![neon](assets/neon.png)](assets/showcase/neon.png)<br><sub>neon</sub> | [![night](assets/night.png)](assets/showcase/night.png)<br><sub>night</sub> | [![nightfox](assets/nightfox.png)](assets/showcase/nightfox.png)<br><sub>nightfox</sub> |
| [![nord](assets/nord.png)](assets/showcase/nord.png)<br><sub>nord</sub> | [![ocean](assets/ocean.png)](assets/showcase/ocean.png)<br><sub>ocean</sub> | [![olive](assets/olive.png)](assets/showcase/olive.png)<br><sub>olive</sub> |
| [![onedark](assets/onedark.png)](assets/showcase/onedark.png)<br><sub>onedark</sub> | [![oxocarbon](assets/oxocarbon.png)](assets/showcase/oxocarbon.png)<br><sub>oxocarbon</sub> | [![palenight](assets/palenight.png)](assets/showcase/palenight.png)<br><sub>palenight</sub> |
| [![paper](assets/paper.png)](assets/showcase/paper.png)<br><sub>paper</sub> | [![plum](assets/plum.png)](assets/showcase/plum.png)<br><sub>plum</sub> | [![retro](assets/retro.png)](assets/showcase/retro.png)<br><sub>retro</sub> |
| [![rose_pine](assets/rose_pine.png)](assets/showcase/rose_pine.png)<br><sub>rose_pine</sub> | [![rose_pine_dawn](assets/rose_pine_dawn.png)](assets/showcase/rose_pine_dawn.png)<br><sub>rose_pine_dawn</sub> | [![sakura](assets/sakura.png)](assets/showcase/sakura.png)<br><sub>sakura</sub> |
| [![sand](assets/sand.png)](assets/showcase/sand.png)<br><sub>sand</sub> | [![selenized_dark](assets/selenized_dark.png)](assets/showcase/selenized_dark.png)<br><sub>selenized_dark</sub> | [![slate](assets/slate.png)](assets/showcase/slate.png)<br><sub>slate</sub> |
| [![solarized](assets/solarized.png)](assets/showcase/solarized.png)<br><sub>solarized</sub> | [![solarized_light](assets/solarized_light.png)](assets/showcase/solarized_light.png)<br><sub>solarized_light</sub> | [![steam_green](assets/steam_green.png)](assets/showcase/steam_green.png)<br><sub>steam_green</sub> |
| [![sunset](assets/sunset.png)](assets/showcase/sunset.png)<br><sub>sunset</sub> | [![synthwave](assets/synthwave.png)](assets/showcase/synthwave.png)<br><sub>synthwave</sub> | [![teal](assets/teal.png)](assets/showcase/teal.png)<br><sub>teal</sub> |
| [![terminal](assets/terminal.png)](assets/showcase/terminal.png)<br><sub>terminal</sub> | [![tokyo_night](assets/tokyo_night.png)](assets/showcase/tokyo_night.png)<br><sub>tokyo_night</sub> | [![tokyo_night_day](assets/tokyo_night_day.png)](assets/showcase/tokyo_night_day.png)<br><sub>tokyo_night_day</sub> |
| [![tokyo_storm](assets/tokyo_storm.png)](assets/showcase/tokyo_storm.png)<br><sub>tokyo_storm</sub> | [![vapor](assets/vapor.png)](assets/showcase/vapor.png)<br><sub>vapor</sub> | [![virtualboy](assets/virtualboy.png)](assets/showcase/virtualboy.png)<br><sub>virtualboy</sub> |
| [![wine](assets/wine.png)](assets/showcase/wine.png)<br><sub>wine</sub> | [![zenburn](assets/zenburn.png)](assets/showcase/zenburn.png)<br><sub>zenburn</sub> | [![zx_spectrum](assets/zx_spectrum.png)](assets/showcase/zx_spectrum.png)<br><sub>zx_spectrum</sub> |

## Troubleshooting

- **Input still reaches the game with `grab = true`.** `EVIOCGRAB` covers one evdev node. A program reading `/dev/input/jsX` (joydev) or a sibling `event*` node of the same pad (an emulator, ES-DE, Moonlight) is not affected. Check its open files (`ls -la /proc/<pid>/fd | grep input`), then turn joydev off in that program (`SDL_JOYSTICK_LINUX_CLASSIC=0`) or point `device` at one event node.
- **The keyboard appears behind the game window.** Run the game in windowed or borderless mode.
- **Letters ignore Caps Lock on Sway.** See the Sway note under [Controls](#controls).

## X11

Works on any EWMH-compliant window manager. The keyboard renders always-on-top without stealing focus from the active window.

**Fullscreen games (Bottles/Wine):** The keyboard does not minimize fullscreen games. The keyboard detects fullscreen windows and positions at the screen edge, ignoring panel and taskbar offsets. On hide, the pointer is returned to the game window center to restore input focus.

## Wayland

Uses wlr-layer-shell for a native overlay, with no compositor rules.

**Supported compositors:**
- **wlroots-based** (Sway, wayfire, river, labwc, dwl): native
- **Hyprland**: native
- **KDE Plasma 6**: native (via Layer Shell Qt)
- **COSMIC (Pop!_OS)**: native (via Smithay)
- **GNOME (Mutter)**: through XWayland. Mutter has no layer-shell, so the keyboard runs as an X11 overlay window under XWayland: bottom or top center, on top, never takes focus, opacity works. Without XWayland it falls back to a normal window that GNOME places itself. Tested on Fedora 45 (GNOME 51).

**Limits:**
- Accents are typed as text in an X11 session, on Sway, labwc, niri and other compositors with the virtual keyboard protocol, and on KDE Plasma 6.8 or later with libei 1.6 or later. Everywhere else they go out as Ctrl+Shift+U codes, which some apps show as `00e9`. That includes X11 apps on Plasma, and X11 with an input method such as IBus or Fcitx. `gamepad-osk --verbose` logs which way each accent went. If accents get lost, set `accents = codes` under `[keys]`. Hyprland can drop them without a message when a `permission` rule denies keyboards.
- On GNOME, some apps get accents as codes (`00e9` for é) until you run `gamepad-osk --setup --install` without sudo in a terminal on the GNOME desktop, then log out and in. This works with US, US international and German layouts. Layouts with other keys for the digits or U, such as French or Russian, still get wrong characters, and on French a few apps that worked before stop working. It does not help input methods such as Japanese or Chinese. It writes `~/.config/environment.d/90-gamepad-osk.conf`, which makes Ctrl+Shift+U start a character code, so apps lose it as a shortcut. To undo it, delete the file and restart the computer.
- Pointer warp on hide is not available (Wayland does not allow clients to move the cursor). If you move the mouse to another monitor with the right stick, move it back before hiding.
- Set `panel_avoid = false` to position at the screen edge regardless of panels.

**Opacity:** `opacity` works on layer-shell compositors. When the compositor supports `wp_alpha_modifier_v1`, it blends the keyboard. On others the keyboard draws itself see-through. The default is 0.95, so the keyboard is slightly see-through unless you set `opacity = 1.0`. Values under 0.2 are raised to 0.2.

## License

MIT

PromptFont by Shinmera (Yukari Hafner), available at https://shinmera.com/promptfont
