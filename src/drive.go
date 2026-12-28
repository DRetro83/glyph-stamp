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
	mounts   []string
	children []string
	number   int
}

func driveID(path string, size int64, model, serial string) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%s|%s", path, size, model, serial)))
	return hex.EncodeToString(h[:10])
}
