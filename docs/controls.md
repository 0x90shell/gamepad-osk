# Controls

These are the defaults. Change the buttons in the settings window or under `[gamepad.buttons]` in the [config](configuration.md).

| Input | Action |
|-------|--------|
| Left stick / D-pad | Choose a key |
| Right stick | Move the mouse |
| A | Press the key (hold to repeat) |
| B | Tap: close, or cancel the accent popup. Hold: [mouse mode](#mouse-mode) |
| X | Backspace (hold to repeat) |
| Y | Space (hold to repeat) |
| RT | Enter (hold to repeat) |
| LT (hold) | Shift |
| L3 (nav stick click) | Caps Lock, letters only |
| RB or R3 (mouse stick click) | Left click (hold to drag) |
| LB | Right click |
| Start | Move the keyboard to the top or bottom |
| LT + hold A on a vowel, N, C or S | Accents: left/right to choose, release A to type |
| LT + the ↑/↓ key | Mouse speed, saved to the config. With the mouse off: Shift+Up/Down |
| LT + the ←/→ key | Select text (with Ctrl: by word) |
| Theme key | Tap: next theme (with LT: previous). Hold: settings window |
| [Toggle combo](#show-and-hide) | Show or hide |

A hold on B or the Theme key takes 2 seconds. `mode_hold_ms` can make it longer, up to 5000. If you let go early, nothing happens, unless it was a tap: under half a second on B, under a quarter second on Theme.

The top row holds shortcuts. With LT they become F1 to F11, and Paste becomes Copy.

## Ctrl, Alt and Super

Press one or more, then the key: Ctrl+Alt+T, Ctrl+Shift+Left, Alt+F4. The next key uses them up. Shortcut keys such as Undo and Copy ignore them. Hold A on Super to send Super alone.

These are blocked, because from the couch you'd have no way back. The status bar says "Blocked Risky Combo".

- Ctrl+Alt+F1 to F12: switches to a text console, where this keyboard can't appear.
- Ctrl+Alt+Esc: on KDE, the next click kills the window it lands on.
- Ctrl+Alt+Backspace: can end the whole X session.

The labels are US. Key Layout in the settings window changes them to UK, German or French (`layout = gb`, `de` or `fr`). Set your desktop to the same layout. These three have an AltGr key, for the symbols at the bottom left of the keys, such as €. As on a real keyboard, the German ^, ´ and \` and the French ^ and ¨ wait for the next letter: press Space after one to type it alone.

Undo, Redo, Cut, Select All, Copy and Paste also work with other desktop layouts. If you switch between layouts that have a letter in different places, this works on X11 and KDE Plasma. Other Wayland desktops don't say which layout is in use, so there that shortcut presses the US key, or the one for the layout you set.

## Mouse mode

Hold B and the keyboard shrinks to one line of hints at the screen edge. The legend under the keys shows this too, or the bar above them with the legend off. A clock after a button in any hint means hold it.

| Input | In mouse mode |
|-------|---------------|
| Mouse stick | Move the pointer |
| Nav stick | Scroll, all four directions |
| A, RB or mouse stick click | Left click (hold to drag) |
| X or LB | Right click |
| Nav stick click | Middle click |
| Y | Back |
| LT + Y | Forward |
| D-pad | Arrow keys |
| LT + up/down | Mouse speed |
| B | Tap or hold: back to the keyboard. From there, a tap closes it |

- Clicks pass through the line to the window under it, except on GNOME Wayland.
- If your config puts Enter, Shift, Close, Flip View or a click on A, X, Y or the nav stick click, that button keeps its action.
- `enabled = false` under `[mouse]` turns the mouse and mouse mode off. B then closes as soon as you press it.

## Show and hide

**With the pad:** set a combo of 2 to 4 buttons.

```ini
[gamepad]
toggle_combo = guide+a       # or select+start, etc.
combo_period_ms = 200        # how close together the presses must be
```

Buttons: `a`, `b`, `x`, `y`, `lb`, `rb`, `lt`, `rt`, `l3`, `r3`, `start`, `select`, `guide`, `up`, `down`, `left`, `right`. Avoid buttons that already do something, such as R3: the first one pressed still does its action.

**With a hotkey:** bind `gamepad-osk --toggle`. It starts the keyboard if it is not running.

**In the background:** `gamepad-osk --daemon` starts hidden, and B hides the keyboard instead of quitting. The systemd service runs it this way:

```bash
systemctl --user enable --now gamepad-osk
```

**With [evsieve](https://github.com/KarsMulder/evsieve):** run the daemon and add a hook.

```bash
evsieve \
  --input /dev/input/by-id/YOUR-PAD-event-joystick \
  --hook btn:select btn:start period=0.2 exec-shell="gamepad-osk --toggle"
```

## Games and other pad readers

While the keyboard shows, it grabs the pad, so the game does not see your button presses. Hiding it gives the pad back once you let go of the buttons (after 500 ms at most), so the game does not see the button or combo that hid it. `grab = false` turns this off.

Before it grabs, it waits up to 500 ms for you to let go of the combo, so other programs (Steam Input, AntiMicroX, evsieve) don't see a button stuck down.

## Caps Lock on a physical keyboard

gamepad-osk follows it, so letters come out as shown. It reads only the Caps Lock light, never keys. Turn Caps Lock off before you disable a keyboard.

On Sway, a keyboard with its own `input` block or `keyboard_grouping none` has its own Caps Lock. Set `follow_caps_lock = false` under `[keys]` there.
