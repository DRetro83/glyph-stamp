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

// w makes a text for Windows. Turn it into a uintptr only inside the call itself: that keeps it alive.
func w(s string) unsafe.Pointer { p, _ := syscall.UTF16PtrFromString(s); return unsafe.Pointer(p) }

func complain(s string) {
	user32.NewProc("MessageBoxW").Call(0, uintptr(w(s)), uintptr(w("Glyph Stamp")), 0x10)
}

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
	r, _, _ := shell32.NewProc("ShellExecuteW").Call(0, uintptr(w("runas")), uintptr(w(self)), uintptr(w(strings.Join(q, " "))), uintptr(w(filepath.Dir(self))), 1)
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

func asUser(name string, args ...string) *exec.Cmd { return exec.Command(name, args...) }

func canAsk() bool { return true } // it already started as administrator

func userID() int { return 0 }

func freeSpace(p string) int64 {
	var free uint64
	r, _, _ := kernel32.NewProc("GetDiskFreeSpaceExW").Call(uintptr(w(p)), uintptr(unsafe.Pointer(&free)), 0, 0)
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

// windowCommand: Edge is on every Windows 10 and 11. Explorer starts it as the normal user, but
// can't pass options along; a shortcut can.
func windowCommand(u string) *exec.Cmd {
	for _, root := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
		for _, p := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`, `BraveSoftware\Brave-Browser\Application\brave.exe`} {
			exe := filepath.Join(os.Getenv(root), p)
			if _, err := os.Stat(exe); os.Getenv(root) == "" || err != nil {
				continue
			}
			lnk := filepath.Join(os.TempDir(), "Glyph Stamp.lnk")
			q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
			ps := "$l=(New-Object -ComObject WScript.Shell).CreateShortcut(" + q(lnk) + ");$l.TargetPath=" + q(exe) + ";$l.Arguments=" + q("--app="+u+" --window-size=920,900") + ";$l.Save()"
			if hidden(sys32(`WindowsPowerShell\v1.0\powershell.exe`), "-NoProfile", "-NonInteractive", "-Command", ps).Run() != nil {
				return nil
			}
			return exec.Command(filepath.Join(os.Getenv("SystemRoot"), "explorer.exe"), lnk)
		}
	}
	return nil
}
