package main

// Older versions of what you downloaded: only ever thrown away when you say so.

import (
	"math/big"
	"os"
	"path/filepath"
	"regexp"
)

type OldFile struct {
	Rel  string `json:"rel"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	New  string `json:"new"` // the newer one that is in the folder
}

var numRe = regexp.MustCompile(`\d+`)

// olderName: is A the same file as B with a lower version in its name? glyph-1.0.9.iso is older than glyph-1.0.33.iso.
func olderName(a, b string) bool {
	if numRe.ReplaceAllString(a, "#") != numRe.ReplaceAllString(b, "#") {
		return false
	}
	x, y := numRe.FindAllString(a, -1), numRe.FindAllString(b, -1)
	for i := range x {
		n, _ := new(big.Int).SetString(x[i], 10)
		m, _ := new(big.Int).SetString(y[i], 10)
		if c := n.Cmp(m); c != 0 {
			return c < 0
		}
	}
	return false
}

// oldFiles: only files that Glyph Stamp downloaded itself (they have a .sha256 next to them), when the newest
// version of the same item is there too. What you put in the folder yourself is never in it.
func oldFiles(home string, items []Item, found map[string]Found) []OldFile {
	r := []OldFile{}
	for _, tab := range []string{"iso", "img"} {
		dir := dirOf(home, tab)
		current := map[string]bool{}
		var newest []string
		for _, i := range items {
			f, ok := found[i.ID]
			if i.Tab != tab || !ok || f.File == "" {
				continue
			}
			current[f.File] = true
			if have(home, tab, f) {
				newest = append(newest, f.File)
			}
		}
		if len(newest) == 0 {
			continue
		}
		list, _ := os.ReadDir(dir)
		for _, e := range list {
			if !e.Type().IsRegular() || !fits(tab, e.Name()) || current[e.Name()] {
				continue
			}
			if st, err := os.Lstat(filepath.Join(dir, e.Name()+".sha256")); err != nil || !st.Mode().IsRegular() {
				continue
			}
			for _, n := range newest {
				if olderName(e.Name(), n) {
					if st, err := e.Info(); err == nil {
						r = append(r, OldFile{Rel: filepath.Base(dir) + "/" + e.Name(), Name: e.Name(), Size: st.Size(), New: n})
					}
					break
				}
			}
		}
	}
	return r
}

// clean removes what is in RELS and still an older version right now.
func (a *App) clean(rels map[string]bool) error {
	items := allItems(a.home)
	a.Lock()
	defer a.Unlock()
	if a.job != nil && a.job.End == "" {
		return fail("running", "")
	}
	for _, o := range oldFiles(a.home, items, a.found) {
		if !rels[o.Rel] {
			continue
		}
		p := filepath.Join(a.home, filepath.FromSlash(o.Rel))
		if err := os.Remove(p); err != nil {
			return fail("folder", err)
		}
		_ = os.Remove(p + ".sha256")
	}
	return nil
}
