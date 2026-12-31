package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

func toolsDir() string { return filepath.Join(dataDir, "tools") }

func tool(name string) string {
	file := name
	if runtime.GOOS == "windows" {
		file += ".exe"
	}
	if p := filepath.Join(toolsDir(), name, file); name == "yt-dlp" && exists(p) {
		return p // the unpacked downloader, which starts faster
	}
	return filepath.Join(toolsDir(), file)
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func unpackedReady() bool { return filepath.Dir(tool("yt-dlp")) != toolsDir() }

func toolsReady() bool {
	for _, t := range []string{"yt-dlp", "deno", "ffmpeg", "ffprobe"} {
		if _, err := os.Stat(tool(t)); err != nil {
			return false
		}
	}
	return true
}

type part struct {
	label, url, sums string
	size             int64    // roughly, for the progress bar
	pick             []string // files to take out of a zip
	folder           string   // or the folder to unpack all of it into
}

var parts = []part{
	{"Downloader", "https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp_win.zip",
		"https://github.com/yt-dlp/yt-dlp/releases/latest/download/SHA2-256SUMS", 24e6, nil, "yt-dlp"},
	{"YouTube helper", "https://github.com/denoland/deno/releases/latest/download/deno-x86_64-pc-windows-msvc.zip",
		"https://github.com/denoland/deno/releases/latest/download/deno-x86_64-pc-windows-msvc.zip.sha256sum", 44e6, []string{"deno.exe"}, ""},
	{"Video joiner", "https://github.com/yt-dlp/FFmpeg-Builds/releases/download/latest/ffmpeg-master-latest-win64-gpl.zip",
		"https://github.com/yt-dlp/FFmpeg-Builds/releases/download/latest/checksums.sha256", 208e6, []string{"ffmpeg.exe", "ffprobe.exe"}, ""},
}

var toolMu sync.Mutex

// installTools downloads the YouTube tools and checks each against its published checksum.
func installTools(ctx context.Context, onlyDownloader bool) error {
	if !toolMu.TryLock() {
		return errors.New("Setup is already running")
	}
	defer toolMu.Unlock()
	if err := os.MkdirAll(toolsDir(), 0o755); err != nil {
		return err
	}
	list := parts
	if onlyDownloader {
		list = parts[:1]
	}
	for i, p := range list {
		if err := installPart(ctx, p, i+1, len(list)); err != nil {
			return fmt.Errorf("%s: %w", p.label, err)
		}
	}
	return nil
}

// installQuietly swaps in the unpacked downloader behind the scenes.
func installQuietly(ctx context.Context) {
	if toolMu.TryLock() {
		defer toolMu.Unlock()
		installPart(ctx, parts[0], 0, 0) // if it fails, the one already here keeps working
	}
}

func fetch(ctx context.Context, u string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err == nil && res.StatusCode != 200 {
		res.Body.Close()
		return nil, fmt.Errorf("download failed with error %d", res.StatusCode)
	}
	return res, err
}

func installPart(ctx context.Context, p part, n, of int) error {
	res, err := fetch(ctx, p.sums)
	if err != nil {
		return err
	}
	sums, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	res.Body.Close()
	if err != nil {
		return err
	}
	want := checksum(string(sums), filepath.Base(p.url))
	if want == "" {
		return errors.New("no published checksum found, so it wasn't installed")
	}
	if res, err = fetch(ctx, p.url); err != nil {
		return err
	}
	defer res.Body.Close()
	tmp := filepath.Join(toolsDir(), "download.tmp")
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	total := res.ContentLength
	if total <= 0 {
		total = p.size
	}
	h, got, last := sha256.New(), int64(0), time.Now()
	buf := make([]byte, 1<<20)
	for {
		k, rerr := res.Body.Read(buf)
		if k > 0 {
			h.Write(buf[:k])
			if _, err := f.Write(buf[:k]); err != nil {
				f.Close()
				return err
			}
			if got += int64(k); n > 0 && time.Since(last) > 200*time.Millisecond {
				last = time.Now()
				emit("setup", map[string]any{"label": p.label, "step": n, "of": of, "pct": 100 * got / total})
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			return rerr
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != want {
		return errors.New("the download didn't match its published checksum, so it wasn't installed")
	}
	z, err := zip.OpenReader(tmp)
	if err != nil {
		return err
	}
	defer z.Close()
	if p.folder != "" {
		return unpack(z, p.folder)
	}
	for _, want := range p.pick {
		ok := false
		for _, e := range z.File {
			if strings.HasSuffix("/"+e.Name, "/"+want) {
				if err := unzip(e, filepath.Join(toolsDir(), want)); err != nil {
					return err
				}
				ok = true
			}
		}
		if !ok {
			return errors.New(want + " is missing from the download")
		}
	}
	return nil
}

// unpack puts a whole zip in its own folder, then swaps that for the one in use.
func unpack(z *zip.ReadCloser, name string) error {
	to := filepath.Join(toolsDir(), name)
	fresh, old := to+".new", to+".old"
	os.RemoveAll(fresh)
	os.RemoveAll(old)
	defer os.RemoveAll(fresh)
	for _, e := range z.File {
		if strings.HasSuffix(e.Name, "/") {
			continue
		}
		if !filepath.IsLocal(filepath.FromSlash(e.Name)) {
			return errors.New("the download has a file outside its folder, so it wasn't installed")
		}
		p := filepath.Join(fresh, filepath.FromSlash(e.Name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := unzip(e, p); err != nil {
			return err
		}
	}
	if exists(to) {
		if err := os.Rename(to, old); err != nil {
			return errors.New("the downloader is in use. Try again when YouTube is finished")
		}
	}
	if err := os.Rename(fresh, to); err != nil {
		os.Rename(old, to)
		return err
	}
	os.RemoveAll(old)
	os.Remove(to + ".exe") // the single-file one it replaces
	return nil
}

func unzip(e *zip.File, to string) error {
	r, err := e.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	f, err := os.OpenFile(to+".new", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return replace(to+".new", to)
}

func replace(from, to string) error { return os.Rename(from, to) }

var reHash = regexp.MustCompile(`(?i)\b[0-9a-f]{64}\b`)

func checksum(list, file string) string {
	lines := strings.Split(list, "\n")
	for _, l := range lines {
		if f := strings.Fields(l); len(f) == 2 && strings.TrimPrefix(f[1], "*") == file {
			return strings.ToLower(f[0])
		}
	}
	// Deno publishes one checksum per file, in PowerShell's layout.
	if strings.Contains(list, file) {
		if all := reHash.FindAllString(list, -1); len(all) == 1 {
			return strings.ToLower(all[0])
		}
	}
	return ""
}

type Video struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	URL      string  `json:"url"`
	Duration float64 `json:"duration"`
	Have     bool    `json:"have"`
	Season   int     `json:"season"`          // used only when Ep is set
	Ep       int     `json:"ep"`              // 0 means number it by upload date
	Aired    string  `json:"aired,omitempty"` // the exact day, when YouTube gives it
}

type Playlist struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
	Fans  int64  `json:"fans,omitempty"` // subscribers, for a channel

	Verified bool `json:"verified,omitempty"` // has YouTube's check mark
}

type Listing struct {
	Name   string  `json:"name"`
	Title  string  `json:"title"`
	URL    string  `json:"url"`
	Many   bool    `json:"many"` // a channel or playlist, so it can be followed
	Videos []Video `json:"videos"`

	Playlists []Playlist `json:"playlists"` // a channel's playlists
	Choices   []Playlist `json:"choices"`   // channels to pick from, when a name was typed
	Channel   string     `json:"channel"`   // for a single video, where it came from
	Within    string     `json:"within"`    // and the playlist its link mentioned
	Verified  bool       `json:"verified"`  // the channel has YouTube's check mark
	Fans      int64      `json:"fans"`      // and this many subscribers

	partial bool // its playlists couldn't be read
}

var reChannel = regexp.MustCompile(`^/(@[^/]+|channel/[^/]+|c/[^/]+|user/[^/]+)(?:/(featured|playlists|videos|shorts|streams))?/?$`)

// cleanYT accepts YouTube links only and points channel links at their videos.
func cleanYT(s string) (string, error) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "@") && !strings.ContainsAny(s, "/ ") {
		s = "https://www.youtube.com/" + s
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", errors.New("That isn't a link")
	}
	h := strings.ToLower(u.Hostname())
	if h != "youtu.be" && h != "youtube.com" && !strings.HasSuffix(h, ".youtube.com") {
		return "", errors.New("Paste a YouTube link: a video, playlist or channel")
	}
	u.Scheme = "https"
	if m := reChannel.FindStringSubmatch(u.Path); m != nil {
		tab := "videos"
		if m[2] == "shorts" || m[2] == "streams" {
			tab = m[2]
		}
		u.Path, u.RawQuery = "/"+m[1]+"/"+tab, ""
	}
	return u.String(), nil
}

func ytArgs(more ...string) []string {
	return append([]string{"--ignore-config", "--encoding", "utf-8", "--no-warnings", "--js-runtimes", "deno:" + tool("deno"), "--ffmpeg-location", toolsDir()}, more...)
}

// ytJSON asks yt-dlp for the contents of a page without downloading any video.
func ytJSON(ctx context.Context, link string, limit int) ([]byte, error) {
	args := ytArgs("--flat-playlist", "-J")
	if limit > 0 {
		args = append(args, "--playlist-end", fmt.Sprint(limit))
	}
	if strings.Contains(link, "watch?") {
		args = append(args, "--no-playlist")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := quiet(exec.CommandContext(ctx, tool("yt-dlp"), append(args, "--", link)...))
	cmd.Cancel = func() error { stop(cmd); return nil }
	var out, bad bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &bad
	if err := cmd.Run(); err != nil {
		return nil, errors.New(ytError(bad.String()))
	}
	return out.Bytes(), nil
}

func ytList(ctx context.Context, link string, limit int, playlists bool) (Listing, error) {
	l := Listing{Videos: []Video{}, Playlists: []Playlist{}}
	if !toolsReady() {
		return l, errors.New("Set up the YouTube tools first")
	}
	if name := strings.TrimSpace(link); playlists && isName(name) {
		return findChannels(ctx, name)
	}
	link, err := cleanYT(link)
	if err != nil {
		return l, err
	}
	u, _ := url.Parse(link)
	channel := reChannel.FindStringSubmatch(u.Path)
	if channel == nil || !playlists {
		raw, err := ytJSON(ctx, link, limit)
		if err != nil {
			return l, err
		}
		return parseListing(raw, link)
	}
	// A channel: fetch its videos and its playlists side by side.
	var lists []Playlist
	var name string
	var missed bool
	done := make(chan bool)
	go func() {
		defer close(done)
		raw, err := ytJSON(ctx, "https://www.youtube.com/"+channel[1]+"/playlists", 0)
		if missed = err != nil; !missed {
			lists, name = parsePlaylists(raw)
		}
	}()
	raw, err := ytJSON(ctx, link, limit)
	<-done
	if err == nil {
		l, err = parseListing(raw, link)
	}
	if err != nil && len(lists) == 0 {
		return l, err
	}
	l.URL, l.Many, l.partial = link, true, missed || err != nil
	if l.Name == "" {
		l.Name = name
	}
	l.Playlists = append([]Playlist{}, lists...)
	return l, nil
}

// isName tells "Mr.Beast" from a link or an @handle.
func isName(s string) bool {
	low := strings.ToLower(s)
	return s != "" && !strings.HasPrefix(s, "@") && !strings.Contains(s, "/") && !strings.Contains(low, "youtube.com") && !strings.Contains(low, "youtu.be")
}

var (
	namesMu  sync.Mutex
	namesFor = map[string][]Playlist{} // searches already made since Spool opened
)

// channelsNamed looks a creator up by name, as YouTube's own channel search does.
func channelsNamed(ctx context.Context, name string) ([]Playlist, error) {
	key := strings.ToLower(strings.Join(strings.Fields(name), " "))
	namesMu.Lock()
	got, ok := namesFor[key]
	namesMu.Unlock()
	if ok || kept("name", key, 24*time.Hour, &got) {
		return got, nil
	}
	if !toolsReady() {
		return nil, errors.New("Set up the YouTube tools first")
	}
	raw, err := ytJSON(ctx, "https://www.youtube.com/results?"+url.Values{"search_query": {name}, "sp": {"EgIQAg=="}}.Encode(), 8)
	if err != nil {
		return nil, err
	}
	got = append([]Playlist{}, parseChannels(raw)...)
	namesMu.Lock()
	namesFor[key] = got
	namesMu.Unlock()
	if len(got) > 0 {
		keep("name", key, got)
	}
	return got, nil
}

func findChannels(ctx context.Context, name string) (Listing, error) {
	l := Listing{Videos: []Video{}, Playlists: []Playlist{}}
	var err error
	if l.Choices, err = channelsNamed(ctx, name); err == nil && len(l.Choices) == 0 {
		err = errors.New("No channel found with that name. Try pasting its link.")
	}
	return l, err
}

func parseChannels(raw []byte) []Playlist {
	var top struct {
		Entries []struct {
			ID, Title, Channel, URL string
			Fans                    float64 `json:"channel_follower_count"`
			Verified                bool    `json:"channel_is_verified"`
		}
	}
	if json.Unmarshal(raw, &top) != nil {
		return nil
	}
	var out []Playlist
	for _, e := range top.Entries {
		u, err := url.Parse(e.URL)
		if err != nil || !strings.HasPrefix(u.Path, "/channel/") && !strings.HasPrefix(u.Path, "/@") {
			continue
		}
		if e.Title == "" {
			e.Title = e.Channel
		}
		if clean, err := cleanYT(e.URL); err == nil && e.Title != "" {
			out = append(out, Playlist{ID: e.ID, Title: e.Title, URL: clean, Fans: int64(e.Fans), Verified: e.Verified})
		}
	}
	return out
}

func parsePlaylists(raw []byte) ([]Playlist, string) {
	var top struct {
		Channel, Uploader string
		Entries           []struct{ ID, Title, URL string }
	}
	if json.Unmarshal(raw, &top) != nil {
		return nil, ""
	}
	var out []Playlist
	for _, e := range top.Entries {
		if u, err := url.Parse(e.URL); err == nil && e.Title != "" {
			if id := u.Query().Get("list"); id != "" {
				out = append(out, Playlist{ID: id, Title: e.Title, URL: "https://www.youtube.com/playlist?list=" + url.QueryEscape(id)})
			}
		}
	}
	if top.Channel == "" {
		top.Channel = top.Uploader
	}
	return out, top.Channel
}

func parseListing(raw []byte, link string) (Listing, error) {
	l := Listing{URL: link, Videos: []Video{}, Playlists: []Playlist{}}
	type entry struct {
		ID, Title, Type, Channel, Uploader string
		Duration                           float64
		LiveStatus                         string `json:"live_status"`
		Availability                       string
		ChannelURL                         string  `json:"channel_url"`
		IEKey                              string  `json:"ie_key"`
		Verified                           bool    `json:"channel_is_verified"`
		Fans                               float64 `json:"channel_follower_count"`
		Kind                               string  `json:"_type"`
		Uploaded                           string  `json:"upload_date"`
		Entries                            []json.RawMessage
	}
	var top entry
	if err := json.Unmarshal(raw, &top); err != nil {
		return l, errors.New("YouTube sent back something unreadable. Try updating the downloader in Settings.")
	}
	have := settings().Downloaded
	add := func(e entry) {
		gone := e.Title == "[Private video]" || e.Title == "[Deleted video]" || e.Availability == "private" || e.Availability == "subscriber_only" || e.Availability == "premium_only"
		if e.ID != "" && !gone && e.LiveStatus != "is_upcoming" && e.LiveStatus != "is_live" {
			v := Video{ID: e.ID, Title: e.Title, URL: "https://www.youtube.com/watch?v=" + e.ID, Duration: e.Duration, Have: slices.Contains(have, e.ID)}
			if d, err := time.Parse("20060102", e.Uploaded); err == nil {
				v.Aired = d.Format(time.DateOnly)
			}
			l.Videos = append(l.Videos, v)
		}
	}
	l.Name, l.Verified, l.Fans = top.Channel, top.Verified, int64(top.Fans)
	if l.Name == "" {
		l.Name = top.Uploader
	}
	if top.Kind != "playlist" {
		add(top)
		l.Channel, _ = cleanYT(top.ChannelURL)
		if u, err := url.Parse(link); err == nil {
			// Lists starting with RD are endless mixes made for one viewer.
			if id := u.Query().Get("list"); id != "" && !strings.HasPrefix(id, "RD") {
				l.Within = "https://www.youtube.com/playlist?list=" + url.QueryEscape(id)
			}
		}
	} else {
		l.Many, l.Title = true, top.Title
		if l.Name == "" {
			l.Name = strings.TrimSuffix(top.Title, " - Videos")
		}
		for _, r := range top.Entries {
			var e entry
			if json.Unmarshal(r, &e) == nil {
				add(e)
			}
		}
	}
	return l, nil
}

func ytError(s string) string {
	msg := ""
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "ERROR:") {
			msg = strings.TrimSpace(strings.TrimPrefix(l, "ERROR:"))
		}
	}
	msg = regexp.MustCompile(`^\[[\w:]+\]\s*(\S+:\s*)?`).ReplaceAllString(msg, "")
	if i := strings.Index(msg, "; please report"); i > 0 {
		msg = msg[:i]
	}
	if msg == "" {
		msg = "YouTube didn't answer. Try again, or update the downloader in Settings."
	}
	return msg
}

type Job struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state"` // waiting, downloading, finishing, done, failed, stopped
	Pct   string `json:"pct"`
	Speed string `json:"speed"`
	Note  string `json:"note"`
	Code  string `json:"code"` // S02E03, or empty when numbered by date
	url   string
	show  string
	vid   Video
}

var (
	jobs    []*Job
	jobMu   sync.Mutex
	jobCmd  *exec.Cmd
	jobBusy bool
)

func jobList() []Job {
	jobMu.Lock()
	defer jobMu.Unlock()
	out := []Job{}
	for _, j := range jobs {
		out = append(out, *j)
	}
	return out
}

func busy() bool { jobMu.Lock(); defer jobMu.Unlock(); return jobBusy }

func setJob(j *Job, f func(*Job)) {
	jobMu.Lock()
	f(j)
	c := *j
	jobMu.Unlock()
	emit("job", c)
}

func ytDownload(show string, vids []Video) error {
	s := settings()
	if !toolsReady() {
		return errors.New("Set up the YouTube tools first")
	}
	if !filepath.IsAbs(s.YTFolder) {
		return errors.New("Choose a folder to save to")
	}
	if fi, err := os.Stat(s.YTFolder); err != nil || !fi.IsDir() {
		return errors.New("The save folder can't be opened: " + s.YTFolder)
	}
	if show = safe(show); show == "" {
		return errors.New("Give the show a name")
	}
	jobMu.Lock()
	defer jobMu.Unlock()
	for _, v := range vids {
		if !regexp.MustCompile(`^[\w-]{6,20}$`).MatchString(v.ID) {
			return errors.New("That video link isn't valid")
		}
		if slices.ContainsFunc(jobs, func(j *Job) bool {
			return j.ID == v.ID && (j.State == "waiting" || j.State == "downloading" || j.State == "finishing")
		}) {
			continue
		}
		jobs = slices.DeleteFunc(jobs, func(j *Job) bool { return j.ID == v.ID })
		j := &Job{ID: v.ID, Title: v.Title, State: "waiting", url: "https://www.youtube.com/watch?v=" + v.ID, show: show, vid: v}
		if v.Ep > 0 {
			j.Code = fmt.Sprintf("S%02dE%02d", v.Season, v.Ep)
		}
		jobs = append(jobs, j)
	}
	if !jobBusy {
		jobBusy = true
		go work()
	}
	return nil
}

var second = time.Second // shorter in tests

// rest is the break between downloads, or 0 when it's switched off in Settings.
// The makers of yt-dlp suggest 5 to 10 seconds, so 7 is the default.
func rest() time.Duration {
	s := settings()
	if !s.YTPause {
		return 0
	}
	return time.Duration(min(max(s.YTPauseSecs, 1), 3600)) * second
}

func nextJob(start bool) *Job {
	jobMu.Lock()
	defer jobMu.Unlock()
	i := slices.IndexFunc(jobs, func(j *Job) bool { return j.State == "waiting" })
	if i < 0 {
		jobBusy = false
		return nil
	}
	if start {
		jobs[i].State, jobs[i].Note = "downloading", ""
	}
	return jobs[i]
}

func work() {
	for first := true; ; first = false {
		if !first {
			j := nextJob(false)
			if j == nil {
				return
			}
			if d := rest(); d > 0 {
				setJob(j, func(j *Job) { j.Note = fmt.Sprintf("starts after a %d second break", int(d/second)) })
				time.Sleep(d)
			}
		}
		j := nextJob(true)
		if j == nil {
			return
		}
		setJob(j, func(*Job) {})
		download(j)
		if slowDown(j) {
			return
		}
	}
}

var reSlow = regexp.MustCompile(`(?i)try again later|rate.?limit|too many requests|error 429|not a bot`)

// slowDown stops the whole line when YouTube says it's had enough, instead of
// asking again for every video that's left.
func slowDown(j *Job) bool {
	jobMu.Lock()
	hit := j.State == "failed" && reSlow.MatchString(j.Note)
	var held []Job
	if hit {
		for _, x := range jobs {
			if x.State == "waiting" || x == j {
				x.State, x.Note = "stopped", "YouTube wants a break. Wait an hour or so, then try again."
				held = append(held, *x)
			}
		}
		jobBusy = false
	}
	jobMu.Unlock()
	for _, x := range held {
		emit("job", x)
	}
	return hit
}

func formatArgs(q string) []string {
	if q == "audio" {
		return []string{"-f", "ba/b", "-x", "--audio-format", "m4a"}
	}
	// MP4 with H.264 plays on nearly every TV, but YouTube only offers it up to 1080p.
	sort := "res:" + q + ",vcodec:h264,acodec:m4a"
	return []string{"-S", sort, "--merge-output-format", "mp4/mkv"}
}

// outName files a video the way media servers expect. With an episode number it's
// Show/Season 02/Show - S02E03 - Title. Without one, the upload date numbers it:
// Show/Season 2026/Show - S2026E1227 - Title [id].
func outName(show string, v Video) string {
	n := strings.ReplaceAll(show, "%", "%%")
	if v.Ep > 0 {
		return fmt.Sprintf("%s/Season %02d/%s - S%02dE%02d - ", n, v.Season, n, v.Season, v.Ep) + "%(title).120B.%(ext)s"
	}
	return n + "/Season %(upload_date>%Y)s/" + n + " - S%(upload_date>%Y)sE%(upload_date>%m%d)s - %(title).120B [%(id)s].%(ext)s"
}

// retry puts failed or stopped downloads back in line.
func retry(id string) {
	jobMu.Lock()
	defer jobMu.Unlock()
	for _, j := range jobs {
		if (id == "" || j.ID == id) && (j.State == "failed" || j.State == "stopped") {
			j.State, j.Note, j.Pct, j.Speed = "waiting", "", "", ""
		}
	}
	if !jobBusy {
		jobBusy = true
		go work()
	}
}

func downloadArgs(j *Job, s Settings) []string {
	a := ytArgs("--no-playlist", "--newline", "--progress", "--no-overwrites", "--windows-filenames", "--no-mtime", "--embed-metadata",
		"--progress-template", "download:PROG|%(progress._percent_str)s|%(progress._speed_str)s",
		"--print", "post_process:STEP|", "--print", "after_move:DONE|%(filepath)s",
		"-P", s.YTFolder, "-P", "temp:"+filepath.Join(dataDir, "partial"), "-o", outName(j.show, j.vid))
	a = append(a, formatArgs(s.YTQuality)...)
	if s.YTThumb {
		a = append(a, "--write-thumbnail", "--convert-thumbnails", "jpg")
	}
	if s.YTSubs {
		a = append(a, "--write-subs", "--sub-langs", "en.*", "--convert-subs", "srt")
	}
	return append(a, "--", j.url)
}

func download(j *Job) {
	cmd := quiet(exec.Command(tool("yt-dlp"), downloadArgs(j, settings())...))
	out, err := cmd.StdoutPipe()
	var bad bytes.Buffer
	cmd.Stderr = &bad
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		setJob(j, func(j *Job) { j.State, j.Note = "failed", plain(err) })
		return
	}
	jobMu.Lock()
	jobCmd = cmd
	jobMu.Unlock()
	file := ""
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		f := strings.Split(strings.TrimSpace(sc.Text()), "|")
		switch f[0] {
		case "PROG":
			if len(f) == 3 {
				setJob(j, func(j *Job) {
					if j.State == "downloading" {
						j.Pct, j.Speed = strings.TrimSpace(f[1]), strings.TrimSpace(f[2])
					}
				})
			}
		case "STEP":
			setJob(j, func(j *Job) {
				if j.State == "downloading" {
					j.State = "finishing"
				}
			})
		case "DONE":
			file = strings.Join(f[1:], "|")
		}
	}
	err = cmd.Wait()
	jobMu.Lock()
	jobCmd = nil
	jobMu.Unlock()
	if file != "" {
		seenDownload(file)
		editSettings(func(s *Settings) {
			if !slices.Contains(s.Downloaded, j.ID) {
				s.Downloaded = append(slices.Clone(s.Downloaded), j.ID)
			}
		})
	}
	setJob(j, func(j *Job) {
		switch {
		case j.State == "stopped":
		case file != "":
			j.State, j.Pct, j.Note = "done", "100%", file
		case err != nil:
			j.State, j.Note = "failed", ytError(bad.String())
		default:
			j.State, j.Note = "failed", "Nothing was saved"
		}
	})
}

func ytStop() {
	jobMu.Lock()
	cmd := jobCmd
	var hit []Job
	for _, j := range jobs {
		if j.State == "waiting" || j.State == "downloading" || j.State == "finishing" {
			j.State = "stopped"
			hit = append(hit, *j)
		}
	}
	jobMu.Unlock()
	if cmd != nil && cmd.Process != nil {
		stop(cmd)
	}
	for _, j := range hit {
		emit("job", j)
	}
}

func follow(l Listing, name string, season int, reverse bool) error {
	return editSettings(func(s *Settings) {
		ids := []string{}
		for _, v := range l.Videos {
			ids = append(ids, v.ID)
		}
		list := slices.DeleteFunc(slices.Clone(s.Channels), func(c Channel) bool { return c.URL == l.URL })
		s.Channels = append(list, Channel{URL: l.URL, Name: safe(name), Seen: ids, Added: time.Now().Format("2006-01-02"), Season: season, Reverse: reverse, Verified: l.Verified})
	})
}

type Fresh struct {
	Name   string  `json:"name"`
	URL    string  `json:"url"`
	Error  string  `json:"error"`
	Videos []Video `json:"videos"` // posted since it was followed

	Total   int  `json:"total"`
	Got     int  `json:"got"`     // already in the media folders, or downloaded
	Checked bool `json:"checked"` // whether the show's folder was found to compare with
}

// checkChannels finds videos posted since each show was followed.
func checkChannels(ctx context.Context) []Fresh {
	s := settings()
	out := make([]Fresh, len(s.Channels))
	each(len(s.Channels), 3, func(i int) {
		c := s.Channels[i]
		out[i] = Fresh{Name: c.Name, URL: c.URL, Videos: []Video{}}
		limit := 1000
		if strings.Contains(c.URL, "list=") {
			limit = 0 // new episodes can be at either end of a playlist
		}
		l, err := ytList(ctx, c.URL, limit, false)
		if err != nil {
			out[i].Error = err.Error()
			return
		}
		if l.Verified && !c.Verified { // followed before Spool showed check marks
			editSettings(func(s *Settings) {
				s.Channels = slices.Clone(s.Channels)
				for k := range s.Channels {
					if s.Channels[k].URL == c.URL {
						s.Channels[k].Verified = true
					}
				}
			})
		}
		show := c.Name
		o := owned(show, l.Videos)
		out[i].Total, out[i].Checked = len(l.Videos), len(o.Folders) > 0
		for k, v := range l.Videos {
			if v.Have || o.Found[v.ID] != "" {
				out[i].Got++
				continue
			}
			if c.Season > 0 {
				v.Season, v.Ep = c.Season, k+1
				if c.Reverse {
					v.Ep = len(l.Videos) - k
				}
			}
			if !slices.Contains(c.Seen, v.ID) {
				out[i].Videos = append(out[i].Videos, v)
			}
		}
	})
	return out
}

// Guide is an online episode list matched to videos by title.
type Guide struct {
	Source string            `json:"source"`
	Name   string            `json:"name"`
	URL    string            `json:"url"`
	Found  map[string][2]int `json:"found"` // video id: season, episode
	Aired  map[string]string `json:"aired"` // video id: the day it came out
}

// guideFor looks the show up online and finds each video in its episode list by title.
func guideFor(ctx context.Context, show string, vids []Video) Guide {
	best := Guide{Found: map[string][2]int{}}
	if norm(show) == "" || len(vids) == 0 {
		return best
	}
	for _, src := range sources() {
		if src == "anidb" {
			continue
		}
		list, err := searchShows(ctx, src, show, 0)
		if err != nil {
			continue
		}
		tried := 0
		for _, c := range list {
			// Creators write "OrbitPals" or "Orbit Pals", so spaces don't count.
			if tried == 2 || !(c.known || norm(c.Name) == norm(show) || isClose(show, c)) {
				continue
			}
			tried++
			eps, err := episodes(ctx, c)
			if err != nil {
				continue
			}
			g := Guide{Source: c.Source, Name: c.Name, URL: c.URL, Found: byTitle(show, vids, eps)}
			if len(g.Found) > len(best.Found) {
				g.Aired = map[string]string{}
				for id, at := range g.Found {
					for _, e := range eps {
						if e.Season == at[0] && e.Number == at[1] && e.Date != "" {
							g.Aired[id] = e.Date
						}
					}
				}
				best = g
			}
		}
	}
	return best
}

func byTitle(show string, vids []Video, eps []Episode) map[string][2]int {
	name := strings.ReplaceAll(words(show), " ", "")
	short := func(s string) string { // "Title | OrbitPals" is just "Title", however the name is spaced
		f := strings.Fields(words(s))
		for i := range f {
			for j, run := i, ""; j < len(f) && len(run) < len(name); j++ {
				if run += f[j]; run == name && j-i+1 < len(f) {
					return strings.Join(append(slices.Clone(f[:i]), f[j+1:]...), " ")
				}
			}
		}
		return strings.Join(f, " ")
	}
	keys := make([]string, len(eps))
	count := map[string]int{}
	for i, e := range eps {
		keys[i] = short(e.Title)
		count[keys[i]]++
	}
	out, used := map[string][2]int{}, map[int]bool{}
	for _, near := range []float64{1, 0.88} { // exact titles first, then small spelling differences
		for _, v := range vids {
			if _, ok := out[v.ID]; ok {
				continue
			}
			w, at, top := short(v.Title), -1, 0.0
			for i, k := range keys {
				if used[i] || eps[i].Number == 0 || count[k] > 1 || len(k) < 4 || numbers(k) != numbers(w) {
					continue
				}
				if a := alike(w, k); a >= near && a > top {
					at, top = i, a
				}
			}
			if at >= 0 {
				used[at] = true
				out[v.ID] = [2]int{eps[at].Season, eps[at].Number}
			}
		}
	}
	return out
}
