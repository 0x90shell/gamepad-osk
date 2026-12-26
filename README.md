# gamepad-osk

An on-screen keyboard for Linux that you drive with a gamepad. Made for the couch and for Sunshine/Moonlight streaming. No Steam needed.

![gamepad-osk](assets/matrix-hero.png)

- Types into the focused app and never takes focus. Works on X11 and Wayland.
- Works with any evdev pad and reconnects when it drops.
- Moves the mouse too: hold B and the whole pad is a mouse.
- 90 themes, with your pad's own button icons on the keys.
- A settings window you can use with the pad.

## Install

**Arch:** `yay -S gamepad-osk-bin`, or `gamepad-osk-git` to build the latest source.

**Other distros:** install SDL3, SDL3_ttf, wayland and libX11 (SDL3 is in the repos from Ubuntu 25.04 and Debian 13), download the x86_64 binary from the [releases page](https://github.com/0x90shell/gamepad-osk/releases), then:

```bash
sudo install -Dm755 gamepad-osk /usr/local/bin/gamepad-osk
sudo /usr/local/bin/gamepad-osk --setup --install
```

[More on installing](docs/install.md): Bazzite, building from source, NixOS, button icons, device access.

**GNOME:** also run `gamepad-osk --setup --install` without sudo, then log out and in. Some apps get accents as codes without it. [Details and limits](docs/desktops.md#gnome-accents)

## Use

Run `gamepad-osk`, or turn on the service to have it ready from login: `systemctl --user enable --now gamepad-osk`.

| Input | Action |
|-------|--------|
| Left stick / D-pad | Choose a key |
| A | Press it |
| B | Tap: close. Hold: mouse mode |
| X / Y / RT | Backspace / Space / Enter |
| LT (hold) | Shift. With A held on a vowel, N, C or S: accents |
| Right stick, RB, LB | Mouse, left click, right click |
| Start | Move the keyboard to the top or bottom |
| Theme key on the keyboard | Tap: next theme. Hold: settings |

[All controls](docs/controls.md)

To show and hide the keyboard from the pad, set a combo in `~/.config/gamepad-osk/config`:

```ini
[gamepad]
toggle_combo = guide+a
```

Or bind `gamepad-osk --toggle` to a hotkey. `gamepad-osk --settings` opens the settings window, and [`config.example`](config.example) lists every option.

## Help

`gamepad-osk --setup` checks your install and says what is wrong. `gamepad-osk --help` lists the options.

- [Install](docs/install.md)
- [Controls, mouse mode, show and hide](docs/controls.md)
- [Configuration](docs/configuration.md)
- [Themes and key style](docs/themes.md)
- [Desktops and troubleshooting](docs/desktops.md)

## License

MIT

PromptFont by Shinmera (Yukari Hafner), available at https://shinmera.com/promptfont
