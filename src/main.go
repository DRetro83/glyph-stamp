// Glyph Stamp: puts an ISO on a USB stick or an IMG on an SD card.
// Part of Glyph, but it runs on its own, on Linux and Windows.
package main

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/ulikunitz/xz"
)

var version = "0.6.0"

//go:embed ui.html
var page string

type Job struct {
	Kind      string   `json:"kind"` // write, save, wipe, part, get, update
	Name      string   `json:"name"`
	Drive     string   `json:"drive"`
	Tab       string   `json:"tab"`
	Steps     []string `json:"steps"`
	Step      string   `json:"step"`
	N         int64    `json:"n"`
	Total     int64    `json:"total"`
	Speed     int64    `json:"speed"`
	End       string   `json:"end"` // "", done, err
	Code      string   `json:"code"`
	Detail    string   `json:"detail"`
	Check     bool     `json:"check"`
	Unchecked bool     `json:"unchecked"` // the download had no checksum
	Touched   bool     `json:"touched"`   // something on the drive was changed
	Out       int64    `json:"out"`       // how big the saved file is
	cancel    context.CancelFunc
	t0        time.Time
	n0        int64
	size      int64 // of the unpacked image, 0 when not known
}

type App struct {
	sync.Mutex
	home    string
	self    string // the .sh this was started from
	newer   *Newer
	updated bool
	checked string // did it look for a newer Glyph Stamp: "", ok, err
	looks   sync.Mutex
	drives  []Drive
	derr    string
	found   map[string]Found
	looking bool
	job     *Job
	seen    time.Time
	opened  bool      // a page has asked for something
	bye     time.Time // the window said it was closing
	quit    chan struct{}
	once    sync.Once
}

func (a *App) close() { a.once.Do(func() { close(a.quit) }) }

func (a *App) step(j *Job, s string, n, total int64) {
	a.Lock()
	defer a.Unlock()
	now := time.Now()
	if j.Step != s || n < j.n0 {
		j.Step, j.t0, j.n0, j.Speed = s, now, n, 0
	}
	if d := now.Sub(j.t0).Seconds(); d >= 1 {
		v := int64(float64(n-j.n0) / d)
		if j.Speed > 0 {
			v = (j.Speed*2 + v) / 3
		}
		j.Speed, j.t0, j.n0 = v, now, n
	}
	j.N, j.Total = n, total
}

// lookDrives: one at a time, so an older answer never replaces a newer one.
func (a *App) lookDrives() {
	a.looks.Lock()
	defer a.looks.Unlock()
	d, err := listDrives(a.home)
	lookInside(d)
	a.Lock()
	defer a.Unlock()
	a.derr = ""
	if err != nil {
		a.derr, d = err.Error(), []Drive{}
	}
	a.drives = d
}

func (a *App) watchDrives() {
	for {
		a.Lock()
		busy := a.job != nil && a.job.End == "" && a.job.Kind != "get"
		a.Unlock()
		if !busy { // don't disturb a drive that is being written
			a.lookDrives()
		}
		time.Sleep(drivePause)
	}
}

func (a *App) lookUp() {
	a.Lock()
	if a.looking {
		a.Unlock()
		return
	}
	a.looking = true
	a.Unlock()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); a.lookNewer() }()
	gate := make(chan bool, 4)
	for _, it := range allItems(a.home) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			gate <- true
			defer func() { <-gate }()
			f, err := resolve(context.Background(), it)
			a.Lock()
			if err != nil {
				if code(err).Code == "net" { // what was found before still counts
					f = a.found[it.ID]
				}
				f.Err = code(err).Code
			}
			a.found[it.ID] = f
			a.Unlock()
		}()
	}
	wg.Wait()
	a.Lock()
	a.looking = false
	a.Unlock()
}

func code(err error) codeErr {
	var c codeErr
	if errors.As(err, &c) {
		return c
	}
	return codeErr{"other", err.Error()}
}

func (a *App) start(j *Job, run func(ctx context.Context, j *Job) error) error {
	a.Lock()
	defer a.Unlock()
	if a.job != nil && a.job.End == "" {
		return fail("running", "")
	}
	ctx, cancel := context.WithCancel(context.Background())
	j.cancel = cancel
	a.job = j
	go func() {
		err := run(ctx, j)
		cancel()
		if j.Kind != "get" { // show what is on it now, not what was
			a.lookDrives()
		}
		a.Lock()
		defer a.Unlock()
		if err != nil {
			c := code(err)
			j.End, j.Code, j.Detail = "err", c.Code, c.Detail
		} else {
			j.End = "done"
		}
	}()
	return nil
}

func (a *App) item(id string) (Item, bool) {
	for _, i := range allItems(a.home) {
		if i.ID == id {
			return i, true
		}
	}
	return Item{}, false
}

// fetchItem makes sure the newest version is in the folder.
func (a *App) fetchItem(ctx context.Context, j *Job, it Item) (string, error) {
	a.step(j, "look", 0, 0)
	f, err := resolve(ctx, it)
	if err != nil {
		if ctx.Err() != nil {
			return "", errStopped
		}
		// no internet: an earlier checked download of the same item will do
		a.Lock()
		old := a.found[it.ID]
		a.Unlock()
		if old.File != "" && have(a.home, it.Tab, old) {
			return target(a.home, it.Tab, old)
		}
		return "", err
	}
	a.Lock()
	a.found[it.ID] = f
	j.Unchecked = j.Unchecked || !f.Safe
	a.Unlock()
	if have(a.home, it.Tab, f) {
		return target(a.home, it.Tab, f)
	}
	return download(ctx, a.home, it.Tab, f, func(s string, n, t int64) { a.step(j, s, n, t) })
}

func (a *App) runHelper(ctx context.Context, j *Job, args []string, feed func(w io.Writer) error) error {
	cmd, err := helperCommand(args)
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
	stop := context.AfterFunc(ctx, func() { in.Close() }) // the helper sees that and stops cleanly
	defer stop()
	feedErr := make(chan error, 1)
	var last msg
	started := false
	sc := bufio.NewScanner(o)
	for sc.Scan() {
		var m msg
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		last = m
		switch m.Phase {
		case "ready":
			if feed != nil && !started {
				started = true
				go func() { feedErr <- feed(in) }()
			}
			a.Lock()
			j.Touched = true
			a.Unlock()
		case "write":
			a.step(j, "write", m.N, j.size)
		case "check", "wipe", "part":
			a.step(j, m.Phase, m.N, m.Total)
		}
	}
	in.Close()
	werr := cmd.Wait()
	if started {
		// a broken image is a better answer than "stopped", which is what the helper then says
		if err := <-feedErr; err != nil && ctx.Err() == nil && code(err).Code == "badfile" {
			return err
		}
	}
	switch {
	case last.Phase == "done":
		return nil
	case last.Phase == "err":
		return fail(last.Code, last.Detail)
	case ctx.Err() != nil:
		return errStopped
	case last.Phase == "":
		return fail("auth", werr)
	}
	return fail("other", werr)
}

func (a *App) write(ctx context.Context, j *Job, p string, d Drive, check, eject bool) error {
	f, err := os.Open(p)
	if err != nil {
		return fail("folder", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return fail("folder", err)
	}
	low := strings.ToLower(p)
	packed := strings.HasSuffix(low, ".xz") || strings.HasSuffix(low, ".gz")
	size := st.Size()
	if packed {
		size = unpackedSize(f, low)
	}
	a.Lock()
	j.size = size
	a.Unlock()
	if size > d.Size {
		return fail("small", size)
	}
	if !packed && j.Tab == "iso" && !startsFromUSB(p) {
		return fail("notusb", "")
	}
	args := []string{"write", "--id", d.ID, "--home", a.home, fmt.Sprintf("--check=%v", check), fmt.Sprintf("--eject=%v", eject)}
	return a.runHelper(ctx, j, args, func(w io.Writer) error {
		var r io.Reader = bufio.NewReaderSize(f, 4<<20)
		var err error
		switch {
		case strings.HasSuffix(low, ".xz"):
			r, err = xz.NewReader(r)
		case strings.HasSuffix(low, ".gz"):
			r, err = gzip.NewReader(r)
		}
		b := make([]byte, 1<<20)
		for err == nil {
			var n int
			n, err = io.ReadFull(r, b)
			if n > 0 {
				if werr := writeFrame(w, b[:n]); werr != nil {
					return werr
				}
			}
		}
		if err != io.EOF && err != io.ErrUnexpectedEOF {
			if c, ok := w.(io.Closer); ok {
				c.Close()
			}
			return fail("badfile", err)
		}
		return writeFrame(w, nil)
	})
}

// unpackedSize reads how big a packed image will be from its end; 0 when it can't tell.
func unpackedSize(f *os.File, name string) int64 {
	defer f.Seek(0, io.SeekStart)
	end, err := f.Seek(0, io.SeekEnd)
	if err != nil || end < 32 {
		return 0
	}
	if !strings.HasSuffix(name, ".xz") { // gzip itself only keeps the size modulo 4 GB
		return gzSize(io.NewSectionReader(f, 0, end))
	}
	var foot [12]byte
	if _, err := f.ReadAt(foot[:], end-12); err != nil || foot[10] != 'Y' || foot[11] != 'Z' {
		return 0
	}
	back := (int64(uint32(foot[4])|uint32(foot[5])<<8|uint32(foot[6])<<16|uint32(foot[7])<<24) + 1) * 4
	if back > 64<<20 || back > end-12 {
		return 0
	}
	idx := make([]byte, back)
	if _, err := f.ReadAt(idx, end-12-back); err != nil || idx[0] != 0 {
		return 0
	}
	pos := 1
	num := func() (v int64, ok bool) {
		for s := 0; s < 63 && pos < len(idx); s += 7 {
			b := idx[pos]
			pos++
			v |= int64(b&0x7f) << s
			if b < 0x80 {
				return v, true
			}
		}
		return 0, false
	}
	n, ok := num()
	var total int64
	for ; ok && n > 0; n-- {
		if _, ok = num(); ok {
			var u int64
			u, ok = num()
			total += u
		}
	}
	if !ok {
		return 0
	}
	return total
}

var palRe = regexp.MustCompile(`(?m)^GLYPH_([A-Z]+)=["']?(#[0-9a-fA-F]{6})["']?\s*$`)

// glyphColours: on a Glyph desktop the window takes Glyph's own colours.
func glyphColours() string {
	c, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(c, "glyph", "palette.env"))
	if err != nil {
		return ""
	}
	names := map[string]string{"LO": "lo", "PANEL": "panel", "VIEW": "view", "WIN": "win", "HOV": "hov", "HI": "hi", "DIM": "dim",
		"TITLE": "tan", "TEXT": "text", "AMBER": "amber", "TINK": "tink", "ROSE": "rose", "ROSEHI": "rosehi", "GREEN": "green", "GREENHI": "greenhi", "OLIVE": "olive"}
	s := ""
	for _, m := range palRe.FindAllStringSubmatch(string(b), -1) {
		if n := names[m[1]]; n != "" {
			s += "--" + n + ":" + m[2] + ";"
		}
	}
	return s
}

func (a *App) handler(root, host string) http.Handler {
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	post := func(name string, do func(q map[string]any) error) {
		mux.HandleFunc("POST "+root+"api/"+name, func(w http.ResponseWriter, r *http.Request) {
			var q map[string]any
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&q); err != nil {
				http.Error(w, "json", 400)
				return
			}
			if err := do(q); err != nil {
				reply(w, map[string]any{"code": code(err).Code, "detail": code(err).Detail})
				return
			}
			reply(w, map[string]any{"code": ""})
		})
	}
	str := func(q map[string]any, k string) string { s, _ := q[k].(string); return s }
	yes := func(q map[string]any, k string) bool { b, _ := q[k].(bool); return b }

	mux.HandleFunc("GET "+root+"{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; img-src data:; form-action 'none'; frame-ancestors 'none'; base-uri 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		g := glyphColours()
		if g != "" {
			g = ":root{" + g + "}"
		}
		_, _ = io.WriteString(w, strings.Replace(page, "/*GLYPH*/", g, 1))
	})
	mux.HandleFunc("GET "+root+"api/state", func(w http.ResponseWriter, r *http.Request) {
		files := listFiles(a.home)
		items := allItems(a.home)
		a.Lock()
		defer a.Unlock()
		a.seen, a.opened = time.Now(), true
		type row struct {
			Item
			Found *Found `json:"found"`
		}
		rows := []row{}
		for _, i := range items {
			x := row{Item: i}
			if f, ok := a.found[i.ID]; ok {
				f.Have = f.File != "" && have(a.home, i.Tab, f)
				x.Found = &f
			}
			rows = append(rows, x)
		}
		reply(w, map[string]any{"os": runtime.GOOS, "version": version, "home": a.home, "free": freeSpace(a.home), "drives": a.drives,
			"driveError": a.derr, "canAsk": canAsk(), "newer": a.newer, "updated": a.updated, "checked": a.checked, "old": oldFiles(a.home, items, a.found), "items": rows, "files": files, "looking": a.looking, "job": a.job})
	})
	drive := func(q map[string]any) (Drive, error) {
		a.Lock()
		defer a.Unlock()
		for _, d := range a.drives {
			if d.ID == str(q, "drive") {
				return d, nil
			}
		}
		return Drive{}, fail("gone", "")
	}
	post("write", func(q map[string]any) error {
		d, err := drive(q)
		if err != nil {
			return err
		}
		check, eject := yes(q, "check"), yes(q, "eject")
		j := &Job{Kind: "write", Drive: d.Name, Check: check}
		steps := []string{"auth", "write"}
		if check {
			steps = append(steps, "check")
		}
		if it, ok := a.item(str(q, "item")); ok {
			j.Name, j.Tab, j.Steps = it.Name, it.Tab, append([]string{"dl"}, steps...)
			return a.start(j, func(ctx context.Context, j *Job) error {
				p, err := a.fetchItem(ctx, j, it)
				if err != nil {
					return err
				}
				return a.write(ctx, j, p, d, check, eject)
			})
		}
		for _, f := range listFiles(a.home) {
			if f.Rel == str(q, "file") {
				j.Name, j.Tab, j.Steps = f.Name, f.Tab, steps
				return a.start(j, func(ctx context.Context, j *Job) error {
					return a.write(ctx, j, filepath.Join(a.home, filepath.FromSlash(f.Rel)), d, check, eject)
				})
			}
		}
		return fail("nofile", "")
	})
	post("save", func(q map[string]any) error {
		d, err := drive(q)
		if err != nil {
			return err
		}
		return a.start(&Job{Kind: "save", Drive: d.Name, Steps: []string{"auth", "save", "check"}}, func(ctx context.Context, j *Job) error { return a.save(ctx, j, d) })
	})
	post("wipe", func(q map[string]any) error {
		d, err := drive(q)
		if err != nil {
			return err
		}
		fs := str(q, "fs")
		return a.start(&Job{Kind: "wipe", Drive: d.Name, Name: fs, Steps: []string{"auth", "wipe"}}, func(ctx context.Context, j *Job) error {
			return a.runHelper(context.Background(), j, []string{"wipe", "--id", d.ID, "--home", a.home, "--fs", fs, "--uid", fmt.Sprint(max(0, userID()))}, nil)
		})
	})
	post("part", func(q map[string]any) error {
		d, err := drive(q)
		if err != nil {
			return err
		}
		n := func(k string) int64 { f, _ := q[k].(float64); return int64(f) }
		c := Change{Op: str(q, "op"), Table: str(q, "table"), Num: int(n("num")), Start: n("start"), Size: n("size"), Format: str(q, "fs"), Label: str(q, "label")}
		if c.Label == "" {
			c.Label = "USB"
		}
		if c.Format == "fat32" {
			c.Label = strings.ToUpper(c.Label)
		}
		if !labelOK.MatchString(c.Label) {
			return fail("label", "")
		}
		if err := checkChange(d, c); err != nil {
			return err
		}
		return a.start(&Job{Kind: "part", Drive: d.Name, Name: c.Op, Steps: []string{"auth", "part"}}, func(ctx context.Context, j *Job) error {
			return a.runHelper(context.Background(), j, []string{"part", "--id", d.ID, "--home", a.home, "--uid", fmt.Sprint(max(0, userID())), "--op", c.Op, "--table", c.Table,
				"--num", fmt.Sprint(c.Num), "--start", fmt.Sprint(c.Start), "--size", fmt.Sprint(c.Size), "--fs", c.Format, "--label", c.Label}, nil)
		})
	})
	post("get", func(q map[string]any) error { // download only: one item, or everything
		var todo []Item
		if it, ok := a.item(str(q, "item")); ok {
			todo = []Item{it}
		} else if yes(q, "all") {
			todo = allItems(a.home)
		} else {
			return fail("nofile", "")
		}
		return a.start(&Job{Kind: "get", Steps: []string{"dl"}}, func(ctx context.Context, j *Job) error {
			var bad []string
			var last error
			for i, it := range todo {
				a.Lock()
				j.Name, j.Detail = it.Name, fmt.Sprintf("%d/%d", i+1, len(todo))
				a.Unlock()
				if _, err := a.fetchItem(ctx, j, it); err != nil {
					if ctx.Err() != nil || code(err).Code == "space" {
						return err
					}
					bad, last = append(bad, it.Name), err
				}
			}
			if len(bad) > 0 {
				if len(todo) == 1 {
					return last
				}
				return fail("some", strings.Join(bad, ", "))
			}
			return nil
		})
	})
	post("update", func(map[string]any) error {
		a.Lock()
		n := a.newer
		a.Unlock()
		if n == nil || !n.Can {
			return fail("nofile", "")
		}
		return a.start(&Job{Kind: "update", Name: "Glyph Stamp " + n.Version, Steps: []string{"dl"}}, func(ctx context.Context, j *Job) error {
			if err := replaceSelf(ctx, a.self, *n, func(s string, at, t int64) { a.step(j, s, at, t) }); err != nil {
				return err
			}
			a.Lock()
			a.newer, a.updated = nil, true
			a.Unlock()
			return nil
		})
	})
	post("restart", func(map[string]any) error {
		a.Lock()
		defer a.Unlock()
		if !a.updated || (a.job != nil && a.job.End == "") {
			return fail("running", "")
		}
		a.updated = false // once
		a.restart()
		return nil
	})
	post("stop", func(map[string]any) error {
		a.Lock()
		defer a.Unlock()
		if a.job != nil && a.job.End == "" && a.job.Kind != "wipe" && a.job.Kind != "part" {
			a.job.cancel()
		}
		return nil
	})
	post("clear", func(map[string]any) error {
		a.Lock()
		defer a.Unlock()
		if a.job != nil && a.job.End != "" {
			a.job = nil
		}
		return nil
	})
	post("add", func(q map[string]any) error {
		it := Item{Tab: str(q, "tab"), Dev: str(q, "dev"), Own: true}
		it.Name = strings.Join(strings.Fields(strings.NewReplacer("|", " ", "\x00", "").Replace(str(q, "name"))), " ")
		if it.Name == "" || len(it.Name) > 120 {
			return fail("noname", "")
		}
		if it.Tab == "img" {
			it.Dev = ""
		} else if it.Tab != "iso" || !devs[it.Dev] {
			return fail("usage", "")
		}
		src, err := checkSource(it.Tab, strings.ReplaceAll(str(q, "src"), "|", "%7C"))
		if err != nil {
			return err
		}
		it.Src = src
		if err := saveOwn(a.home, append(ownItems(a.home), it)); err != nil {
			return fail("folder", err)
		}
		go a.lookUp()
		return nil
	})
	post("remove", func(q map[string]any) error {
		var keep []Item
		for _, i := range ownItems(a.home) {
			if i.ID != str(q, "item") {
				keep = append(keep, i)
			}
		}
		return saveOwn(a.home, keep)
	})
	post("look", func(map[string]any) error { go a.lookUp(); return nil })
	post("clean", func(q map[string]any) error {
		rels := map[string]bool{}
		l, _ := q["files"].([]any)
		for _, x := range l {
			if s, ok := x.(string); ok {
				rels[s] = true
			}
		}
		return a.clean(rels)
	})
	post("folder", func(q map[string]any) error {
		tab := "iso"
		if str(q, "tab") == "img" {
			tab = "img"
		}
		openFolder(dirOf(a.home, tab))
		return nil
	})
	post("bye", func(map[string]any) error { // closed, or only reloaded: the main loop finds out
		a.Lock()
		defer a.Unlock()
		a.bye = time.Now()
		return nil
	})
	post("quit", func(map[string]any) error {
		a.Lock()
		defer a.Unlock()
		if a.job != nil && a.job.End == "" {
			return fail("running", "")
		}
		time.AfterFunc(300*time.Millisecond, a.close)
		return nil
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// other websites can't reach this: they don't know the secret path, and the name must be ours
		if r.Host != host || !strings.HasPrefix(r.URL.Path, root) {
			http.NotFound(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func pickHome(want string) string {
	if want == "" {
		if e, err := os.Executable(); err == nil {
			want = filepath.Dir(e)
		}
	}
	if w, err := filepath.Abs(want); err == nil {
		want = w
	}
	ok := func(d string) bool {
		for _, t := range []string{"iso", "img"} {
			if os.MkdirAll(dirOf(d, t), 0o755) != nil {
				return false
			}
		}
		f, err := os.CreateTemp(dirOf(d, "iso"), ".test-*")
		if err != nil {
			return false
		}
		f.Close()
		return os.Remove(f.Name()) == nil
	}
	if ok(want) {
		return want
	}
	h, _ := os.UserHomeDir() // a read-only place: use a folder at home
	h = filepath.Join(h, "Glyph-Stamp")
	if ok(h) {
		return h
	}
	return want
}

func main() {
	args := os.Args[1:]
	if len(args) > 1 && args[0] == "helper" {
		os.Exit(helper(args[1:]))
	}
	home, self, browser, tab := "", "", true, false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--home":
			if i++; i < len(args) {
				home = args[i]
			}
		case "--self":
			if i++; i < len(args) {
				self = args[i]
			}
		case "--browser": // a normal tab instead of a window of its own
			tab = true
		case "--no-browser":
			browser = false
		case "--version":
			fmt.Println("Glyph Stamp", version)
			return
		case "--list": // which drives it would offer; changes nothing
			d, err := listDrives(home)
			if err != nil {
				fmt.Println(err)
				os.Exit(1)
			}
			for _, x := range d {
				fmt.Printf("%s  %s  %s  %.1f GB  %s\n", x.Path, x.Kind, x.Name, float64(x.Size)/1e9, x.Label)
			}
			return
		}
	}
	if elevate(args) {
		return
	}
	a := &App{home: pickHome(home), self: self, found: map[string]Found{}, drives: []Drive{}, quit: make(chan struct{}), seen: time.Now()}
	if _, err := os.Stat(filepath.Join(a.home, "library.txt")); err != nil {
		_ = saveOwn(a.home, nil)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		complain("Glyph Stamp: " + err.Error())
		os.Exit(1)
	}
	var secret [16]byte
	_, _ = rand.Read(secret[:])
	root := "/" + hex.EncodeToString(secret[:]) + "/"
	host := l.Addr().String()
	go a.watchDrives()
	go a.lookUp()
	go func() {
		srv := &http.Server{Handler: a.handler(root, host), ReadHeaderTimeout: 10 * time.Second}
		_ = srv.Serve(l)
	}()
	u := "http://" + host + root
	fmt.Println("Glyph Stamp", version, "·", a.home)
	fmt.Println("If no window opens, go to:", u)
	if browser {
		a.show(u, tab)
	}
	for {
		select {
		case <-a.quit:
			return
		case <-time.After(time.Second):
			a.Lock()
			closed := !a.bye.IsZero() && time.Since(a.bye) > 5*time.Second && a.seen.Before(a.bye.Add(1500*time.Millisecond))
			idle := (closed || time.Since(a.seen) > 5*time.Minute) && (a.job == nil || a.job.End != "") // first finish what is running
			a.Unlock()
			if idle { // the window was closed
				return
			}
		}
	}
}

// show opens the window, and falls back to a normal browser tab when nothing appears.
func (a *App) show(u string, tab bool) {
	c := windowCommand(u + "#window")
	if tab || c == nil {
		openURL(u)
		return
	}
	ended := make(chan bool, 1)
	if c.Start() != nil {
		openURL(u)
		return
	}
	go func() { _ = c.Wait(); ended <- true }()
	go func() {
		late := time.After(20 * time.Second)
		for {
			select {
			case <-ended: // closed, or it handed the window to a browser that was already open
				a.Lock()
				if a.opened { // still open? then the page keeps asking, and this does nothing
					a.bye = time.Now()
				}
				ok := a.opened
				a.Unlock()
				if ok {
					return
				}
				ended = nil
				late = time.After(5 * time.Second)
			case <-late:
				a.Lock()
				ok := a.opened
				a.Unlock()
				if !ok {
					openURL(u)
					return
				}
				late = nil // it is there; now only wait for its end
				if ended == nil {
					return
				}
			}
		}
	}()
}

func start(c *exec.Cmd) {
	if c.Start() == nil {
		go func() { _ = c.Wait() }()
	}
}
