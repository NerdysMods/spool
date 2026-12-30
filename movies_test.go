package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestQuality(t *testing.T) {
	for n, want := range map[string]string{"Low Tide 2002 (2160p).mkv": "2160p", "Low.Tide.4K.HDR.mkv": "2160p", "Low Tide [1080p].mp4": "1080p", "Low Tide.mkv": "", "720 Days.mkv": "", "Low.Tide.1080i.HDTV.ts": "1080i"} {
		if got := qualityIn(n); got != want {
			t.Errorf("%s: %q, want %q", n, got, want)
		}
	}
	for _, c := range []struct {
		w, h int
		want string
	}{{3840, 1600, "2160p"}, {1920, 800, "1080p"}, {1440, 1080, "1080p"}, {1280, 534, "720p"}, {720, 576, "576p"}, {720, 480, "480p"}, {640, 360, "480p"}, {0, 0, ""}} {
		if got := qualityOf(c.w, c.h, false); got != c.want {
			t.Errorf("%dx%d: %s, want %s", c.w, c.h, got, c.want)
		}
	}
}

func movieRun(t *testing.T, root string) (map[string]Planned, []Folder) {
	t.Helper()
	items, _ := scan([]string{root})
	markExtras(items)
	movieCaptions(items)
	q := PlanRequest{Mode: "same", Movie: "{n} ({y}) - {quality}", MovieDir: "{n} ({y})", Show: "{n} - {s00e00} - {t}"}
	for _, it := range items {
		q.Rows = append(q.Rows, Row{Item: it})
	}
	ps, fs, err := planAll(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]Planned{}
	for _, p := range ps {
		rel, _ := filepath.Rel(root, p.Path)
		m[filepath.ToSlash(rel)] = p
	}
	return m, fs
}

func TestMovieFolders(t *testing.T) {
	setup(t)
	root := t.TempDir()
	put(root,
		"Family/Low Tide 2002 (2160p).mkv", "Family/Low Tide 2002 (2160p).en.srt", "Family/Low Tide 2002 (2160p).nfo", // loose in a collection
		"Family/Paper Rocket 1998 (1080p).mp4", "Family/Paper Rocket II 2004 (720p).mp4",
		"Paper Rocket Collection/Paper Rocket III 2011 1080p.mkv",      // a collection with one movie in it
		"The.Glass.Canyon.2014.1080p.BluRay/The.Glass.Canyon.2014.mkv", // its own folder, which has the quality
		"The.Glass.Canyon.2014.1080p.BluRay/Subs/English.srt", "The.Glass.Canyon.2014.1080p.BluRay/Featurettes/Making.mkv",
		"Night Orchard (2018)/Night Orchard (2018) - 1080p.mkv",                  // right already
		"Toy Yard/Toy Yard 1995 1080p.mkv", "Toy Yard/Toy Yard 2 1999 1080p.mkv", // named like the first, but a set
		"Up Hill/Up Hill 2009 1080p.mkv", "Up Hill/Down Hill (2012)/Down Hill 2012 1080p.mkv")
	start := tree(root)
	m, fs := movieRun(t, root)
	for f, want := range map[string]string{
		"Family/Low Tide 2002 (2160p).mkv":                             "Family/Low Tide (2002)/Low Tide (2002) - 2160p.mkv",
		"Family/Low Tide 2002 (2160p).en.srt":                          "Family/Low Tide (2002)/Low Tide (2002) - 2160p.en.srt",
		"Family/Paper Rocket 1998 (1080p).mp4":                         "Family/Paper Rocket (1998)/Paper Rocket (1998) - 1080p.mp4",
		"Family/Paper Rocket II 2004 (720p).mp4":                       "Family/Paper Rocket II (2004)/Paper Rocket II (2004) - 720p.mp4",
		"Paper Rocket Collection/Paper Rocket III 2011 1080p.mkv":      "Paper Rocket Collection/Paper Rocket III (2011)/Paper Rocket III (2011) - 1080p.mkv",
		"The.Glass.Canyon.2014.1080p.BluRay/The.Glass.Canyon.2014.mkv": "The.Glass.Canyon.2014.1080p.BluRay/The Glass Canyon (2014) - 1080p.mkv",
		"Night Orchard (2018)/Night Orchard (2018) - 1080p.mkv":        "Night Orchard (2018)/Night Orchard (2018) - 1080p.mkv",
		"Toy Yard/Toy Yard 1995 1080p.mkv":                             "Toy Yard/Toy Yard (1995)/Toy Yard (1995) - 1080p.mkv",
		"Up Hill/Up Hill 2009 1080p.mkv":                               "Up Hill/Up Hill (2009)/Up Hill (2009) - 1080p.mkv",
		"Up Hill/Down Hill (2012)/Down Hill 2012 1080p.mkv":            "Up Hill/Down Hill (2012)/Down Hill (2012) - 1080p.mkv",
	} {
		if got, _ := filepath.Rel(root, m[f].To); filepath.ToSlash(got) != want {
			t.Errorf("%s\n -> %s (%s, %s)\nwant %s", f, got, m[f].Status, m[f].Note, want)
		}
	}
	if p := m["Night Orchard (2018)/Night Orchard (2018) - 1080p.mkv"]; p.Status != "same" {
		t.Error(p)
	}
	if len(m["Family/Low Tide 2002 (2160p).mkv"].With) != 1 {
		t.Error("its .nfo should go along")
	}
	if len(fs) != 1 || filepath.Base(fs[0].To) != "The Glass Canyon (2014)" {
		t.Fatal(fs)
	}
	var mv []Move
	for _, p := range m {
		if p.Status == "ready" {
			mv = append(append(mv, Move{From: p.Path, To: p.To}), p.With...)
		}
	}
	b, err := runBatch(mv, toMoves(fs), func(int, int) {})
	if err != nil || strings.Contains(tree(root), "BluRay") || !exists(filepath.Join(root, "The Glass Canyon (2014)", "Featurettes", "Making.mkv")) {
		t.Fatal(err, tree(root))
	}
	for _, x := range b.Moves {
		if x.Error != "" {
			t.Error(x)
		}
	}
	// A second look finds nothing left to do.
	m, fs = movieRun(t, root)
	for f, p := range m {
		if p.Status == "ready" {
			t.Error("again:", f, "->", p.To)
		}
	}
	if len(fs) != 0 {
		t.Error(fs)
	}
	if _, err := undo(b.ID, nil, func(int, int) {}); err != nil || tree(root) != start {
		t.Fatal(err, tree(root))
	}
}

func TestNewDefaults(t *testing.T) {
	d := defaults()
	s := Settings{MovieFmt: "{n} ({y})", MovieTree: "Movies/{n}", ShowTree: "{n} ({y})/Season {s00}/{n} ({y}) - {s00e00} - {t}", MovieDirs: d.MovieDirs}
	newDefaults([]byte(`{"movieFmt": "{n} ({y})"}`), &s)
	if s.MovieFmt != d.MovieFmt || s.MovieTree != "Movies/{n}" || s.ShowTree != d.ShowTree {
		t.Error(s)
	}
	s.MovieFmt = "{n} ({y})" // picked again since, so it stays
	if newDefaults([]byte(`{"movieDirs": ""}`), &s); s.MovieFmt != "{n} ({y})" {
		t.Error(s)
	}
	s.TMDBKey, s.Library, s.YTPauseSecs, s.MovieDirs = "key", "/lib", 99, ""
	if useDefaults(&s); s.TMDBKey != "key" || s.Library != "/lib" || s.YTPauseSecs != d.YTPauseSecs || s.MovieDirs != d.MovieDirs {
		t.Error(s)
	}
}

// The folders a rename made go away on undo, even if the show's folder got a new name since.
func TestUndoAfterShowRenamed(t *testing.T) {
	setup(t)
	root := t.TempDir()
	put(root, "Far Bay/Movies/Low Tide (2007).mp4", "Far Bay/S01/Far Bay - S01E01.mkv")
	p := func(s string) string { return filepath.Join(root, filepath.FromSlash(s)) }
	quiet := func(int, int) {}
	a, _ := runBatch([]Move{{From: p("Far Bay/Movies/Low Tide (2007).mp4"), To: p("Far Bay/Movies/Low Tide (2007)/Low Tide (2007) - 480p.mp4")}}, nil, quiet)
	time.Sleep(5 * time.Millisecond)
	if _, err := runBatch(nil, []Move{{From: p("Far Bay"), To: p("Far Bay (2005)")}}, quiet); err != nil {
		t.Fatal(err)
	}
	if _, err := undo(a.ID, nil, quiet); err != nil || !exists(p("Far Bay (2005)/Movies/Low Tide (2007).mp4")) || exists(p("Far Bay (2005)/Movies/Low Tide (2007)")) {
		t.Fatal(err, tree(root))
	}
}

// A movie on its own in a folder gets every caption there, whatever they're called.
func TestMovieCaptions(t *testing.T) {
	setup(t)
	root := t.TempDir()
	put(root,
		"The.Glass.Canyon.2014.1080p.BluRay/The.Glass.Canyon.2014.1080p.mkv",
		"The.Glass.Canyon.2014.1080p.BluRay/abc-tgc.srt",
		"The.Glass.Canyon.2014.1080p.BluRay/Glass.Canyon.2013.720p.lit.srt",
		"The.Glass.Canyon.2014.1080p.BluRay/Subs/2_English.srt", "The.Glass.Canyon.2014.1080p.BluRay/Subs/3_English.srt",
		"The.Glass.Canyon.2014.1080p.BluRay/Subs/Lithuanian.srt", "The.Glass.Canyon.2014.1080p.BluRay/Subs/spa.srt",
		"The.Glass.Canyon.2014.1080p.BluRay/Subs/English SDH.srt",
		"The English Gate (1996)/The English Gate (1996) - 1080p.mkv", "The English Gate (1996)/english gate.srt",
		"Family/Low Tide 2002 1080p.mkv", "Family/English.srt", "Family/Paper Rocket 1998.srt",
		"Pair/Night Orchard 2018 1080p.mkv", "Pair/Porch Light 2011 1080p.mkv", "Pair/English.srt")
	start := tree(root)
	m, fs := movieRun(t, root)
	g, G := "The.Glass.Canyon.2014.1080p.BluRay/", "The.Glass.Canyon.2014.1080p.BluRay/The Glass Canyon (2014) - 1080p"
	for f, want := range map[string]string{
		g + "abc-tgc.srt":                          G + ".srt",
		g + "Glass.Canyon.2013.720p.lit.srt":       G + ".lit.srt",
		g + "Subs/2_English.srt":                   G + ".en.srt",
		g + "Subs/3_English.srt":                   G + ".2.en.srt",
		g + "Subs/Lithuanian.srt":                  G + ".lt.srt",
		g + "Subs/spa.srt":                         G + ".spa.srt",
		g + "Subs/English SDH.srt":                 G + ".en.sdh.srt",
		"The English Gate (1996)/english gate.srt": "The English Gate (1996)/The English Gate (1996) - 1080p.srt",
		"Family/English.srt":                       "Family/Low Tide (2002)/Low Tide (2002) - 1080p.en.srt",
		"Family/Paper Rocket 1998.srt":             "Family/Paper Rocket (1998)/Paper Rocket (1998).srt",
	} {
		if got, _ := filepath.Rel(root, m[f].To); filepath.ToSlash(got) != want {
			t.Errorf("%s\n -> %s (%s, %s)\nwant %s", f, got, m[f].Status, m[f].Note, want)
		}
	}
	if p := m["Pair/English.srt"]; p.To != "" {
		t.Error("two movies, so it could be either's:", p.To)
	}
	var mv []Move
	for _, p := range m {
		if p.Status == "ready" {
			mv = append(append(mv, Move{From: p.Path, To: p.To}), p.With...)
		}
	}
	b, err := runBatch(mv, toMoves(fs), func(int, int) {})
	if err != nil {
		t.Fatal(err)
	}
	if m, _ = movieRun(t, root); true {
		for f, p := range m {
			if p.Status == "ready" {
				t.Error("again:", f, "->", p.To)
			}
		}
	}
	t.Log(tree(root))
	if _, err := undo(b.ID, nil, func(int, int) {}); err != nil || tree(root) != start {
		t.Fatal(err, tree(root))
	}
}
