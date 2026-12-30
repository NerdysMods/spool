package main

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func files(root string) (out []string) {
	filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			r, _ := filepath.Rel(root, p)
			out = append(out, r+"="+read(p))
		}
		return nil
	})
	sort.Strings(out)
	return
}

func TestBringAlong(t *testing.T) {
	root := setup(t)
	s := filepath.Join(root, "Survivor", "S51")
	ep := func(n string) string { return filepath.Join(s, "Survivor.S51E"+n+".The.Name.1080p.x265-GRP") }
	write(t, filepath.Join(ep("13"), "Survivor.S51E13.The.Name.1080p.x265-GRP.mkv"), "v13")
	write(t, filepath.Join(ep("13"), "Survivor.S51E13.The.Name.1080p.x265-GRP.nfo"), "nfo")
	write(t, filepath.Join(ep("13"), "readme.txt"), "txt1")
	write(t, filepath.Join(ep("13"), "RARBG.txt"), "txt2")
	write(t, filepath.Join(ep("13"), "Subs", "2_English.srt"), "en")
	write(t, filepath.Join(ep("13"), "Subs", "3_English.srt"), "en2")
	write(t, filepath.Join(ep("13"), "Subs", "4_Spanish.srt"), "es")
	write(t, filepath.Join(ep("06"), "abc.srt"), "s6")
	write(t, filepath.Join(ep("06"), "English SDH.srt"), "sdh")
	write(t, filepath.Join(ep("06"), "Survivor.S51E06.The.Name.1080p.mkv"), "v6")
	// A folder inside a folder, with extras in both.
	in := filepath.Join(ep("08"), filepath.Base(ep("08")))
	write(t, filepath.Join(in, "Survivor - S51E08 - Other.mkv"), "v8")
	write(t, filepath.Join(in, "Subs", "English.srt"), "s8")
	write(t, filepath.Join(ep("08"), "info.nfo"), "n8")
	write(t, filepath.Join(ep("08"), "cover.jpg"), "j8")
	// Next to each other in the season folder: only files with the episode's own name go along.
	write(t, filepath.Join(s, "Survivor.S51E01.First.720p.mkv"), "v1")
	write(t, filepath.Join(s, "Survivor.S51E01.First.720p.nfo"), "n1")
	write(t, filepath.Join(s, "Survivor.S51E01.First.720p.en.srt"), "c1")
	write(t, filepath.Join(s, "season.nfo"), "keep")
	before := files(root)
	items, _ := scan([]string{s})
	q := PlanRequest{Lift: true, Mode: "same", Show: "{n} - {s00e00} - {t}", Movie: "{n}"}
	for _, it := range items {
		q.Rows = append(q.Rows, Row{Item: it})
	}
	ps, err := plan(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	var ms []Move
	for _, p := range ps {
		if p.Status != "ready" {
			t.Error(p)
			continue
		}
		ms = append(append(ms, Move{From: p.Path, To: p.To}), p.With...)
	}
	b, _ := runBatch(ms, nil, func(_, _ int) {})
	for _, m := range b.Moves {
		if m.Error != "" {
			t.Error(m)
		}
	}
	w, x, y, z := "Survivor - S51E08 - Other", "Survivor - S51E13 - The Name", "Survivor - S51E06 - The Name", "Survivor - S51E01 - First"
	want := []string{w + ".mkv=v8", w + ".en.srt=s8", w + ".nfo=n8", x + ".mkv=v13", x + ".nfo=nfo", x + ".en.srt=en", x + ".2.en.srt=en2", x + ".es.srt=es", x + ".txt=txt2", x + ".readme.txt=txt1", y + ".mkv=v6", y + ".srt=s6", y + ".en.sdh.srt=sdh", z + ".mkv=v1", z + ".nfo=n1", z + ".en.srt=c1", "season.nfo=keep"}
	sort.Strings(want)
	if got := files(s); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if l, _ := os.ReadDir(s); len(l) != len(want) {
		t.Error("folders left behind", l)
	}
	if _, err := undo(b.ID, nil, func(_, _ int) {}); err != nil || strings.Join(files(root), "\n") != strings.Join(before, "\n") {
		t.Error("undo", err, files(root))
	}
}

func TestRightCaptionKeepsItsName(t *testing.T) {
	root := setup(t)
	s := filepath.Join(root, "Survivor", "S51")
	for _, n := range []string{"Survivor - S51E01 - First.mkv", "Survivor - S51E01 - First.en.srt", "Survivor - S51E01 - First.2.en.srt", "Survivor - S51E01 - Different.en.srt"} {
		write(t, filepath.Join(s, n), "x")
	}
	items, _ := scan([]string{s})
	q := PlanRequest{Lift: true, Mode: "same", Show: "{n} - {s00e00} - {t}", Movie: "{n}"}
	for _, it := range items {
		q.Rows = append(q.Rows, Row{Item: it})
	}
	ps, _ := plan(context.Background(), q)
	for _, p := range ps {
		if n := filepath.Base(p.Path); strings.Contains(n, "- First.") && !strings.Contains(n, ".2.") && p.Status != "same" {
			t.Error(p)
		}
	}
}
