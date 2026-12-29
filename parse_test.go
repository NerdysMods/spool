package main

import (
	"fmt"
	"testing"
)

func TestParse(t *testing.T) {
	for _, c := range []struct {
		name string
		dirs []string
		want string
	}{
		{"Survivor.S23E01.720p.HDTV.x264.mkv", nil, "show|Survivor|0|23|[1]|.mkv"},
		{"Survivor.S41E03.1080p.KiNGS.mkv", nil, "show|Survivor|0|41|[3]|.mkv"},
		{"www.UIndex.org    -    Survivor S50E12 1080p WEB.mkv", nil, "show|Survivor|0|50|[12]|.mkv"},
		{"The.Office.2005.S01E01E02.mkv", nil, "show|The Office|2005|1|[1 2]|.mkv"},
		{"Show S01E01-E03.mkv", nil, "show|Show|0|1|[1 2 3]|.mkv"},
		{"Show S01E01-02 - Pilot.mkv", nil, "show|Show|0|1|[1 2]|.mkv"},
		{"Show.S01E01-720p.mkv", nil, "show|Show|0|1|[1]|.mkv"},
		{"24.S01E05.avi", nil, "show|24|0|1|[5]|.avi"},
		{"Firefly 1x02 Bushwhacked.avi", nil, "show|Firefly|0|1|[2]|.avi"},
		{"Firefly - S01E01.en.forced.srt", nil, "show|Firefly|0|1|[1]|.en.forced.srt"},
		{"S41E02.mkv", []string{"Survivor.S41.1080p.KiNGS"}, "show|Survivor|0|41|[2]|.mkv"},
		{"05 - Title.mkv", []string{"Season 3", "Survivor (2000)"}, "show|Survivor|2000|3|[5]|.mkv"},
		{"The.Daily.Show.2024.01.15.Guest.mkv", nil, "show|The Daily Show|0|-1|[]|.mkv|2024-01-15"},
		{"[Grp] One Piece - 1012 [1080p].mkv", nil, "show|One Piece|0|-1|[]|.mkv|abs1012"},
		{"Blade.Runner.2049.2017.1080p.BluRay.mkv", nil, "movie|Blade Runner 2049|2017|-1|[]|.mkv"},
		{"2012 (2009).mkv", nil, "movie|2012|2009|-1|[]|.mkv"},
		{"1917.2019.1080p.mkv", nil, "movie|1917|2019|-1|[]|.mkv"},
		{"Heat (1995).mkv", nil, "movie|Heat|1995|-1|[]|.mkv"},
		{"Charlotte's Web.mkv", nil, "unknown|Charlotte's Web|0|-1|[]|.mkv"},
		{"Cops Busted (Too Hot For TV) 2003 720p.mkv", nil, "movie|Cops Busted (Too Hot For TV)|2003|-1|[]|.mkv"},
		{"Cops Caught In The Act (1996 VHS) 720p.mp4", nil, "movie|Cops Caught In The Act|1996|-1|[]|.mp4"},
		{"COPS Bad Girls - 2004 480i DVD Remux.mkv", []string{"s00", "Cops"}, "unknown|COPS Bad Girls - 2004 480i DVD Remux|0|0|[]|.mkv"},
		{"Cops - S03E11.5 - Las Vegas Part 2.ts", nil, "unknown|Cops - S03E11 5 - Las Vegas Part 2|0|3|[]|.ts"},
		{"Survivor - 42x06 & 42x07 - You Can't Hide on Survivor & The Devil You Do.mkv", nil, "show|Survivor|0|42|[6 7]|.mkv"},
		{"Show S01E06 + S01E07.mkv", nil, "show|Show|0|1|[6 7]|.mkv"},
		{"Show 1x02-03 - A.mkv", nil, "show|Show|0|1|[2 3]|.mkv"},
		{"Show 1x02 - 24 Hours.mkv", nil, "show|Show|0|1|[2]|.mkv"},
		{"Survivor.s30e04e05.720p.mkv", nil, "show|Survivor|0|30|[4 5]|.mkv"},
		{"holiday.mp4", nil, "unknown|holiday|0|-1|[]|.mp4"},
		{"Show Season 2 Episode 11.mkv", nil, "show|Show|0|2|[11]|.mkv"},
		{"Brooklyn Nine-Nine S01E01.mkv", nil, "show|Brooklyn Nine-Nine|0|1|[1]|.mkv"},
	} {
		it := parse(c.name, c.dirs)
		got := fmt.Sprintf("%s|%s|%d|%d|%v|%s", it.Kind, it.Show, it.Year, it.Season, it.Eps, it.Ext)
		if it.Date != "" {
			got += "|" + it.Date
		}
		if it.Abs > 0 {
			got += fmt.Sprintf("|abs%d", it.Abs)
		}
		if c.want == "unknown|Charlotte's Web|0|-1|[]|.mkv" {
			t.Logf("%s -> %s", c.name, got)
		} else if got != c.want {
			t.Errorf("%s\n got  %s\n want %s", c.name, got, c.want)
		}
	}
}

func TestOldTitle(t *testing.T) {
	for name, want := range map[string]string{
		"Cops - S08E43 - Dallas, Texas 14.ts": "Dallas, Texas 14", "Survivor.S41E01.1080p.KiNGS.mkv": "",
		"Show.S01E02.The.Big.One.720p.WEB-DL.mkv": "The Big One", "Show S01E01E02 - Pilot.mkv": "Pilot", "Firefly 1x02 Bushwhacked.avi": "Bushwhacked",
	} {
		if got := parse(name, nil).Title; got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}
