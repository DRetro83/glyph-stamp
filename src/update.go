package main

// A newer Glyph Stamp: look on GitHub at the start, say so, and only replace the file when asked.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Newer struct {
	Version string `json:"version"`
	Can     bool   `json:"can"` // it can replace itself here
	found   Found
}

var tagRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)$`)

// newerThan compares 1.2.3 with 1.2.4; anything that is not such a number is never newer.
func newerThan(a, b string) bool {
	x, y := tagRe.FindStringSubmatch(a), tagRe.FindStringSubmatch(b)
	if x == nil || y == nil {
		return false
	}
	for i := 1; i < 4; i++ {
		n, _ := strconv.Atoi(x[i])
		m, _ := strconv.Atoi(y[i])
		if n != m {
			return n > m
		}
	}
	return false
}

func findNewer(ctx context.Context, self string) (*Newer, error) {
	t, err := text(ctx, githubAPI+"/repos/DRetro83/glyph-stamp/releases?per_page=20")
	if err != nil {
		return nil, err
	}
	var rel []struct {
		Tag    string `json:"tag_name"`
		Draft  bool
		Assets []struct {
			Name, Digest string
			Size         int64
			URL          string `json:"browser_download_url"`
		}
	}
	if err := json.Unmarshal([]byte(t), &rel); err != nil {
		return nil, err
	}
	var best *Newer
	have := version
	for _, r := range rel {
		if r.Draft || !newerThan(r.Tag, have) {
			continue
		}
		n := &Newer{Version: strings.TrimPrefix(r.Tag, "v")}
		for _, a := range r.Assets {
			if s, ok := strings.CutPrefix(a.Digest, "sha256:"); a.Name == "Glyph-Stamp.sh" && ok && len(s) == 64 {
				n.found = Found{URL: a.URL, File: a.Name, Size: a.Size, Sum: s}
				n.Can = canReplace(self)
			}
		}
		best, have = n, r.Tag
	}
	return best, nil
}

// canReplace: only the .sh this was started from, in a folder we may write.
func canReplace(self string) bool {
	st, err := os.Stat(self)
	if self == "" || err != nil || !st.Mode().IsRegular() || !strings.HasSuffix(self, ".sh") {
		return false
	}
	f, err := os.CreateTemp(filepath.Dir(self), ".test-*")
	if err != nil {
		return false
	}
	f.Close()
	return os.Remove(f.Name()) == nil
}

func replaceSelf(ctx context.Context, self string, n Newer, step func(string, int64, int64)) error {
	part := self + ".new"
	_ = os.Remove(part)
	defer os.Remove(part) // gone already when all went well
	if err := fetch(ctx, n.found, part, 0, step); err != nil {
		return err
	}
	s, err := hashFile(ctx, part, func(at int64) { step("hash", at, n.found.Size) })
	if err != nil {
		return err
	}
	if s != n.found.Sum {
		return fail("sum", "")
	}
	if err := os.Chmod(part, 0o755); err != nil && !os.IsPermission(err) { // exFAT has no such thing
		return fail("folder", err)
	}
	if err := os.Rename(part, self); err != nil {
		return fail("folder", err)
	}
	return nil
}

func (a *App) lookNewer() {
	n, err := findNewer(context.Background(), a.self)
	a.Lock()
	defer a.Unlock()
	if err != nil {
		a.checked = "err"
		return
	}
	a.checked = "ok"
	if !a.updated {
		a.newer = n
	}
}

// restart starts the new file and ends this one.
func (a *App) restart() {
	start(asUser("sh", a.self))
	time.AfterFunc(300*time.Millisecond, func() { close(a.quit) })
}
