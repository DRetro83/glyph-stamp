package main

// Keep a whole stick or card as an .img.gz in the folder IMG. The helper only reads the drive and hands the
// data over; the file is written here, as the normal user.

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

const broken = 0xffffffff // instead of a length: reading failed, a message follows

// sendDrive is the helper's side: the size, the drive in frames, and a sha256 over it.
func sendDrive(d io.ReaderAt, size int64, to, stdin *os.File) (err error) {
	stopped := new(atomic.Bool)
	go func() { _, _ = io.Copy(io.Discard, stdin); stopped.Store(true) }()
	emit(msg{Phase: "read", Total: size})
	defer func() {
		if err != nil {
			_ = binary.Write(to, binary.LittleEndian, uint32(broken))
		}
	}()
	sum := sha256.New()
	buf := make([]byte, chunk)
	for at := int64(0); at < size; {
		if stopped.Load() {
			return errStopped
		}
		b := buf[:min(int64(chunk), size-at)]
		if _, err := io.ReadFull(io.NewSectionReader(d, at, int64(len(b))), b); err != nil {
			return fail("unreadable", err)
		}
		sum.Write(b)
		if err := writeFrame(to, b); err != nil {
			return errStopped // the program is gone
		}
		at += int64(len(b))
	}
	if err := writeFrame(to, nil); err != nil {
		return errStopped
	}
	emit(msg{Phase: "sum", Detail: hex.EncodeToString(sum.Sum(nil))})
	return nil
}

var notPlain = regexp.MustCompile(`[^A-Za-z0-9._]+`)

func saveName(d Drive, now time.Time) string {
	n := strings.Trim(notPlain.ReplaceAllString(d.Name, "-"), "-.")
	if n == "" {
		n = "USB"
	}
	return fmt.Sprintf("backup-%.40s-%s.img.gz", n, now.Format("20060102-150405"))
}

var sizeNote = regexp.MustCompile(`^size=(\d{1,18})$`)

// gzSize: Glyph Stamp notes in its own copies how big the drive was. 0 when it is not there.
func gzSize(r io.Reader) int64 {
	z, err := gzip.NewReader(r)
	if err != nil {
		return 0
	}
	if m := sizeNote.FindStringSubmatch(z.Comment); m != nil {
		n, _ := strconv.ParseInt(m[1], 10, 64)
		return n
	}
	return 0
}

func fileErr(err error) error {
	if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.Errno(112)) { // 112: the same on Windows
		return fail("space", err)
	}
	return fail("folder", err)
}

func (a *App) save(ctx context.Context, j *Job, d Drive) error {
	if free := freeSpace(a.home); free >= 0 && free < d.Used/2 {
		return fail("space", "")
	}
	cmd, err := helperCommand([]string{"read", "--id", d.ID, "--home", a.home})
	if err != nil {
		return err
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	o, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	a.step(j, "auth", 0, 0)
	if err := cmd.Start(); err != nil {
		return fail("other", err)
	}
	stop := context.AfterFunc(ctx, func() { in.Close() })
	defer stop()
	defer func() { in.Close(); o.Close(); _ = cmd.Wait() }()
	r := bufio.NewReaderSize(o, 1<<20)
	line := func() (m msg, err error) {
		l, err := r.ReadBytes('\n')
		if err == nil {
			err = json.Unmarshal(l, &m)
		}
		if err == nil && m.Phase == "err" {
			return m, fail(m.Code, m.Detail)
		}
		if err != nil && ctx.Err() != nil {
			err = errStopped
		}
		return m, err
	}
	m, err := line()
	if errors.Is(err, io.EOF) {
		return fail("auth", "")
	}
	for err == nil && m.Phase != "read" {
		m, err = line()
	}
	if err != nil {
		return err
	}
	size := m.Total

	p := filepath.Join(dirOf(a.home, "img"), saveName(d, time.Now()))
	part := p + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o644)
	if err != nil {
		return fileErr(err)
	}
	defer os.Remove(part) // gone already when all went well
	defer f.Close()
	w := bufio.NewWriterSize(f, 1<<20)
	z, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
	z.Comment = fmt.Sprintf("size=%d", size)
	sum := sha256.New()
	buf := make([]byte, chunk)
	var n int64
	for {
		var h [4]byte
		if _, err := io.ReadFull(r, h[:]); err != nil {
			return errStopped
		}
		k := binary.LittleEndian.Uint32(h[:])
		if k == 0 {
			break
		}
		if k == broken {
			_, err := line()
			if err == nil {
				err = fail("unreadable", "")
			}
			return err
		}
		if k > chunk {
			return fail("other", "frame")
		}
		if _, err := io.ReadFull(r, buf[:k]); err != nil {
			return errStopped
		}
		sum.Write(buf[:k])
		if _, err := z.Write(buf[:k]); err != nil {
			return fileErr(err)
		}
		n += int64(k)
		a.step(j, "save", n, size)
	}
	if m, err = line(); err != nil {
		return err
	}
	want := hex.EncodeToString(sum.Sum(nil))
	if n != size || m.Phase != "sum" || m.Detail != want {
		return fail("badcopy", "")
	}
	for _, do := range []func() error{z.Close, w.Flush, f.Sync} {
		if err := do(); err != nil {
			return fileErr(err)
		}
	}

	// unpack it again, to know that it is good
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return fileErr(err)
	}
	back, err := gzip.NewReader(bufio.NewReaderSize(f, 1<<20))
	if err != nil {
		return fail("badcopy", err)
	}
	sum.Reset()
	n = 0
	for {
		if ctx.Err() != nil {
			return errStopped
		}
		k, err := back.Read(buf)
		sum.Write(buf[:k])
		n += int64(k)
		a.step(j, "check", n, size)
		if err == io.EOF {
			break
		}
		if err != nil {
			return fail("badcopy", err)
		}
	}
	if hex.EncodeToString(sum.Sum(nil)) != want {
		return fail("badcopy", "")
	}
	st, err := f.Stat()
	if err != nil {
		return fileErr(err)
	}
	f.Close()
	if err := os.Rename(part, p); err != nil {
		return fileErr(err)
	}
	a.Lock()
	j.Name, j.Out = filepath.Base(p), st.Size()
	a.Unlock()
	return nil
}
