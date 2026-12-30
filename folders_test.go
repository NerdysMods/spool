package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSeasonMark(t *testing.T) {
	for name, want := range map[string]int{"S07. Survivor Pearl Islands": 7, "S16. Survivor Micronesia – Fans vs. Favorites 2008": 16, "Survivor.s22.720p-CRR": 22, "Survivor.S25.720p-CRR": 25, "S50": 50, "Season 3": 3, "season_04": 4, "Specials": 0,
		"Survivor S01-S21": -1, "Seasons 1-3": -1, "Season 1-3": -1, "S01 & S02": -1, "Survivor": -1, "Survivor Borneo 2000": -1, "Cops S01E02": -1} {
		n, ok := seasonMark(name)
		if !ok {
			n = -1
		}
		if n != want {
			t.Errorf("%s: %d, want %d", name, n, want)
		}
	}
}

func TestPlanFolders(t *testing.T) {
	root := t.TempDir()
	show := filepath.Join(root, "Survivor S01-S21")
	os.MkdirAll(filepath.Join(show, "S09"), 0o755)
	in := func(d string, seasons ...int) (out []SeasonFile) {
		for _, s := range seasons {
			out = append(out, SeasonFile{Dir: filepath.Join(show, d), Show: "Survivor", Season: s})
		}
		return
	}
	var fs []SeasonFile
	fs = append(fs, in("S03. Survivor Africa 2001", 0, 3, 3)...) // with a special in it
	fs = append(fs, in("Survivor.s22.720p-CRR", 22)...)
	fs = append(fs, in("S50", 50)...)
	fs = append(fs, in("S08. Survivor All-Stars 2004", 7, 8)...)
	fs = append(fs, in("S09. Survivor Vanuatu", 9)...) // S09 is there already
	fs = append(fs, in("S10. Survivor Palau", 10)...)
	fs = append(fs, in("Season 10", 10)...)
	fs = append(fs, in("Extras", 5)...)
	fs = append(fs, in("Specials", 0)...)
	fs = append(fs, SeasonFile{Dir: filepath.Join(root, "Cops.S05.720p"), Show: "Cops", Season: 5}, SeasonFile{Dir: show, Show: "Survivor", Season: 1})
	got := map[string]string{}
	for _, f := range planFolders(fs, "S{s00}", "") {
		got[filepath.Base(f.From)] = strings.TrimPrefix(f.To, show+"/") + "|" + f.Note
	}
	want := map[string]string{"S03. Survivor Africa 2001": "S03|", "Survivor.s22.720p-CRR": "S22|", "S08. Survivor All-Stars 2004": "|Has episodes", "S09. Survivor Vanuatu": "|There's already", "S10. Survivor Palau": "|Two of your", "Season 10": "|Two of your", "Cops.S05.720p": "|It isn't inside"}
	for k, w := range want {
		if !strings.HasPrefix(got[k], w) || strings.HasSuffix(w, "|") && got[k] != w {
			t.Errorf("%s: %q, want %q", k, got[k], w)
		}
	}
	if len(got) != len(want) {
		t.Error(got)
	}
}

func TestFolderRenameAndUndo(t *testing.T) {
	root := setup(t)
	show := filepath.Join(root, "Survivor")
	old := filepath.Join(show, "S07. Survivor Pearl Islands")
	write(t, filepath.Join(old, "a.avi"), "A")
	write(t, filepath.Join(old, "b.avi"), "B")
	no := func(_, _ int) {}
	gap := func() { time.Sleep(3 * time.Millisecond) } // records are named by the millisecond
	// An earlier rename, then the folder and a file, then the folder again.
	b1, _ := runBatch([]Move{{From: filepath.Join(old, "a.avi"), To: filepath.Join(old, "a1.avi")}}, nil, no)
	mid, last := filepath.Join(show, "S07"), filepath.Join(show, "Season 07")
	gap()
	b2, _ := runBatch([]Move{{From: filepath.Join(old, "b.avi"), To: filepath.Join(old, "b1.avi")}}, []Move{{From: old, To: mid}}, no)
	gap()
	b3, _ := runBatch(nil, []Move{{From: mid, To: last}}, no)
	if read(filepath.Join(last, "a1.avi")) != "A" || read(filepath.Join(last, "b1.avi")) != "B" {
		t.Fatal("not renamed", b2, b3)
	}
	// The oldest by itself still finds its file in the renamed folder.
	if back, err := undo(b1.ID, nil, no); err != nil || back.Moves[0].Error != "" || read(filepath.Join(last, "a.avi")) != "A" {
		t.Fatal(back, err)
	}
	back, err := undoAll([]string{b2.ID, b3.ID}, nil, no)
	if err != nil || len(back.Folders) != 2 || read(filepath.Join(old, "a.avi")) != "A" || read(filepath.Join(old, "b.avi")) != "B" {
		t.Fatal(back, err)
	}
	if _, err := os.Stat(mid); err == nil {
		t.Error("folder left behind")
	}
	// A folder that's already there is never replaced or merged.
	os.MkdirAll(mid, 0o755)
	if b, _ := runBatch(nil, []Move{{From: old, To: mid}}, no); b.Folders[0].Error == "" || read(filepath.Join(old, "a.avi")) != "A" {
		t.Error(b)
	}
	if b, _ := runBatch(nil, []Move{{From: old, To: filepath.Join(root, "elsewhere")}}, no); b.Folders[0].Error == "" {
		t.Error("folders only get a new name, not a new place")
	}
}
