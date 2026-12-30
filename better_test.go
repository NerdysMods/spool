package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestJudge(t *testing.T) {
	q := func(w, h int, codec string, mbps, secs float64, sound int) Quality {
		return Quality{Path: codec + "/" + strings.Repeat("x", w/100), Width: w, Height: h, Codec: codec, Rate: mbps * 1e6, Secs: secs, Sound: sound, Size: int64(mbps * 1e6 * secs / 8)}
	}
	bad := Quality{Path: "bad", Bad: "it looks broken or unfinished", Size: 5}
	for name, c := range map[string]struct {
		a, b Quality
		same bool
		best string // a, b or nothing
		sure bool
	}{
		"bigger picture":                       {q(1280, 720, "h264", 3, 1320, 2), q(1920, 1080, "h264", 5, 1322, 2), true, "b", true},
		"bigger but starved":                   {q(1280, 720, "h264", 5, 1320, 2), q(1920, 1080, "h264", 0.6, 1320, 2), true, "", false},
		"same size, newer format":              {q(1920, 1080, "h264", 4, 1320, 2), q(1920, 1080, "hevc", 3.5, 1320, 2), true, "b", true},
		"same picture, better sound":           {q(1920, 1080, "h264", 4, 1320, 2), q(1920, 1080, "h264", 4.2, 1320, 6), true, "b", true},
		"tie stays put":                        {q(1920, 1080, "h264", 4, 1320, 2), q(1920, 1080, "h264", 4.1, 1320, 2), true, "a", true},
		"like 1080i at 1 GB against 480p at 7": {q(720, 480, "mpeg2video", 42, 1320, 2), q(1920, 1080, "mpeg2video", 6, 1320, 2), true, "b", true},
		"different lengths":                    {q(1920, 1080, "h264", 4, 1320, 2), q(1920, 1080, "h264", 4, 2640, 2), true, "", false},
		"different numbers need a person":      {q(1280, 720, "h264", 3, 1320, 2), q(1920, 1080, "h264", 5, 1320, 2), false, "b", false},
		"one broken, ask first":                {bad, q(640, 480, "mpeg4", 1, 1320, 2), true, "b", false},
		"both broken":                          {bad, bad, true, "", false},
	} {
		v := judge(c.a, c.b, c.same)
		want := map[string]string{"a": c.a.Path, "b": c.b.Path, "": ""}[c.best]
		if v.Better != want || v.Sure != c.sure || v.Why == "" {
			t.Errorf("%s: %q sure=%v (%s)", name, v.Better, v.Sure, v.Why)
		}
	}
}

func TestKeepBetter(t *testing.T) {
	for _, listed := range []bool{true, false} { // with the other copy on the list, and not
		for _, keepNew := range []bool{true, false} {
			root := setup(t)
			cops := filepath.Join(root, "Media", "tv shows", "Cops")
			from, in := filepath.Join(cops, "s30", "Cops - S32E05 - Name.mkv"), filepath.Join(cops, "S32", "Cops - S32E05 - Name.mkv")
			write(t, from, "new")
			write(t, in, "old")
			write(t, filepath.Join(cops, "s30", "Cops - S32E05 - Name.nfo"), "nfo")
			write(t, filepath.Join(cops, "s30", "Cops - S30E01 - First.mkv"), "one")
			before := files(root)
			scanned := []string{filepath.Join(cops, "s30")}
			if listed {
				scanned = []string{cops}
			}
			items, _ := scan(scanned)
			q := PlanRequest{Lift: true, Shelf: "S{s00}", Mode: "same", Show: "{n} - {s00e00} - {t}", Movie: "{n}", Picks: map[string]Candidate{}}
			for _, it := range items {
				q.Rows = append(q.Rows, Row{Item: it})
			}
			// With no list to settle the number, the move is a doubt, so stand in for a site that has it.
			mine := func() []Planned {
				out := make([]Planned, len(q.Rows))
				for i, r := range q.Rows {
					out[i] = Planned{Path: r.Path, To: r.Path, Status: "same"}
					if r.Path == from {
						out[i].To, out[i].Status = in, "ready"
					}
				}
				pairUp(q, out)
				bringAlong(q, out)
				checkClashes(out)
				return out
			}
			for _, p := range mine() {
				if p.Path == from && (p.Status != "clash" || p.Rival != in) {
					t.Errorf("not paired: %+v", p)
				}
			}
			win, lose := in, from
			if keepNew {
				win, lose = from, in
			}
			q.Keep = map[string]string{strings.ToLower(in): win}
			var ms []Move
			for _, p := range mine() {
				if p.Status == "clash" {
					t.Errorf("still a clash: %+v", p)
				}
				if p.Status == "ready" {
					ms = append(append(append(ms, p.First...), Move{From: p.Path, To: p.To, Aside: p.Aside}), p.With...)
				}
			}
			for i, j := 0, len(ms)-1; i < j; i, j = i+1, j-1 { // whatever order they arrive in
				ms[i], ms[j] = ms[j], ms[i]
			}
			b, _ := runBatch(ms, nil, func(_, _ int) {})
			for _, m := range b.Moves {
				if m.Error != "" {
					t.Error(m)
				}
			}
			kept, gone := read(in), read(filepath.Join(root, "Media", asideName, "Cops", filepath.Base(lose)))
			if keepNew && (kept != "new" || gone != "old") || !keepNew && (kept != "old" || gone != "new") {
				t.Errorf("listed=%v new=%v: kept %q, set aside %q\n%v", listed, keepNew, kept, gone, files(root))
			}
			if again, _ := scan([]string{filepath.Join(root, "Media")}); len(again) != 2 {
				t.Error("set-aside copies shouldn't be listed again", len(again))
			}
			if _, err := undo(b.ID, nil, func(_, _ int) {}); err != nil || strings.Join(files(root), "\n") != strings.Join(before, "\n") || exists(filepath.Join(root, "Media", asideName)) {
				t.Error("undo", err, files(root))
			}
		}
	}
}

func TestJudgeByName(t *testing.T) {
	q := func(name string, mbps float64) Quality {
		return Quality{Path: "/tv/Cops/s32/" + name, Width: 1920, Height: 1080, Codec: "h264", Rate: mbps * 1e6, Secs: 1320, Sound: 2, Size: int64(mbps * 1e6)}
	}
	for _, c := range []struct{ worse, better, why string }{
		{"Cops.S32E05.1080p.WEB-DL.mkv", "Cops.S32E05.1080p.Hybrid.mkv", "Hybrid"},
		{"Cops.S32E05.1080p.WEB-DL.partial.mkv", "Cops.S32E05.1080p.HDTV.mkv", "partial"},
		{"Cops.S32E05.1080p.HDTV.KTXL.mkv", "Cops.S32E05.1080p.HDTV.mkv", "TV station"},
		{"Cops.S32E05.1080p.WEB.x264.mkv", "Cops.S32E05.1080p.WEB-DL.mkv", "original web copy"},
	} {
		// The worse one is much bigger, and in place, and still loses.
		if v := judge(q(c.worse, 20), q(c.better, 4), true); !strings.HasSuffix(v.Better, c.better) || !v.Sure || !strings.Contains(v.Why, c.why) {
			t.Errorf("%s against %s: %+v", c.worse, c.better, v)
		}
	}
	// A word in the title they share says nothing.
	if v := judge(q("Cops - S32E05 - Partial Recall.mkv", 4), q("Cops - S32E05 - Partial Recall.mkv", 4), true); strings.Contains(v.Why, "partial") {
		t.Error(v)
	}
	i, p := q("a.mkv", 9), q("b.mkv", 4)
	i.Lines = true
	if v := judge(i, p, true); v.Better != p.Path {
		t.Error("1080p beats 1080i", v)
	}
}

func TestDupesFolder(t *testing.T) {
	root := setup(t)
	ep := filepath.Join(root, "Media", "tv shows", "Cops", "s30", "Cops - S32E05 - Name.mkv")
	write(t, ep, "x")
	if d := dupesPlace(ep); d.Set || d.Here || d.Path != filepath.Join(root, "Media", asideName) {
		t.Error("should suggest one next to the shows", d)
	}
	mine := filepath.Join(root, "Elsewhere", "My dupes")
	if err := setDupes(`"` + mine + `"`); err != nil || !exists(mine) {
		t.Fatal(err)
	}
	if d := dupesPlace(ep); !d.Set || !d.Here || d.Path != mine {
		t.Error(d)
	}
	to := aside(ep)
	if to != filepath.Join(mine, "Cops", "Cops - S32E05 - Name.mkv") {
		t.Error(to)
	}
	b, _ := runBatch([]Move{{From: ep, To: to, Aside: true}}, nil, func(_, _ int) {})
	if all, _ := scan([]string{root}); len(all) != 0 {
		t.Error("copies set aside shouldn't be listed", all)
	}
	setDupes("") // changing it later doesn't get in the way of undo
	if _, err := undo(b.ID, nil, func(_, _ int) {}); err != nil || read(ep) != "x" || !exists(mine) {
		t.Error("undo", err)
	}
	if setDupes("not a full path") == nil {
		t.Error("needs a full path")
	}
}
