# Desktops and troubleshooting

| Desktop | How it runs |
|---|---|
| X11, any EWMH window manager | Always on top, without taking focus |
| Sway, Wayfire, river, labwc, dwl, niri, Hyprland, COSMIC, KDE Plasma 6 | Native Wayland overlay (wlr-layer-shell) |
| GNOME on Wayland | Overlay through XWayland. Without XWayland, a normal window that GNOME places |

## Troubleshooting

- **The pad does nothing, or no keys arrive.** Run `gamepad-osk --setup`. See [Device access](install.md#device-access).
- **Input still reaches the game with `grab = true`.** The grab covers one event device. The game may read `/dev/input/jsX` or another `event*` device of the same pad. Start that program with `SDL_JOYSTICK_LINUX_CLASSIC=0` in its environment, or set `device` to the event device it reads.
- **The keyboard is behind the game.** Run the game windowed or borderless.
- **There is a gap between the keyboard and the screen edge.** On Wayland, set `panel_avoid = false`. Also check `margin`.
- **Letters ignore Caps Lock on Sway.** See [Caps Lock](controls.md#caps-lock-on-a-physical-keyboard).
- **The pointer is on the wrong monitor after hiding.** On X11 it goes back to the game. Wayland does not allow that, so move it back before you hide.
- **The keyboard is see-through.** The default `opacity` is 0.95. Set it to 1.0.

## Accents

Accents are typed as text on:

- X11
- Sway, labwc, niri and other compositors with the virtual keyboard protocol
- KDE Plasma 6.8 or later, with libei 1.6 or later

Elsewhere they are sent as Ctrl+Shift+U codes, which some apps show as `00e9` instead of é. That includes X11 apps on Plasma, and X11 with an input method such as IBus or Fcitx.

If accents get lost, set `accents = codes` under `[keys]`. On Hyprland, a `permission` rule that denies keyboards can drop them. `gamepad-osk --verbose` logs how each accent was sent.

## GNOME accents

GNOME needs a setting for the codes to work in every app. In a terminal on the GNOME desktop, run this without sudo, then log out and in:

```bash
gamepad-osk --setup --install
```

- It works with US, US international and German layouts.
- Layouts that move the digits or U, such as French or Russian, still get wrong characters. On French, a few apps that worked before stop working.
- It does not help input methods such as Japanese or Chinese.
- Apps can no longer use Ctrl+Shift+U as a shortcut.

To undo it, delete `~/.config/environment.d/90-gamepad-osk.conf` and restart the computer.
