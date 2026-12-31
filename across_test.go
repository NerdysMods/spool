package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Movies among the shows and shows among the movies trade places, and an undo puts them back.
func TestAcross(t *testing.T) {
	setup(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var eps []map[string]any
		for s := 0; s <= 2; s++ {
			for n := 1; n <= 3; n++ {
				eps = append(eps, map[string]any{"season": s, "number": n, "name": fmt.Sprintf("Town %d%02d", s, n), "airdate": "2015-01-01"})
			}
		}
		json.NewEncoder(w).Encode(eps)
	}))
	defer srv.Close()
	tvmaze = srv.URL
	root := t.TempDir()
	put(root,
		"tv shows/Saltwater/S01/Saltwater - S01E01 - Town 101.mkv",
		"TV Shows Folder 2/Porch Light/S01/Porch Light - S01E01 - Town 101.mkv",
		"movies/Night Orchard (2018)/Night Orchard (2018) - 1080p.mkv", "Movies Folder 2/x.txt", "other videos/y.txt",
		// movies among the shows
		"tv shows/The.Glass.Canyon.2014.1080p.mkv", "tv shows/The.Glass.Canyon.2014.1080p.en.srt",
		"TV Shows Folder 2/Paper.Rocket.1998.720p.WEB/Paper.Rocket.1998.720p.mkv", "TV Shows Folder 2/Paper.Rocket.1998.720p.WEB/Trailers/Teaser.mkv", "TV Shows Folder 2/Paper.Rocket.1998.720p.WEB/Subs/2_English.srt",
		"tv shows/Saltwater/Saltwater The Movie 2016 1080p.mkv",        // kept with its show
		"tv shows/Unknown Film 2003 1080p/Unknown Film 2003 1080p.mkv", // no site has it
		// shows among the movies
		"movies/Lantern Bay (2019)/Season 1/lantern.bay.s01e01.mkv", "movies/Lantern Bay (2019)/Season 1/lantern.bay.s01e02.mkv", "movies/Lantern Bay (2019)/Trailers/Teaser.mkv",
		"movies/saltwater.s01e02.1080p.mkv", // its show has a folder already
		"movies/Porch.Light.S02E01.1080p/porch.light.s02e01.mkv", "movies/Porch.Light.S02E01.1080p/info.nfo",
		"Movies Folder 2/quiet.mile.s01e01.mkv",
		"movies/Orbit Collection/Orbit 1.mkv", "movies/Orbit Collection/Orbit 2.mkv", // numbered, but not episodes
		"other videos/the.home.show.s01e01.mkv", "other videos/Low.Tide.2002.1080p.mkv") // mixed, so they stay
	start := tree(root)
	for _, d := range []string{"movies", "Movies Folder 2", "other videos", "tv shows", "TV Shows Folder 2"} {
		cfg.MediaFolders = append(cfg.MediaFolders, filepath.Join(root, d))
	}
	run := func() (map[string]Planned, []Move, []Move) {
		t.Helper()
		items, _ := scan(cfg.MediaFolders)
		markExtras(items)
		movieCaptions(items)
		q := PlanRequest{Mode: "same", Lift: true, Shelf: "S{s00}", Show: "{n} - {s00e00} - {t}", Movie: "{n} ({y}) - {quality}", MovieDir: "{n} ({y})", roots: libraryRoots(), kinds: libraryKinds(), Picks: map[string]Candidate{}}
		for _, it := range items {
			q.Rows = append(q.Rows, Row{Item: it})
			if it.Kind == "show" || it.Kind == "movie" && it.Show != "Unknown Film" {
				q.Picks[it.Group] = Candidate{Source: "tvmaze", ID: 1, Name: it.Show, Year: it.Year}
			}
		}
		ps, dirs, err := planAll(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		m, mv, fs, sf := map[string]Planned{}, []Move{}, []Move{}, []SeasonFile{}
		for i, p := range ps {
			rel, _ := filepath.Rel(root, p.Path)
			m[filepath.ToSlash(rel)] = p
			if p.Status == "ready" {
				mv = append(append(mv, Move{From: p.Path, To: p.To, Filed: p.Filed}), p.With...)
			}
			if r := q.Rows[i]; r.Kind == "show" && p.To != "" {
				sf = append(sf, SeasonFile{Dir: filepath.Dir(p.To), Show: q.Picks[r.Group].Name, Season: p.Season, Sure: !p.Guess && !r.Loose && len(r.Eps) > 0})
			}
		}
		more := acrossShows(sf, planFolders(sf, "S{s00}", ""), &filer{roots: libraryRoots(), kinds: libraryKinds()})
		for _, f := range append(more, dirs...) {
			if f.To != "" {
				fs = append(fs, Move{From: f.From, To: f.To, Across: f.Across})
			}
		}
		return m, mv, fs
	}
	_, mv, fs := run()
	b, err := runBatch(mv, fs, func(int, int) {})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range append(b.Moves, b.Folders...) {
		if x.Error != "" {
			t.Error(x)
		}
	}
	got := strings.Split(tree(root), "\n")
	var files []string
	for _, l := range got {
		if filepath.Ext(strings.TrimSpace(l)) != "" && !strings.HasSuffix(l, ".txt") {
			files = append(files, strings.TrimSpace(l))
		}
	}
	want := []string{
		"Movies Folder 2/Paper Rocket (1998)/Paper Rocket (1998) - 720p.en.srt",
		"Movies Folder 2/Paper Rocket (1998)/Paper Rocket (1998) - 720p.mkv",
		"Movies Folder 2/Paper Rocket (1998)/Trailers/Teaser.mkv",
		"TV Shows Folder 2/Porch Light/S01/Porch Light - S01E01 - Town 101.mkv",
		"TV Shows Folder 2/Porch Light/S02/Porch Light - S02E01 - Town 201.mkv",
		"TV Shows Folder 2/Porch Light/S02/Porch Light - S02E01 - Town 201.nfo",
		"TV Shows Folder 2/Quiet Mile/S01/Quiet Mile - S01E01 - Town 101.mkv",
		"movies/Night Orchard (2018)/Night Orchard (2018) - 1080p.mkv",
		"movies/The Glass Canyon (2014)/The Glass Canyon (2014) - 1080p.en.srt",
		"movies/The Glass Canyon (2014)/The Glass Canyon (2014) - 1080p.mkv",
		"tv shows/Lantern Bay (2019)/S01/Lantern Bay - S01E01 - Town 101.mkv",
		"tv shows/Lantern Bay (2019)/S01/Lantern Bay - S01E02 - Town 102.mkv",
		"tv shows/Lantern Bay (2019)/Trailers/Teaser.mkv",
		"tv shows/Saltwater/S01/Saltwater - S01E01 - Town 101.mkv",
		"tv shows/Saltwater/S01/Saltwater - S01E02 - Town 102.mkv",
	}
	sort.Strings(files)
	for _, w := range want {
		if !strings.Contains("\n"+strings.Join(files, "\n")+"\n", "\n"+w+"\n") {
			t.Error("missing:", w)
		}
	}
	all := strings.Join(files, "\n")
	for _, stays := range []string{"tv shows/Saltwater/Saltwater", "tv shows/Unknown Film", "movies/Orbit Collection/", "other videos/The Home Show", "other videos/Low Tide (2002)/"} {
		if !strings.Contains(strings.ToLower(all), strings.ToLower(stays)) {
			t.Error("should have stayed:", stays)
		}
	}
	for _, gone := range []string{"Porch.Light.S02E01", "Paper.Rocket.1998", "movies/Lantern Bay"} {
		if strings.Contains(strings.Join(got, "\n"), gone) {
			t.Error("left behind:", gone)
		}
	}
	t.Log("\n" + all)
	if _, mv, fs = run(); len(mv)+len(fs) > 0 {
		t.Error("again:", mv, fs)
	}
	cfg.MediaFolders = nil // even if the folders aren't attached anymore
	if _, err := undo(b.ID, nil, func(int, int) {}); err != nil || tree(root) != start {
		t.Fatal(err, "\n", tree(root), "\nwas\n", start)
	}
}

func TestKinds(t *testing.T) {
	setup(t)
	cfg.MediaFolders = []string{"/x/tv shows", "/x/Movies Folder 2", "/x/other videos", "/x/Anime", "/x/TV Movies", "/x/Film"}
	cfg.MediaKinds = map[string]string{"/x/Anime": "mixed"}
	k := libraryKinds()
	for p, want := range map[string]string{"/x/tv shows": "tv", "/x/movies folder 2": "movie", "/x/other videos": "mixed", "/x/anime": "mixed", "/x/tv movies": "mixed", "/x/film": "movie"} {
		if k[p] != want {
			t.Error(p, k[p])
		}
	}
}

// Between drives the folder's files are copied, and undo copies them back.
func TestAcrossTwoDrives(t *testing.T) {
	setup(t)
	far, err := os.MkdirTemp("/dev/shm", "spool")
	if err != nil {
		t.Skip("no second drive here")
	}
	defer os.RemoveAll(far)
	near := t.TempDir()
	put(near, "tv/Up Hill (2009)/Up Hill (2009).mkv", "tv/Up Hill (2009)/Trailers/a.mkv")
	put(far, "movies/x.txt")
	cfg.MediaFolders = []string{filepath.Join(near, "tv"), filepath.Join(far, "movies")}
	start, there := tree(near), tree(far)
	f := []Move{{From: filepath.Join(near, "tv", "Up Hill (2009)"), To: filepath.Join(far, "movies", "Up Hill (2009)"), Across: true}}
	b, err := runBatch(nil, f, func(int, int) {})
	if err != nil || b.Folders[0].Error != "" {
		t.Fatal(err, b.Folders)
	}
	if !exists(filepath.Join(far, "movies/Up Hill (2009)/Trailers/a.mkv")) || exists(filepath.Join(near, "tv", "Up Hill (2009)")) {
		t.Error(tree(near), tree(far))
	}
	if _, err := undo(b.ID, nil, func(int, int) {}); err != nil || tree(near) != start || tree(far) != there {
		t.Error(err, tree(near), tree(far))
	}
	bad := []Move{{From: filepath.Join(near, "tv"), To: filepath.Join(far, "movies", "tv"), Across: true}, {From: filepath.Join(near, "tv", "Up Hill (2009)"), To: filepath.Join(far, "Up"), Across: true}}
	moveFolders(bad, func() {})
	if bad[0].Error == "" || bad[1].Error == "" || tree(near) != start {
		t.Error("only between media folders", bad)
	}
}
