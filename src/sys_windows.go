package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const drivePause = 5 * time.Second

var (
	shell32  = syscall.NewLazyDLL("shell32.dll")
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
)

func w(s string) uintptr { p, _ := syscall.UTF16PtrFromString(s); return uintptr(unsafe.Pointer(p)) }

func complain(s string) { user32.NewProc("MessageBoxW").Call(0, w(s), w("Glyph Stamp"), 0x10) }

// elevate: Windows only lets an administrator write a whole drive, so ask once at the start.
func elevate(args []string) bool {
	if r, _, _ := shell32.NewProc("IsUserAnAdmin").Call(); r != 0 {
		return false
	}
	for _, a := range args {
		if a == "--elevated" {
			return false
		}
	}
	self, err := os.Executable()
	if err != nil {
		return false
	}
	q := []string{}
	for _, a := range append(args, "--elevated") {
		q = append(q, syscall.EscapeArg(a))
	}
	r, _, _ := shell32.NewProc("ShellExecuteW").Call(0, w("runas"), w(self), w(strings.Join(q, " ")), w(filepath.Dir(self)), 1)
	if r <= 32 {
		complain("Glyph Stamp needs administrator rights to write a USB stick.\n\nGlyph Stamp heeft beheerdersrechten nodig om een USB-stick te schrijven.")
	}
	return true
}

func helperCommand(args []string) (*exec.Cmd, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return hidden(self, append([]string{"helper"}, args...)...), nil
}

func canAsk() bool { return true } // it already started as administrator

func userID() int { return 0 }

func freeSpace(p string) int64 {
	var free uint64
	r, _, _ := kernel32.NewProc("GetDiskFreeSpaceExW").Call(w(p), uintptr(unsafe.Pointer(&free)), 0, 0)
	if r == 0 {
		return -1
	}
	return int64(free)
}

// explorer opens it as the normal user, not as administrator
func openURL(u string) {
	start(exec.Command(filepath.Join(os.Getenv("SystemRoot"), "explorer.exe"), u))
}
func openFolder(p string) { openURL(p) }
