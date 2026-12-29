package main

import (
	"context"
	"errors"
	"hash/crc32"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// A channel's "Season 1", "Season 2" playlists can serve as a show's episode list.
// Files are matched to them by title, since their numbers may come from somewhere else.

var (
	reSeasonIn = regexp.MustCompile(`(?i)\b(?:season|series|temporada|staffel|saison|s)\s*0*(\d{1,4})\b`)
	reEpIn     = regexp.MustCompile(`(?i)\b(?:episode|ep\.?|e|s\d+\s*e)\s*0*(\d{1,3})\b`)
	reTag      = regexp.MustCompile(`\s*#\w+`)

	seasonsMu sync.Mutex
	seasonsOf = map[string]seasonList{} // by link
)

type seasonList struct {
	at  time.Time
	eps []Episode
}

// cleanTitle turns "The Lost Comet | SolarBalls #space" into "The Lost Comet".
func cleanTitle(show, s string) string {
	s = strings.TrimSpace(reTag.ReplaceAllString(s, ""))
	for _, sep := range []string{" | ", " ｜ ", " // "} {
		parts := strings.Split(s, sep)
		keep := slices.DeleteFunc(slices.Clone(parts), func(p string) bool { return norm(p) == norm(show) || norm(p) == "" })
		if len(keep) > 0 {
			s = strings.Join(keep, sep)
		}
	}
	return s
}

// numberList numbers a playlist: by the numbers in its titles if every video has
// its own, otherwise by position.
func numberList(show string, season int, vids []Video) []Episode {
	said, seen := make([]int, len(vids)), map[int]bool{}
	for i, v := range vids {
		if m := reEpIn.FindStringSubmatch(v.Title); m != nil {
			said[i] = atoi(m[1])
			seen[said[i]] = true
		}
	}
	use := len(vids) > 1 && len(seen) == len(vids) && !slices.Contains(said, 0)
	out := []Episode{}
	for i, v := range vids {
		n := i + 1
		if use {
			n = said[i]
		}
		out = append(out, Episode{Season: season, Number: n, Title: cleanTitle(show, v.Title)})
	}
	return out
}

func ytSeasons(ctx context.Context, show, link string) ([]Episode, error) {
	link, err := cleanYT(link)
	if err != nil {
		return nil, err
	}
	seasonsMu.Lock()
	defer seasonsMu.Unlock()
	if l, ok := seasonsOf[link]; ok && time.Since(l.at) < time.Hour {
		return l.eps, nil
	}
	l, err := ytList(ctx, link, 1, true)
	if err != nil {
		return nil, err
	}
	type want struct {
		season int
		url    string
	}
	var lists []want
	if u, _ := url.Parse(link); u.Query().Get("list") != "" {
		n := 1
		if m := reSeasonIn.FindStringSubmatch(l.Title); m != nil {
			n = atoi(m[1])
		}
		lists = append(lists, want{n, link})
	}
	for _, p := range l.Playlists {
		m := reSeasonIn.FindStringSubmatch(p.Title)
		if m == nil || slices.ContainsFunc(lists, func(w want) bool { return w.season == atoi(m[1]) }) {
			continue
		}
		lists = append(lists, want{atoi(m[1]), p.URL})
	}
	if len(lists) == 0 {
		return nil, errors.New("That channel has no playlists with a season number in the name")
	}
	parts, errs := make([][]Episode, len(lists)), make([]error, len(lists))
	each(len(lists), 2, func(i int) {
		pl, err := ytList(ctx, lists[i].url, 0, false)
		parts[i], errs[i] = numberList(show, lists[i].season, pl.Videos), err
	})
	eps := []Episode{}
	for i := range parts {
		if errs[i] != nil {
			return nil, errs[i]
		}
		eps = append(eps, parts[i]...)
	}
	seasonsOf[link] = seasonList{time.Now(), eps}
	return eps, nil
}

func ytCandidate(show, link string) Candidate {
	link, _ = cleanYT(link)
	return Candidate{ID: int(crc32.ChecksumIEEE([]byte(link))), Name: show, Source: "youtube", URL: link, Close: true}
}

// matchTitles pairs files with episodes by title. A file without a title keeps
// its own numbers if the playlists have that episode.
func matchTitles(show string, items []Item, eps []Episode) map[string][]Episode {
	var vids []Video
	out := map[string][]Episode{}
	stem := map[string][]string{} // a subtitle goes wherever its video goes
	for _, it := range items {
		t := it.Title
		if t == "" && len(it.Eps) == 0 {
			t = strings.TrimSuffix(it.Name, it.Ext)
		}
		if t = reExtra.ReplaceAllString(t, ""); t == "" {
			if got := find(it, eps); got != nil {
				out[it.Path] = got
			}
			continue
		}
		k := words(t)
		if stem[k] == nil {
			vids = append(vids, Video{ID: k, Title: t})
		}
		stem[k] = append(stem[k], it.Path)
	}
	for k, at := range byTitle(show, vids, eps) {
		i := slices.IndexFunc(eps, func(e Episode) bool { return e.Season == at[0] && e.Number == at[1] })
		for _, p := range stem[k] {
			out[p] = eps[i : i+1]
		}
	}
	return out
}

// tieShow remembers that a show goes by its YouTube playlists.
func tieShow(show, link string) error {
	link, err := cleanYT(link)
	if err != nil {
		return err
	}
	return editSettings(func(s *Settings) {
		s.ShowLinks = maps.Clone(s.ShowLinks)
		if s.ShowLinks == nil {
			s.ShowLinks = map[string]string{}
		}
		s.ShowLinks[norm(show)] = link
	})
}
