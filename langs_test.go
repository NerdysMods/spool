package main

import "testing"

func TestSubtitleLanguages(t *testing.T) {
	for name, want := range map[string]string{
		"The Paper Rocket 2021 (2160p).lit.srt":       ".lit.srt",
		"The Paper Rocket 2021 (2160p).eng.SDH.srt":   ".eng.sdh.srt",
		"The Paper Rocket 2021 (2160p).lit.SDH.srt":   ".lit.sdh.srt",
		"the.paper.rocket.2021.1080p.lit.srt":         ".lit.srt",
		"the.paper.rocket.2021.1080p.web.x264.lt.srt": ".lt.srt",
		"Lantern Bay - S01E02 - Low Tide.bul.srt":     ".bul.srt",
		"the.paper.rocket.pt-pt.srt":                  ".pt-pt.srt",
		"the.black.cat.srt":                           ".srt",
		"moon.lit.srt":                                ".srt",
		"lantern.bay.s01e02.the.black.cat.srt":        ".srt",
		"The Paper Rocket (2021).srt":                 ".srt",
		"The Black Cat (1934).mkv":                    ".mkv",
	} {
		if _, ext := splitExt(name); ext != want {
			t.Errorf("%s: %s, want %s", name, ext, want)
		}
	}
}
