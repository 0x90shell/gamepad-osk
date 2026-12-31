# gamepad-osk

An on-screen keyboard and mouse for Linux, built for controllers. It's for couch gaming setups where there's no keyboard within reach. It doesn't need Steam.

Works across distros and desktops, on X11 and Wayland.

![The keyboard in the Matrix theme](assets/matrix-hero.png)

- **Keyboard and mouse together:** type with the left stick, move the pointer with the right stick, and click with the bumpers.
- **Mouse mode:** hold B and the whole controller is a mouse, with scroll wheel, middle click, back and forward.
- **Set up from the couch:** change the settings with your controller. Niche options live in a [config file](docs/configuration.md).
- **Your controller's buttons on the keys:** Xbox, PlayStation, Nintendo and 8BitDo icons.
- **90 [themes](docs/themes.md)**, plus a theme maker you use with the controller.
- **Show or hide it with a button combo** that you choose. No extra tools needed.
- **Made for gaming:** your controller's presses don't reach the game while you type.
- **More than letters:** accents, media keys, F1 to F11, and shortcuts like Undo and Alt+Tab.
- **US, UK, German and French** layouts.
- **Blocks risky combos** like Ctrl+Alt+F2 that could strand you on the couch.

Everything is covered in the [docs](#help), `gamepad-osk --help` and `man gamepad-osk`.

**Mouse mode** shrinks the keyboard to one line:

![The mouse mode line, listing what each button does](assets/mouse-mode.png)

**Settings**, with a live preview:

<img src="assets/settings.png" alt="The settings window" width="460">

## Install

**Arch:** `yay -S gamepad-osk-bin`, or `gamepad-osk-git` to build the latest source.

**Other distros:** install SDL3, SDL3_ttf, wayland and libX11, download the x86_64 binary from the [releases page](https://github.com/0x90shell/gamepad-osk/releases), then:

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
