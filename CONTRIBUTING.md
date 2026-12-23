# Contributing

Bug reports, fixes and ideas are welcome. For anything bigger than a small fix, open an issue first so we can agree on the approach.

## Reporting a bug

Use the bug template. The most useful things to include:

- your controller (name, and USB or Bluetooth)
- your desktop and session (X11, Sway, KDE, GNOME, gamescope...)
- a log from `gamepad-osk --verbose`

## Building and testing

Install the build dependencies listed in [docs/install.md](docs/install.md#from-source), then:

```bash
go build -o gamepad-osk .
go test ./...
```

The tests run in a temp home and never touch your own config.

Run `gofmt -l .` and `go vet ./...` before sending a pull request.

## Pull requests

- Keep each pull request to one change.
- Add a test for new behavior or a fixed bug.
- If you change `config.example` or the Promptfont path, say so in the description: packagers depend on both.
- Commit messages: a short subject, then a sentence or two on why.
