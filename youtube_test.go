package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestChannelLinks(t *testing.T) {
	for in, want := range map[string]string{
		"https://www.youtube.com/@SolarBalls/playlists": "https://www.youtube.com/@SolarBalls/videos",
		"https://www.youtube.com/@SolarBalls/featured":  "https://www.youtube.com/@SolarBalls/videos",
		"https://www.youtube.com/@SolarBalls/shorts":    "https://www.youtube.com/@SolarBalls/shorts",
		"https://www.youtube.com/playlist?list=PL1":     "https://www.youtube.com/playlist?list=PL1",
	} {
		if got, _ := cleanYT(in); got != want {
			t.Errorf("%s -> %s", in, got)
		}
	}
}

func TestPlaylistsTab(t *testing.T) {
	l, name := parsePlaylists([]byte(`{"_type":"playlist","channel":"SolarBalls","entries":[
	{"_type":"url","ie_key":"YoutubeTab","id":"PLa","title":"Season 1","url":"https://www.youtube.com/playlist?list=PLa"},
	{"_type":"url","id":"x","title":"Not a list","url":"https://www.youtube.com/watch?v=x"}]}`))
	if len(l) != 1 || l[0].ID != "PLa" || l[0].Title != "Season 1" || name != "SolarBalls" {
		t.Error(l, name)
	}
	dataDir, cfg = t.TempDir(), defaults()
	v, err := parseListing([]byte(`{"_type":"playlist","title":"Season 1","channel":"SolarBalls","entries":[{"id":"aaaaaaaaaaa","title":"One"},{"id":"bbbbbbbbbbb","title":"[Private video]"},{"id":"ccccccccccc","title":"Two"}]}`), "u")
	if err != nil || len(v.Videos) != 2 {
		t.Error(v, err)
	}
}

func TestByTitle(t *testing.T) {
	eps := []Episode{{2026, 2, "What If All Planets Shared ONE Orbit? - Part 3", ""}, {2026, 3, "Rogue Planet Army - Part 1", ""}, {2026, 4, "Rogue Planet Army - Part 2", ""}, {2026, 10, "The Planets Against The Sun", ""}}
	vids := []Video{{ID: "a", Title: "Rogue Planet Army - Part 2 | SolarBalls"}, {ID: "b", Title: "What If All Planets Shared ONE Orbit - Part 3"}, {ID: "c", Title: "Rogue Planet Army - Part 9"},
		{ID: "d", Title: "The Planets Against the Sun!"}, {ID: "e", Title: "Merch announcement"}}
	got := byTitle("SolarBalls", vids, eps)
	if len(got) != 3 || got["a"] != [2]int{2026, 4} || got["b"] != [2]int{2026, 2} || got["d"] != [2]int{2026, 10} {
		t.Error(got)
	}
}

func TestOutName(t *testing.T) {
	if got := outName("100% Fun", Video{Season: 2, Ep: 3}); got != "100%% Fun/Season 02/100%% Fun - S02E03 - %(title).120B.%(ext)s" {
		t.Error(got)
	}
}

func TestOwned(t *testing.T) {
	root := t.TempDir()
	dataDir, cfg = t.TempDir(), defaults()
	tv := filepath.Join(root, "Plex", "tv shows")
	for _, f := range []string{
		"SolarBalls (2022) {tvdb-420}/Season 2026/SolarBalls - S2026E04 - Rogue Planet Army - Part 2.mkv",
		"SolarBalls (2022) {tvdb-420}/Season 2026/SolarBalls - S2026E04 - Rogue Planet Army - Part 2.en.srt",
		"SolarBalls (2022) {tvdb-420}/Season 2026/SolarBalls - S2026E12.mkv",
		"SolarBalls (2022) {tvdb-420}/Season 2022/SolarBalls - S2022E0601 - Space Is Normal [idAAAAAAAAA].mp4",
		"Solar Opposites/Season 1/Solar Opposites - S01E01 - The Big Bang.mkv",
		"Cops/s01/Cops - S01E01 - Pilot.mkv",
	} {
		write(t, filepath.Join(tv, filepath.FromSlash(f)), "x")
	}
	vids := []Video{{ID: "one", Title: "Rogue Planet Army – Part 2 | SolarBalls"}, {ID: "two", Title: "Rogue Planet Army - Part 3"}, {ID: "idAAAAAAAAA", Title: "Renamed since"},
		{ID: "num", Title: "The Mission to the Sun - Part 2", Season: 2026, Ep: 12}, {ID: "bb", Title: "The Big Bang"}}
	for _, r := range []string{tv, filepath.Join(root, "Plex")} { // the TV folder itself, or the one above it
		cfg.MediaFolders = []string{r}
		o := owned("Solar Balls", vids)
		if len(o.Folders) != 1 || o.Files != 3 || len(o.Found) != 3 || o.Found["one"] == "" || o.Found["idAAAAAAAAA"] == "" || o.Found["num"] == "" || o.Numbers["one"] != [2]int{2026, 4} {
			t.Errorf("%s: %+v", r, o)
		}
	}
	cfg.MediaFolders = []string{filepath.Join(root, "gone")}
	if o := owned("SolarBalls", vids); len(o.Failed) != 1 || len(o.Found) != 0 {
		t.Errorf("%+v", o)
	}
}

// queue runs three downloads through a stand-in yt-dlp script.
func queue(t *testing.T, script string, pause bool) []Job {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script")
	}
	dataDir, cfg = t.TempDir(), defaults()
	cfg.YTFolder, cfg.YTPause = t.TempDir(), pause
	for _, n := range []string{"yt-dlp", "deno", "ffmpeg", "ffprobe"} {
		write(t, tool(n), "#!/bin/sh\necho x >> "+filepath.Join(dataDir, "calls")+"\n"+script)
		os.Chmod(tool(n), 0o755)
	}
	jobs = nil
	if err := ytDownload("Show", []Video{{ID: "aaaaaaaaaaa"}, {ID: "bbbbbbbbbbb"}, {ID: "ccccccccccc"}}); err != nil {
		t.Fatal(err)
	}
	for i := 0; busy() && i < 200; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	return jobList()
}

func TestBreakBetweenDownloads(t *testing.T) {
	defer func() { second = time.Second }()
	second = 20 * time.Millisecond // so the default 7 seconds takes 140 ms here
	for _, on := range []bool{true, false} {
		start := time.Now()
		for _, j := range queue(t, "echo 'DONE|/x.mp4'\n", on) {
			if j.State != "done" {
				t.Errorf("%+v", j)
			}
		}
		if d := time.Since(start); (d >= 280*time.Millisecond) != on {
			t.Error("switched on:", on, "took", d)
		}
	}
}

func TestStopsWhenAskedTo(t *testing.T) {
	for _, j := range queue(t, "echo \"ERROR: [youtube] aaaaaaaaaaa: This content isn't available, try again later\" >&2\nexit 1\n", false) {
		if j.State != "stopped" || j.Note == "" {
			t.Errorf("%+v", j)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dataDir, "calls")); len(b) != 2 {
		t.Errorf("asked YouTube %d times, want 1", len(b)/2)
	}
	if queue(t, "echo 'ERROR: [youtube] x: Video unavailable' >&2\nexit 1\n", false); len(jobList()) != 3 || jobList()[2].State != "failed" {
		t.Error("one missing video stopped the rest", jobList())
	}
}

func TestChannelSearch(t *testing.T) {
	got := parseChannels([]byte(`{"entries":[{"id":"UC1","title":"SolarBalls","url":"https://www.youtube.com/channel/UC1","channel_is_verified":true},{"id":"v","title":"A video","url":"https://www.youtube.com/watch?v=v"},{"id":"UC2","channel":"Solar Fans","url":"https://www.youtube.com/@solarfans"}]}`))
	if len(got) != 2 || got[0].Title != "SolarBalls" || got[0].URL != "https://www.youtube.com/channel/UC1/videos" || got[1].Title != "Solar Fans" || !got[0].Verified || got[1].Verified {
		t.Error(got)
	}
}

func TestIsName(t *testing.T) {
	for s, want := range map[string]bool{"Mr.beast": true, "MrBeast": true, "solar balls": true, "@MrBeast": false, "youtube.com/@a": false, "https://youtu.be/x": false, "": false} {
		if isName(s) != want {
			t.Error(s)
		}
	}
}
