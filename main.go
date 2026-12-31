package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const version = "2.1.1"

//go:embed web
var webFS embed.FS

var (
	token   string
	subs    = map[chan []byte]bool{}
	subMu   sync.Mutex
	lastSub = time.Now()
	active  int
)

// emit tells every open window that something changed.
func emit(kind string, v any) {
	b, _ := json.Marshal(map[string]any{"kind": kind, "data": v})
	subMu.Lock()
	defer subMu.Unlock()
	for c := range subs {
		select {
		case c <- b:
		default:
		}
	}
}

type api func(ctx context.Context, body json.RawMessage) (any, error)

func on[T any](f func(context.Context, T) (any, error)) api {
	return func(ctx context.Context, raw json.RawMessage) (any, error) {
		var q T
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &q); err != nil {
				return nil, err
			}
		}
		return f(ctx, q)
	}
}

type none struct{}

func public(s Settings) map[string]any {
	chans := []map[string]any{}
	for _, c := range s.Channels {
		chans = append(chans, map[string]any{"name": c.Name, "url": c.URL, "added": c.Added, "season": c.Season, "verified": c.Verified})
	}
	return map[string]any{"version": version, "updates": s.Updates, "newest": newestNow(), "lastFolder": s.LastFolder, "mode": s.Mode, "library": s.Library, "showFmt": s.ShowFmt, "showTree": s.ShowTree, "seasonDirs": s.SeasonDirs, "showDirs": s.ShowDirs, "view": s.View,
		"movieFmt": s.MovieFmt, "movieTree": s.MovieTree, "movieDirs": s.MovieDirs, "hasTmdb": s.TMDBKey != "", "mediaFolders": s.MediaFolders, "mediaKinds": libraryKinds(), "watch": s.Watch, "tidy": s.Tidy, "dupes": s.Dupes, "hasTvdb": s.TVDBKey != "", "hasOmdb": s.OMDbKey != "", "hasAcoustid": s.AcoustID != "", "hasAnidb": s.AniDBClient != "", "hasAcoustidUser": s.AcoustIDUser != "", "hasTvdbPin": s.TVDBPin != "",
		"musicFmt": s.MusicFmt, "musicTree": s.MusicTree, "movieSource": s.MovieSource, "source": s.ShowSource, "sources": sources(), "ytFolder": s.YTFolder, "ytQuality": s.YTQuality,
		"ytOK": s.YTOK, "ytThumb": s.YTThumb, "ytSubs": s.YTSubs, "ytPause": s.YTPause, "ytPauseSecs": s.YTPauseSecs, "channels": chans, "tools": toolsReady(), "jobs": jobList()}
}

var renameMu sync.Mutex

var routes = map[string]api{
	"state": on(func(_ context.Context, _ none) (any, error) { return public(settings()), nil }),
	"settings": on(func(_ context.Context, q map[string]json.RawMessage) (any, error) {
		// Only the fields sent change; lists the app keeps for itself can't be set here.
		delete(q, "channels")
		delete(q, "downloaded")
		delete(q, "dupes")
		b, _ := json.Marshal(q)
		var bad error
		err := editSettings(func(s *Settings) {
			n := *s
			n.MediaKinds = maps.Clone(s.MediaKinds)
			if bad = json.Unmarshal(b, &n); bad == nil {
				*s = n
			}
		})
		return public(settings()), errors.Join(bad, err)
	}),
	"defaults": on(func(_ context.Context, _ none) (any, error) {
		err := editSettings(useDefaults)
		return public(settings()), err
	}),
	"pick": on(func(_ context.Context, q struct {
		Title, Start string
		Several      bool
	}) (any, error) {
		p, err := pickFolders(q.Title, strings.Trim(strings.TrimSpace(q.Start), `"`), q.Several)
		return map[string][]string{"paths": p}, err
	}),
	"browse": on(func(_ context.Context, q struct{ Path string }) (any, error) { return browse(q.Path) }),
	"scan": on(func(_ context.Context, q struct{ Paths []string }) (any, error) {
		start := time.Now()
		items, failed := scan(q.Paths)
		markExtras(items)
		movieCaptions(items)
		items, held := holdBack(items, 3*time.Second)
		if len(items) > 0 && len(q.Paths) > 0 {
			editSettings(func(s *Settings) {
				s.LastFolder = filepath.Dir(filepath.Clean(strings.Trim(strings.TrimSpace(q.Paths[0]), `"`)))
			})
		}
		return map[string]any{"items": items, "held": held, "failed": failed, "ms": time.Since(start).Milliseconds()}, nil
	}),
	"library": on(func(_ context.Context, _ none) (any, error) { return checkLibrary() }),
	"finished": on(func(_ context.Context, q struct{ Paths []string }) (any, error) {
		sayOK(q.Paths)
		return nil, nil
	}),
	"seen": on(func(_ context.Context, q struct {
		Paths []string
		Undo  bool
	}) (any, error) {
		return nil, markSeen(q.Paths, q.Undo)
	}),
	"search": on(func(ctx context.Context, q struct {
		Name string
		Year int
	}) (any, error) {
		return movies(ctx, q.Name, q.Year)
	}),
	"match": on(func(ctx context.Context, q struct {
		Name  string
		Year  int
		Items []Item
	}) (any, error) {
		return matchShow(ctx, q.Name, q.Year, q.Items)
	}),
	"testkeys": on(func(ctx context.Context, _ none) (any, error) {
		s, out := settings(), map[string]string{}
		if s.TVDBKey != "" {
			if _, err := tvdbToken(ctx, true); err != nil {
				out["tvdb"] = err.Error()
			}
		}
		if s.TMDBKey != "" {
			if _, err := searchMovies(ctx, "Heat", 1995); err != nil {
				out["tmdb"] = err.Error()
			}
		}
		if s.OMDbKey != "" {
			if _, err := omdbMovies(ctx, "Heat", 1995); err != nil {
				out["omdb"] = err.Error()
			}
		}
		if s.AcoustID != "" {
			if _, err := askAcoustID(ctx, url.Values{"trackid": {"9ff43b6a-4f16-427c-93c2-92307ca505e0"}, "meta": {"recordingids"}}); err != nil {
				out["acoustid"] = err.Error()
			}
		}
		return out, nil
	}),
	"music": on(func(ctx context.Context, q struct {
		Paths []string
		Sound bool
	}) (any, error) {
		return musicInfo(ctx, q.Paths, q.Sound, progress())
	}),
	"saved": on(func(_ context.Context, q struct{ Paths []string }) (any, error) {
		return savedInfo(q.Paths, progress()), nil
	}),
	"checkupdate": on(func(ctx context.Context, _ none) (any, error) { return checkRelease(ctx) }),
	"getupdate":   on(func(_ context.Context, _ none) (any, error) { return nil, getRelease(context.Background()) }),
	"update": on(func(_ context.Context, _ none) (any, error) {
		if busy() {
			return nil, errors.New("Downloads are still running. Update when they finish.")
		}
		if !renameMu.TryLock() {
			return nil, errors.New("Files are being renamed. Update when that finishes.")
		}
		if err := applyUpdate(true); err != nil {
			renameMu.Unlock()
			return nil, err
		}
		time.AfterFunc(300*time.Millisecond, func() { os.Exit(0) })
		return nil, nil
	}),
	"quit": on(func(_ context.Context, _ none) (any, error) {
		if busy() || !renameMu.TryLock() {
			return nil, errors.New("Spool is busy")
		}
		time.AfterFunc(200*time.Millisecond, func() { os.Exit(0) }) // the lock is kept, so nothing new starts
		return nil, nil
	}),
	"plan": on(func(ctx context.Context, q PlanRequest) (any, error) {
		q.sets = map[string]Set{}
		if s := settings(); s.Watch && s.Tidy {
			q.roots, q.kinds, q.showDir = libraryRoots(), libraryKinds(), s.ShowDirs
		}
		files, dirs, err := planAll(ctx, q)
		return map[string]any{"files": files, "sets": q.sets, "dirs": dirs}, err
	}),
	"dupes": on(func(_ context.Context, q struct{ From string }) (any, error) { return dupesPlace(q.From), nil }),
	"setdupes": on(func(_ context.Context, q struct{ Path string }) (any, error) {
		err := setDupes(q.Path)
		return public(settings()), err
	}),
	"compare": on(func(ctx context.Context, q struct{ A, B string }) (any, error) { return compare(ctx, q.A, q.B) }),
	"folders": on(func(_ context.Context, q struct {
		Files []SeasonFile
		Style string
		Shows string // how the shows' own folders are named
	}) (any, error) {
		out := planFolders(q.Files, q.Style, q.Shows)
		if s := settings(); s.Watch && s.Tidy {
			out = acrossShows(q.Files, out, &filer{roots: libraryRoots(), kinds: libraryKinds()})
		}
		return out, nil
	}),
	"rename": on(func(_ context.Context, q struct{ Moves, Folders []Move }) (any, error) {
		if !renameMu.TryLock() {
			return nil, errors.New("A rename is already running")
		}
		defer renameMu.Unlock()
		if len(q.Moves)+len(q.Folders) == 0 {
			return nil, errors.New("There's nothing left to rename")
		}
		b, err := runBatch(q.Moves, q.Folders, progress())
		seenAfter(b)
		return b, err
	}),
	"undo": on(func(_ context.Context, q struct {
		IDs  []string
		Only map[string][]string // for one rename, just these shows
	}) (any, error) {
		if !renameMu.TryLock() {
			return nil, errors.New("A rename is already running")
		}
		defer renameMu.Unlock()
		return undoAll(q.IDs, q.Only, progress())
	}),
	"history": on(func(_ context.Context, _ none) (any, error) { return history(), nil }),
	"setup": on(func(_ context.Context, q struct{ Update bool }) (any, error) {
		return nil, installTools(context.Background(), q.Update)
	}),
	"ytlist": on(func(ctx context.Context, q struct {
		URL   string
		Limit int
		Saved bool // the copy from last time, if there is one
	}) (any, error) {
		if q.Saved {
			return listSaved(q.URL, q.Limit), nil
		}
		return listNow(ctx, q.URL, q.Limit)
	}),
	"ytguide": on(func(ctx context.Context, q struct {
		Show   string
		Videos []Video
	}) (any, error) {
		return guideFor(ctx, q.Show, q.Videos), nil
	}),
	"guide": on(func(ctx context.Context, c Candidate) (any, error) {
		eps, err := episodes(ctx, c)
		return slices.DeleteFunc(slices.Clone(eps), func(e Episode) bool { return e.Number < 1 }), err
	}),
	"ytowned": on(func(_ context.Context, q struct {
		Show   string
		Videos []Video
	}) (any, error) {
		return owned(q.Show, q.Videos), nil
	}),
	// ytseasons ties a show to its YouTube playlists, or unties it if the link is empty.
	"ytseasons": on(func(ctx context.Context, q struct {
		Show  string
		Link  string
		Items []Item
	}) (any, error) {
		if q.Link == "" {
			return nil, editSettings(func(s *Settings) {
				s.ShowLinks = maps.Clone(s.ShowLinks)
				delete(s.ShowLinks, norm(q.Show))
			})
		}
		c := ytCandidate(q.Show, q.Link)
		eps, err := ytSeasons(ctx, q.Show, q.Link)
		if err != nil {
			return nil, err
		}
		n := len(matchTitles(q.Show, q.Items, eps))
		if n == 0 {
			return nil, errors.New("None of your files have a title that's in those playlists")
		}
		err = tieShow(q.Show, c.URL)
		return Fit{Candidate: c, Total: len(q.Items), Found: n}, err
	}),
	"ytsuggest": on(func(ctx context.Context, q struct{ Name string }) (any, error) {
		if !isName(strings.TrimSpace(q.Name)) {
			return []Playlist{}, nil
		}
		return channelsNamed(ctx, q.Name)
	}),
	"yttie": on(func(_ context.Context, q struct{ Show, Link string }) (any, error) {
		return nil, tieShow(q.Show, q.Link)
	}),
	"ytretry": on(func(_ context.Context, q struct{ ID string }) (any, error) { retry(q.ID); return nil, nil }),
	"ytget": on(func(_ context.Context, q struct {
		Show   string
		Videos []Video
		Link   string
	}) (any, error) {
		if err := ytDownload(q.Show, q.Videos); err != nil || q.Link == "" {
			return nil, err
		}
		return nil, tieShow(q.Show, q.Link)
	}),
	"ytstop":  on(func(_ context.Context, _ none) (any, error) { ytStop(); return nil, nil }),
	"ytcheck": on(func(ctx context.Context, _ none) (any, error) { return checkChannels(ctx), nil }),
	"follow": on(func(_ context.Context, q struct {
		Listing Listing
		Name    string
		Season  int
		Reverse bool
	}) (any, error) {
		u, err := cleanYT(q.Listing.URL)
		if err != nil {
			return nil, err
		}
		q.Listing.URL = u
		err = follow(q.Listing, q.Name, q.Season, q.Reverse)
		return public(settings()), err
	}),
	"unfollow": on(func(_ context.Context, q struct{ URL string }) (any, error) {
		err := editSettings(func(s *Settings) {
			s.Channels = slices.DeleteFunc(slices.Clone(s.Channels), func(c Channel) bool { return c.URL == q.URL })
		})
		return public(settings()), err
	}),
	"show": on(func(_ context.Context, q struct{ Path string }) (any, error) {
		if fi, err := os.Stat(q.Path); err == nil && fi.IsDir() {
			showFolder(q.Path)
			return nil, nil
		}
		return nil, errors.New("That folder can't be opened")
	}),
}

// steps tells the window how far along one part of a longer job is. Each call to the
// function it returns counts one more.
func steps(say string, total int) func() {
	var mu sync.Mutex
	last, done := time.Now(), 0
	return func() {
		mu.Lock()
		defer mu.Unlock()
		if done++; done == total || time.Since(last) > 80*time.Millisecond {
			last = time.Now()
			emit("step", map[string]any{"say": say, "done": done, "total": total})
		}
	}
}

var (
	nowMu   sync.Mutex
	nowLast time.Time
)

// nowOn tells the window which file or folder is being renamed, a few times a second.
func nowOn(to string) {
	nowMu.Lock()
	defer nowMu.Unlock()
	if time.Since(nowLast) > 90*time.Millisecond {
		nowLast = time.Now()
		emit("now", filepath.Base(to))
	}
}

func progress() func(int, int) {
	var mu sync.Mutex
	last := time.Time{}
	return func(done, total int) {
		mu.Lock()
		defer mu.Unlock()
		if done == total || time.Since(last) > 80*time.Millisecond {
			last = time.Now()
			emit("rename", map[string]int{"done": done, "total": total})
		}
	}
}

func browse(p string) (any, error) {
	type out struct {
		Path   string   `json:"path"`
		Up     string   `json:"up"`
		Dirs   []string `json:"dirs"`
		Files  int      `json:"files"`
		Drives []string `json:"drives"`
	}
	o := out{Dirs: []string{}, Drives: drives()}
	p = strings.Trim(strings.TrimSpace(p), `"`)
	if p == "" {
		if h, err := os.UserHomeDir(); err == nil {
			p = h
		}
	}
	o.Path = filepath.Clean(p)
	if u := filepath.Dir(o.Path); u != o.Path {
		o.Up = u
	}
	l, err := os.ReadDir(o.Path)
	if err != nil {
		return o, fmt.Errorf("Can't open %s: %s", o.Path, plain(err))
	}
	for _, e := range l {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && !strings.HasPrefix(e.Name(), "$") {
			o.Dirs = append(o.Dirs, e.Name())
		} else if isMedia(e.Name()) {
			o.Files++
		}
	}
	sort.Slice(o.Dirs, func(i, j int) bool { return natural(o.Dirs[i], o.Dirs[j]) })
	return o, nil
}

func handler(host string) http.Handler {
	web, _ := fs.Sub(webFS, "web")
	files := http.FileServerFS(web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only this computer, only our own window: other sites can't reach in.
		if r.Host != host {
			http.Error(w, "wrong host", 403)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		name, isAPI := strings.CutPrefix(r.URL.Path, "/api/")
		if !isAPI {
			files.ServeHTTP(w, r)
			return
		}
		key := r.Header.Get("X-Spool")
		if name == "events" {
			key = r.URL.Query().Get("t")
		}
		if subtle.ConstantTimeCompare([]byte(key), []byte(token)) != 1 {
			http.Error(w, "not allowed", 403)
			return
		}
		if name == "events" {
			events(w, r)
			return
		}
		f, ok := routes[name]
		if !ok || r.Method != "POST" {
			http.NotFound(w, r)
			return
		}
		subMu.Lock()
		active++
		subMu.Unlock()
		defer func() { subMu.Lock(); active--; lastSub = time.Now(); subMu.Unlock() }()
		var raw json.RawMessage
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<20)).Decode(&raw); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		res, err := f(r.Context(), raw)
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			w.WriteHeader(422)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		json.NewEncoder(w).Encode(res)
	})
}

func events(w http.ResponseWriter, r *http.Request) {
	c := make(chan []byte, 512)
	subMu.Lock()
	subs[c] = true
	subMu.Unlock()
	defer func() { subMu.Lock(); delete(subs, c); lastSub = time.Now(); subMu.Unlock() }()
	w.Header().Set("Content-Type", "text/event-stream")
	rc := http.NewResponseController(w)
	fmt.Fprint(w, ": hi\n\n")
	rc.Flush()
	beat := time.NewTicker(10 * time.Second)
	defer beat.Stop()
	for {
		select {
		case b := <-c:
			fmt.Fprintf(w, "data: %s\n\n", b)
		case <-beat.C:
			fmt.Fprint(w, ": beat\n\n")
		case <-r.Context().Done():
			return
		}
		if rc.Flush() != nil {
			return
		}
	}
}

// idle reports whether every window is closed and nothing is running.
func idle() bool {
	subMu.Lock()
	defer subMu.Unlock()
	return len(subs) == 0 && active == 0 && time.Since(lastSub) > 30*time.Second && !busy()
}

func main() {
	os.MkdirAll(dataDir, 0o755)
	if settle() {
		return
	}
	tidyFolder()
	if _, _, old, err := updatePaths(); err == nil {
		time.AfterFunc(5*time.Second, func() { os.Remove(old) }) // the version this one replaced
	}
	size := int64(0)
	if updateReady(&size); updateReady(&size) && applyUpdate(false) == nil {
		return // a new version was waiting, and it's now starting
	}
	runFile := filepath.Join(dataDir, "running.json")
	if b, err := os.ReadFile(runFile); err == nil && os.Getenv("SPOOL_PORT") == "" {
		var u string
		if json.Unmarshal(b, &u) == nil {
			// A copy of this version is reused. An older one is asked to close,
			// so opening a new version always gets you the new version.
			if v := running(u, "state"); v == version {
				openWindow(u)
				return
			} else if v != "" {
				running(u, "quit")
				time.Sleep(600 * time.Millisecond)
				if running(u, "state") == v && newer(v, "0.4") { // busy with a rename or download
					openWindow(u)
					return
				}
			}
		}
	}
	loadSettings()
	b := make([]byte, 16)
	rand.Read(b)
	token = env("SPOOL_TOKEN", hex.EncodeToString(b))
	ln, err := net.Listen("tcp", "127.0.0.1:"+env("SPOOL_PORT", "0"))
	if err != nil {
		os.Exit(1)
	}
	addr := ln.Addr().String()
	u := "http://" + addr + "/?t=" + token
	writeJSON(runFile, u)
	go http.Serve(ln, handler(addr))
	go watchUpdates()
	go watchReleases()
	go warmTools()
	fmt.Println(u)
	openWindow(u)
	lastSub = time.Now().Add(30 * time.Second)
	for !idle() {
		time.Sleep(2 * time.Second)
	}
	if b, _ := os.ReadFile(runFile); strings.Contains(string(b), addr) { // unless a newer copy took over
		os.Remove(runFile)
	}
}

// running asks another open copy of Spool something and returns its version, or "".
func running(s, ask string) string {
	u, err := url.Parse(s)
	if err != nil || u.Hostname() != "127.0.0.1" {
		return ""
	}
	req, _ := http.NewRequest("POST", "http://"+u.Host+"/api/"+ask, strings.NewReader("{}"))
	req.Header.Set("X-Spool", u.Query().Get("t"))
	res, err := (&http.Client{Timeout: 2 * time.Second}).Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	var st struct{ Version string }
	json.NewDecoder(res.Body).Decode(&st)
	return st.Version
}
