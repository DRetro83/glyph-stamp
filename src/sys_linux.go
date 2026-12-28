package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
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

// open starts a program as the person at the screen, also when this was started with sudo.
func open(what string) {
	c := exec.Command("xdg-open", what)
	if u := os.Getenv("SUDO_USER"); u != "" && os.Geteuid() == 0 {
		a := []string{"-u", u, "env"}
		for _, k := range []string{"DISPLAY", "WAYLAND_DISPLAY", "XAUTHORITY"} {
			if v := os.Getenv(k); v != "" {
				a = append(a, k+"="+v)
			}
		}
		r := "/run/user/" + os.Getenv("SUDO_UID")
		c = exec.Command("sudo", append(a, "XDG_RUNTIME_DIR="+r, "DBUS_SESSION_BUS_ADDRESS=unix:path="+r+"/bus", "xdg-open", what)...)
	}
	start(c)
}

func openURL(u string)    { open(u) }
func openFolder(p string) { open(p) }

func elevate([]string) bool { return false } // only the helper gets more rights, when it is needed

func complain(s string) { fmt.Fprintln(os.Stderr, s) }
