package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExtras(t *testing.T) {
	root := t.TempDir()
	want := map[string]string{ // file: the folder it's an extra of, or its kind
		"tv/Bright Hours/S01/Bright Hours - S01E01 - One.mkv":                                     "show",
		"tv/Bright Hours/S01/Bright Hours - S01E02 - Two.mkv":                                     "show",
		"tv/Bright Hours/S01/Bright.Hours.S01E03.The.Interview.720p/abc.mkv":                      "",
		"tv/Bright Hours/S01/Bright.Hours.S01E04.720p/Bright.Hours.S01E04.mkv":                    "show",
		"tv/Bright Hours/S01/Bright.Hours.S01E04.720p/Subs/2_English.srt":                         "show",
		"tv/Bright Hours/Specials/Bright Hours - S00E01 - Recap.mkv":                              "show",
		"tv/Bright Hours/Behind the Scenes/Behind the Scenes S01E02.mkv":                          "@tv/Bright Hours",
		"tv/Bright Hours/Behind the Scenes/Blood.mkv":                                             "@tv/Bright Hours",
		"tv/Bright Hours/Behind the Scenes/S01/Episode 1 - Set Visit.mkv":                         "@tv/Bright Hours",
		"tv/Bright Hours/Honest Trailers/Honest Trailers - 04.mkv":                                "@tv/Bright Hours",
		"tv/Bright Hours/Fan Things/Vibes Edit - 1.mkv":                                           "@tv/Bright Hours",
		"tv/Bright Hours/S01/Set Tour/Set Tour 1.mkv":                                             "@tv/Bright Hours",
		"tv/Bright Hours/Music/01 - Song.flac":                                                    "@tv/Bright Hours",
		"tv/Bright Hours/Music/Album Two/02 - Song.mp3":                                           "@tv/Bright Hours",
		"tv/Bright Hours/S01/Featurettes/Scenes/s01e02 - the big race.mkv":                        "@tv/Bright Hours",
		"tv/Bright Hours/S01/Featurettes/Specials/Bright Hours (2019) - S00E03 - Holiday (1).mkv": "show",
		"tv/Bright Hours/S01/Featurettes/Specials/Cast Dinner.mkv":                                "@tv/Bright Hours",
		"tv/Bright Hours/S01/Featurettes/Visualizer/01 - Loop.mkv":                                "@tv/Bright Hours",
		"tv/Bright Hours/Extras/Bright Hours - The Movie (2015).mkv":                              "@tv/Bright Hours",
		"tv/Bright Hours/Extras/Misc/Low Tide (2025).mkv":                                         "@tv/Bright Hours",
		"tv/Bright Hours/theme.mp3":                                                               "@tv/Bright Hours",
		"tv/Bright Hours/Extras/Bright Hours - S00E02 - Reunion.mkv":                              "show",
		"tv/Bright Hours/Bright.Hours.S02E01.1080p/Bright.Hours.S02E01.mkv":                       "show",
		"tv/Bright Hours/Movies/The Long Night (2014).mkv":                                        "movie",
		"tv/Mini/Mini - S01E01.mkv":                                                               "show",
		"tv/Mini/Trailers/Teaser One.mkv":                                                         "@tv/Mini",
		"tv/Trailer Folk/Season 1/Trailer Folk S01E01.mkv":                                        "show",
		"tv/Star Road/Star Road/Season 1/Star Road S01E01.mkv":                                    "show",
		"tv/Star Road/Making Of/How It Began.mkv":                                                 "@tv/Star Road",
		"tv/Star Road/Star Road Far Side/Season 1/Star Road Far Side S01E01.mkv":                  "show",
		"dl/Other Show S02 1080p/Other.Show.S02E01.mkv":                                           "show",
		"dl/Lone Show/03 - Third.mkv":                                                             "",
		"dl/Some.Film.2019.1080p/Some.Film.2019.1080p.mkv":                                        "movie",
		"mv/Paper Rocket (2021)/Paper Rocket (2021).mkv":                                          "movie",
		"mv/Paper Rocket (2021)/Featurettes/How It Flew.mkv":                                      "@mv/Paper Rocket (2021)",
		"mv/The Interview Room (2014)/The Interview Room (2014).mkv":                              "movie",
		"music/The Porch Owls/Slow Rain/11 - Paper Boats.mp3":                                     "music",
	}
	for f := range want {
		p := filepath.Join(root, filepath.FromSlash(f))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(f), 0o644)
	}
	check := func(roots ...string) {
		for i := range roots {
			roots[i] = filepath.Join(root, filepath.FromSlash(roots[i]))
		}
		items, _ := scan(roots)
		markExtras(items)
		for _, it := range items {
			rel, _ := filepath.Rel(root, it.Path)
			w, got := want[filepath.ToSlash(rel)], it.Kind
			if it.Home != "" {
				h, _ := filepath.Rel(root, it.Home)
				got = "@" + filepath.ToSlash(h)
			}
			if w == "" && it.Kind != "extra" {
				continue
			}
			if got != w {
				t.Errorf("%s: %s, want %s", rel, got, w)
			}
		}
	}
	check("tv", "dl", "mv", "music")
	check("tv/Bright Hours", "tv/Mini")
}
