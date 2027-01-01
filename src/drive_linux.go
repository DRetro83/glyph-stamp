package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// allowTest is only filled in the test build (testhook.go).
var allowTest = func(name string) bool { return false }

type anyStr string // lsblk writes numbers and booleans as text in older versions

func (a *anyStr) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "null" {
		s = ""
	}
	var q string
	if len(b) > 0 && b[0] == '"' && json.Unmarshal(b, &q) == nil {
		s = q
	}
	*a = anyStr(s)
	return nil
}
func (a anyStr) yes() bool  { return a == "true" || a == "1" }
func (a anyStr) int() int64 { n, _ := strconv.ParseInt(string(a), 10, 64); return n }

type blk struct {
	Name, Path, Type, Size, Tran, Rm, Ro, Model, Serial, Label, Fsused, Mountpoint, Fstype, Pttype anyStr
	MajMin                                                                                         anyStr `json:"maj:min"`
	Children                                                                                       []blk
}

type mount struct{ dev, point, source string }

func unescape(s string) string {
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(s)
}

func mounts() ([]mount, error) {
	b, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil, err
	}
	var r []mount
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) < 10 {
			continue
		}
		m := mount{dev: f[2], point: unescape(f[4])}
		for i, x := range f {
			if x == "-" && i+2 < len(f) {
				m.source = unescape(f[i+2])
				if p, err := filepath.EvalSymlinks(m.source); err == nil {
					m.source = p
				}
			}
		}
		r = append(r, m)
	}
	return r, nil
}

// systemPoint: a drive with one of these open belongs to the running system.
func systemPoint(p string) bool {
	if p == "/" || p == "[SWAP]" {
		return true
	}
	for _, s := range []string{"/boot", "/efi", "/usr", "/var", "/home", "/etc", "/opt", "/nix", "/gnu", "/srv", "/root",
		"/run/live", "/lib/live", "/usr/lib/live", "/cdrom", "/run/initramfs", "/run/archiso", "/sysroot", "/flash", "/storage"} {
		if p == s || strings.HasPrefix(p, s+"/") {
			return true
		}
	}
	return false
}

// tableOf looks on the drive itself when it may (the helper always can), otherwise it takes the system's word.
func tableOf(dev, said string) string {
	f, err := os.Open(dev)
	if err != nil {
		return said
	}
	defer f.Close()
	b := make([]byte, 8192)
	if _, err := io.ReadFull(f, b); err != nil {
		return said
	}
	switch {
	case string(b[512:520]) == "EFI PART" || string(b[4096:4104]) == "EFI PART":
		return "gpt"
	case string(b[3:11]) == "EXFAT   " || string(b[3:11]) == "NTFS    " || string(b[54:57]) == "FAT" || string(b[82:87]) == "FAT32":
		return "" // one file system over the whole drive ends its first sector the same way
	case b[510] == 0x55 && b[511] == 0xaa:
		return "dos"
	}
	return ""
}

func sysInt(p string) int64 {
	b, _ := os.ReadFile(p)
	n, _ := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	return n
}

func under(p, dir string) bool {
	return dir == "/" || p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, "/")+"/")
}

func listDrives(home string) ([]Drive, error) {
	cols := "NAME,PATH,TYPE,SIZE,TRAN,RM,RO,MODEL,SERIAL,LABEL,FSUSED,MOUNTPOINT,FSTYPE,PTTYPE,MAJ:MIN"
	b, err := exec.Command("lsblk", "-J", "-b", "-o", cols).Output()
	if err != nil {
		return nil, err
	}
	var l struct{ Blockdevices []blk }
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, err
	}
	ms, err := mounts()
	if err != nil {
		return nil, err
	}
	homeMount := mount{} // the drive this program itself is on
	if h, err := filepath.EvalSymlinks(home); err == nil && home != "" {
		for _, m := range ms {
			if under(h, m.point) && len(m.point) >= len(homeMount.point) {
				homeMount = m
			}
		}
	}
	swaps, _ := os.ReadFile("/proc/swaps")
	drives := []Drive{}
	for _, d := range l.Blockdevices {
		name := string(d.Name)
		kind := ""
		switch {
		case allowTest(name):
			kind = "usb"
		case d.Type != "disk":
		case strings.HasPrefix(name, "mmcblk"):
			t, _ := os.ReadFile("/sys/block/" + name + "/device/type")
			if strings.TrimSpace(string(t)) == "SD" { // not the built-in eMMC
				kind = "sd"
			}
		case d.Tran == "usb" && d.Rm.yes():
			kind = "usb"
		case d.Tran == "usb":
			kind = "ext"
		}
		if kind == "" || d.Ro.yes() || d.Size.int() <= 0 {
			continue
		}
		r := Drive{Path: string(d.Path), Kind: kind, Size: d.Size.int(), Name: strings.TrimSpace(strings.ReplaceAll(string(d.Model), "_", " "))}
		if r.Name == "" {
			r.Name = name
		}
		r.ID = driveID(r.Path, r.Size, string(d.Model), string(d.Serial))
		system := false
		var walk func(n blk, top bool)
		walk = func(n blk, top bool) {
			if !top {
				r.children = append(r.children, string(n.Path))
			}
			if n.Label != "" && r.Label == "" {
				r.Label = string(n.Label)
			}
			r.Used += n.Fsused.int()
			if systemPoint(string(n.Mountpoint)) {
				system = true
			}
			for _, sw := range strings.Split(string(swaps), "\n") {
				if f := strings.Fields(sw); len(f) > 0 && f[0] == string(n.Path) {
					system = true
				}
			}
			same := func(m mount) bool {
				return m.dev != "" && (m.dev == string(n.MajMin) || m.source == string(n.Path))
			}
			if same(homeMount) {
				system = true
			}
			for _, m := range ms {
				if same(m) {
					if systemPoint(m.point) {
						system = true
					}
					r.mounts = append(r.mounts, m.point)
				}
			}
			for _, c := range n.Children {
				walk(c, false)
			}
		}
		walk(d, true)
		r.Table, r.Whole, r.Parts = tableOf(string(d.Path), string(d.Pttype)), d.Fstype != "", []Part{}
		r.FS = string(d.Fstype)
		for _, c := range d.Children {
			if c.Type != "part" {
				continue
			}
			dir := "/sys/class/block/" + string(c.Name) + "/" // always counted in 512 bytes
			p := Part{Num: int(sysInt(dir + "partition")), Path: string(c.Path), Start: sysInt(dir+"start") * 512, Size: sysInt(dir+"size") * 512,
				FS: string(c.Fstype), Label: string(c.Label), Used: c.Fsused.int()}
			r.Parts = append(r.Parts, p)
		}
		r.Gaps = append([]gap{}, gaps(r)...)
		if !system {
			drives = append(drives, r)
		}
	}
	return drives, nil
}

func openDrive(d Drive, flag int) (*os.File, error) {
	for i := len(d.mounts) - 1; i >= 0; i-- { // last opened first
		if o, err := exec.Command("umount", d.mounts[i]).CombinedOutput(); err != nil {
			return nil, fail("busy", strings.TrimSpace(string(o)))
		}
	}
	// O_EXCL on a drive: the kernel says no while any part of it is in use
	f, err := os.OpenFile(d.Path, flag|syscall.O_EXCL, 0)
	if err != nil {
		return nil, fail("busy", err)
	}
	size, err := f.Seek(0, io.SeekEnd)
	if err != nil || size != d.Size {
		f.Close()
		return nil, fail("gone", "size")
	}
	return f, nil
}

func ioctl(f *os.File, req uintptr) { _, _, _ = syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), req, 0) }

func reread(f *os.File) { ioctl(f, 0x125F) } // BLKRRPART: look at the partition table again

// readDrive closes what is open on it first, so the copy is not taken halfway a change.
func readDrive(d Drive) error {
	f, err := openDrive(d, os.O_RDONLY)
	if err != nil {
		return err
	}
	defer f.Close()
	return sendDrive(f, d.Size, os.Stdout, os.Stdin)
}

func writeDrive(d Drive, in io.Reader, check bool) error {
	f, err := openDrive(d, os.O_RDWR)
	if err != nil {
		return err
	}
	defer f.Close()
	err = writeImage(f, d.Size, in, check, func() {
		ioctl(f, 0x1261) // BLKFLSBUF: forget what is in memory, so the check really reads the drive
	})
	if err == nil {
		reread(f)
	}
	return err
}

func tool(names ...string) string {
	for _, n := range names {
		for _, dir := range []string{"/usr/sbin", "/sbin", "/usr/bin", "/bin", "/usr/local/sbin"} {
			if st, err := os.Stat(dir + "/" + n); err == nil && st.Mode()&0o111 != 0 {
				return dir + "/" + n
			}
		}
	}
	return ""
}

func wipeDrive(d Drive, format, label string, uid int) error {
	if d.Size >= 2<<40 {
		return fail("large", "")
	}
	mk, err := fsTool(format) // look before anything is erased
	if err != nil {
		return err
	}
	ptype := map[string]byte{"exfat": 0x07, "ntfs": 0x07, "fat32": 0x0c, "ext4": 0x83, "btrfs": 0x83}[format]
	f, err := openDrive(d, os.O_RDWR)
	if err != nil {
		return err
	}
	emit(msg{Phase: "wipe", N: 20, Total: 100})
	zero := make([]byte, 4<<20)
	if d.Size < 3*int64(len(zero)) {
		f.Close()
		return fail("small", d.Size)
	}
	for _, off := range []int64{0, d.Size - int64(len(zero))} {
		if _, err := f.WriteAt(zero, off); err != nil {
			f.Close()
			return fail("write", err)
		}
	}
	// one partition over the whole drive, starting at 1 MB
	mbr := make([]byte, 512)
	const start = 2048
	p := mbr[446:462]
	copy(p[1:4], []byte{0xfe, 0xff, 0xff})
	p[4] = ptype
	copy(p[5:8], []byte{0xfe, 0xff, 0xff})
	binary.LittleEndian.PutUint32(p[8:], start)
	binary.LittleEndian.PutUint32(p[12:], uint32(d.Size/512-start))
	binary.LittleEndian.PutUint32(mbr[440:], uint32(time.Now().UnixNano()))
	mbr[510], mbr[511] = 0x55, 0xaa
	if _, err = f.WriteAt(mbr, 0); err == nil {
		err = f.Sync()
	}
	if err != nil {
		f.Close()
		return fail("write", err)
	}
	reread(f)
	f.Close()
	part := partPath(d.Path, 1)
	emit(msg{Phase: "wipe", N: 50, Total: 100})
	if err := waitPart(d.Path, part, start*512, (d.Size/512-start)*512); err != nil {
		return err
	}
	closePart(part)
	err = makeFS(mk, format, label, part, uid)
	settle(d.Path)
	return err
}

func ejectDrive(d Drive) {
	syscall.Sync()
	if d.Kind != "sd" { // a built-in card reader must stay on
		_ = exec.Command("udisksctl", "power-off", "-b", d.Path).Run()
	}
}

func makeFS(mk, format, label, part string, uid int) error {
	var tries [][]string
	switch format {
	case "exfat":
		tries = [][]string{{"-L", label, part}, {"-n", label, part}} // exfatprogs, exfat-utils
	case "fat32":
		tries = [][]string{{"-F", "32", "-n", label, part}}
	case "ntfs":
		tries = [][]string{{"-Q", "-F", "-L", label, part}}
	case "btrfs":
		tries = [][]string{{"-q", "-f", "-L", label, part}}
	case "ext4":
		tries = [][]string{{"-q", "-F", "-L", label, "-E", fmt.Sprintf("root_owner=%d:%d", uid, uid), part}}
	}
	var last error
	for _, a := range tries {
		o, err := exec.Command(mk, a...).CombinedOutput()
		if err == nil {
			syscall.Sync()
			return nil
		}
		last = fail("format", strings.TrimSpace(string(o)))
	}
	return last
}

// lookInside adds the names of what is on each drive, where it is open now.
func lookInside(ds []Drive) {
	ms, err := mounts()
	if err != nil {
		return
	}
	in := func(path string) Inside {
		for _, m := range ms {
			if m.source == path {
				return look(m.point)
			}
		}
		return Inside{}
	}
	for i := range ds {
		ds[i].Inside = in(ds[i].Path)
		for k := range ds[i].Parts {
			ds[i].Parts[k].Inside = in(ds[i].Parts[k].Path)
		}
		if len(ds[i].Parts) == 1 {
			ds[i].Inside = ds[i].Parts[0].Inside
		}
	}
}
