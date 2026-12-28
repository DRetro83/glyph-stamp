package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// Drive is a USB stick or SD card that may be written.
type Drive struct {
	ID       string `json:"id"` // path + size + model + serial: changes when another stick gets the same name
	Path     string `json:"path"`
	Name     string `json:"name"`
	Kind     string `json:"kind"` // usb, sd, ext
	Size     int64  `json:"size"`
	Label    string `json:"label"`
	Used     int64  `json:"used"`
	Table    string `json:"table"` // gpt, dos, or "" when there is none
	Whole    bool   `json:"whole"` // one file system over the whole drive, such as a stick with an ISO on it
	FS       string `json:"fs"`    // which file system that is
	Parts    []Part `json:"parts"`
	Gaps     []gap  `json:"gaps"`
	mounts   []string
	children []string
	number   int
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
}

func driveID(path string, size int64, model, serial string) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%s|%s", path, size, model, serial)))
	return hex.EncodeToString(h[:10])
}
