package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func write(t *testing.T, p, body string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(p string) string { b, _ := os.ReadFile(p); return string(b) }

func setup(t *testing.T) string {
	dataDir = t.TempDir()
	cfg = defaults()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"season":1,"number":1,"name":"The Train Job","airdate":"2002-09-20"},
		{"season":1,"number":2,"name":"What? Who: \"Me\"/You","airdate":"2002-09-27"},
		{"season":1,"number":3,"name":"Three","airdate":"2002-10-04"},{"season":1,"number":null,"name":"Special","airdate":"2002-10-05"}]`)
	}))
	t.Cleanup(srv.Close)
	tvmaze = srv.URL
	return t.TempDir()
}

func planned(t *testing.T, root, mode string) []Planned {
	t.Helper()
	items, failed := scan([]string{root})
	if len(failed) > 0 {
		t.Fatal(failed)
	}
	q := PlanRequest{Picks: map[string]Candidate{"show:firefly": {ID: 7, Name: "Firefly", Year: 2002}}, Mode: mode, Library: filepath.Join(root, "lib"),
		Show: cfg.ShowFmt, Movie: cfg.MovieFmt}
	if mode == "folders" {
		q.Show, q.Movie = "{n} ({y})/Season {s00}/{n} ({y}) - {s00e00} - {t}", cfg.MovieTree
	}
	for _, it := range items {
		q.Rows = append(q.Rows, Row{Item: it})
	}
	ps, err := plan(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

func moves(ps []Planned) (m []Move) {
	for _, p := range ps {
		if p.Status == "ready" {
			m = append(m, Move{From: p.Path, To: p.To})
		}
	}
	return
}

func TestRenameAndUndo(t *testing.T) {
	for _, mode := range []string{"same", "folders"} {
		root := setup(t)
		src := filepath.Join(root, "in")
		write(t, filepath.Join(src, "Firefly.S01E01.720p.mkv"), "one")
		write(t, filepath.Join(src, "Firefly.S01E01.en.srt"), "sub")
		write(t, filepath.Join(src, "firefly 1x02.mkv"), "two")
		write(t, filepath.Join(src, "Firefly.S01E09.mkv"), "nine")
		b, err := runBatch(moves(planned(t, root, mode)), nil, func(_, _ int) {})
		if err != nil {
			t.Fatal(err)
		}
		dir := src
		pre := "Firefly"
		if mode == "folders" {
			dir, pre = filepath.Join(root, "lib", "Firefly (2002)", "Season 01"), "Firefly (2002)"
		}
		for f, want := range map[string]string{" - S01E01 - The Train Job.mkv": "one", " - S01E01 - The Train Job.en.srt": "sub", " - S01E02 - What Who - 'Me'-You.mkv": "two"} {
			if got := read(filepath.Join(dir, pre+f)); got != want {
				l, _ := os.ReadDir(dir)
				t.Errorf("%s: %s%s = %q; have %v", mode, pre, f, got, l)
			}
		}
		if read(filepath.Join(dir, pre+" - S01E09.mkv")) != "nine" { // not in the list, so a best guess
			t.Error("an episode the list doesn't have should keep its own number")
		}
		if _, err := undo(b.ID, nil, func(_, _ int) {}); err != nil {
			t.Fatal(err)
		}
		if read(filepath.Join(src, "firefly 1x02.mkv")) != "two" || read(filepath.Join(src, "Firefly.S01E09.mkv")) != "nine" || read(filepath.Join(src, "Firefly.S01E01.en.srt")) != "sub" {
			t.Error(mode, "undo did not restore")
		}
		if _, err := os.Stat(filepath.Join(root, "lib")); err == nil {
			t.Error("undo left empty folders")
		}
		if _, err := undo(b.ID, nil, func(_, _ int) {}); err == nil {
			t.Error("second undo allowed")
		}
	}
}

func TestNeverOverwrites(t *testing.T) {
	root := setup(t)
	write(t, filepath.Join(root, "Firefly.S01E01.mkv"), "new")
	write(t, filepath.Join(root, "Firefly - S01E01 - The Train Job.mkv"), "keep")
	write(t, filepath.Join(root, "Firefly.S01E02.720p.mkv"), "a")
	write(t, filepath.Join(root, "Firefly.S01E02.1080p.mkv"), "b")
	for _, p := range planned(t, root, "same") {
		if p.Status != "clash" {
			t.Errorf("%s: %s", p.Path, p.Status)
		}
	}
	// Even if the plan is out of date, the move itself refuses.
	m := []Move{{From: filepath.Join(root, "Firefly.S01E01.mkv"), To: filepath.Join(root, "Firefly - S01E01 - The Train Job.mkv")}}
	b, _ := runBatch(m, nil, func(_, _ int) {})
	if b.Moves[0].Error == "" || read(m[0].To) != "keep" || read(m[0].From) != "new" {
		t.Error("overwrote", b.Moves)
	}
}

func TestAcrossDrives(t *testing.T) {
	a := filepath.Join(t.TempDir(), "a.mkv")
	d, err := os.MkdirTemp("/dev/shm", "spool")
	if err != nil {
		t.Skip()
	}
	defer os.RemoveAll(d)
	write(t, a, "data")
	if err := moveFile(a, filepath.Join(d, "b.mkv")); err != nil || read(filepath.Join(d, "b.mkv")) != "data" || read(a) != "" {
		t.Error(err)
	}
	write(t, a, "data2")
	if err := moveFile(a, filepath.Join(d, "b.mkv")); err == nil || read(a) != "data2" || read(filepath.Join(d, "b.mkv")) != "data" {
		t.Error("overwrote across drives")
	}
	if l, _ := os.ReadDir(d); len(l) != 1 {
		t.Error("left a partial file")
	}
}

func TestYouTubeLinks(t *testing.T) {
	for in, want := range map[string]string{
		"@SomeOne": "https://www.youtube.com/@SomeOne/videos", "youtube.com/@a?x=1": "https://youtube.com/@a/videos",
		"https://www.youtube.com/watch?v=abc": "https://www.youtube.com/watch?v=abc", "https://youtu.be/abc": "https://youtu.be/abc",
		"https://evil.com/youtube.com": "", "https://notyoutube.com/x": "", "--exec": "",
	} {
		if got, _ := cleanYT(in); got != want {
			t.Errorf("%s -> %s", in, got)
		}
	}
}

func TestUndoSeveral(t *testing.T) {
	root := setup(t)
	at := func(n string) string { return filepath.Join(root, n) }
	write(t, at("a.mkv"), "1")
	write(t, at("x.mkv"), "2")
	var ids []string
	// The same file is renamed twice, so the order of undoing matters.
	for _, m := range []Move{{From: at("a.mkv"), To: at("b.mkv")}, {From: at("x.mkv"), To: at("y.mkv")}, {From: at("b.mkv"), To: at("c.mkv")}} {
		b, err := runBatch([]Move{m}, nil, func(_, _ int) {})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, b.ID)
		time.Sleep(3 * time.Millisecond)
	}
	last := [2]int{}
	back, err := undoAll(ids, nil, func(d, n int) { last = [2]int{d, n} })
	if err != nil || len(back.Moves) != 3 || read(at("a.mkv")) != "1" || read(at("x.mkv")) != "2" || last != [2]int{3, 3} {
		t.Error(err, back, last)
	}
}

func TestNamesFromFile(t *testing.T) {
	root := setup(t)
	for _, f := range []string{"Season 02, Episode 17 Firefly Back from the Outback.avi", "Season 01, Episode 04 Three.avi", "Season 01, Episode 03 Three.avi", "Season 00, Episode 05 Behind the Scenes.avi", "Season 01, Episode 08.avi"} {
		write(t, filepath.Join(root, "Firefly", f), "x")
	}
	want := map[string][2]string{
		"Season 02, Episode 17 Firefly Back from the Outback.avi": {"Firefly - S02E17 - Firefly Back from the Outback.avi", "ready"},
		"Season 01, Episode 04 Three.avi":                         {"Firefly - S01E03 - Three.avi", "clash"}, // the list has it as episode 3, like the next one
		"Season 01, Episode 03 Three.avi":                         {"Firefly - S01E03 - Three.avi", "clash"},
		"Season 00, Episode 05 Behind the Scenes.avi":             {"Firefly - S00E05 - Behind the Scenes.avi", "ready"},
		"Season 01, Episode 08.avi":                               {"Firefly - S01E08.avi", "ready"},
	}
	ps := planned(t, root, "same")
	if len(ps) != len(want) {
		t.Fatal(ps)
	}
	for _, p := range ps {
		if w := want[filepath.Base(p.Path)]; p.Rel != w[0] || p.Status != w[1] {
			t.Errorf("%s -> %s (%s: %s)", filepath.Base(p.Path), p.Rel, p.Status, p.Note)
		}
	}
}
