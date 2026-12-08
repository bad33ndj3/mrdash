package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
)

const launchdLabel = "io.github.bad33ndj3.mrdash"

const plistTemplate = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key><array><string>%s</string><string>serve</string></array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>EnvironmentVariables</key><dict><key>PATH</key><string>%s</string></dict>
  <key>StandardOutPath</key><string>%s</string>
  <key>StandardErrorPath</key><string>%s</string>
</dict></plist>
`

const unitTemplate = `[Unit]
Description=mrdash, local MR review dashboard

[Service]
ExecStart=%s serve
Environment=PATH=%s
Restart=always
RestartSec=5

[Install]
WantedBy=default.target
`

// autostart installs (on) or removes (off) a per-user service that runs `mrdash serve` at login
// and restarts it when it stops. The binary may update itself in place (update.go).
func autostart(on bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	path := os.Getenv("PATH") // launchd/systemd start with a bare PATH; glab must be found
	switch runtime.GOOS {
	case "darwin":
		return autostartDarwin(on, home, exe, path)
	case "linux":
		return autostartLinux(on, home, exe, path)
	}
	return fmt.Errorf("autostart is not supported on %s", runtime.GOOS)
}

func autostartDarwin(on bool, home, exe, path string) error {
	plist := filepath.Join(home, "Library", "LaunchAgents", launchdLabel+".plist")
	domain := "gui/" + strconv.Itoa(os.Getuid())
	_ = exec.Command("launchctl", "bootout", domain+"/"+launchdLabel).Run() // fine when not loaded
	if !on {
		if err := os.Remove(plist); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		fmt.Println("autostart off")
		return nil
	}
	dir, err := stateDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	logFile := filepath.Join(dir, "serve.log")
	if err := os.MkdirAll(filepath.Dir(plist), 0o750); err != nil {
		return err
	}
	body := fmt.Sprintf(plistTemplate, launchdLabel, exe, path, logFile, logFile)
	err = os.WriteFile(plist, []byte(body), 0o600) // #nosec G703 -- path is under the user home
	if err != nil {
		return err
	}
	if out, err := exec.Command("launchctl", "bootstrap", domain, plist).CombinedOutput(); err != nil {
		return fmt.Errorf("launchctl bootstrap: %v: %s", err, out)
	}
	fmt.Printf("autostart on: %s (log %s)\n", plist, logFile)
	return nil
}

func autostartLinux(on bool, home, exe, path string) error {
	unit := filepath.Join(home, ".config", "systemd", "user", "mrdash.service")
	if !on {
		_ = exec.Command("systemctl", "--user", "disable", "--now", "mrdash.service").Run()
		if err := os.Remove(unit); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		fmt.Println("autostart off")
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(unit), 0o750); err != nil {
		return err
	}
	err := os.WriteFile(unit, []byte(fmt.Sprintf(unitTemplate, exe, path)), 0o600) // #nosec G703 -- path is under the user home
	if err != nil {
		return err
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", "--now", "mrdash.service"}} {
		if out, err := exec.Command("systemctl", append([]string{"--user"}, args...)...).CombinedOutput(); err != nil {
			return fmt.Errorf("systemctl %s: %v: %s", args[0], err, out)
		}
	}
	fmt.Printf("autostart on: %s\n", unit)
	return nil
}
