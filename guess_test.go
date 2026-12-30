package main

import (
	"context"
	"path/filepath"
	"testing"
)

func guessed(t *testing.T, picks map[string]Candidate, names ...string) map[string]Planned {
	t.Helper()
	q := PlanRequest{Picks: picks, Mode: "same", Show: "{n} - {s00e00} - {t}", Movie: "{n} ({y})"}
	for _, n := range names {
		it := parse(filepath.Base(n), dirsOf(n))
		it.Path, it.Dir = n, filepath.Dir(n)
		q.Rows = append(q.Rows, Row{Item: it})
	}
	ps, err := plan(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]Planned{}
	for _, p := range ps {
		m[p.Path] = p
	}
	return m
}

func dirsOf(p string) (out []string) {
	for d := filepath.Dir(p); d != "/" && d != "."; d = filepath.Dir(d) {
		out = append(out, filepath.Base(d))
	}
	return
}

func TestGuessWithNoMatch(t *testing.T) {
	want := map[string]string{
		"/a/survivor.s28e14.Reunion.web-dl.720p.mkv":                     "Survivor - S28E14 - Reunion.mkv",
		"/a/Survivor.S28E13.Straw.That.Broke.the.Camels.Back.720p.mkv":   "Survivor - S28E13 - Straw That Broke the Camels Back.mkv",
		"/a/survivor.s28e12.havoc.to.wreak.AMZN.WEB-DL.DDP5.1.H.264.mkv": "Survivor - S28E12 - Havoc to Wreak.mkv",
		"/a/survivor.s28e11.WEB.h264-GRP.mkv":                            "Survivor - S28E11.mkv",
		"/a/survivor.s28e14.Reunion.web-dl.720p.en.srt":                  "Survivor - S28E14 - Reunion.en.srt",
		"/a/survivor.s28e09e10.one.and.two.mkv":                          "Survivor - S28E09-E10 - One and Two.mkv",
		"/b/the.daily.thing.2024.01.15.some.guest.720p.mkv":              "The Daily Thing - 2024-01-15 - Some Guest.mkv",
		"/c/NCIS.S01E02.Episode.2.mkv":                                   "NCIS - S01E02.mkv",
		"/c/Vegas.Strip.S01E00.Episode.100.ts":                           "Vegas Strip - S01E00 - Episode 100.ts",
		"/d/Some Show/Season 3/05 - the big one.mkv":                     "Some Show - S03E05 - The Big One.mkv",
		"/e/the.lost.film.1999.1080p.bluray.mkv":                         "The Lost Film (1999).mkv",
	}
	var names []string
	for n := range want {
		names = append(names, n)
	}
	for n, p := range guessed(t, nil, names...) {
		if p.Rel != want[n] || p.Status != "ready" || !p.Guess && !isSub(n) {
			t.Errorf("%s -> %s (%s, %v), want %s", filepath.Base(n), p.Rel, p.Status, p.Guess, want[n])
		}
	}
	// The maker's name on every file isn't a title.
	for n, p := range guessed(t, nil, "/a/x.s01e01.KINGS.mkv", "/a/x.s01e02.KINGS.mkv", "/a/x.s01e03.KINGS.mkv") {
		if p.Rel != "X - S01E0"+n[10:11]+".mkv" {
			t.Error(n, p.Rel)
		}
	}
}

func TestGuessWithAList(t *testing.T) {
	setup(t) // Firefly's list has S01E01 to E03
	pick := map[string]Candidate{"show:firefly": {ID: 7, Name: "Firefly", Year: 2002}}
	m := guessed(t, pick, "/a/firefly.s28e14.Reunion.web-dl.720p.mkv", "/a/firefly.s01e02.Completely.Different.720p.mkv", "/a/firefly.s01e01.720p.mkv")
	for n, want := range map[string]string{
		"/a/firefly.s28e14.Reunion.web-dl.720p.mkv":       "Firefly - S28E14 - Reunion.mkv",
		"/a/firefly.s01e02.Completely.Different.720p.mkv": "Firefly - S01E02 - Completely Different.mkv",
	} {
		if p := m[n]; p.Rel != want || p.Status != "ready" || !p.Guess {
			t.Errorf("%s -> %+v", n, p)
		}
	}
	if p := m["/a/firefly.s01e01.720p.mkv"]; p.Guess || p.Status != "ready" {
		t.Errorf("the list has this one: %+v", p)
	}
}

func TestNice(t *testing.T) {
	for in, want := range map[string]string{"survivor": "Survivor", "NCIS": "NCIS", "iZombie": "iZombie", "brooklyn nine-nine": "Brooklyn Nine-Nine", "the last of us": "The Last of Us", "rocky ii": "Rocky II", "don't look up": "Don't Look Up", "24": "24", "what is it for": "What Is It For", "9-1-1": "9-1-1", "1st place": "1st Place"} {
		if got := nice(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func TestUnstarred(t *testing.T) {
	for _, c := range [][3]string{{"D*mn the Torpedoes!", "Damn the Torpedoes", "Damn the Torpedoes"}, {"D*mn the Torpedoes", "Another Title", "D*mn the Torpedoes"}, {"Plain", "Other", "Plain"}, {"D*mn", "", "D*mn"}} {
		if got := unstarred(c[0], c[1]); got != c[2] {
			t.Errorf("%s with %s: %s, want %s", c[0], c[1], got, c[2])
		}
	}
	if !reSpecial.MatchString("Specials (2002-09)") || reSpecial.MatchString("Special Ops") {
		t.Error("specials folder")
	}
}

func TestManyEpisodesInOne(t *testing.T) {
	var eps []Episode
	for n := 1; n <= 12; n++ {
		eps = append(eps, Episode{Season: 8, Number: n, Title: "A Long Enough Title"})
	}
	if v := values(Item{Title: "First - Last"}, Candidate{Name: "Show"}, eps); v["s00e00"] != "S08E01-E12" || v["t"] != "First - Last" {
		t.Error(v)
	}
	if v := values(Item{Title: "x"}, Candidate{Name: "Show"}, eps[:2]); v["s00e00"] != "S08E01-E02" || v["t"] != "A Long Enough Title & A Long Enough Title" {
		t.Error(v)
	}
	if v := values(Item{}, Candidate{Name: "Show"}, []Episode{eps[0], eps[1], eps[4]}); v["s00e00"] != "S08E01-E02-E05" {
		t.Error(v)
	}
	if it := parse("Show - S08E01-E12 - First.mkv", nil); len(it.Eps) != 12 {
		t.Error(it.Eps)
	}
}

func TestGapWithItsOwnTitle(t *testing.T) {
	all := []Episode{{Season: 7, Number: 25, Title: "Kelp Dance"}, {Season: 7, Number: 26, Title: "The Curse"}, {Season: 7, Number: 27, Title: "A Day Without Tears"}, {Season: 7, Number: 28, Title: "Summer Job"}}
	row := func(n string) Row { return Row{Item: Item{Name: n, Path: n}} }
	var rows []Row
	for _, n := range []string{"Show - S07E26a - The Curse.mkv", "Show - S07E26b - Perfect Chemistry.mkv", "Show - S07E27 - Summer Job.mkv"} {
		r := row(n)
		r.Item = parse(n, nil)
		r.Path = n
		rows = append(rows, r)
	}
	at, _ := placeAll(rows, rows[0].Group, Candidate{Name: "Show"}, all)
	if p := at[rows[1].Path]; p.Doubt == "" {
		t.Errorf("a file with another title shouldn't take it: %+v", p)
	}
}
