package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func tree(root string) string {
	var out []string
	filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err == nil {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	slices.Sort(out)
	return strings.Join(out, "\n")
}

func put(root string, files ...string) {
	for _, f := range files {
		p := filepath.Join(root, filepath.FromSlash(f))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(f), 0o644)
	}
}

func seasonFiles(root string) (out []SeasonFile) {
	items, _ := scan([]string{root})
	for _, it := range items {
		if it.Kind == "show" {
			out = append(out, SeasonFile{Dir: it.Dir, Show: it.Show, Season: it.Season})
		}
	}
	return
}

func toMoves(fs []Folder) (out []Move) {
	for _, f := range fs {
		if f.To != "" {
			out = append(out, Move{From: f.From, To: f.To})
		}
	}
	return
}

func TestDoubledFolder(t *testing.T) {
	setup(t)
	root := t.TempDir()
	put(root, "tv/Far Bay/poster.jpg", "tv/Far Bay/Far Bay/Season 1/Far Bay - S01E01 - One.mkv", "tv/Far Bay/Far Bay/Season 2/Far Bay - S02E01 - Two.mkv", "tv/Far Bay/Far Bay/Trailers/Teaser.mkv", "tv/Far Bay/Far Bay/tvshow.nfo", "tv/Other/S01/Other - S01E01.mkv")
	show := filepath.Join(root, "tv", "Far Bay")
	start := tree(root)
	quiet := func(int, int) {}

	// First only the season folders, as an earlier version did.
	fs := planFolders(seasonFiles(filepath.Join(root, "tv")), "S{s00}", "")
	if len(fs) != 3 || fs[2].From != filepath.Join(show, "Far Bay") || fs[2].To != show {
		t.Fatalf("%+v", fs)
	}
	one, err := runBatch(nil, toMoves(fs[:2]), quiet)
	if err != nil {
		t.Fatal(err)
	}
	middle := tree(root)
	time.Sleep(5 * time.Millisecond)
	two, err := runBatch(nil, toMoves(planFolders(seasonFiles(filepath.Join(root, "tv")), "S{s00}", "")), quiet)
	if err != nil || len(two.Folders) != 1 || two.Folders[0].Error != "" {
		t.Fatal(err, two.Folders)
	}
	want := "far bay/s01"
	if now := tree(show); strings.Contains(now, "Far Bay/") || !strings.Contains(now, "Trailers/Teaser.mkv") || !strings.Contains(now, "S02/Far Bay - S02E01 - Two.mkv") || !strings.Contains(now, "tvshow.nfo") {
		t.Fatalf("want no %s:\n%s", want, now)
	}
	if again := planFolders(seasonFiles(filepath.Join(root, "tv")), "S{s00}", ""); len(again) != 0 {
		t.Fatal(again)
	}

	// The older rename can be undone by itself, while the show stays moved up.
	if _, err := undo(one.ID, nil, quiet); err != nil {
		t.Fatal(err)
	}
	if now := tree(show); !strings.Contains(now, "Season 1/Far Bay - S01E01") || strings.Contains(now, "Far Bay/") {
		t.Fatal(now)
	}
	if _, err := undo(two.ID, nil, quiet); err != nil {
		t.Fatal(err)
	}
	if now := tree(root); now != start {
		t.Fatalf("got\n%s\nwant\n%s", now, start)
	}

	// Both at once, then undone, newest first.
	b, err := runBatch(nil, toMoves(planFolders(seasonFiles(filepath.Join(root, "tv")), "S{s00}", "")), quiet)
	if err != nil || strings.Contains(tree(show), "Far Bay/") || !strings.Contains(tree(show), "S01/") {
		t.Fatal(err, tree(show))
	}
	if back, err := undo(b.ID, nil, quiet); err != nil || tree(root) != start || back.Folders[0].Names == nil {
		t.Fatal(err, tree(root))
	}
	if middle == start {
		t.Fatal("the first rename did nothing")
	}
}

func TestDoubledLeftAlone(t *testing.T) {
	setup(t)
	root := t.TempDir()
	put(root, "a/Far Bay/Far Bay/Season 1/Far Bay - S01E01.mkv", "a/Far Bay/S01/Far Bay - S01E02.mkv", // would land on S01
		"b/Star Road/Star Road/S01/Star Road - S01E01.mkv", "b/Star Road/Star Road Far Side/S01/Star Road Far Side - S01E01.mkv", // a set of shows
		"c/Low Tide (2008)/Low Tide/S01/Low Tide - S01E01.mkv") // the same but for the year
	get := func(d string) Folder {
		fs := planFolders(seasonFiles(filepath.Join(root, d)), "S{s00}", "")
		for _, f := range fs {
			if doubled(f.From) {
				return f
			}
		}
		return Folder{}
	}
	if f := get("a"); f.To != "" || !strings.Contains(f.Note, "both have \u201cS01\u201d") {
		t.Errorf("%+v", f)
	}
	if f := get("b"); f.From != "" {
		t.Errorf("%+v", f)
	}
	if f := get("c"); f.To != filepath.Join(root, "c", "Low Tide (2008)") {
		t.Errorf("%+v", f)
	}
	put(root, "e/S01/Far.Bay.S01E03.720p/Far.Bay.S01E03.720p/Far.Bay.S01E03.720p.mkv") // one episode's download
	if f := get("e"); f.From != "" || doubled(filepath.Join(root, "e", "S01", "Far.Bay.S01E03.720p", "Far.Bay.S01E03.720p")) {
		t.Errorf("%+v", f)
	}
	// Asked to anyway, it still refuses and moves nothing.
	before := tree(root)
	m := []Move{{From: filepath.Join(root, "a", "Far Bay", "Far Bay"), To: filepath.Join(root, "a", "Far Bay")}, {From: filepath.Join(root, "b", "Star Road", "Star Road Far Side"), To: filepath.Join(root, "b", "Star Road")}}
	os.Rename(filepath.Join(m[0].From, "Season 1"), filepath.Join(m[0].From, "S01"))
	mid := tree(root)
	moveFolders(m, func() {})
	if m[0].Error == "" || m[1].Error == "" || tree(root) != mid || mid == before {
		t.Error(m)
	}
	// One that fails partway puts the rest back.
	put(root, "d/From/one.txt", "d/From/two.txt", "d/To/two.txt")
	mid = tree(root)
	if err := carry(filepath.Join(root, "d", "From"), filepath.Join(root, "d", "To"), []string{"one.txt", "two.txt"}); err == nil || tree(root) != mid {
		t.Error(err, tree(root))
	}
}

func TestUndoOneShow(t *testing.T) {
	setup(t)
	root := t.TempDir()
	put(root, "tv/Far Bay/Season 1/far.bay.s01e01.mkv", "tv/Far Bay/Season 1/Featurettes/Scenes/s01e02 - a race.mkv", "tv/Low Tide/Season 2/low.tide.s02e01.mkv", "tv/One Off/one.off.s01e01.mkv")
	p := func(s string) string { return filepath.Join(root, "tv", filepath.FromSlash(s)) }
	quiet := func(int, int) {}
	start := tree(root)
	b, err := runBatch([]Move{
		{From: p("Far Bay/Season 1/far.bay.s01e01.mkv"), To: p("Far Bay/Season 1/Far Bay - S01E01.mkv")},
		{From: p("Far Bay/Season 1/Featurettes/Scenes/s01e02 - a race.mkv"), To: p("Far Bay/Season 1/Featurettes/Scenes/Wrong Show - S01E02.mkv")},
		{From: p("Low Tide/Season 2/low.tide.s02e01.mkv"), To: p("Low Tide/Season 2/Low Tide - S02E01.mkv")},
		{From: p("One Off/one.off.s01e01.mkv"), To: p("One Off/One Off - S01E01.mkv")},
	}, []Move{{From: p("Far Bay/Season 1"), To: p("Far Bay/S01")}, {From: p("Low Tide/Season 2"), To: p("Low Tide/S02")}}, quiet)
	if err != nil {
		t.Fatal(err)
	}
	h := history()[0]
	if h.Moves[1].Show != p("Far Bay") || h.Moves[3].Show != p("One Off") || h.Folders[1].Show != p("Low Tide") {
		t.Fatal(h.Moves, h.Folders)
	}
	back, err := undoAll([]string{b.ID}, map[string][]string{b.ID: {p("Far Bay")}}, quiet)
	if err != nil || len(back.Moves) != 2 || len(back.Folders) != 1 {
		t.Fatal(err, back)
	}
	if !exists(p("Far Bay/Season 1/Featurettes/Scenes/s01e02 - a race.mkv")) || !exists(p("Low Tide/S02/Low Tide - S02E01.mkv")) || !exists(p("One Off/One Off - S01E01.mkv")) {
		t.Fatal(tree(root))
	}
	if h := history()[0]; h.Undone || h.Moves[0].Error != "undone" || h.Moves[2].Error != "" {
		t.Fatal(h)
	}
	// The rest can still be undone later.
	if _, err := undoAll([]string{b.ID}, nil, quiet); err != nil || tree(root) != start || !history()[0].Undone {
		t.Fatal(err, tree(root))
	}
}

func TestShowFolders(t *testing.T) {
	setup(t)
	root := t.TempDir()
	put(root, "tv/FAR BAY/Season 1/Far Bay - S01E01.mkv", "tv/FAR BAY/Trailers/Teaser.mkv", // its own folder, in capitals
		"tv/Low.Tide.2008/Low Tide - S01E01.mkv",      // no season folders
		"tv/One Off/One Off/S01/One Off - S01E01.mkv", // in two folders
		"tv/Star Road/Star Road/S01/Star Road - S01E01.mkv", "tv/Star Road/Star Road Far Side/S01/Star Road Far Side - S01E01.mkv",
		"downloads/Far Bay - S01E02.mkv", "downloads/Low Tide - S01E02.mkv")
	start := tree(root)
	files := seasonFiles(root)
	for i := range files {
		if files[i].Show == "Low Tide" {
			files[i].Year = 2008
		}
	}
	quiet := func(int, int) {}
	fs := planFolders(files, "S{s00}", "{n} ({y})")
	b, err := runBatch(nil, toMoves(fs), quiet)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range b.Folders {
		if f.Error != "" {
			t.Error(f)
		}
	}
	for _, want := range []string{"tv/Far Bay/S01/Far Bay - S01E01.mkv", "tv/Far Bay/Trailers/Teaser.mkv", "tv/Low Tide (2008)/Low Tide - S01E01.mkv", "tv/One Off/S01/One Off - S01E01.mkv", "tv/Star Road/Star Road/S01/Star Road - S01E01.mkv", "tv/Star Road/Star Road Far Side/S01/Star Road Far Side - S01E01.mkv", "downloads/Low Tide - S01E02.mkv"} {
		if !exists(filepath.Join(root, filepath.FromSlash(want))) {
			t.Errorf("no %s in\n%s", want, tree(root))
		}
	}
	// History keeps a show's folder with the rest of the show, so it can be undone alone.
	far := filepath.Join(root, "tv", "FAR BAY")
	if _, err := undoAll([]string{b.ID}, map[string][]string{b.ID: {far}}, quiet); err != nil || !exists(filepath.Join(far, "Season 1")) || !exists(filepath.Join(root, "tv", "Low Tide (2008)")) {
		t.Fatal(err, tree(root))
	}
	if _, err := undoAll([]string{b.ID}, nil, quiet); err != nil || tree(root) != start {
		t.Fatal(err, tree(root))
	}
}

// Season folders with the show's name in them, inside a show folder that ends in a year.
func TestLongSeasonFolders(t *testing.T) {
	setup(t)
	root := t.TempDir()
	put(root, "tv/Far Bay (2011)/S01/Far Bay - S01E01.mkv", "tv/Far Bay (2011)/Extras/Far Bay - After Dark (2017)/Far Bay After Dark Season 1 1080p/Far Bay - After Dark - S01E01.mkv", "tv/Far Bay (2011)/Extras/Far Bay - After Dark (2017)/Far Bay After Dark Season 2 1080p/Far Bay - After Dark - S02E01.mkv",
		"tv/Low Tide/Low Tide Season 1/Low Tide - S01E01.mkv")
	files := seasonFiles(root)
	for i := range files {
		files[i].Year = map[string]int{"Far Bay": 2011, "Far Bay - After Dark": 2017, "Low Tide": 2008}[files[i].Show]
	}
	got := map[string]string{}
	for _, f := range planFolders(files, "S{s00}", "{n} ({y})") {
		if _, twice := got[f.From]; twice || f.Note != "" {
			t.Error("twice, or left alone:", f)
		}
		got[f.From] = filepath.Base(f.To)
	}
	in := filepath.Join(root, "tv", "Far Bay (2011)", "Extras", "Far Bay - After Dark (2017)")
	want := map[string]string{filepath.Join(in, "Far Bay After Dark Season 1 1080p"): "S01", filepath.Join(in, "Far Bay After Dark Season 2 1080p"): "S02", filepath.Join(root, "tv", "Low Tide", "Low Tide Season 1"): "S01", filepath.Join(root, "tv", "Low Tide"): "Low Tide (2008)"}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s: %q, want %q", k, got[k], w)
		}
	}
	if len(got) != len(want) {
		t.Error(got)
	}
}
