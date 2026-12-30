# Configuration

Your config is `~/.config/gamepad-osk/config`, created on the first run. [`config.example`](../config.example) explains every option. Change it with the settings window or a text editor.

## Settings window

Open it with `gamepad-osk --settings`, or hold the Theme key. It works with the pad only. Like the keyboard it shows over everything, and other programs keep the keyboard focus.

| | Pad |
|---|---|
| Move | Stick or D-pad |
| Change the value | Left / right or A |
| Open a list (Theme, Part, Pick a Color) | A |
| Close, or leave a list without a change | B |
| Change page | LB / RB or Select |
| Fine slider steps | Hold X |
| Save | Start |
| Put this page back as saved (asks first) | Y |

- The hints along the bottom follow Button Hints, and show button names when it is off.
- If you put Type (`press`) on B, A and B trade places.
- If the pad drops out, connect it again to go on, or click the window (or run `gamepad-osk --toggle`) to close it. Closing it that way loses unsaved changes.
- Up on the top row goes to the bottom row, and down on the bottom row to the top. Holding the direction stops at the end.
- A value past a limit counts as the nearest one allowed: `opacity` 0.5 to 1, `padding` 0 to 20, `repeat_delay_ms` 200 to 2000.
- The Edge Gap slider (`margin`) stops at 200 pixels unless your config already has more. For more, edit the file.
- Saving writes only what you changed and restarts the running keyboard.
- On the Pad Test page, hold B or press LB and RB together to leave.
- If the file changed while the window was open, choose Keep Mine or Use File.
- Not in the window, so edit the file: `panel_avoid`, `unit_size`, `follow_caps_lock`, `device`, `grab`, `swap_xy`, `swap_ab`, `accents`, `combo_period_ms`, and any toggle combo beyond the four it offers.

## Which file is used

The first one found:

1. `--config` flag
2. `~/.config/gamepad-osk/config` (or `$XDG_CONFIG_HOME/gamepad-osk/config`)
3. `/etc/gamepad-osk/config`
4. `config` next to the binary

`gamepad-osk --help` shows the one in use. On the first run, your config starts as a copy of 3 or 4 if one exists.

With `--config`, the app uses only that file and the `themes` folder beside it. The file must exist. For a portable setup, keep a `config` next to the binary and run `./gamepad-osk -c config`.

## Editing the file

- Changes made on the keyboard, such as the theme, edit only their own line. Your comments stay.
- A bad value, unknown key or repeated key prints a warning, and the app starts with the default or the nearest allowed value. `gamepad-osk --setup` lists them all.
- To use one pad for a single run: `gamepad-osk --device /dev/input/eventX`.
- One button on two actions puts every button back to its default until you fix the line.

## Button names

`a`, `b`, `x` and `y` mean the bottom, right, left and top button, whatever your pad prints on them. You can also write:

- places: `south`, `east`, `west`, `north`
- PlayStation names: `cross`, `circle`, `square`, `triangle`, `l1`, `r1`, `l2`, `r2`, `share` or `create`, `options`

Some drivers report swapped buttons. The app fixes the known ones by itself. If yours are still wrong, set `swap_xy` or `swap_ab` to `true` or `false` under `[gamepad]`.

To confirm on the right, Nintendo style:

```ini
[gamepad.buttons]
press = b
close = a
```
