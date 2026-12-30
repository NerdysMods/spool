package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestShelve(t *testing.T) {
	root := setup(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var out []string
		for _, e := range []struct {
			s, n int
			t    string
		}{{36, 1, "First Light"}, {36, 20, "Night Owls"}, {37, 1, "Second Wind"}, {37, 19, "Zoomin' & Shroomin'"}, {37, 20, "Other Thing"}, {37, 21, "Folder Fun"}, {37, 22, "Twice Over"}, {38, 1, "Brand New"}} {
			out = append(out, fmt.Sprintf(`{"season":%d,"number":%d,"name":%q}`, e.s, e.n, e.t))
		}
		fmt.Fprint(w, "["+strings.Join(out, ",")+"]")
	}))
	t.Cleanup(srv.Close)
	tvmaze = srv.URL
	cops := filepath.Join(root, "Cops")
	for _, f := range []string{
		"s36/Cops - S36E01 - First Light.mkv",
		"s36/Cops - S37E19 - Zoomin' & Shroomin'.mkv",
		"s36/Cops - S37E19 - Zoomin' & Shroomin'.en.srt",
		"s36/Cops - S37E20 - Night Owls.mkv",
		"s36/Cops - S37E33 - Nobody Knows This.mkv",
		"s36/Cops - S38E01 - Brand New.mkv",
		"s36/Cops - S00E05 - A Special.mkv",
		"s36/Cops.S37E21.720p-GRP/Cops.S37E21.720p-GRP.mkv",
		"s36/Cops - S37E22 - Twice Over.mkv",
		"s37/Cops - S37E22 - Twice Over.mkv",
		"s37/Cops - S37E01 - Second Wind.mkv",
	} {
		write(t, filepath.Join(cops, f), f)
	}
	before := files(root)
	items, _ := scan([]string{cops})
	q := PlanRequest{Lift: true, Shelf: "S{s00}", Mode: "same", Show: "{n} - {s00e00} - {t}", Movie: "{n}", Picks: map[string]Candidate{"show:cops": {ID: 1, Name: "Cops", Source: "tvmaze"}}}
	for _, it := range items {
		q.Rows = append(q.Rows, Row{Item: it})
	}
	ps, err := plan(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"s36/Cops - S36E01 - First Light.mkv":               "same s36/Cops - S36E01 - First Light.mkv",
		"s36/Cops - S37E19 - Zoomin' & Shroomin'.mkv":       "ready s37/Cops - S37E19 - Zoomin' & Shroomin'.mkv",
		"s36/Cops - S37E19 - Zoomin' & Shroomin'.en.srt":    "ready s37/Cops - S37E19 - Zoomin' & Shroomin'.en.srt",
		"s36/Cops - S37E20 - Night Owls.mkv":                "ready s36/Cops - S36E20 - Night Owls.mkv", // the folder was right, not the number
		"s36/Cops - S37E33 - Nobody Knows This.mkv":         "doubt s37/Cops - S37E33 - Nobody Knows This.mkv",
		"s36/Cops - S38E01 - Brand New.mkv":                 "ready S38/Cops - S38E01 - Brand New.mkv",
		"s36/Cops - S00E05 - A Special.mkv":                 "same s36/Cops - S00E05 - A Special.mkv",
		"s36/Cops.S37E21.720p-GRP/Cops.S37E21.720p-GRP.mkv": "ready s37/Cops - S37E21 - Folder Fun.mkv",
		"s36/Cops - S37E22 - Twice Over.mkv":                "clash s37/Cops - S37E22 - Twice Over.mkv",
	}
	var ms []Move
	for _, p := range ps {
		from, _ := filepath.Rel(cops, p.Path)
		to, _ := filepath.Rel(cops, p.To)
		if w := want[from]; w != "" && w != p.Status+" "+to {
			t.Errorf("%s\n got  %s %s (%s)\n want %s", from, p.Status, to, p.Note, w)
		}
		if p.Status == "ready" {
			ms = append(append(ms, Move{From: p.Path, To: p.To}), p.With...)
		}
	}
	b, _ := runBatch(ms, []Move{{From: filepath.Join(cops, "s37"), To: filepath.Join(cops, "Season 37")}}, func(_, _ int) {})
	if read(filepath.Join(cops, "Season 37", "Cops - S37E21 - Folder Fun.mkv")) == "" || exists(filepath.Join(cops, "s36", "Cops.S37E21.720p-GRP")) || !exists(filepath.Join(cops, "S38")) {
		t.Error("not moved", files(cops))
	}
	if _, err := undo(b.ID, nil, func(_, _ int) {}); err != nil || strings.Join(files(root), "\n") != strings.Join(before, "\n") || exists(filepath.Join(cops, "S38")) {
		t.Error("undo", err, files(root))
	}
	// Loose season folders could belong to any show, so nothing moves between them.
	if n, ok := folderSeason("/tv shows/s36", "Cops"); ok {
		t.Error(n)
	}
}
