package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const drivePause = 2 * time.Second

func helperCommand(args []string) (*exec.Cmd, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	args = append([]string{"helper"}, args...)
	if os.Geteuid() == 0 {
		return exec.Command(self, args...), nil
	}
	p, err := exec.LookPath("pkexec")
	if err != nil {
		return nil, fail("nopkexec", "")
	}
	return exec.Command(p, append([]string{self}, args...)...), nil
}

// canAsk: can it get the rights to write a drive?
func canAsk() bool {
	if os.Geteuid() == 0 {
		return true
	}
	_, err := exec.LookPath("pkexec")
	return err == nil
}

func userID() int {
	for _, k := range []string{"PKEXEC_UID", "SUDO_UID"} {
		if n, err := strconv.Atoi(os.Getenv(k)); err == nil {
			return n
		}
	}
	return os.Getuid()
}

func freeSpace(p string) int64 {
	var s syscall.Statfs_t
	if syscall.Statfs(p, &s) != nil {
		return -1
	}
	return int64(s.Bavail) * int64(s.Bsize)
}

// asUser makes a command for the person at the screen, also when this was started with sudo.
func asUser(name string, args ...string) *exec.Cmd {
	u := os.Getenv("SUDO_USER")
	if u == "" || os.Geteuid() != 0 {
		return exec.Command(name, args...)
	}
	a := []string{"-u", u, "env"}
	for _, k := range []string{"DISPLAY", "WAYLAND_DISPLAY", "XAUTHORITY"} {
		if v := os.Getenv(k); v != "" {
			a = append(a, k+"="+v)
		}
	}
	r := "/run/user/" + os.Getenv("SUDO_UID")
	a = append(a, "XDG_RUNTIME_DIR="+r, "DBUS_SESSION_BUS_ADDRESS=unix:path="+r+"/bus", name)
	return exec.Command("sudo", append(a, args...)...)
}

func open(what string) { start(asUser("xdg-open", what)) }

// windowCommand: a window of its own, without tabs and address bar. Browsers of the Chromium
// family can do that; nil when there is none (Firefox can't).
func windowCommand(u string) *exec.Cmd {
	args := []string{"--app=" + u, "--class=glyph-stamp", "--window-size=920,900", "--no-first-run", "--no-default-browser-check"}
	home, _ := os.UserHomeDir()
	for _, n := range []string{"chromium", "chromium-browser", "google-chrome-stable", "google-chrome", "brave-browser", "brave", "microsoft-edge-stable", "microsoft-edge", "vivaldi-stable", "vivaldi"} {
		p, err := exec.LookPath(n)
		if err != nil {
			continue
		}
		// a small profile of its own, so your tabs and add-ons stay out of it. A snap can't
		// write there, and with sudo it would belong to the wrong person.
		real, _ := filepath.EvalSymlinks(p)
		snap := strings.HasPrefix(p, "/snap/") || strings.HasSuffix(real, "/snap")
		if b, err := os.ReadFile(p); err == nil && len(b) < 1<<16 && strings.Contains(string(b), "/snap/bin/") {
			snap = true
		}
		if c, err := os.UserCacheDir(); err == nil && !snap && os.Geteuid() != 0 {
			args = append(args, "--user-data-dir="+filepath.Join(c, "glyph-stamp", "window"))
		}
		return asUser(p, args...)
	}
	if f, err := exec.LookPath("flatpak"); err == nil {
		for _, id := range []string{"org.chromium.Chromium", "com.google.Chrome", "com.brave.Browser", "com.microsoft.Edge", "io.github.ungoogled_software.ungoogled_chromium"} {
			for _, d := range []string{"/var/lib/flatpak/app/", home + "/.local/share/flatpak/app/"} {
				if _, err := os.Stat(d + id); err == nil {
					return asUser(f, append([]string{"run", id}, args...)...)
				}
			}
		}
	}
	return nil
}

func openURL(u string)    { open(u) }
func openFolder(p string) { open(p) }

func elevate([]string) bool { return false } // only the helper gets more rights, when it is needed

func complain(s string) { fmt.Fprintln(os.Stderr, s) }
