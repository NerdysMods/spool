package main

import (
	"testing"
)

func TestSeasonPlaylists(t *testing.T) {
	eps := append(numberList("OrbitPals", 1, []Video{{Title: "Space is normal | OrbitPals"}, {Title: "What if the Sun disappeared? #space"}}),
		numberList("OrbitPals", 2, []Video{{Title: "Episode 2: Pluto"}, {Title: "Episode 1: The Moon Revolution - Part 1"}})...)
	if eps[0].Title != "Space is normal" || eps[1].Title != "What if the Sun disappeared?" || eps[2].Number != 2 || eps[3].Number != 1 {
		t.Error(eps)
	}
	var items []Item
	for _, n := range []string{"OrbitPals - S2022E02 - What if the Sun disappeared.mkv", "OrbitPals - S2022E02 - What if the Sun disappeared.en.srt", "OrbitPals - S2022E01 - Space is normal.mkv",
		"OrbitPals - S01E02.mkv", "OrbitPals - S2024E09 - Something else.mkv"} {
		it := parse(n, nil)
		it.Path = n
		items = append(items, it)
	}
	got := matchTitles("Orbit Pals", items, eps)
	if len(got) != 4 || got[items[0].Path][0].Number != 2 || got[items[0].Path][0].Season != 1 || got[items[1].Path][0].Number != 2 || got[items[2].Path][0].Number != 1 || got[items[3].Path][0].Title != eps[1].Title {
		t.Errorf("%+v", got)
	}
}
