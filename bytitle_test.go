package main

import (
	"strings"
	"testing"
)

// Names from a real folder, where a special was counted as the season's first episode.
func TestPlaceByTitle(t *testing.T) {
	all := []Episode{{0, 2, "Countdown to Africa", ""}, {2, 16, "The Australian Outback Reunion", ""}, {2, 17, "Back from the Outback", ""},
		{3, 1, "Question of Trust", ""}, {3, 2, "Who's Zooming Whom", ""}, {3, 3, "The Gods Are Angry", ""}, {3, 8, "The First 21 Days", ""}, {3, 9, "Smoking Out The Snake", ""}, {3, 10, "Dinner, Movie and a Betrayal", ""}, {3, 14, "Reunion", ""},
		{4, 14, "Reunion", ""}, {10, 14, "The Ultimate Shock", ""}, {10, 15, "Survivor: Palau - The Reunion", ""}, {12, 3, "Only Here", ""}}
	x := indexTitles("Survivor", all)
	for name, want := range map[string][2]string{
		"Season 03, Episode 01 Countdown to Africa.avi":                           {"S00E02", "moved"},
		"Season 03, Episode 02 Question of Trust.avi":                             {"S03E01", "moved"},
		"Season 03, Episode 04 The Gods Are Angry.avi":                            {"S03E03", "moved"},
		"Season 03, Episode 09&10 The First 21 Days, Smoking Out the Snake.avi":   {"S03E08-E09", "moved"},
		"Season 03, Episode 11 Dinner, Movies and a Betrayal.avi":                 {"S03E10", "moved"},
		"Season 03, Episode 15 Reunion.avi":                                       {"S03E14", "moved"},
		"Season 02, Episode 17 Survivor Back from the Outback.avi":                {"S02E17", ""},
		"Season 02, Episode 16 Survivor The Australian Outback - The Reunion.avi": {"S02E16", ""},
		"Season 10, Episode 14 & 15 The Ultimate Shock and The Reunion.avi":       {"S10E14-E15", ""},
		"Season 03, Episode 01 Something Else Entirely.avi":                       {"S03E01", "doubt"},
		"Season 05, Episode 01 Only Here.avi":                                     {"S12E03", "doubt"},
		"Season 05, Episode 01 Reunion.avi":                                       {"", ""}, // two seasons have one
		"Season 03, Episode 01.avi":                                               {"S03E01", ""},
	} {
		p := x.place(parse(name, []string{"Survivor"}), all)
		got, how := "", ""
		if p.Eps != nil {
			got = code(p.Eps)
		}
		if p.Doubt != "" {
			how = "doubt"
		} else if p.Moved {
			how = "moved"
		}
		if got != want[0] || how != want[1] {
			t.Errorf("%s: %s %s, want %v (%s)", name, got, how, want, p.Doubt)
		}
	}
	for name, n := range map[string]int{"Season 01, Episode 9 - 24 Hours Later.avi": 1, "Season 01 Episode 03 and 04 and 05.avi": 3, "Season 1, Episode 7 100 Miles.avi": 1} {
		if it := parse(name, []string{"X"}); len(it.Eps) != n {
			t.Error(name, it.Eps, it.Title)
		}
	}
}

func TestFillGaps(t *testing.T) {
	all := []Episode{{4, 8, "Jury's Out", ""}, {4, 9, "Look Closer: The First 24 Days", ""}, {4, 10, "Two Peas in a Pod", ""}, {4, 11, "The Princess", ""}}
	for _, c := range []struct {
		next, want, how string
	}{
		{"Season 04, Episode 09 Two Peas in a Pod.avi", "S04E09", "ready"},             // a gap of exactly one
		{"Season 04, Episode 10 The Princess.avi", "S04E09", "doubt"},                  // no file right after it
		{"Season 04, Episode 09 Look Closer The First 24 Days.avi", "S04E08", "doubt"}, // no gap
	} {
		var rows []Row
		for _, n := range []string{"Season 04, Episode 08 Jury's Out.avi", "Season 04, Episode 08b Recap.avi", "Season 04, Episode 08b Recap.en.srt", c.next} {
			it := parse(n, []string{"Survivor"})
			it.Path = n
			rows = append(rows, Row{Item: it})
		}
		at, _ := placeAll(rows, rows[0].Group, Candidate{Name: "Survivor"}, all)
		for _, f := range []string{"Season 04, Episode 08b Recap.avi", "Season 04, Episode 08b Recap.en.srt"} {
			p := at[f]
			if code(p.Eps) != c.want || (p.Doubt == "") != (c.how == "ready") {
				t.Errorf("%s with %s: %+v", f, c.next, p)
			}
		}
		if rows[1].Title != "Recap" || rows[1].Part != "b" {
			t.Error(rows[1].Item)
		}
	}
	if it := parse("Show - S01E01a - Help Wanted.mkv", nil); it.Part != "a" || it.Title != "Help Wanted" {
		t.Error(it)
	}
	if it := parse("Show - S01E01 - A Bad Day.mkv", nil); it.Part != "" || it.Title != "A Bad Day" {
		t.Error(it)
	}
}

func TestPickedByHand(t *testing.T) {
	all := []Episode{{4, 8, "Jury's Out", ""}, {4, 9, "Two Peas in a Pod", ""}, {0, 3, "The First 24 Days", ""}}
	var rows []Row
	for _, n := range []string{"Season 04, Episode 08 Jury's Out.avi", "Season 04, Episode 08b Recap.avi", "Season 04, Episode 09 Two Peas in a Pod.avi"} {
		it := parse(n, []string{"Survivor"})
		it.Path = n
		rows = append(rows, Row{Item: it})
	}
	at, _ := placeAll(rows, rows[0].Group, Candidate{Name: "Survivor"}, all)
	if p := at[rows[1].Path]; p.Doubt == "" || !strings.Contains(p.Why, "Can't be S04E09") {
		t.Error(p)
	}
	rows[1].Fixed = []int{0, 3}
	at, _ = placeAll(rows, rows[0].Group, Candidate{Name: "Survivor"}, all)
	if p := at[rows[1].Path]; p.Doubt != "" || code(p.Eps) != "S00E03" {
		t.Error(p)
	}
}
