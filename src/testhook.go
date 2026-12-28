//go:build stamptest && linux

package main

// Only in the test build: a loop device counts as a USB stick, and Debian and GitHub are a small
// server on this computer. The released program is built without this file.

import (
	"os"
	"strings"
)

func init() {
	allowTest = func(name string) bool {
		l := os.Getenv("UW_LOOP")
		return l != "" && strings.HasPrefix(name, "loop") && strings.Contains(l, name)
	}
	if b := os.Getenv("UW_WEB"); b != "" {
		debianBase, githubAPI, allowPlain = b, b+"/api", true
	}
}
