package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func hidden(name string, a ...string) *exec.Cmd {
	c := exec.Command(name, a...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return c
}

func sys32(p string) string { return filepath.Join(os.Getenv("SystemRoot"), "System32", p) }

const psList = `[Console]::OutputEncoding=[Text.Encoding]::UTF8
$ErrorActionPreference='Stop'
$media=@{}; Get-CimInstance Win32_DiskDrive | ForEach-Object { $media[[int]$_.Index]=[string]$_.MediaType }
$r=@(Get-Disk | Where-Object { "$($_.BusType)" -in 'USB','SD' } | ForEach-Object {
 $n=[int]$_.Number
 $v=@(Get-Partition -DiskNumber $n -ErrorAction SilentlyContinue | Where-Object { [int][char]$_.DriveLetter -ne 0 } | ForEach-Object {
  $x=$_ | Get-Volume -ErrorAction SilentlyContinue
  @{ L=[string]$_.DriveLetter; T=[string]$x.FileSystemLabel; U=[long]($x.Size-$x.SizeRemaining) } })
 @{ N=$n; Name=[string]$_.FriendlyName; Serial=[string]$_.SerialNumber; Size=[long]$_.Size; Bus="$($_.BusType)";
    Sys=[bool]($_.IsBoot -or $_.IsSystem); RO=[bool]$_.IsReadOnly; Media=[string]$media[$n]; Vol=$v } })
ConvertTo-Json -InputObject $r -Depth 5 -Compress`

func listDrives(home string) ([]Drive, error) {
	b, err := hidden(sys32(`WindowsPowerShell\v1.0\powershell.exe`), "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", psList).Output()
	if err != nil {
		return nil, err
	}
	var l []struct {
		N                        int
		Name, Serial, Bus, Media string
		Size                     int64
		Sys, RO                  bool
		Vol                      []struct {
			L, T string
			U    int64
		}
	}
	s := strings.TrimPrefix(strings.TrimSpace(string(b)), "\ufeff")
	if err := json.Unmarshal([]byte(s), &l); err != nil {
		return nil, err
	}
	windows := strings.ToUpper(strings.TrimSuffix(os.Getenv("SystemDrive"), ":"))
	self := strings.ToUpper(strings.TrimSuffix(filepath.VolumeName(home), ":"))
	r := []Drive{}
	for _, d := range l {
		if d.Sys || d.RO || d.Size <= 0 || d.N == 0 { // disk 0 is never offered
			continue
		}
		x := Drive{Path: fmt.Sprintf(`\\.\PhysicalDrive%d`, d.N), Name: strings.TrimSpace(d.Name), Size: d.Size, number: d.N, Kind: "usb"}
		if d.Bus == "SD" {
			x.Kind = "sd"
		} else if !strings.Contains(strings.ToLower(d.Media), "removable") {
			x.Kind = "ext"
		}
		skip := false
		for _, v := range d.Vol {
			u := strings.ToUpper(v.L)
			if u == windows || u == self {
				skip = true
			}
			if x.Label == "" && v.T != "" {
				x.Label = v.T
			}
			x.Used += v.U
			x.mounts = append(x.mounts, u+":")
		}
		if skip {
			continue
		}
		x.ID = driveID(x.Path, x.Size, d.Name, d.Serial)
		r = append(r, x)
	}
	return r, nil
}

func diskpart(lines ...string) error {
	c := hidden(sys32("diskpart.exe"))
	c.Stdin = strings.NewReader(strings.Join(lines, "\r\n") + "\r\nexit\r\n")
	o, err := c.CombinedOutput()
	if err != nil {
		return fmt.Errorf("diskpart: %v %s", err, strings.TrimSpace(string(o)))
	}
	return nil
}

// clean empties the partition table (and with it the drive letters).
func clean(d Drive) error {
	sel := fmt.Sprintf("select disk %d", d.number)
	err := diskpart(sel, "clean")
	if err != nil {
		time.Sleep(2 * time.Second)
		err = diskpart(sel, "clean")
	}
	if err != nil {
		return fail("busy", err)
	}
	return nil
}

func readDrive(d Drive) error {
	f, err := os.Open(d.Path)
	if err != nil {
		return fail("busy", err)
	}
	defer f.Close()
	return sendDrive(f, d.Size, os.Stdout, os.Stdin)
}

func writeDrive(d Drive, in io.Reader, check bool) error {
	if err := clean(d); err != nil { // takes the drive letters away
		return err
	}
	f, err := os.OpenFile(d.Path, os.O_RDWR, 0)
	if err != nil {
		return fail("busy", err)
	}
	err = writeImage(f, d.Size, in, check, func() {})
	f.Close()
	if err == nil {
		_ = diskpart("rescan")
	}
	return err
}

func wipeDrive(d Drive, format, label string, _ int) error {
	if format != "exfat" && format != "fat32" {
		return fail("usage", format)
	}
	if format == "fat32" && d.Size > 32<<30 {
		return fail("fat32big", "")
	}
	if d.Size >= 2<<40 {
		return fail("large", "")
	}
	if err := clean(d); err != nil {
		return err
	}
	emit(msg{Phase: "wipe", N: 50, Total: 100})
	err := diskpart(fmt.Sprintf("select disk %d", d.number), "create partition primary",
		fmt.Sprintf(`format fs=%s label="%s" quick`, format, label), "assign")
	if err != nil {
		return fail("format", err)
	}
	return nil
}

func ejectDrive(Drive) {} // everything is written and flushed: it can be taken out

func lookInside(ds []Drive) {
	for i := range ds {
		if len(ds[i].mounts) == 1 {
			ds[i].Inside = look(ds[i].mounts[0] + `\`)
		}
	}
}
