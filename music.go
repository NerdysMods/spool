package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

// Track is what a music file's tags, or its sound, say about it.
type Track struct {
	Title       string `json:"title"`
	Artist      string `json:"artist"`
	AlbumArtist string `json:"albumArtist"`
	Album       string `json:"album"`
	Year        int    `json:"year"`
	Track       int    `json:"track"`
	Disc        int    `json:"disc"`
	Problem     string `json:"problem,omitempty"`
}

var audioExt = set("mp3 flac m4a ogg opus")

// chunk reads a file in 64 KB pieces, so tags cost one or two trips to a network drive.
type chunk struct {
	r   io.ReaderAt
	at  int64
	buf []byte
}

func (c *chunk) read(off int64, n int) ([]byte, bool) {
	if n < 0 || n > 4<<20 || off < 0 {
		return nil, false
	}
	if off < c.at || off+int64(n) > c.at+int64(len(c.buf)) {
		b := make([]byte, max(n, 64<<10))
		k, _ := c.r.ReadAt(b, off)
		c.at, c.buf = off, b[:k]
		if k < n {
			return nil, false
		}
	}
	i := off - c.at
	return c.buf[i : i+int64(n)], true
}

func readTags(p string) (Track, error) {
	f, err := os.Open(p)
	if err != nil {
		return Track{}, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return Track{}, err
	}
	return tagsFrom(f, fi.Size()), nil
}

func tagsFrom(r io.ReaderAt, size int64) Track {
	c, t := &chunk{r: r}, Track{}
	h, ok := c.read(0, 12)
	if !ok {
		return t
	}
	switch {
	case string(h[:3]) == "ID3":
		id3v2(c, &t)
	case string(h[:4]) == "fLaC":
		flac(c, &t)
	case string(h[:4]) == "OggS":
		ogg(c, &t)
	case string(h[4:8]) == "ftyp":
		mp4(c, 0, size, &t, "")
	}
	if t.Title == "" && size > 128 {
		id3v1(c, size, &t)
	}
	return t
}

func (t *Track) set(k, v string) {
	if v = strings.TrimSpace(v); v == "" {
		return
	}
	first := func(s string) int { return atoi(regexp.MustCompile(`^\d*`).FindString(s)) }
	put := func(p *string) {
		if *p == "" {
			*p = v
		}
	}
	switch k {
	case "TIT2", "TT2", "TITLE", "\xa9nam":
		put(&t.Title)
	case "TPE1", "TP1", "ARTIST", "\xa9ART":
		put(&t.Artist)
	case "TPE2", "TP2", "ALBUMARTIST", "ALBUM ARTIST", "aART":
		put(&t.AlbumArtist)
	case "TALB", "TAL", "ALBUM", "\xa9alb":
		put(&t.Album)
	case "TRCK", "TRK", "TRACKNUMBER":
		t.Track = first(v)
	case "TPOS", "TPA", "DISCNUMBER":
		t.Disc = first(v)
	case "TDRC", "TYER", "TYE", "DATE", "YEAR", "\xa9day":
		if y := reYear.FindString(v); y != "" && t.Year == 0 {
			t.Year = atoi(y)
		}
	}
}

func syncsafe(b []byte) int { return int(b[0])<<21 | int(b[1])<<14 | int(b[2])<<7 | int(b[3]) }

func id3v2(c *chunk, t *Track) {
	h, _ := c.read(0, 10)
	ver, flags, end := h[3], h[5], int64(10+syncsafe(h[6:10]))
	at := int64(10)
	if ver >= 3 && flags&0x40 != 0 { // extended header
		if x, ok := c.read(at, 4); ok {
			if ver == 4 {
				at += int64(syncsafe(x))
			} else {
				at += int64(binary.BigEndian.Uint32(x)) + 4
			}
		}
	}
	for at < end {
		var id string
		var n int
		if ver == 2 {
			f, ok := c.read(at, 6)
			if !ok || f[0] == 0 {
				return
			}
			id, n = string(f[:3]), int(f[3])<<16|int(f[4])<<8|int(f[5])
			at += 6
		} else {
			f, ok := c.read(at, 10)
			if !ok || f[0] == 0 {
				return
			}
			id, n = string(f[:4]), int(binary.BigEndian.Uint32(f[4:8]))
			if ver == 4 {
				n = syncsafe(f[4:8])
			}
			at += 10
		}
		if n <= 0 || at+int64(n) > end {
			return
		}
		if id[0] == 'T' && n < 8192 { // text only; pictures are stepped over
			if b, ok := c.read(at, n); ok {
				if flags&0x80 != 0 {
					b = bytes.ReplaceAll(b, []byte{0xff, 0}, []byte{0xff})
				}
				t.set(id, id3text(b))
			}
		}
		at += int64(n)
	}
}

func id3text(b []byte) string {
	if len(b) < 2 {
		return ""
	}
	enc, b := b[0], b[1:]
	switch enc {
	case 1, 2:
		order := binary.ByteOrder(binary.BigEndian)
		if len(b) >= 2 && b[0] == 0xff && b[1] == 0xfe {
			order, b = binary.LittleEndian, b[2:]
		} else if len(b) >= 2 && b[0] == 0xfe && b[1] == 0xff {
			b = b[2:]
		}
		var u []uint16
		for i := 0; i+1 < len(b); i += 2 {
			v := order.Uint16(b[i:])
			if v == 0 {
				break
			}
			u = append(u, v)
		}
		return string(utf16.Decode(u))
	case 3:
		s, _, _ := strings.Cut(string(b), "\x00")
		return s
	}
	return latin1(b)
}

func latin1(b []byte) string {
	var s strings.Builder
	for _, x := range b {
		if x == 0 {
			break
		}
		s.WriteRune(rune(x))
	}
	return s.String()
}

func id3v1(c *chunk, size int64, t *Track) {
	b, ok := c.read(size-128, 128)
	if !ok || string(b[:3]) != "TAG" {
		return
	}
	t.set("TIT2", latin1(b[3:33]))
	t.set("TPE1", latin1(b[33:63]))
	t.set("TALB", latin1(b[63:93]))
	t.set("TYER", latin1(b[93:97]))
	if b[125] == 0 && b[126] != 0 && t.Track == 0 {
		t.Track = int(b[126])
	}
}

func flac(c *chunk, t *Track) {
	for at := int64(4); ; {
		h, ok := c.read(at, 4)
		if !ok {
			return
		}
		last, kind, n := h[0]&0x80 != 0, h[0]&0x7f, int(h[1])<<16|int(h[2])<<8|int(h[3])
		if kind == 4 {
			if b, ok := c.read(at+4, n); ok {
				vorbis(b, t)
			}
			return
		}
		if last {
			return
		}
		at += 4 + int64(n)
	}
}

func vorbis(b []byte, t *Track) {
	next := func() ([]byte, bool) {
		if len(b) < 4 {
			return nil, false
		}
		n := int(binary.LittleEndian.Uint32(b))
		if n < 0 || n > len(b)-4 {
			return nil, false
		}
		s := b[4 : 4+n]
		b = b[4+n:]
		return s, true
	}
	if _, ok := next(); !ok || len(b) < 4 { // the encoder's name
		return
	}
	n := int(binary.LittleEndian.Uint32(b))
	b = b[4:]
	for ; n > 0; n-- {
		s, ok := next()
		if !ok {
			return
		}
		if k, v, ok := strings.Cut(string(s), "="); ok && len(v) < 2000 {
			t.set(strings.ToUpper(k), v)
		}
	}
}

func ogg(c *chunk, t *Track) {
	var packet []byte
	done := 0
	for at := int64(0); len(packet) < 2<<20; {
		h, ok := c.read(at, 27)
		if !ok || string(h[:4]) != "OggS" {
			return
		}
		n := int(h[26])
		seg, ok := c.read(at+27, n)
		if !ok {
			return
		}
		seg = bytes.Clone(seg)
		at += 27 + int64(n)
		for _, l := range seg {
			b, ok := c.read(at, int(l))
			if !ok {
				return
			}
			packet = append(packet, b...)
			at += int64(l)
			if l < 255 { // the packet ends here; the second one holds the comments
				if done++; done == 2 {
					for _, head := range []string{"\x03vorbis", "OpusTags"} {
						if bytes.HasPrefix(packet, []byte(head)) {
							vorbis(packet[len(head):], t)
						}
					}
					return
				}
				packet = nil
			}
		}
	}
}

func mp4(c *chunk, at, end int64, t *Track, in string) {
	for at+8 <= end {
		h, ok := c.read(at, 8)
		if !ok {
			return
		}
		n, name, head := int64(binary.BigEndian.Uint32(h)), string(h[4:8]), int64(8)
		if n == 1 {
			if x, ok := c.read(at+8, 8); ok {
				n, head = int64(binary.BigEndian.Uint64(x)), 16
			}
		} else if n == 0 {
			n = end - at
		}
		if n < head || at+n > end {
			return
		}
		switch {
		case in == "ilst":
			// each item wraps a "data" box: size, name, type, locale, value
			if b, ok := c.read(at+8, 16); ok && string(b[4:8]) == "data" && n-24 > 0 && n < 8192 {
				if v, ok := c.read(at+24, int(n-24)); ok {
					switch {
					case name == "trkn" && len(v) >= 4:
						t.Track = int(binary.BigEndian.Uint16(v[2:]))
					case name == "disk" && len(v) >= 4:
						t.Disc = int(binary.BigEndian.Uint16(v[2:]))
					default:
						t.set(name, string(v))
					}
				}
			}
		case name == "moov", name == "udta", name == "ilst":
			mp4(c, at+head, at+n, t, name)
		case name == "meta":
			mp4(c, at+head+4, at+n, t, name)
		}
		at += n
	}
}

func musicValues(t Track) map[string]string {
	v := map[string]string{"t": t.Title, "artist": t.Artist, "albumartist": t.AlbumArtist, "album": t.Album}
	if v["albumartist"] == "" {
		v["albumartist"] = t.Artist
	}
	v["n"] = v["albumartist"]
	if t.Year > 0 {
		v["y"] = fmt.Sprint(t.Year)
	}
	if t.Track > 0 {
		v["track"] = fmt.Sprintf("%02d", t.Track)
	}
	if t.Disc > 0 {
		v["disc"] = fmt.Sprint(t.Disc)
	}
	return v
}

// musicInfo reads every file's tags, or listens to each file.
func musicInfo(ctx context.Context, paths []string, sound bool, progress func(int, int)) (map[string]Track, error) {
	if sound {
		if strings.TrimSpace(settings().AcoustID) == "" {
			return nil, errors.New("Add an AcoustID key in Settings to match by sound")
		}
		if !toolsReady() {
			return nil, errors.New("Matching by sound uses the YouTube tools. Set them up on the YouTube tab first.")
		}
	}
	out := map[string]Track{}
	var mu sync.Mutex
	done, par := 0, 12
	if sound {
		par = 3
	}
	each(len(paths), par, func(i int) {
		var t Track
		var err error
		if ctx.Err() == nil {
			if t, err = readTags(paths[i]); err == nil && sound {
				t, err = listen(ctx, paths[i], t)
			}
			if err != nil {
				t.Problem = plain(err)
			}
		}
		mu.Lock()
		out[paths[i]] = t
		done++
		progress(done, len(paths))
		mu.Unlock()
	})
	return out, ctx.Err()
}

var (
	acoustid = env("SPOOL_ACOUSTID", "https://api.acoustid.org/v2")
	pace     sync.Mutex
	paceAt   time.Time
)

// waitTurn spaces requests out to what AcoustID allows, three a second.
func waitTurn() {
	pace.Lock()
	defer pace.Unlock()
	time.Sleep(time.Until(paceAt))
	paceAt = time.Now().Add(350 * time.Millisecond)
}

type acoustAnswer struct {
	Status string
	Error  struct {
		Code    int
		Message string
	}
	Results []struct {
		Score      float64
		Recordings []struct {
			Title         string
			Artists       []struct{ Name string }
			Releasegroups []struct {
				Title          string
				Type           string
				Secondarytypes []string
				Artists        []struct{ Name string }
				Releases       []struct {
					Date    struct{ Year int }
					Mediums []struct {
						Position int
						Tracks   []struct{ Position int }
					}
				}
			}
		}
	}
}

func askAcoustID(ctx context.Context, q url.Values) (acoustAnswer, error) {
	s := settings()
	q.Set("client", strings.TrimSpace(s.AcoustID))
	if u := strings.TrimSpace(s.AcoustIDUser); u != "" {
		q.Set("user", u)
	}
	var a acoustAnswer
	for try := 0; ; try++ {
		waitTurn()
		req, err := http.NewRequestWithContext(ctx, "POST", acoustid+"/lookup", strings.NewReader(q.Encode()))
		if err != nil {
			return a, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("User-Agent", "Spool/"+version)
		res, err := client.Do(req)
		if err != nil {
			return a, errors.New("couldn't reach AcoustID")
		}
		a = acoustAnswer{}
		err = json.NewDecoder(res.Body).Decode(&a)
		res.Body.Close()
		if res.StatusCode == 429 && try < 4 {
			time.Sleep(time.Duration(try+1) * 2 * time.Second)
			continue
		}
		if err != nil {
			return a, errors.New("AcoustID sent back something unreadable")
		}
		if a.Status != "ok" {
			return a, errors.New("AcoustID says: " + a.Error.Message)
		}
		return a, nil
	}
}

func listen(ctx context.Context, p string, tags Track) (Track, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	d, err := quiet(exec.CommandContext(ctx, tool("ffprobe"), "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", "-i", p)).Output()
	secs, _ := strconv.ParseFloat(strings.TrimSpace(string(d)), 64)
	if err != nil || secs < 1 {
		return tags, errors.New("This file can't be played")
	}
	fp, err := quiet(exec.CommandContext(ctx, tool("ffmpeg"), "-nostdin", "-v", "error", "-i", p, "-map", "0:a:0", "-t", "120", "-f", "chromaprint", "-fp_format", "base64", "-")).Output()
	if err != nil || len(fp) < 10 {
		return tags, errors.New("This file can't be played")
	}
	a, err := askAcoustID(ctx, url.Values{"meta": {"recordings releasegroups releases tracks compress"}, "duration": {strconv.Itoa(int(secs))}, "fingerprint": {strings.TrimSpace(string(fp))}})
	if err != nil {
		return tags, err
	}
	t, ok := bestSong(a, tags)
	if !ok {
		return tags, errors.New("AcoustID doesn't know this song")
	}
	return t, nil
}

// bestSong picks among the recordings that sound the same, leaning on the file's
// own tags, then on proper albums over compilations, then on the earliest release.
func bestSong(a acoustAnswer, tags Track) (Track, bool) {
	var best Track
	top := -1.0
	for _, r := range a.Results {
		if r.Score < 0.5 {
			continue
		}
		for _, rec := range r.Recordings {
			if rec.Title == "" {
				continue
			}
			t := Track{Title: rec.Title}
			var names []string
			for _, x := range rec.Artists {
				names = append(names, x.Name)
			}
			t.Artist = strings.Join(names, " & ")
			s := r.Score * 10
			if tags.Title != "" {
				s += 3 * alike(words(tags.Title), words(t.Title))
			}
			if tags.Artist != "" {
				s += 3 * alike(words(tags.Artist), words(t.Artist))
			}
			if len(rec.Releasegroups) == 0 && s > top {
				top, best = s, t
			}
			for _, g := range rec.Releasegroups {
				u, gs := t, s
				u.Album = g.Title
				if len(g.Artists) > 0 {
					u.AlbumArtist = g.Artists[0].Name
				}
				if tags.Album != "" {
					gs += 4 * alike(words(tags.Album), words(g.Title))
				}
				if g.Type == "Album" {
					gs += 2
				}
				if len(g.Secondarytypes) > 0 {
					gs -= 2
				}
				for _, rel := range g.Releases {
					if y := rel.Date.Year; y > 0 && (u.Year == 0 || y < u.Year) {
						u.Year = y
					}
					for _, m := range rel.Mediums {
						if len(m.Tracks) > 0 && u.Track == 0 {
							u.Track, u.Disc = m.Tracks[0].Position, m.Position
						}
					}
				}
				if u.Year > 0 {
					gs -= float64(u.Year-1900) / 1000
				}
				if gs > top {
					top, best = gs, u
				}
			}
		}
	}
	return best, top >= 0
}
