package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Loose episodes go to their show's folder and season, and an undo brings everything back.
func TestFiling(t *testing.T) {
	setup(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var eps []map[string]any
		for s := 1; s <= 3; s++ {
			for n := 1; n <= 5; n++ {
				eps = append(eps, map[string]any{"season": s, "number": n, "name": fmt.Sprintf("Town %d%02d", s, n), "airdate": "2015-01-01"})
			}
		}
		json.NewEncoder(w).Encode(eps)
	}))
	defer srv.Close()
	tvmaze = srv.URL
	root := t.TempDir()
	put(root,
		"tv/Lantern Bay/S01/Lantern Bay - S01E01 - Town 101.mkv", "tv/Lantern Bay/S02/Lantern Bay - S02E01 - Town 201.mkv",
		"tv/Saltwater (2019)/Season 1/Saltwater - S01E01 - Town 101.mkv",
		"tv/Porch Light/Porch Light - S01E01 - Town 101.mkv", "tv/Low Tide/S01/Low Tide - S01E01 - Town 101.mkv",
		// new
		"tv/Lantern.Bay.S02E02.1080p.WEB-GRP/lantern.bay.s02e02.1080p.mkv", "tv/Lantern.Bay.S02E02.1080p.WEB-GRP/info.nfo", "tv/Lantern.Bay.S02E02.1080p.WEB-GRP/Subs/2_English.srt", "tv/Lantern.Bay.S02E02.1080p.WEB-GRP/screens/a.jpg",
		"tv/lantern.bay.s03e01.1080p.mkv",                                                          // loose, and a season there's no folder for
		"tv/Lantern Bay/lantern.bay.s01e02.mkv",                                                    // in the show's folder, outside the seasons
		"tv/Downloads/saltwater.s02e01.mkv",                                                        // another way of naming seasons
		"tv/Porch.Light.S01E02.720p/porch.light.s01e02.mkv",                                        // a show without season folders
		"tv/Night.Orchard.S01.1080p/night.orchard.s01e01.mkv",                                      // a new show
		"tv/Night.Orchard.S01.1080p/night.orchard.s01e02.mkv",                                      //
		"tv/Downloads/paper.moons.s02e03.mkv",                                                      // a new show in a folder for all sorts
		"tv/Lantern Bay/The Storm Arc/lantern.bay.s01e03.mkv",                                      // sorted by hand
		"tv/Odd Folder/quiet.mile.s01e01.mkv",                                                      // could be its folder, so it's left
		"tv/No Such Show S01E01/no.such.show.s01e01.mkv",                                           // no site has it
		"tv/Low.Tide.S01E02.1080p/low.tide.s01e02.mkv", "tv/Low.Tide.S01E02.1080p/sample.clip.mkv") // something else is in there
	start := tree(root)
	cfg.MediaFolders, cfg.Watch = []string{filepath.Join(root, "tv")}, true
	run := func() (map[string]Planned, []Move) {
		t.Helper()
		items, _ := scan(cfg.MediaFolders)
		markExtras(items)
		movieCaptions(items)
		q := PlanRequest{Mode: "same", Lift: true, Shelf: "S{s00}", Show: "{n} - {s00e00} - {t}", Movie: "{n}", roots: libraryRoots(), Picks: map[string]Candidate{}}
		for _, it := range items {
			q.Rows = append(q.Rows, Row{Item: it})
			if it.Kind == "show" && it.Group != "" && it.Show != "No Such Show" && it.Show != "no such show" {
				q.Picks[it.Group] = Candidate{Source: "tvmaze", ID: 1, Name: it.Show}
			}
		}
		ps, _, err := planAll(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		m, mv := map[string]Planned{}, []Move{}
		for _, p := range ps {
			rel, _ := filepath.Rel(root, p.Path)
			m[filepath.ToSlash(rel)] = p
			if p.Status == "ready" {
				mv = append(append(mv, Move{From: p.Path, To: p.To, Filed: p.Filed}), p.With...)
			}
		}
		return m, mv
	}
	m, mv := run()
	for f, want := range map[string]string{
		"tv/Lantern.Bay.S02E02.1080p.WEB-GRP/lantern.bay.s02e02.1080p.mkv": "tv/Lantern Bay/S02/Lantern Bay - S02E02 - Town 202.mkv",
		"tv/Lantern.Bay.S02E02.1080p.WEB-GRP/Subs/2_English.srt":           "tv/Lantern Bay/S02/Lantern Bay - S02E02 - Town 202.en.srt",
		"tv/lantern.bay.s03e01.1080p.mkv":                                  "tv/Lantern Bay/S03/Lantern Bay - S03E01 - Town 301.mkv",
		"tv/Lantern Bay/lantern.bay.s01e02.mkv":                            "tv/Lantern Bay/S01/Lantern Bay - S01E02 - Town 102.mkv",
		"tv/Downloads/saltwater.s02e01.mkv":                                "tv/Saltwater (2019)/S02/Saltwater - S02E01 - Town 201.mkv",
		"tv/Night.Orchard.S01.1080p/night.orchard.s01e01.mkv":              "tv/Night Orchard/S01/Night Orchard - S01E01 - Town 101.mkv",
		"tv/Downloads/paper.moons.s02e03.mkv":                              "tv/Paper Moons/S02/Paper Moons - S02E03 - Town 203.mkv",
		"tv/Lantern Bay/The Storm Arc/lantern.bay.s01e03.mkv":              "tv/Lantern Bay/The Storm Arc/Lantern Bay - S01E03 - Town 103.mkv",
		"tv/Odd Folder/quiet.mile.s01e01.mkv":                              "tv/Odd Folder/Quiet Mile - S01E01 - Town 101.mkv",
		"tv/Low.Tide.S01E02.1080p/low.tide.s01e02.mkv":                     "tv/Low Tide/S01/Low Tide - S01E02 - Town 102.mkv",
		"tv/Lantern Bay/S01/Lantern Bay - S01E01 - Town 101.mkv":           "tv/Lantern Bay/S01/Lantern Bay - S01E01 - Town 101.mkv",
	} {
		if got, _ := filepath.Rel(root, m[f].To); filepath.ToSlash(got) != want {
			t.Errorf("%s\n -> %s (%s, %s)\nwant %s", f, got, m[f].Status, m[f].Note, want)
		}
	}
	if p := m["tv/No Such Show S01E01/no.such.show.s01e01.mkv"]; p.Filed {
		t.Error("no site has it, so it stays:", p.To)
	}
	t.Log(m["tv/lantern.bay.s03e01.1080p.mkv"].Rel, "|", m["tv/lantern.bay.s03e01.1080p.mkv"].Note, "|", m["tv/Lantern.Bay.S02E02.1080p.WEB-GRP/lantern.bay.s02e02.1080p.mkv"].Note)

	b, err := runBatch(mv, nil, func(int, int) {})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range b.Moves {
		if x.Error != "" {
			t.Error(x)
		}
	}
	after := tree(root)
	for _, gone := range []string{"Lantern.Bay.S02E02", "Night.Orchard.S01.1080p", "Porch.Light.S01E02"} {
		if strings.Contains(after, gone) {
			t.Error("should be gone:", gone)
		}
	}
	if !strings.Contains(after, "Low.Tide.S01E02.1080p") {
		t.Error("something else was in there, so it stays")
	}
	t.Log(after)
	m, _ = run()
	for f, p := range m {
		if p.Filed || p.Status == "ready" {
			t.Error("again:", f, "->", p.To, p.Note)
		}
	}
	if _, err := undo(b.ID, nil, func(int, int) {}); err != nil || tree(root) != start {
		t.Fatal(err, "\n", tree(root), "\nwas\n", start)
	}

	// Files that only came along with a new one stay put, and a flat show stays flat.
	items, _ := scan(cfg.MediaFolders)
	q := PlanRequest{Mode: "same", Lift: true, Shelf: "S{s00}", Show: "{n} - {s00e00} - {t}", roots: libraryRoots(), Picks: map[string]Candidate{"x": {Source: "tvmaze", ID: 1, Name: "Porch Light"}}}
	for _, it := range items {
		if strings.EqualFold(it.Show, "Porch Light") {
			it.Group, it.Old = "x", !strings.Contains(it.Path, "720p")
			q.Rows = append(q.Rows, Row{Item: it})
		}
	}
	ps, _, err := planAll(context.Background(), q)
	if err != nil || len(ps) != 2 {
		t.Fatal(err, ps)
	}
	if i := slices.IndexFunc(ps, func(p Planned) bool { return p.Filed }); i < 0 || filepath.Dir(ps[i].To) != filepath.Join(root, "tv", "Porch Light") || ps[1-i].Status != "same" {
		t.Error("flat show", ps)
	}
}

// Two folders named as one library are looked through as one.
func TestFilingTwins(t *testing.T) {
	setup(t)
	root := t.TempDir()
	put(root,
		"tv shows/Lantern Bay/S01/Lantern Bay - S01E01 - The Train Job.mkv", "TV Shows Folder 2/Lantern Bay/S02/Lantern Bay - S02E01.mkv",
		"TV Shows Folder 2/Saltwater/S01/Saltwater - S01E01 - The Train Job.mkv", "TV 4K/Porch Light/S01/Porch Light - S01E01 - The Train Job.mkv",
		"tv shows/saltwater.s01e02.mkv", "tv shows/lantern.bay.s02e02.mkv", "tv shows/lantern.bay.s01e02.mkv", "tv shows/porch.light.s01e02.mkv", "TV 4K/saltwater.s01e03.mkv")
	for _, d := range []string{"tv shows", "TV Shows Folder 2", "TV 4K"} {
		cfg.MediaFolders = append(cfg.MediaFolders, filepath.Join(root, d))
	}
	items, _ := scan(cfg.MediaFolders)
	q := PlanRequest{Mode: "same", Lift: true, Shelf: "S{s00}", Show: "{n} - {s00e00}", roots: libraryRoots(), Picks: map[string]Candidate{}}
	for _, it := range items {
		q.Rows = append(q.Rows, Row{Item: it})
		q.Picks[it.Group] = Candidate{Source: "tvmaze", ID: 1, Name: map[string]string{"l": "Lantern Bay", "s": "Saltwater", "p": "Porch Light"}[strings.ToLower(it.Show[:1])]}
	}
	ps, _, err := planAll(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"tv shows/saltwater.s01e02.mkv":   "TV Shows Folder 2/Saltwater/S01",
		"tv shows/lantern.bay.s02e02.mkv": "TV Shows Folder 2/Lantern Bay/S02",
		"tv shows/lantern.bay.s01e02.mkv": "tv shows/Lantern Bay/S01",
		"tv shows/porch.light.s01e02.mkv": "tv shows/Porch Light/S01", // the 4K library is separate
		"TV 4K/saltwater.s01e03.mkv":      "TV 4K/Saltwater/S01",
	}
	for _, p := range ps {
		f, _ := filepath.Rel(root, p.Path)
		got, _ := filepath.Rel(root, filepath.Dir(p.To))
		if w := want[filepath.ToSlash(f)]; w != "" && filepath.ToSlash(got) != w {
			t.Errorf("%s -> %s, want %s", f, got, w)
		}
	}
	if !twins(`/x/movies`, `/x/Movies Folder 2`) || twins(`/x/TV`, `/x/TV 4K`) || twins(`/x/1`, `/x/2`) {
		t.Error("twins")
	}
}
