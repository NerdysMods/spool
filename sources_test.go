package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTags(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("needs ffmpeg")
	}
	dir := t.TempDir()
	cover := filepath.Join(dir, "cover.png")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc=s=900x900", "-frames:v", "1", cover).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	meta := []string{"-metadata", "title=Þórsmörk – 東京", "-metadata", "artist=The Örtists", "-metadata", "album_artist=Various", "-metadata", "album=Big: Album", "-metadata", "date=1997-05-01", "-metadata", "track=3/12", "-metadata", "disc=2/2"}
	for name, extra := range map[string][]string{
		"v24.mp3": {"-id3v2_version", "4"}, "v23.mp3": {"-id3v2_version", "3"}, "a.flac": nil, "a.m4a": nil, "a.ogg": {"-c:a", "libvorbis"}, "a.opus": {"-c:a", "libopus"},
		"pic.mp3": {"-i", cover, "-map", "0:a", "-map", "1:v", "-c:v", "copy", "-id3v2_version", "3"},
	} {
		p := filepath.Join(dir, name)
		args := []string{"-v", "error", "-y", "-f", "lavfi", "-i", "sine=d=2"}
		if len(extra) > 0 && extra[0] == "-i" {
			args, extra = append(args, extra[:2]...), extra[2:]
		}
		if out, err := exec.Command("ffmpeg", append(append(append(args, extra...), meta...), p)...).CombinedOutput(); err != nil {
			t.Log(name, "skipped:", string(out))
			continue
		}
		got, err := readTags(p)
		want := Track{Title: "Þórsmörk – 東京", Artist: "The Örtists", AlbumArtist: "Various", Album: "Big: Album", Year: 1997, Track: 3, Disc: 2}
		if err != nil || got != want {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
	junk := filepath.Join(dir, "junk.mp3")
	os.WriteFile(junk, []byte("ID3\x04\x00\x00\x7f\x7f\x7f\x7fTIT2\xff\xff\xff\xff"), 0o644)
	if got, err := readTags(junk); err != nil || got.Title != "" {
		t.Error(got, err)
	}
}

func FuzzTags(f *testing.F) {
	f.Add([]byte("ID3\x03\x00\x00\x00\x00\x00\x20TIT2\x00\x00\x00\x03\x00\x00\x00Hi"))
	f.Add([]byte("fLaC\x84\x00\x00\x10aaaaaaaaaaaaaaaa"))
	f.Add([]byte("\x00\x00\x00\x08ftyp\x00\x00\x00\x20moov\x00\x00\x00\x18udta"))
	f.Add([]byte("OggS\x00\x02\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x01\x05abcde"))
	f.Fuzz(func(t *testing.T, b []byte) { tagsFrom(strings.NewReader(string(b)), int64(len(b))) })
}

func TestMusicNames(t *testing.T) {
	root := setup(t)
	rows := []Row{
		{Item: Item{Path: filepath.Join(root, "a.mp3"), Dir: root, Kind: "music", Ext: ".mp3", Track: &Track{Title: "One: Two", Artist: "Band", Album: "Hits", Year: 1999, Track: 4}}},
		{Item: Item{Path: filepath.Join(root, "b.mp3"), Dir: root, Kind: "music", Ext: ".mp3", Track: &Track{Title: "Song", Track: 1}}},
		{Item: Item{Path: filepath.Join(root, "c.mp3"), Dir: root, Kind: "music", Ext: ".mp3", Track: &Track{}}},
	}
	ps, err := plan(context.Background(), PlanRequest{Rows: rows, Mode: "same", Music: cfg.MusicFmt})
	if err != nil || ps[0].Rel != "04 - Band - One - Two.mp3" || ps[1].Rel != "01 - Song.mp3" || ps[2].Status != "missing" {
		t.Errorf("%+v %v", ps, err)
	}
	ps, _ = plan(context.Background(), PlanRequest{Rows: rows[:1], Mode: "folders", Library: root, Music: cfg.MusicTree})
	if ps[0].Rel != filepath.Join("Music", "Band", "Hits (1999)", "04 - One - Two.mp3") {
		t.Error(ps[0].Rel)
	}
}

func TestScanMusic(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"tv/theme.mp3", "tv/Show S01E01.mkv", "tv/extra.mp3", "cd/01.flac", "cd/cover.jpg"} {
		write(t, filepath.Join(root, f), "x")
	}
	items, _ := scan([]string{root})
	if len(items) != 2 || items[0].Kind != "music" || items[1].Kind != "show" {
		t.Errorf("%+v", items)
	}
}

func TestSaved(t *testing.T) {
	for raw, want := range map[string]string{
		`{"@type":"Movie","year":1975,"imdbId":71853,"tmdbId":762,"language":"en","id":762,"name":"Monty Python and the Holy Grail","aliasNames":[]}`:                                           "movie Monty Python and the Holy Grail 1975 []",
		`{"@type":"Episode","seriesName":"Firefly","season":1,"episode":1,"title":"Serenity","absolute":11,"seriesInfo":{"name":"Firefly","startDate":{"year":2002,"month":9,"day":20}}}`:       "show Firefly 2002 [{1 1 Serenity }]",
		`{"@type":"MultiEpisode","episodes":[{"@type":"Episode","seriesName":"A","season":2,"episode":3,"title":"X"},{"@type":"Episode","seriesName":"A","season":2,"episode":4,"title":"Y"}]}`: "show A 0 [{2 3 X } {2 4 Y }]",
		`{"@type":"Episode","seriesName":"A","special":5,"title":"Z"}`: "show A 0 [{0 5 Z }]",
		`{"@type":"AudioTrack","title":"x"}`:                           "none", `garbage`: "none",
	} {
		got := "none"
		if k := readKnown([]byte(raw)); k != nil {
			got = fmt.Sprintf("%s %s %d %v", k.Kind, k.Name, k.Year, k.Eps)
		}
		if got != want {
			t.Errorf("%s\n got  %s\n want %s", raw, got, want)
		}
	}
}

func TestAniDB(t *testing.T) {
	asked := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked[r.URL.Path]++
		if r.URL.Path == "/titles" {
			fmt.Fprint(w, `<?xml version="1.0"?><animetitles><anime aid="69"><title xml:lang="x-jat" type="main">One Piece</title><title xml:lang="en" type="official">One Piece</title></anime><anime aid="70"><title xml:lang="x-jat" type="main">Shingeki no Kyojin</title><title xml:lang="en" type="official">Attack on Titan</title></anime></animetitles>`)
			return
		}
		if r.URL.Query().Get("client") != "spooltest" || r.URL.Query().Get("clientver") != "1" {
			fmt.Fprint(w, `<error>Banned</error>`)
			return
		}
		fmt.Fprint(w, `<?xml version="1.0"?><anime id="70"><episodes><episode id="1"><epno type="1">2</epno><airdate>2013-04-14</airdate><title xml:lang="ja">J</title><title xml:lang="en">That Day</title></episode><episode id="2"><epno type="1">1</epno><title xml:lang="en">To You</title></episode><episode id="3"><epno type="3">C1</epno><title xml:lang="en">Opening</title></episode><episode id="4"><epno type="2">S1</epno><title xml:lang="en">Recap</title></episode></episodes></anime>`)
	}))
	defer srv.Close()
	dataDir, cfg = t.TempDir(), defaults()
	anidbAPI, anidbTitles = srv.URL+"/api", srv.URL+"/titles"
	cfg.AniDBClient, cfg.ShowSource = "SpoolTest", "anidb"
	items := []Item{parse("[Grp] Shingeki no Kyojin - 02 [1080p].mkv", nil)}
	for range 2 {
		m, err := matchShow(context.Background(), items[0].Show, 0, items)
		if err != nil || m.Best < 0 || m.List[m.Best].Name != "Attack on Titan" || m.Fits[0].Found != 1 {
			t.Fatalf("%+v %v", m, err)
		}
	}
	eps, _ := anidbEpisodes(context.Background(), 70)
	if len(eps) != 3 || eps[0].Season != 0 || eps[2].Title != "That Day" {
		t.Error(eps)
	}
	if asked["/titles"] != 1 || asked["/api"] != 1 {
		t.Error("asked again instead of using the saved copy", asked)
	}
}

func TestMovieSites(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/search/movie":
			fmt.Fprint(w, `{"results":[{"id":1,"title":"Something Else","release_date":"1995-01-01"}]}`)
		case r.URL.Query().Get("apikey") == "bad":
			w.WriteHeader(401)
		default:
			fmt.Fprint(w, `{"Search":[{"Title":"Rare Film","Year":"1995","imdbID":"tt0012345","Type":"movie"}],"Response":"True"}`)
		}
	}))
	defer srv.Close()
	dataDir, cfg, tmdb, omdb = t.TempDir(), defaults(), srv.URL, srv.URL
	cache.Clear()
	cfg.TMDBKey, cfg.OMDbKey = "k", "k"
	l, err := movies(context.Background(), "Rare Film", 1995)
	if err != nil || len(l) != 2 || l[0].Close || !l[1].Close || l[1].Source != "omdb" {
		t.Errorf("%+v %v", l, err)
	}
	cfg.OMDbKey, cfg.MovieSource = "bad", "omdb"
	cache.Clear()
	if _, err := movies(context.Background(), "Rare Film", 1995); err == nil || !strings.Contains(err.Error(), "OMDb") {
		t.Error(err)
	}
}

func TestBestSong(t *testing.T) {
	var a acoustAnswer
	a.Results = append(a.Results, a.Results...)
	raw := `{"status":"ok","results":[{"score":0.98,"recordings":[{"title":"Song","artists":[{"name":"Band"}],"releasegroups":[
	{"title":"Now Hits 40","type":"Album","secondarytypes":["Compilation"],"releases":[{"date":{"year":1998},"mediums":[{"position":2,"tracks":[{"position":9}]}]}]},
	{"title":"Real Album","type":"Album","artists":[{"name":"Band"}],"releases":[{"date":{"year":2005},"mediums":[{"position":1,"tracks":[{"position":3}]}]},{"date":{"year":1997}}]}]}]}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, raw) }))
	defer srv.Close()
	acoustid = srv.URL
	a, err := askAcoustID(context.Background(), map[string][]string{})
	if err != nil {
		t.Fatal(err)
	}
	got, ok := bestSong(a, Track{})
	if want := (Track{Title: "Song", Artist: "Band", AlbumArtist: "Band", Album: "Real Album", Year: 1997, Track: 3, Disc: 1}); !ok || got != want {
		t.Errorf("%+v", got)
	}
	if got, _ := bestSong(a, Track{Album: "Now Hits 40"}); got.Album != "Now Hits 40" {
		t.Error("ignored the file's own album", got)
	}
}
