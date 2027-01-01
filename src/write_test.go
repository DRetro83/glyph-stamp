package main

import (
	"bytes"
	"crypto/rand"
	"io"
	"testing"
)

// ram is a drive in memory; past "real" it forgets what it gets, like a fake 1 TB stick.
type ram struct {
	b    []byte
	real int64
}

func (r *ram) WriteAt(p []byte, o int64) (int, error) {
	if o < r.real {
		copy(r.b[o:], p)
	}
	return len(p), nil
}
func (r *ram) ReadAt(p []byte, o int64) (int, error) { return copy(p, r.b[o:]), nil }
func (r *ram) Sync() error                           { return nil }

func TestWrite(t *testing.T) {
	out.SetEscapeHTML(false)
	for _, n := range []int{1, 512, 5000, chunk - 1, chunk, chunk + 1, 3*chunk + 777} {
		img := make([]byte, n)
		_, _ = rand.Read(img)
		d := &ram{make([]byte, 20<<20), 20 << 20}
		if err := writeImage(d, 20<<20, bytes.NewReader(img), true, func() {}); err != nil || !bytes.Equal(d.b[:n], img) {
			t.Fatal(n, err)
		}
		if n > 2*chunk {
			f := &ram{make([]byte, 20<<20), chunk}
			if err := writeImage(f, 20<<20, bytes.NewReader(img), true, func() {}); code(err).Code != "differs" {
				t.Fatal("fake stick not found", err)
			}
		}
	}
	if err := writeImage(&ram{make([]byte, 2<<20), 2 << 20}, 2<<20, io.LimitReader(rand.Reader, 3<<20), true, func() {}); code(err).Code != "small" {
		t.Fatal(err)
	}
}

// The last sector holds a copy of the old partition table, also when the size is not a multiple of 4096.
func TestEnds(t *testing.T) {
	size := int64(20<<20 + 3*512)
	d := &ram{bytes.Repeat([]byte{7}, int(size)), size}
	if err := writeImage(d, size, bytes.NewReader(make([]byte, 5000)), true, func() {}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(d.b[size-1<<20:], make([]byte, 1<<20)) {
		t.Fatal("something of the old table is left at the end")
	}
}

// A copy of a whole drive has to fit back on it, whatever its size.
func TestWhole(t *testing.T) {
	size := int64(20<<20 + 3*512)
	img := make([]byte, size)
	_, _ = rand.Read(img)
	d := &ram{make([]byte, size), size}
	if err := writeImage(d, size, bytes.NewReader(img), true, func() {}); err != nil || !bytes.Equal(d.b, img) {
		t.Fatal(err)
	}
}

func TestOlderName(t *testing.T) {
	for _, x := range []struct {
		a, b string
		want bool
	}{
		{"glyph-1.0.9-amd64.iso", "glyph-1.0.33-amd64.iso", true}, {"glyph-1.0.33-amd64.iso", "glyph-1.0.9-amd64.iso", false},
		{"glyph-1.0.33-amd64.iso", "glyph-1.0.33-amd64.iso", false}, {"debian-13.8.0-arm64-netinst.iso", "debian-13.9.0-amd64-netinst.iso", false},
		{"debian-live-13.8.0-amd64-kde.iso", "debian-live-13.9.0-amd64-gnome.iso", false}, {"glyph-handheld-rp6-20261127.img.xz", "glyph-handheld-rp6-20261228.img.xz", true},
		{"arch.iso", "arch.iso", false},
	} {
		if olderName(x.a, x.b) != x.want {
			t.Fatal(x)
		}
	}
}

func TestNewer(t *testing.T) {
	for _, x := range []struct {
		a, b string
		want bool
	}{{"v0.5.1", "0.5.0", true}, {"v0.10.0", "0.9.9", true}, {"v0.5.0", "0.5.0", false}, {"v0.4.9", "0.5.0", false}, {"nightly", "0.5.0", false}, {"v1.0.0-rc1", "0.5.0", false}} {
		if newerThan(x.a, x.b) != x.want {
			t.Fatal(x)
		}
	}
}
