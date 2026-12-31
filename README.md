# gamepad-osk

A controller-driven on-screen keyboard and mouse for Linux couch gaming, no Steam needed. Works across distros and desktops, on X11 and Wayland.

![The keyboard in the Matrix theme](assets/matrix-hero.png)

- Type, move the pointer and click, all [without switching modes](docs/controls.md).
- [Mouse mode](docs/controls.md#mouse-mode) turns the whole controller into a mouse, with scroll wheel, middle click, back and forward.
- Change the [settings](docs/configuration.md#settings-window) from the couch with your controller. Advanced options live in a [config file](config.example).
- Your controller's presses [don't reach the game](docs/controls.md#games-and-other-pad-readers) while you type.
- Xbox, PlayStation, Nintendo and 8BitDo [button icons](docs/themes.md#key-style) on the keys, and a [legend](docs/themes.md#key-style) for the rest.
- 90 themes, all [pictured in the gallery](docs/themes.md#gallery), plus a [theme maker](docs/themes.md#your-own-theme) you use with the controller.
- [Show or hide it](docs/controls.md#show-and-hide) with a button combo you choose.
- [Accents](docs/desktops.md#accents), media keys, F1 to F11, and shortcuts like Undo and Alt+Tab.
- US, UK, German and French [layouts](docs/controls.md#ctrl-alt-and-super).
- [Blocks risky combos](docs/controls.md#ctrl-alt-and-super) like Ctrl+Alt+F2 that could strand you on the couch.

Everything is covered in the [docs](#help), `gamepad-osk --help` and `man gamepad-osk`.

**Mouse mode** shrinks the keyboard to one line:

![The mouse mode line, listing what each button does](assets/mouse-mode.png)

**Settings**, with a live preview:

<img src="assets/settings.png" alt="The settings window" width="460">

## Install

**Arch:** `yay -S gamepad-osk-bin`, or `gamepad-osk-git` to build the latest source.

**Other distros:** install SDL3, SDL3_ttf, wayland and libX11, download the x86_64 binary and `gamepad-osk.1` (the man page) from the [releases page](https://github.com/0x90shell/gamepad-osk/releases), then:

```bash
sudo install -Dm755 gamepad-osk /usr/local/bin/gamepad-osk
sudo install -Dm644 gamepad-osk.1 /usr/local/share/man/man1/gamepad-osk.1
sudo /usr/local/bin/gamepad-osk --setup --install
```

Restart the computer after the first install. On most systems, typing works only then.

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
