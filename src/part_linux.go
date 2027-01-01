package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func fsTool(format string) (string, error) {
	t := map[string][3]string{"exfat": {"mkfs.exfat", "", "exfatprogs"}, "fat32": {"mkfs.vfat", "mkfs.fat", "dosfstools"},
		"ext4": {"mkfs.ext4", "", "e2fsprogs"}, "ntfs": {"mkfs.ntfs", "mkntfs", "ntfs-3g"}, "btrfs": {"mkfs.btrfs", "", "btrfs-progs"}}[format]
	if t[0] == "" {
		return "", fail("usage", format)
	}
	if mk := tool(t[0], t[1]); mk != "" {
		return mk, nil
	}
	return "", fail("tool", t[2])
}

func partPath(dev string, n int) string {
	if c := dev[len(dev)-1]; c >= '0' && c <= '9' {
		return fmt.Sprintf("%sp%d", dev, n)
	}
	return fmt.Sprintf("%s%d", dev, n)
}

func settle(dev string) {
	if u := tool("udevadm"); u != "" {
		_ = exec.Command(u, "settle", "--timeout=5").Run()
	}
}

func partx(dev string) {
	if x := tool("partx"); x != "" {
		_ = exec.Command(x, "-u", dev).Run()
	}
}

// waitPart waits until the system sees the partition at exactly this place. The name alone is not
// enough: right after a change it can still be the old one.
func waitPart(dev, part string, start, size int64) error {
	settle(dev)
	dir := "/sys/class/block/" + filepath.Base(part) + "/"
	for i := 0; ; i++ {
		if _, err := os.Stat(part); err == nil && sysInt(dir+"start")*512 == start && sysInt(dir+"size")*512 == size {
			return nil
		}
		if i == 10 { // the kernel did not look by itself
			partx(dev)
		}
		if i == 60 {
			return fail("replug", part)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// closePart: a desktop can open a new partition by itself. Close it again.
func closePart(part string) {
	if ms, err := mounts(); err == nil {
		for _, m := range ms {
			if m.source == part {
				_ = exec.Command("umount", m.point).Run()
			}
		}
	}
}

func changeDrive(d Drive, c Change, uid int) error {
	if err := checkChange(d, c); err != nil {
		return err
	}
	sf := tool("sfdisk")
	if sf == "" {
		return fail("tool", "fdisk")
	}
	mk := ""
	if c.Op == "add" || c.Op == "format" {
		var err error
		if mk, err = fsTool(c.Format); err != nil { // before anything is changed
			return err
		}
	}
	f, err := openDrive(d, os.O_RDWR) // closes everything on it, and fails when something is still in use
	if err != nil {
		return err
	}
	emit(msg{Phase: "part", N: 10, Total: 100})
	if c.Op == "table" {
		zero := make([]byte, 4*mib)
		if d.Size < 16*mib {
			f.Close()
			return fail("small", d.Size)
		}
		for _, off := range []int64{0, d.Size - int64(len(zero))} {
			if _, err = f.WriteAt(zero, off); err != nil {
				break
			}
		}
		if err == nil {
			err = f.Sync()
		}
	}
	f.Close()
	if err != nil {
		return fail("write", err)
	}
	run := func(in string, a ...string) error {
		x := exec.Command(sf, a...)
		x.Stdin = strings.NewReader(in)
		x.Env = append(os.Environ(), "LC_ALL=C")
		if o, err := x.CombinedOutput(); err != nil {
			return fail("table", strings.TrimSpace(string(o)))
		}
		return nil
	}
	sector := sysInt("/sys/class/block/" + filepath.Base(d.Path) + "/queue/logical_block_size")
	if sector < 512 {
		sector = 512
	}
	kind := map[string]string{"exfat": "7", "ntfs": "7", "fat32": "c", "ext4": "83", "btrfs": "83"}[c.Format]
	if d.Table == "gpt" {
		kind = "EBD0A0A2-B9E5-4433-87C0-68B6B72699C7" // data for Windows and everyone
		if c.Format == "ext4" || c.Format == "btrfs" {
			kind = "0FC63DAF-8483-4772-8E79-3D69D8477DE4" // Linux data
		}
	}
	num := c.Num
	switch c.Op {
	case "table":
		err = run("label: "+c.Table+"\n", "--wipe", "always", d.Path)
	case "delete":
		err = run("", "--delete", d.Path, fmt.Sprint(num))
	case "format":
		err = run("", "--part-type", d.Path, fmt.Sprint(num), kind)
	case "add":
		used := map[int]bool{}
		for _, p := range d.Parts {
			used[p.Num] = true
		}
		for num = 1; used[num]; num++ {
		}
		err = run(fmt.Sprintf("%s : start=%d, size=%d, type=%s\n", partPath(d.Path, num), c.Start/sector, c.Size/sector, kind), "--append", "--wipe-partitions", "always", d.Path)
	}
	if err != nil {
		return err
	}
	emit(msg{Phase: "part", N: 50, Total: 100})
	settle(d.Path)
	if c.Op == "table" || c.Op == "delete" {
		partx(d.Path)
		syscall.Sync()
		return nil
	}
	part := partPath(d.Path, num)
	if err := waitPart(d.Path, part, c.Start, c.Size); err != nil {
		return err
	}
	closePart(part)
	if p, err := os.OpenFile(part, os.O_RDWR|syscall.O_EXCL, 0); err != nil {
		return fail("busy", err)
	} else { // forget the old file system
		_, err = p.WriteAt(make([]byte, mib), 0)
		if err == nil {
			err = p.Sync()
		}
		p.Close()
		if err != nil {
			return fail("write", err)
		}
	}
	err = makeFS(mk, c.Format, c.Label, part, uid)
	settle(d.Path) // so the list shows the new name and format right away
	return err
}
