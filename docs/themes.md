# Themes and key style

Set the theme with the Theme key, the settings window, `--theme` or the config. The [gallery](#gallery) shows the 90 that come with it. You can also [make your own](#your-own-theme).

## Key style

```ini
[theme]
key_style = square   # or rounded
key_shadow = true    # false for flat keys
key_hints = pad      # the button hints on Backspace, Space, Enter, Shift and Caps
legend = true        # lines under the keys saying what the other buttons do
```

`key_hints` is one of:

- `pad`: your pad's own icons, in one color
- `pad_color`: the same, with the face buttons in the pad's colors
- `generic`: plain icons that show only the button's place
- `text`: button names
- `off`: nothing on the keys

![Each key_hints mode on an Xbox pad and a PlayStation pad](../assets/pad-looks.png)

The legend is the line under the keys. It names the buttons that the keys don't show, such as the mouse clicks and mouse mode. With `key_hints = off` it uses your pad's icons and lists every button. `legend = false` removes it and makes the keyboard a little shorter.

If your pad gets the generic icons, set `controller` in `[gamepad]`. Without [Promptfont](install.md#promptfont), every icon mode shows names.

## Your own theme

Open the settings window and go to the Colors page. Pick the theme to start from and a part of the keyboard. Choose a color with Pick a Color, then adjust its hue, saturation and lightness if you like. Hold X for small steps. The preview below shows the change.

Built-in themes never change. Your first change to one makes a copy in a custom slot, and Save keeps it. There are five slots. When all are used, delete a theme to make room. Your themes come first in the theme list, with the theme they started from: Custom 1 (from Nord). Custom Slot goes straight to one of them, or picks the empty slot for your next one. Reset Part undoes one part, and Delete Theme removes a theme you made.

A line under the rows tells you when something gets hard to see. You can save it anyway, unless the text or the cursor is so close to the keys that you couldn't type. Fix Contrast makes those parts lighter or darker. It never changes the keys or the background, so it can't help when no color stands out from both.

Each theme is a small file in the `themes` folder beside your config, usually `~/.config/gamepad-osk/themes/custom_1.theme`:

```ini
base = nord          # the built-in theme it starts from
keys = #2b2440       # the parts you changed
cursor = #ffcc00
```

The parts are `background`, `keys`, `special_keys`, `borders`, `text`, `small_text`, `cursor`, `shift_on`, `blink`, `icons` and `shadow`. You can write such a file by hand or share it. Files with other names don't use up a slot. If you change a theme in the settings window and its file changes too, Save asks which one to keep. Saving a theme you changed drops any comments in its file. Configs in the same folder share their themes. To rename a theme, rename the file (use `a-z`, `0-9` and `_`) and pick it again. `gamepad-osk --setup` lists any mistakes in these files, and themes with text or a cursor you can't see. The settings window uses the default theme in place of one of those, so you can always pick another.

## Gallery

Click an image to see the theme with rounded keys, without a shadow, and with the accent popup open.

| | | |
|:---:|:---:|:---:|
| [![acme](../assets/acme.png)](../assets/showcase/acme.png)<br><sub>acme</sub> | [![alucard](../assets/alucard.png)](../assets/showcase/alucard.png)<br><sub>alucard</sub> | [![autumn](../assets/autumn.png)](../assets/showcase/autumn.png)<br><sub>autumn</sub> |
| [![ayu_dark](../assets/ayu_dark.png)](../assets/showcase/ayu_dark.png)<br><sub>ayu_dark</sub> | [![ayu_light](../assets/ayu_light.png)](../assets/showcase/ayu_light.png)<br><sub>ayu_light</sub> | [![candy](../assets/candy.png)](../assets/showcase/candy.png)<br><sub>candy</sub> |
| [![catppuccin](../assets/catppuccin.png)](../assets/showcase/catppuccin.png)<br><sub>catppuccin</sub> | [![catppuccin_frappe](../assets/catppuccin_frappe.png)](../assets/showcase/catppuccin_frappe.png)<br><sub>catppuccin_frappe</sub> | [![catppuccin_latte](../assets/catppuccin_latte.png)](../assets/showcase/catppuccin_latte.png)<br><sub>catppuccin_latte</sub> |
| [![cga](../assets/cga.png)](../assets/showcase/cga.png)<br><sub>cga</sub> | [![chalk](../assets/chalk.png)](../assets/showcase/chalk.png)<br><sub>chalk</sub> | [![cobalt](../assets/cobalt.png)](../assets/showcase/cobalt.png)<br><sub>cobalt</sub> |
| [![colorblind_dark](../assets/colorblind_dark.png)](../assets/showcase/colorblind_dark.png)<br><sub>colorblind_dark</sub> | [![colorblind_light](../assets/colorblind_light.png)](../assets/showcase/colorblind_light.png)<br><sub>colorblind_light</sub> | [![copper](../assets/copper.png)](../assets/showcase/copper.png)<br><sub>copper</sub> |
| [![coral](../assets/coral.png)](../assets/showcase/coral.png)<br><sub>coral</sub> | [![cyberpunk](../assets/cyberpunk.png)](../assets/showcase/cyberpunk.png)<br><sub>cyberpunk</sub> | [![dark](../assets/dark.png)](../assets/showcase/dark.png)<br><sub>dark</sub> |
| [![dayfox](../assets/dayfox.png)](../assets/showcase/dayfox.png)<br><sub>dayfox</sub> | [![dracula](../assets/dracula.png)](../assets/showcase/dracula.png)<br><sub>dracula</sub> | [![eink](../assets/eink.png)](../assets/showcase/eink.png)<br><sub>eink</sub> |
| [![eink_warm](../assets/eink_warm.png)](../assets/showcase/eink_warm.png)<br><sub>eink_warm</sub> | [![ember](../assets/ember.png)](../assets/showcase/ember.png)<br><sub>ember</sub> | [![everforest](../assets/everforest.png)](../assets/showcase/everforest.png)<br><sub>everforest</sub> |
| [![everforest_light](../assets/everforest_light.png)](../assets/showcase/everforest_light.png)<br><sub>everforest_light</sub> | [![fjord](../assets/fjord.png)](../assets/showcase/fjord.png)<br><sub>fjord</sub> | [![flexoki_dark](../assets/flexoki_dark.png)](../assets/showcase/flexoki_dark.png)<br><sub>flexoki_dark</sub> |
| [![flexoki_light](../assets/flexoki_light.png)](../assets/showcase/flexoki_light.png)<br><sub>flexoki_light</sub> | [![forest](../assets/forest.png)](../assets/showcase/forest.png)<br><sub>forest</sub> | [![gameboy](../assets/gameboy.png)](../assets/showcase/gameboy.png)<br><sub>gameboy</sub> |
| [![github_dark](../assets/github_dark.png)](../assets/showcase/github_dark.png)<br><sub>github_dark</sub> | [![github_light](../assets/github_light.png)](../assets/showcase/github_light.png)<br><sub>github_light</sub> | [![gold](../assets/gold.png)](../assets/showcase/gold.png)<br><sub>gold</sub> |
| [![gotham](../assets/gotham.png)](../assets/showcase/gotham.png)<br><sub>gotham</sub> | [![gruvbox](../assets/gruvbox.png)](../assets/showcase/gruvbox.png)<br><sub>gruvbox</sub> | [![gruvbox_light](../assets/gruvbox_light.png)](../assets/showcase/gruvbox_light.png)<br><sub>gruvbox_light</sub> |
| [![high_contrast](../assets/high_contrast.png)](../assets/showcase/high_contrast.png)<br><sub>high_contrast</sub> | [![horizon](../assets/horizon.png)](../assets/showcase/horizon.png)<br><sub>horizon</sub> | [![ice](../assets/ice.png)](../assets/showcase/ice.png)<br><sub>ice</sub> |
| [![kanagawa](../assets/kanagawa.png)](../assets/showcase/kanagawa.png)<br><sub>kanagawa</sub> | [![kanagawa_lotus](../assets/kanagawa_lotus.png)](../assets/showcase/kanagawa_lotus.png)<br><sub>kanagawa_lotus</sub> | [![lagoon](../assets/lagoon.png)](../assets/showcase/lagoon.png)<br><sub>lagoon</sub> |
| [![lavender](../assets/lavender.png)](../assets/showcase/lavender.png)<br><sub>lavender</sub> | [![light](../assets/light.png)](../assets/showcase/light.png)<br><sub>light</sub> | [![lilac](../assets/lilac.png)](../assets/showcase/lilac.png)<br><sub>lilac</sub> |
| [![material](../assets/material.png)](../assets/showcase/material.png)<br><sub>material</sub> | [![matrix](../assets/matrix.png)](../assets/showcase/matrix.png)<br><sub>matrix</sub> | [![mellow](../assets/mellow.png)](../assets/showcase/mellow.png)<br><sub>mellow</sub> |
| [![midnight](../assets/midnight.png)](../assets/showcase/midnight.png)<br><sub>midnight</sub> | [![mint](../assets/mint.png)](../assets/showcase/mint.png)<br><sub>mint</sub> | [![modus_operandi](../assets/modus_operandi.png)](../assets/showcase/modus_operandi.png)<br><sub>modus_operandi</sub> |
| [![modus_vivendi](../assets/modus_vivendi.png)](../assets/showcase/modus_vivendi.png)<br><sub>modus_vivendi</sub> | [![monokai](../assets/monokai.png)](../assets/showcase/monokai.png)<br><sub>monokai</sub> | [![morning_mist](../assets/morning_mist.png)](../assets/showcase/morning_mist.png)<br><sub>morning_mist</sub> |
| [![morning_sun](../assets/morning_sun.png)](../assets/showcase/morning_sun.png)<br><sub>morning_sun</sub> | [![moss](../assets/moss.png)](../assets/showcase/moss.png)<br><sub>moss</sub> | [![navy](../assets/navy.png)](../assets/showcase/navy.png)<br><sub>navy</sub> |
| [![neon](../assets/neon.png)](../assets/showcase/neon.png)<br><sub>neon</sub> | [![night](../assets/night.png)](../assets/showcase/night.png)<br><sub>night</sub> | [![nightfox](../assets/nightfox.png)](../assets/showcase/nightfox.png)<br><sub>nightfox</sub> |
| [![nord](../assets/nord.png)](../assets/showcase/nord.png)<br><sub>nord</sub> | [![ocean](../assets/ocean.png)](../assets/showcase/ocean.png)<br><sub>ocean</sub> | [![olive](../assets/olive.png)](../assets/showcase/olive.png)<br><sub>olive</sub> |
| [![onedark](../assets/onedark.png)](../assets/showcase/onedark.png)<br><sub>onedark</sub> | [![oxocarbon](../assets/oxocarbon.png)](../assets/showcase/oxocarbon.png)<br><sub>oxocarbon</sub> | [![palenight](../assets/palenight.png)](../assets/showcase/palenight.png)<br><sub>palenight</sub> |
| [![paper](../assets/paper.png)](../assets/showcase/paper.png)<br><sub>paper</sub> | [![plum](../assets/plum.png)](../assets/showcase/plum.png)<br><sub>plum</sub> | [![retro](../assets/retro.png)](../assets/showcase/retro.png)<br><sub>retro</sub> |
| [![rose_pine](../assets/rose_pine.png)](../assets/showcase/rose_pine.png)<br><sub>rose_pine</sub> | [![rose_pine_dawn](../assets/rose_pine_dawn.png)](../assets/showcase/rose_pine_dawn.png)<br><sub>rose_pine_dawn</sub> | [![sakura](../assets/sakura.png)](../assets/showcase/sakura.png)<br><sub>sakura</sub> |
| [![sand](../assets/sand.png)](../assets/showcase/sand.png)<br><sub>sand</sub> | [![selenized_dark](../assets/selenized_dark.png)](../assets/showcase/selenized_dark.png)<br><sub>selenized_dark</sub> | [![slate](../assets/slate.png)](../assets/showcase/slate.png)<br><sub>slate</sub> |
| [![solarized](../assets/solarized.png)](../assets/showcase/solarized.png)<br><sub>solarized</sub> | [![solarized_light](../assets/solarized_light.png)](../assets/showcase/solarized_light.png)<br><sub>solarized_light</sub> | [![steam_green](../assets/steam_green.png)](../assets/showcase/steam_green.png)<br><sub>steam_green</sub> |
| [![sunset](../assets/sunset.png)](../assets/showcase/sunset.png)<br><sub>sunset</sub> | [![synthwave](../assets/synthwave.png)](../assets/showcase/synthwave.png)<br><sub>synthwave</sub> | [![teal](../assets/teal.png)](../assets/showcase/teal.png)<br><sub>teal</sub> |
| [![terminal](../assets/terminal.png)](../assets/showcase/terminal.png)<br><sub>terminal</sub> | [![tokyo_night](../assets/tokyo_night.png)](../assets/showcase/tokyo_night.png)<br><sub>tokyo_night</sub> | [![tokyo_night_day](../assets/tokyo_night_day.png)](../assets/showcase/tokyo_night_day.png)<br><sub>tokyo_night_day</sub> |
| [![tokyo_storm](../assets/tokyo_storm.png)](../assets/showcase/tokyo_storm.png)<br><sub>tokyo_storm</sub> | [![vapor](../assets/vapor.png)](../assets/showcase/vapor.png)<br><sub>vapor</sub> | [![virtualboy](../assets/virtualboy.png)](../assets/showcase/virtualboy.png)<br><sub>virtualboy</sub> |
| [![wine](../assets/wine.png)](../assets/showcase/wine.png)<br><sub>wine</sub> | [![zenburn](../assets/zenburn.png)](../assets/showcase/zenburn.png)<br><sub>zenburn</sub> | [![zx_spectrum](../assets/zx_spectrum.png)](../assets/showcase/zx_spectrum.png)<br><sub>zx_spectrum</sub> |
