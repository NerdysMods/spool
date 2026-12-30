package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// AniDB blocks programs that ask too often, so everything is kept on disk for a week
// and requests are spaced out.
var (
	anidbAPI    = env("SPOOL_ANIDB", "http://api.anidb.net:9001/httpapi")
	anidbTitles = env("SPOOL_ANIDB_TITLES", "https://anidb.net/api/anime-titles.xml.gz")
	anidbMu     sync.Mutex
	anidbNext   time.Time
)

const anidbKeep = 7 * 24 * time.Hour

func anidbFetch(ctx context.Context, name, u string) ([]byte, error) {
	anidbMu.Lock()
	defer anidbMu.Unlock()
	p := filepath.Join(dataDir, "cache", name)
	if fi, err := os.Stat(p); err == nil && time.Since(fi.ModTime()) < anidbKeep {
		return os.ReadFile(p)
	}
	select {
	case <-time.After(time.Until(anidbNext)):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Spool/"+version)
	res, err := client.Do(req)
	anidbNext = time.Now().Add(2500 * time.Millisecond)
	if err != nil {
		return nil, errors.New("couldn't reach AniDB")
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil || res.StatusCode != 200 {
		return nil, fmt.Errorf("AniDB answered with error %d", res.StatusCode)
	}
	if bytes.HasPrefix(b, []byte{0x1f, 0x8b}) {
		z, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		if b, err = io.ReadAll(io.LimitReader(z, 256<<20)); err != nil {
			return nil, err
		}
	}
	var bad struct {
		XMLName xml.Name `xml:"error"`
		Text    string   `xml:",chardata"`
	}
	if xml.Unmarshal(b, &bad) == nil {
		if strings.EqualFold(strings.TrimSpace(bad.Text), "banned") {
			return nil, errors.New("AniDB has paused requests from you. Try again tomorrow.")
		}
		return nil, errors.New("AniDB says: " + strings.TrimSpace(bad.Text))
	}
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, b, 0o644)
	return b, nil
}

type anidbTitle struct {
	Lang string `xml:"http://www.w3.org/XML/1998/namespace lang,attr"`
	Type string `xml:"type,attr"`
	Text string `xml:",chardata"`
}

func anidbShows(ctx context.Context, name string) ([]Candidate, error) {
	b, err := anidbFetch(ctx, "anidb-titles.xml", anidbTitles)
	if err != nil {
		return nil, err
	}
	var all struct {
		Anime []struct {
			ID     int          `xml:"aid,attr"`
			Titles []anidbTitle `xml:"title"`
		} `xml:"anime"`
	}
	if err := xml.Unmarshal(b, &all); err != nil {
		return nil, errors.New("AniDB's title list couldn't be read")
	}
	out, want := []Candidate{}, words(name)
	for _, a := range all.Anime {
		c, near := Candidate{ID: a.ID, Source: "anidb", URL: "https://anidb.net/anime/" + strconv.Itoa(a.ID)}, 0.0
		for _, t := range a.Titles {
			if t.Type == "main" && c.Name == "" || t.Type == "official" && t.Lang == "en" {
				c.Name = quotes(t.Text)
			}
			s := alike(want, words(t.Text))
			if norm(t.Text) == norm(name) {
				s = 2
			} else if t.Type == "short" {
				s = 0
			}
			near = max(near, s)
		}
		if near >= 0.7 {
			c.rank, c.known = near, near == 2
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].rank > out[j].rank })
	return out[:min(len(out), 10)], nil
}

func anidbEpisodes(ctx context.Context, id int) ([]Episode, error) {
	s := settings()
	q := url.Values{"request": {"anime"}, "client": {strings.ToLower(strings.TrimSpace(s.AniDBClient))}, "clientver": {strings.TrimSpace(s.AniDBVersion)}, "protover": {"1"}, "aid": {strconv.Itoa(id)}}
	b, err := anidbFetch(ctx, fmt.Sprintf("anidb-%d.xml", id), anidbAPI+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	var a struct {
		Episodes []struct {
			No struct {
				Type string `xml:"type,attr"`
				Text string `xml:",chardata"`
			} `xml:"epno"`
			Aired  string       `xml:"airdate"`
			Titles []anidbTitle `xml:"title"`
		} `xml:"episodes>episode"`
	}
	if err := xml.Unmarshal(b, &a); err != nil {
		return nil, errors.New("AniDB's answer couldn't be read")
	}
	out := []Episode{}
	for _, e := range a.Episodes {
		ep := Episode{Season: 1, Number: atoi(strings.TrimLeft(e.No.Text, "SCTPO")), Date: e.Aired}
		if strings.HasPrefix(e.No.Text, "S") {
			ep.Season = 0
		} else if e.No.Type != "1" {
			continue // openings, trailers and the like
		}
		for _, t := range e.Titles {
			if ep.Title == "" || t.Lang == "en" {
				ep.Title = quotes(t.Text)
			}
		}
		out = append(out, ep)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Season < out[j].Season || out[i].Season == out[j].Season && out[i].Number < out[j].Number
	})
	return out, nil
}

// quotes fixes AniDB writing "I`m" for "I'm".
func quotes(s string) string { return strings.ReplaceAll(s, "`", "'") }

// animeLike spots the way anime files are usually named: "[Group] Show - 012".
func animeLike(items []Item) bool {
	for _, it := range items {
		if it.Abs > 0 || strings.HasPrefix(it.Name, "[") {
			return true
		}
	}
	return false
}
