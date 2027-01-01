package main

// The part that touches the drive. It runs as administrator, in its own process ("helper"),
// and never opens a file of the user: the image comes in over stdin, in small frames.

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"hash"
	"io"
	"os"
	"regexp"
	"sync/atomic"
)

const (
	chunk    = 4 << 20
	syncStep = 16 << 20
)

// codeErr carries a short code; the page turns it into a sentence.
type codeErr struct{ Code, Detail string }

func (e codeErr) Error() string { return e.Code + ": " + e.Detail }

func fail(code string, detail any) error { return codeErr{code, fmt.Sprint(detail)} }

type msg struct {
	Phase  string `json:"p,omitempty"` // ready, write, check, done, err
	N      int64  `json:"n,omitempty"`
	Total  int64  `json:"t,omitempty"`
	Code   string `json:"c,omitempty"`
	Detail string `json:"d,omitempty"`
}

var out = json.NewEncoder(os.Stdout)

func emit(m msg) { _ = out.Encode(m) }

// frames: 4 bytes length + data; length 0 = the image is complete.
// The end of stdin without that means: stopped, or the program is gone.
type frameReader struct {
	r    *bufio.Reader
	left uint32
	done bool
}

var errStopped = fail("stopped", "")

func (f *frameReader) Read(p []byte) (int, error) {
	if f.done {
		return 0, io.EOF
	}
	if f.left == 0 {
		var h [4]byte
		if _, err := io.ReadFull(f.r, h[:]); err != nil {
			return 0, errStopped
		}
		f.left = binary.LittleEndian.Uint32(h[:])
		if f.left == 0 {
			f.done = true
			return 0, io.EOF
		}
	}
	if uint32(len(p)) > f.left {
		p = p[:f.left]
	}
	n, err := f.r.Read(p)
	f.left -= uint32(n)
	if err != nil {
		return n, errStopped
	}
	return n, nil
}

func writeFrame(w io.Writer, b []byte) error {
	var h [4]byte
	binary.LittleEndian.PutUint32(h[:], uint32(len(b)))
	if _, err := w.Write(h[:]); err != nil {
		return err
	}
	if len(b) == 0 {
		return nil
	}
	_, err := w.Write(b)
	return err
}

type device interface {
	io.ReaderAt
	io.WriterAt
	Sync() error
}

// writeImage puts the image on the drive. The first part (with the partition table) goes last:
// until then the system sees an empty drive and leaves it alone, and a drive that was
// interrupted never looks finished.
func writeImage(d device, size int64, in io.Reader, check bool, dropCache func()) error {
	stopped := new(atomic.Bool)
	first := make([]byte, chunk)
	buf := make([]byte, chunk)
	zero := make([]byte, 1<<20)
	if size < int64(len(zero)) {
		return fail("small", size)
	}
	for _, off := range []int64{0, size - int64(len(zero))} { // old partition tables, front and back
		if _, err := d.WriteAt(zero, off); err != nil {
			return fail("write", err)
		}
	}
	var sum hash.Hash = sha256.New()
	var total, synced int64
	for {
		b := buf
		if total == 0 {
			b = first
		}
		n, err := io.ReadFull(in, b)
		end := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
		if err != nil && !end {
			return err
		}
		if n > 0 {
			for n%4096 != 0 && total+int64(n) < size { // whole sectors only; the drive itself can end halfway
				b[n] = 0
				n++
			}
			if total+int64(n) > size {
				return fail("small", total+int64(n))
			}
			sum.Write(b[:n])
			if total == 0 {
				first = first[:n]
			} else if _, err := d.WriteAt(b[:n], total); err != nil {
				return fail("write", err)
			}
			total += int64(n)
			if total-synced >= syncStep {
				if err := d.Sync(); err != nil {
					return fail("write", err)
				}
				synced = total
			}
			emit(msg{Phase: "write", N: total})
		}
		if end {
			break
		}
	}
	if total == 0 {
		return fail("empty", "")
	}
	if err := d.Sync(); err != nil {
		return fail("write", err)
	}
	if fr, ok := in.(*frameReader); ok { // still listen for "stop"
		go func() { _, _ = io.Copy(io.Discard, fr.r); stopped.Store(true) }()
	}
	if check {
		dropCache()
		back := sha256.New()
		back.Write(first)
		for off := int64(len(first)); off < total; {
			if stopped.Load() {
				return errStopped
			}
			b := buf[:min(int64(len(buf)), total-off)]
			if _, err := io.ReadFull(io.NewSectionReader(d, off, int64(len(b))), b); err != nil {
				return fail("read", err)
			}
			back.Write(b)
			off += int64(len(b))
			emit(msg{Phase: "check", N: off, Total: total})
		}
		if !bytes.Equal(sum.Sum(nil), back.Sum(nil)) {
			return fail("differs", "")
		}
	}
	if stopped.Load() {
		return errStopped
	}
	if _, err := d.WriteAt(first, 0); err != nil {
		return fail("write", err)
	}
	if err := d.Sync(); err != nil {
		return fail("write", err)
	}
	if check {
		dropCache()
		b := make([]byte, len(first))
		if _, err := io.ReadFull(io.NewSectionReader(d, 0, int64(len(b))), b); err != nil {
			return fail("read", err)
		}
		if !bytes.Equal(b, first) {
			return fail("differs", "")
		}
	}
	return nil
}

var labelOK = regexp.MustCompile(`^[A-Za-z0-9_-]{1,11}$`)

// helper is what runs as administrator. It looks for the drive again by itself and
// refuses anything that is not on its own list of safe drives.
func helper(args []string) int {
	fs := flag.NewFlagSet("helper", flag.ExitOnError)
	id := fs.String("id", "", "")
	home := fs.String("home", "", "")
	check := fs.Bool("check", false, "")
	eject := fs.Bool("eject", false, "")
	format := fs.String("fs", "exfat", "")
	label := fs.String("label", "USB", "")
	uid := fs.Int("uid", 0, "")
	var c Change
	fs.StringVar(&c.Op, "op", "", "")
	fs.StringVar(&c.Table, "table", "", "")
	fs.IntVar(&c.Num, "num", 0, "")
	fs.Int64Var(&c.Start, "start", 0, "")
	fs.Int64Var(&c.Size, "size", 0, "")
	what := args[0]
	_ = fs.Parse(args[1:])
	err := func() error {
		drives, err := listDrives(*home)
		if err != nil {
			return fail("list", err)
		}
		var d *Drive
		for i := range drives {
			if drives[i].ID == *id {
				d = &drives[i]
			}
		}
		if d == nil {
			return fail("gone", "")
		}
		emit(msg{Phase: "ready"})
		switch what {
		case "write":
			in := &frameReader{r: bufio.NewReaderSize(os.Stdin, 1<<20)}
			// wait for the first data before anything is erased
			if _, err := in.r.Peek(4); err != nil {
				return errStopped
			}
			if err := writeDrive(*d, in, *check); err != nil {
				return err
			}
		case "read":
			if err := readDrive(*d); err != nil {
				return err
			}
		case "wipe":
			if !labelOK.MatchString(*label) {
				return fail("label", "")
			}
			if err := wipeDrive(*d, *format, *label, *uid); err != nil {
				return err
			}
		case "part":
			if !labelOK.MatchString(*label) {
				return fail("label", "")
			}
			c.Format, c.Label = *format, *label
			if err := changeDrive(*d, c, *uid); err != nil {
				return err
			}
		default:
			return fail("usage", what)
		}
		if *eject {
			ejectDrive(*d)
		}
		return nil
	}()
	if err != nil {
		var c codeErr
		if !errors.As(err, &c) {
			c = codeErr{"other", err.Error()}
		}
		emit(msg{Phase: "err", Code: c.Code, Detail: c.Detail})
		return 1
	}
	emit(msg{Phase: "done"})
	return 0
}
