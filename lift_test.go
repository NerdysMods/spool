package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestLifted(t *testing.T) {
	for p, want := range map[string]string{
		"/tv/Survivor/S51/Survivor.S51E13.1080p.HEVC.x265-GRP/Survivor.S51E13.1080p.mkv":                                                                          "/tv/Survivor/S51",
		"/tv/Survivor/Season 51/Survivor S51E13/Survivor - S51E13 - Name.en.srt":                                                                                  "/tv/Survivor/Season 51",
		"/tv/Survivor/Survivor.s22.720p-GRP/survivor.s22e01/survivor.s22e01.mkv":                                                                                  "/tv/Survivor/Survivor.s22.720p-GRP",
		"/tv/Survivor/S51/Survivor.S51E13.1080p.HEVC.x265-GRP/Survivor.S51E13.1080p.HEVC.x265-GRP/Survivor - S51E13 - Heavy Is the Head That Wears the Crown.mkv": "/tv/Survivor/S51",
		"/tv/Survivor/S51/Survivor.S51E13.1080p/Survivor.S51E14.1080p/Survivor.S51E14.mkv":                                                                        "",                 // two different episodes: not sure, so left alone
		"/tv/Survivor/S51/Survivor - S51E12 - My Time Is Up.mkv":                                                                                                  "",                 // already in the season folder
		"/tv/Survivor/S50/Survivor.S51E13.1080p/Survivor.S51E13.mkv":                                                                                              "/tv/Survivor/S50", // moved on to S51 from there
		"/tv/Survivor/Survivor.S51E13.1080p/Survivor.S51E13.mkv":                                                                                                  "",                 // not in a season folder
		"/tv/Survivor/S51/Extras/Survivor.S51E13.mkv":                                                                                                             "",
	} {
		it := parse(filepath.Base(p), dirsOf(p))
		it.Dir = filepath.Dir(p)
		if got := lifted(it); got != want {
			t.Errorf("%s: %q", p, got)
		}
	}
}

func TestLiftAndUndo(t *testing.T) {
	root := setup(t)
	s := filepath.Join(root, "Survivor", "S51")
	ep := func(n, rest string) string { return filepath.Join(s, "Survivor.S51E"+n+".1080p-GRP", rest) }
	write(t, filepath.Join(s, "Survivor - S51E12 - My Time Is Up.mkv"), "12")
	write(t, ep("06", "Survivor.S51E06.1080p-GRP.mkv"), "6") // nothing else in it
	write(t, ep("08", "Survivor.S51E08.1080p-GRP.mkv"), "8") // with small extras
	write(t, ep("08", "info.nfo"), "nfo")
	write(t, ep("08", "Screens/one.jpg"), "jpg")
	write(t, ep("13", "Survivor.S51E13.1080p-GRP.mkv"), "13") // with something that matters
	write(t, ep("13", "sample.mkv"), "sample")
	write(t, ep("13", "info.nfo"), "nfo13")
	write(t, ep("14", "Survivor.S51E14.1080p-GRP.mkv"), "14") // with a big picture
	os.WriteFile(ep("14", "big.jpg"), bytes.Repeat([]byte("x"), extraMax+1), 0o644)

	items, _ := scan([]string{s})
	q := PlanRequest{Lift: true, Mode: "same", Show: "{n} - {s00e00} - {t}", Movie: "{n}"}
	for _, it := range items {
		q.Rows = append(q.Rows, Row{Item: it})
	}
	ps, err := plan(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	no := func(_, _ int) {}
	var ms []Move
	for _, m := range moves(ps) {
		if filepath.Base(m.From) != "sample.mkv" {
			ms = append(ms, m)
		}
	}
	b, _ := runBatch(ms, []Move{{From: s, To: filepath.Join(root, "Survivor", "Season 51")}}, no)
	now := filepath.Join(root, "Survivor", "Season 51")
	for _, n := range []string{"06", "08", "13", "14"} {
		if read(filepath.Join(now, "Survivor - S51E"+n+".mkv")) == "" {
			t.Error("not moved up", n, b.Moves)
		}
	}
	left, _ := os.ReadDir(now)
	dirs := map[string]bool{}
	for _, e := range left {
		if e.IsDir() {
			dirs[e.Name()] = true
		}
	}
	if len(dirs) != 2 || !dirs["Survivor.S51E13.1080p-GRP"] || !dirs["Survivor.S51E14.1080p-GRP"] {
		t.Error("only the two with something in them stay", dirs)
	}
	if read(filepath.Join(now, "Survivor.S51E13.1080p-GRP", "info.nfo")) != "nfo13" || read(filepath.Join(now, "Survivor.S51E13.1080p-GRP", "sample.mkv")) != "sample" {
		t.Error("a folder that stays must keep everything")
	}
	if _, err := undo(b.ID, nil, no); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{ep("06", "Survivor.S51E06.1080p-GRP.mkv"): "6", ep("08", "info.nfo"): "nfo", ep("08", "Screens/one.jpg"): "jpg", ep("08", "Survivor.S51E08.1080p-GRP.mkv"): "8", ep("13", "info.nfo"): "nfo13", ep("13", "Survivor.S51E13.1080p-GRP.mkv"): "13"} {
		if read(p) != want {
			t.Error("undo didn't restore", p)
		}
	}
}
