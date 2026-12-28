package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

// Drive is a USB stick or SD card that may be written.
type Drive struct {
	ID    string `json:"id"` // path + size + model + serial: changes when another stick gets the same name
	Path  string `json:"path"`
	Name  string `json:"name"`
	Kind  string `json:"kind"` // usb, sd, ext
	Size  int64  `json:"size"`
	Label string `json:"label"`
	Used  int64  `json:"used"`
	Table string `json:"table"` // gpt, dos, or "" when there is none
	Whole bool   `json:"whole"` // one file system over the whole drive, such as a stick with an ISO on it
	FS    string `json:"fs"`    // which file system that is
	Parts []Part `json:"parts"`
	Inside
	Gaps     []gap `json:"gaps"`
	mounts   []string
	children []string
	number   int
}

// Inside is what a person sees first when opening it. Seen is false when it is not open now.
type Inside struct {
	Seen  bool     `json:"seen"`
	Names []string `json:"names"`
	More  bool     `json:"more"`
}

// look reads only the names at the top. Nothing is opened.
func look(dir string) Inside {
	f, err := os.Open(dir)
	if err != nil {
		return Inside{}
	}
	defer f.Close()
	l, err := f.ReadDir(300)
	if err != nil && err != io.EOF {
		return Inside{}
	}
	r := Inside{Seen: true, Names: []string{}}
	for _, e := range l {
		n := e.Name()
		if strings.HasPrefix(n, ".") || strings.HasPrefix(n, "$") || n == "System Volume Information" || n == "lost+found" {
			continue
		}
		if e.IsDir() {
			n += "/"
		}
		r.Names = append(r.Names, n)
	}
	sort.Slice(r.Names, func(i, j int) bool {
		a, b := r.Names[i], r.Names[j]
		if d := strings.HasSuffix(a, "/"); d != strings.HasSuffix(b, "/") {
			return d // folders first
		}
		return strings.ToLower(a) < strings.ToLower(b)
	})
	if len(r.Names) > 8 {
		r.Names, r.More = r.Names[:8], true
	}
	return r
}

// Part is one partition. Start and Size are in bytes.
type Part struct {
	Num   int    `json:"num"`
	Path  string `json:"path"`
	Start int64  `json:"start"`
	Size  int64  `json:"size"`
	FS    string `json:"fs"`
	Label string `json:"label"`
	Used  int64  `json:"used"`
	Inside
}

func driveID(path string, size int64, model, serial string) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%s|%s", path, size, model, serial)))
	return hex.EncodeToString(h[:10])
}
