package main

// The library: what can be put on a drive, where it comes from, and the folders ISO and IMG.

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	debianBase = "https://cdimage.debian.org"
	githubAPI  = "https://api.github.com"
	allowPlain = false // http:// is only for the test build
)

type Item struct {
	ID   string `json:"id"`
	Tab  string `json:"tab"` // iso, img
	Dev  string `json:"dev"` // pc64, pc32, arm64, arm32 ("" for img)
	Name string `json:"name"`
	Src  string `json:"src"`
	Own  bool   `json:"own"`
}

var builtin = []Item{
	{"glyph", "iso", "pc64", "Glyph OS", "github:DRetro83/glyph#glyph-iso", false},
	{"gnome", "iso", "pc64", "Debian GNOME", "debian:live-gnome", false},
	{"kde", "iso", "pc64", "Debian KDE Plasma", "debian:live-kde", false},
	{"xfce", "iso", "pc64", "Debian Xfce", "debian:live-xfce", false},
	{"net64", "iso", "pc64", "Debian netinst", "debian:netinst-amd64", false},
	{"net32", "iso", "pc32", "Debian netinst", "debian12:netinst-i386", false},
	{"neta64", "iso", "arm64", "Debian netinst", "debian:netinst-arm64", false},
	{"neta32", "iso", "arm32", "Debian netinst", "debian:netinst-armhf", false},
	{"rp6", "img", "", "Glyph handheld (Retroid Pocket 6)", "github:DRetro83/glyph-handheld#rp6", false},
}

// Found is what the internet says about an item right now.
type Found struct {
	URL  string `json:"-"`
	File string `json:"file"`
	Size int64  `json:"size"`
	Sum  string `json:"-"`
	Safe bool   `json:"safe"` // there is a sha256 to check it with
	Err  string `json:"err"`
	Have bool   `json:"have"` // this very file is in the folder, checked
}

type File struct {
	Rel  string `json:"rel"`
	Tab  string `json:"tab"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	Full int64  `json:"full"` // unpacked, when that is known
	USB  bool   `json:"usb"`  // can start from a stick when copied as it is
}

var isoRe = regexp.MustCompile(`(?i)\.iso$`)
var imgRe = regexp.MustCompile(`(?i)\.img(\.xz|\.gz)?$`)

func fits(tab, name string) bool {
	if tab == "img" {
		return imgRe.MatchString(name)
	}
	return isoRe.MatchString(name)
}

func dirOf(home, tab string) string { return filepath.Join(home, strings.ToUpper(tab)) }

// ---- library.txt: one line per item, "iso | pc64 | Name | source"

var repoRe = regexp.MustCompile(`^[A-Za-z0-9][\w.-]*/[\w.-]+(#[\w.-]+)?$`)
var devs = map[string]bool{"pc64": true, "pc32": true, "arm64": true, "arm32": true}

func checkSource(tab, src string) (string, error) {
	src = strings.TrimSpace(src)
	u := strings.TrimSuffix(strings.TrimSuffix(src, "/"), ".git")
	u = strings.TrimPrefix(u, "https://github.com/")
	u = strings.TrimPrefix(strings.TrimPrefix(u, "github:"), "github.com/")
	if repoRe.MatchString(u) {
		return "github:" + u, nil
	}
	p, err := url.Parse(src)
	if err != nil || p.Host == "" || p.User != nil || !(p.Scheme == "https" || (allowPlain && p.Scheme == "http")) {
		return "", fail("link", "")
	}
	if !fits(tab, path.Base(p.Path)) {
		return "", fail("linktype", "")
	}
	return src, nil
}

func ownItems(home string) []Item {
	b, _ := os.ReadFile(filepath.Join(home, "library.txt"))
	var r []Item
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(strings.TrimPrefix(l, "\ufeff"))
		f := strings.SplitN(l, "|", 4)
		if strings.HasPrefix(l, "#") || len(f) != 4 {
			continue
		}
		for i := range f {
			f[i] = strings.TrimSpace(f[i])
		}
		it := Item{Tab: strings.ToLower(f[0]), Dev: strings.ToLower(f[1]), Name: f[2], Own: true}
		if it.Tab == "img" {
			it.Dev = ""
		} else if it.Tab != "iso" || !devs[it.Dev] {
			continue
		}
		src, err := checkSource(it.Tab, f[3])
		if err != nil || it.Name == "" {
			continue
		}
		it.Src = src
		h := sha256.Sum256([]byte(it.Tab + it.Dev + it.Name + src))
		it.ID = "own" + hex.EncodeToString(h[:6])
		r = append(r, it)
	}
	return r
}

const libHead = `# Glyph Stamp: your own library. One line per item:
#   iso | pc64 | Arch Linux | https://geo.mirror.pkgbuild.com/iso/latest/archlinux-x86_64.iso
#   img | -    | My image   | name/project          (the newest .img of a GitHub project)
# Second column: pc64, pc32, arm64 or arm32 (for img: -)

`

func saveOwn(home string, items []Item) error {
	var b strings.Builder
	b.WriteString(libHead)
	for _, i := range items {
		d := i.Dev
		if d == "" {
			d = "-"
		}
		fmt.Fprintf(&b, "%s | %s | %s | %s\n", i.Tab, d, i.Name, i.Src)
	}
	p := filepath.Join(home, "library.txt")
	if err := os.WriteFile(p+".new", []byte(b.String()), 0o644); err != nil {
		return err
	}
	return os.Rename(p+".new", p)
}

// ---- the folders

func listFiles(home string) []File {
	r := []File{}
	for _, tab := range []string{"iso", "img"} {
		root := dirOf(home, tab)
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() || !fits(tab, d.Name()) || len(r) > 500 {
				return nil
			}
			st, err := d.Info()
			if err != nil {
				return nil
			}
			rel, _ := filepath.Rel(home, p)
			x := File{Rel: filepath.ToSlash(rel), Tab: tab, Name: d.Name(), Size: st.Size(), USB: tab == "img" || startsFromUSB(p)}
			if tab == "img" && !strings.HasSuffix(strings.ToLower(p), ".img") {
				if f, err := os.Open(p); err == nil {
					x.Full = unpackedSize(f, strings.ToLower(p))
					f.Close()
				}
			}
			r = append(r, x)
			return nil
		})
	}
	return r
}

// startsFromUSB: an ISO made for USB has a boot record in its first 512 bytes. Windows' ISOs do not.
func startsFromUSB(p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	var b [512]byte
	if _, err := io.ReadFull(f, b[:]); err != nil {
		return false
	}
	return b[510] == 0x55 && b[511] == 0xaa
}

// ---- looking it up

var client = &http.Client{
	Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 30 * time.Second, TLSHandshakeTimeout: 20 * time.Second},
	CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" && !allowPlain {
			return errors.New("redirect to http")
		}
		if len(via) > 8 {
			return errors.New("too many redirects")
		}
		return nil
	},
}

func get(ctx context.Context, method, u string, h map[string]string) (*http.Response, error) {
	q, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return nil, err
	}
	q.Header.Set("User-Agent", "glyph-stamp/"+version)
	for k, v := range h {
		q.Header.Set(k, v)
	}
	return client.Do(q)
}

func text(ctx context.Context, u string) (string, error) {
	c, stop := context.WithTimeout(ctx, 40*time.Second)
	defer stop()
	r, err := get(c, "GET", u, nil)
	if err != nil {
		return "", fail("net", err)
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return "", fail("net", fmt.Sprint(r.StatusCode, " ", u))
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		return "", fail("net", err)
	}
	return string(b), nil
}

var sumRe = regexp.MustCompile(`^([0-9a-fA-F]{64})(?:[ \t]+[*]?(?:\./)?(.+?))?\s*$`)

func sums(t string) map[string]string {
	r := map[string]string{}
	for _, l := range strings.Split(t, "\n") {
		if m := sumRe.FindStringSubmatch(l); m != nil {
			r[path.Base(m[2])] = strings.ToLower(m[1])
		}
	}
	return r
}

func headSize(ctx context.Context, u string) int64 {
	c, stop := context.WithTimeout(ctx, 40*time.Second)
	defer stop()
	r, err := get(c, "HEAD", u, nil)
	if err != nil {
		return 0
	}
	r.Body.Close()
	if r.StatusCode != 200 || r.ContentLength < 0 {
		return 0
	}
	return r.ContentLength
}

func resolve(ctx context.Context, it Item) (Found, error) {
	kind, rest, _ := strings.Cut(it.Src, ":")
	switch kind {
	case "debian", "debian12":
		what, arch, _ := strings.Cut(rest, "-")
		var dir, pat string
		if what == "live" {
			dir, pat = "/debian-cd/current-live/amd64/iso-hybrid/", `^debian-live-[\d.]+-amd64-`+arch+`\.iso$`
		} else {
			dir, pat = "/debian-cd/current/"+arch+"/iso-cd/", `^debian-[\d.]+-`+arch+`-netinst\.iso$`
		}
		if kind == "debian12" { // the last one for 32-bit pcs: the highest 12.x in the archive
			t, err := text(ctx, debianBase+"/cdimage/archive/")
			if err != nil {
				return Found{}, err
			}
			best := -1
			for _, m := range regexp.MustCompile(`href="12\.(\d+)\.0/"`).FindAllStringSubmatch(t, -1) {
				if n, _ := strconv.Atoi(m[1]); n > best {
					best = n
				}
			}
			if best < 0 {
				return Found{}, fail("notfound", "")
			}
			dir = fmt.Sprintf("/cdimage/archive/12.%d.0/%s/iso-cd/", best, arch)
		}
		t, err := text(ctx, debianBase+dir+"SHA256SUMS")
		if err != nil {
			return Found{}, err
		}
		re := regexp.MustCompile(pat)
		for f, s := range sums(t) {
			if re.MatchString(f) {
				u := debianBase + dir + f
				return Found{URL: u, File: f, Sum: s, Safe: true, Size: headSize(ctx, u)}, nil
			}
		}
		return Found{}, fail("notfound", "")
	case "github":
		repo, tag, _ := strings.Cut(rest, "#")
		t, err := text(ctx, githubAPI+"/repos/"+repo+"/releases?per_page=50")
		if err != nil {
			return Found{}, err
		}
		var rel []struct {
			Tag    string `json:"tag_name"`
			Draft  bool
			Assets []struct {
				Name, Digest, State string
				Size                int64
				URL                 string    `json:"browser_download_url"`
				Updated             time.Time `json:"updated_at"`
			}
		}
		if err := json.Unmarshal([]byte(t), &rel); err != nil {
			return Found{}, fail("net", err)
		}
		var f Found
		var newest time.Time
		sumURL := map[string]string{}
		for _, r := range rel {
			if r.Draft || (tag != "" && r.Tag != tag) {
				continue
			}
			for _, a := range r.Assets {
				sumURL[a.URL] = a.URL
				if fits(it.Tab, a.Name) && a.Updated.After(newest) {
					newest = a.Updated
					f = Found{URL: a.URL, File: a.Name, Size: a.Size}
					if s, ok := strings.CutPrefix(a.Digest, "sha256:"); ok && len(s) == 64 {
						f.Sum = s
					}
				}
			}
		}
		if f.File == "" {
			return Found{}, fail("notfound", "")
		}
		if u := sumURL[f.URL+".sha256"]; f.Sum == "" && u != "" {
			if t, err := text(ctx, u); err == nil {
				for _, s := range sums(t) {
					f.Sum = s
				}
			}
		}
		f.Safe = f.Sum != ""
		return f, nil
	default: // a plain link: look for a checksum next to it
		u, err := url.Parse(it.Src)
		if err != nil {
			return Found{}, fail("link", "")
		}
		f := Found{URL: it.Src, File: path.Base(u.Path), Size: headSize(ctx, it.Src)}
		for _, n := range []string{f.File + ".sha256", "SHA256SUMS", "sha256sums.txt", "sha256sum.txt", f.File + ".sha256sum"} {
			v := *u
			v.Path, v.RawPath, v.RawQuery = path.Join(path.Dir(u.Path), n), "", ""
			t, err := text(ctx, v.String())
			if err != nil {
				continue
			}
			m := sums(t)
			if s := m[f.File]; s != "" {
				f.Sum = s
			} else if s := m["."]; s != "" && strings.HasPrefix(n, f.File) { // only the number
				f.Sum = s
			}
			if f.Sum != "" {
				break
			}
		}
		f.Safe = f.Sum != ""
		return f, nil
	}
}

var nameOK = regexp.MustCompile(`^[^\x00-\x1f<>:"/\\|?*]{1,200}$`)

// target: where the file goes, or an error when the name is not a plain file name.
func target(home, tab string, f Found) (string, error) {
	if !nameOK.MatchString(f.File) || strings.HasPrefix(f.File, ".") || !fits(tab, f.File) {
		return "", fail("name", f.File)
	}
	return filepath.Join(dirOf(home, tab), f.File), nil
}

// have: is this very file in the folder? Next to a checked download is a small .sha256 file.
func have(home, tab string, f Found) bool {
	p, err := target(home, tab, f)
	if err != nil {
		return false
	}
	st, err := os.Stat(p)
	if err != nil || (f.Size > 0 && st.Size() != f.Size) {
		return false
	}
	if f.Sum == "" {
		return f.Size > 0
	}
	b, _ := os.ReadFile(p + ".sha256")
	for _, s := range sums(string(b)) {
		return s == f.Sum
	}
	return false
}

func hashFile(ctx context.Context, p string, step func(int64)) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	b := make([]byte, 4<<20)
	var n int64
	for {
		if ctx.Err() != nil {
			return "", errStopped
		}
		k, err := f.Read(b)
		h.Write(b[:k])
		n += int64(k)
		step(n)
		if err == io.EOF {
			return hex.EncodeToString(h.Sum(nil)), nil
		}
		if err != nil {
			return "", err
		}
	}
}

func note(p, sum string) { // a missing note only means: check again next time
	_ = os.WriteFile(p+".sha256", []byte(sum+"  "+filepath.Base(p)+"\n"), 0o644)
}

// download gets the file into the folder, going on where an earlier try stopped, and checks it.
func download(ctx context.Context, home, tab string, f Found, step func(phase string, n, t int64)) (string, error) {
	p, err := target(home, tab, f)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", fail("folder", err)
	}
	if st, err := os.Stat(p); err == nil && f.Sum != "" && (f.Size == 0 || st.Size() == f.Size) {
		s, err := hashFile(ctx, p, func(n int64) { step("hash", n, st.Size()) }) // put there by hand
		if err != nil {
			return "", err
		}
		if s == f.Sum {
			note(p, s)
			return p, nil
		}
	}
	part := p + ".part"
	for try := 0; ; try++ {
		var at int64
		if st, err := os.Stat(part); err == nil {
			at = st.Size()
		}
		if at > 0 && (f.Sum == "" || (f.Size > 0 && at > f.Size)) { // can't be sure it is the same file
			_ = os.Remove(part)
			at = 0
		}
		resumed := at > 0
		if free := freeSpace(filepath.Dir(p)); f.Size > 0 && free >= 0 && free < f.Size-at {
			return "", fail("space", f.Size-at)
		}
		if f.Size == 0 || at < f.Size {
			if err := fetch(ctx, f, part, at, step); err != nil {
				return "", err
			}
		}
		if f.Sum != "" {
			st, err := os.Stat(part)
			if err != nil {
				return "", fail("folder", err)
			}
			s, err := hashFile(ctx, part, func(n int64) { step("hash", n, st.Size()) })
			if err != nil {
				return "", err
			}
			if s != f.Sum {
				_ = os.Remove(part)
				if resumed && try == 0 { // the first half was of an older version
					continue
				}
				return "", fail("sum", "")
			}
		}
		_ = os.Remove(p + ".sha256")
		_ = os.Remove(p) // Windows does not rename over a file
		if err := os.Rename(part, p); err != nil {
			return "", fail("folder", err)
		}
		if f.Sum != "" {
			note(p, f.Sum)
		}
		return p, nil
	}
}

func fetch(ctx context.Context, f Found, part string, at int64, step func(string, int64, int64)) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	h := map[string]string{}
	if at > 0 {
		h["Range"] = fmt.Sprintf("bytes=%d-", at)
	}
	r, err := get(ctx, "GET", f.URL, h)
	if err != nil {
		if ctx.Err() != nil {
			return errStopped
		}
		return fail("net", err)
	}
	defer r.Body.Close()
	mode := os.O_CREATE | os.O_WRONLY
	switch {
	case r.StatusCode == 206 && at > 0 && strings.HasPrefix(r.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", at)):
		mode |= os.O_APPEND
	case r.StatusCode == 200:
		at = 0
		mode |= os.O_TRUNC
	default:
		return fail("net", r.Status)
	}
	total := f.Size
	if total == 0 && r.ContentLength > 0 {
		total = at + r.ContentLength
	}
	o, err := os.OpenFile(part, mode, 0o644)
	if err != nil {
		return fail("folder", err)
	}
	defer o.Close()
	quiet := time.AfterFunc(60*time.Second, func() { cancel(errors.New("quiet")) }) // no data for a minute
	defer quiet.Stop()
	w := bufio.NewWriterSize(o, 1<<20)
	b := make([]byte, 256<<10)
	n := at
	for {
		k, err := r.Body.Read(b)
		if k > 0 {
			quiet.Reset(60 * time.Second)
			if _, err := w.Write(b[:k]); err != nil {
				return fail("folder", err)
			}
			n += int64(k)
			step("dl", n, total)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			_ = w.Flush()
			if ctx.Err() != nil && context.Cause(ctx).Error() != "quiet" {
				return errStopped
			}
			return fail("net", err)
		}
	}
	if err := w.Flush(); err != nil {
		return fail("folder", err)
	}
	if total > 0 && n != total {
		return fail("net", "incomplete")
	}
	return o.Sync()
}

func allItems(home string) []Item {
	own := ownItems(home)
	sort.SliceStable(own, func(i, j int) bool { return strings.ToLower(own[i].Name) < strings.ToLower(own[j].Name) })
	return append(append([]Item{}, builtin...), own...)
}
