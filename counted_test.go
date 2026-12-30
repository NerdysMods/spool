package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// split makes a list with this many episodes in each season.
func split(seasons ...int) (out []Episode) {
	n := 0
	for s, k := range seasons {
		for e := 1; e <= k; e++ {
			n++
			out = append(out, Episode{Season: s + 1, Number: e, Title: fmt.Sprint("Part ", n, " of it")})
		}
	}
	return append(out, Episode{Season: 0, Number: 1, Title: "Interview"})
}

// inFolders makes "[Group] Show - 019.mkv" files, with seasons starting where given.
func inFolders(name string, last int, starts ...int) (out []Item) {
	for s, from := range starts {
		to := last
		if s+1 < len(starts) {
			to = starts[s+1] - 1
		}
		for n := from; n <= to; n++ {
			out = append(out, parse(fmt.Sprintf(name, n), []string{fmt.Sprint("Season ", s+1), "Dragon Ball Super"}))
		}
	}
	return
}

func TestCountedThrough(t *testing.T) {
	files := inFolders("[Anime Time] Dragon Ball Super - %03d.mkv", 131, 1, 19, 28, 47, 77)
	one, many := split(131), split(14, 13, 19, 30, 55)
	for what, all := range map[string][]Episode{"one long season": one, "seasons": many} {
		f := fit(Candidate{Name: "Dragon Ball Super"}, all, files)
		if f.Found != 131 {
			t.Errorf("%s: found %d of 131", what, f.Found)
		}
	}
	if a, b := fit(Candidate{Source: "anidb"}, one, files), fit(Candidate{Source: "tvdb"}, many, files); b.compare(a) >= 0 {
		t.Error("the list with seasons like the folders should win", a, b)
	}
	at := func(all []Episode, items []Item, n int) string {
		c := counted(items, all)
		if p := indexTitles("X", all).place(c[n], all); p.Eps != nil {
			return code(p.Eps)
		}
		return ""
	}
	for n, want := range map[int]string{0: "S01E01", 18: "S02E05", 27: "S03E01", 130: "S05E55"} {
		if got := at(many, files, n); got != want {
			t.Errorf("file %d is %s, want %s", n+1, got, want)
		}
	}

	restart := append(inFolders("Show - %02d.mkv", 12, 1), parse("Show - 01.mkv", []string{"Season 2", "Show"}), parse("Show - 02.mkv", []string{"Season 2", "Show"}))
	if countsOn(restart, split(12, 12)) {
		t.Error("numbers that start over belong to their season")
	}
	lone := func(season string, ns ...int) (out []Item) {
		for _, n := range ns {
			out = append(out, parse(fmt.Sprintf("Show - %02d.mkv", n), []string{season, "Show"}))
		}
		return
	}
	if countsOn(lone("Season 2", 5, 6), split(12, 24)) || countsOn(lone("Season 2", 5, 6), split(12)) {
		t.Error("a few episodes of season 2 aren't the show's fifth and sixth")
	}
	if got := at(split(12, 13), lone("Season 2", 13, 14, 25), 2); got != "S02E13" {
		t.Error("season 2 alone, numbered on from season 1:", got)
	}
	own := split(12)
	for n := 13; n <= 24; n++ {
		own = append(own, Episode{Season: 2, Number: n, Title: "x"})
	}
	if countsOn(inFolders("Show - %02d.mkv", 24, 1, 13), own) {
		t.Error("the list already numbers them this way")
	}
	named := parse("Show - S02E19.mkv", []string{"Season 2", "Show"})
	if named.Loose || countsOn([]Item{named}, split(18, 18)) {
		t.Error("S02E19 says its season itself")
	}
}

func TestCountedTitles(t *testing.T) {
	all := split(18, 18)
	items := inFolders("[A] Show - %03d.mkv", 36, 1, 19)
	items[18].Title = "Part 20 of it" // its number says 19, its title 20
	x := indexTitles("Show", all)
	c := counted(items, all)
	if p := x.place(c[18], all); p.Eps == nil || code(p.Eps) != "S02E02" {
		t.Error("the title should settle it", p)
	}
}

func TestCountedPlan(t *testing.T) {
	root := setup(t) // its list only has three episodes
	for s, ns := range [][]int{{1, 2}, {3, 4}} {
		for _, n := range ns {
			write(t, filepath.Join(root, "Firefly", fmt.Sprint("Season ", s+1), fmt.Sprintf("[G] Firefly - %03d.mkv", n)), "x")
		}
	}
	items, _ := scan([]string{root})
	var rows []Row
	for _, it := range items {
		rows = append(rows, Row{Item: it})
	}
	g := items[0].Group
	ps, err := plan(context.Background(), PlanRequest{Rows: rows, Picks: map[string]Candidate{g: {ID: 1, Source: "tvmaze", Name: "Firefly"}}, Mode: "same", Show: "{n} - {s00e00} - {t}"})
	if err != nil {
		t.Fatal(err)
	}
	if p := ps[2]; p.Status != "ready" || !strings.Contains(p.To, "S01E03 - Three") {
		t.Error("third of the show", p)
	}
	if p := ps[3]; p.Status != "doubt" {
		t.Error("past the end of the list, so it shouldn't go ahead by itself", p)
	}
}

func TestAniDBQuotes(t *testing.T) {
	if quotes("I`m Here, Too! Beerus` Planet") != "I'm Here, Too! Beerus' Planet" {
		t.Error("quotes")
	}
}

// One file left in the wrong season's folder, when the rest have their names already.
func TestCountedStray(t *testing.T) {
	all := split(16, 24, 7, 17)
	all[47].Title, all[7].Title = "The Shadow Dragons", "Early Days"
	x := indexTitles("Show", all)
	stray := parse("[A] Show - 048 - The Shadow Dragons.mkv", []string{"S03", "Show"})
	if p := x.place(stray, all); p.Doubt != "" || p.Eps == nil || code(p.Eps) != "S04E01" || p.Why == "" {
		t.Errorf("%+v", p)
	}
	// Its number says something else, so somebody should look.
	stray = parse("[A] Show - 005 - The Shadow Dragons.mkv", []string{"S03", "Show"})
	if p := x.place(stray, all); p.Doubt == "" {
		t.Errorf("%+v", p)
	}
}
