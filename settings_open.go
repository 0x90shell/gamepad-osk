package main

import (
	"log"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
)

// settingsLaunch is how the keyboard starts the settings window: its own
// process, which then holds the keyboard over IPC
type settingsLaunch struct {
	argv, env []string
}

// newSettingsLaunch is the command for self with the keyboard's --config,
// --device and --verbose, through setsid -f: the middle process exits at once, so the window
// is no child of a keyboard that later restarts in place. The keyboard's SDL
// variables stay out (the window chooses its own) and so does a hidden start.
func newSettingsLaunch(self, config, device, setsid string, verbose bool, env []string) settingsLaunch {
	var argv []string
	if setsid != "" {
		argv = append(argv, setsid, "-f")
	}
	argv = append(argv, self, "--settings")
	if config != "" {
		argv = append(argv, "--config", config)
	}
	if device != "" {
		argv = append(argv, "--device", device)
	}
	if verbose {
		argv = append(argv, "--verbose")
	}
	env = slices.DeleteFunc(slices.Clone(env), func(e string) bool {
		return strings.HasPrefix(e, "SDL_") || strings.HasPrefix(e, startHiddenEnv+"=")
	})
	return settingsLaunch{argv: argv, env: env}
}

// startSettings runs the launch; without setsid the window gets its own
// session here and a goroutine reaps it
func startSettings(l settingsLaunch) error {
	cmd := exec.Command(l.argv[0], l.argv[1:]...) //nolint:gosec,noctx // G204: our own binary and setsid; the window outlives us
	cmd.Env, cmd.Stdout, cmd.Stderr = l.env, os.Stderr, os.Stderr
	if l.argv[1] != "-f" {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// openSettings starts the settings window from the Theme key's hold
func (app *App) openSettings() {
	if app.settings == nil {
		log.Printf("Settings: cannot start the window: %v", app.restartErr)
		app.out().Flash("Settings Unavailable")
		return
	}
	run := app.startSettings
	if run == nil {
		run = startSettings
	}
	if err := run(*app.settings); err != nil {
		log.Printf("Settings: cannot start the window: %v", err)
		app.out().Flash("Settings Unavailable")
		return
	}
	Debugf("Settings: started %v", app.settings.argv)
	app.out().Flash("Opening Settings")
}
