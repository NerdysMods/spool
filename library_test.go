package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestLibrary(t *testing.T) {
	setup(t)
	root := t.TempDir()
	tv, films := filepath.Join(root, "tv"), filepath.Join(root, "films")
	n := 0
	lay := func(age time.Duration, files ...string) {
		put(root, files...)
		for _, f := range files {
			n++
			p := filepath.Join(root, filepath.FromSlash(f))
			at := time.Now().Add(-age - time.Duration(n)*time.Second)
			os.Chtimes(p, at, at)
		}
	}
	check := func() (Check, []string) {
		t.Helper()
		c, err := checkLibrary()
		if err != nil {
			t.Fatal(err)
		}
		var fresh []string
		for _, it := range c.Items {
			if it.New {
				p, _ := filepath.Rel(root, it.Path)
				fresh = append(fresh, filepath.ToSlash(p))
			}
		}
		return c, fresh
	}
	lay(time.Hour, "tv/Lantern Bay/S01/Lantern Bay - S01E01 - A.mkv", "tv/Lantern Bay/S01/Lantern Bay - S01E02 - B.mkv", "tv/Saltwater/S01/Saltwater - S01E01 - A.mkv", "films/Low Tide (2002)/Low Tide (2002) - 1080p.mkv")
	cfg.MediaFolders = []string{tv, films, filepath.Join(tv, "Saltwater")}
	if c, f := check(); c.First != 4 || len(f) != 0 || c.Files != 4 {
		t.Fatal("attached", c, f)
	}
	if c, f := check(); c.First+c.New+len(f) != 0 {
		t.Fatal("nothing changed", c, f)
	}

	// A folder and a file renamed by hand aren't new.
	os.Rename(filepath.Join(tv, "Saltwater"), filepath.Join(tv, "Salt Water"))
	os.Rename(filepath.Join(tv, "Lantern Bay/S01/Lantern Bay - S01E02 - B.mkv"), filepath.Join(tv, "Lantern Bay/S01/two.mkv"))
	if _, f := check(); len(f) != 0 {
		t.Fatal("renamed by hand", f)
	}

	lay(time.Hour, "tv/Lantern Bay/S01/lantern.bay.s01e03.1080p.mkv", "tv/Lantern Bay/Trailers/Teaser.mkv", "films/Low Tide (2002)/English.srt", "films/The.Glass.Canyon.2014.1080p.mkv")
	lay(0, "tv/Lantern Bay/S01/lantern.bay.s01e04.1080p.mkv")
	os.Chtimes(filepath.Join(tv, "Lantern Bay/S01/lantern.bay.s01e04.1080p.mkv"), time.Now(), time.Now())
	want := []string{"films/Low Tide (2002)/English.srt", "films/The.Glass.Canyon.2014.1080p.mkv", "tv/Lantern Bay/S01/lantern.bay.s01e03.1080p.mkv"}
	c, f := check()
	slices.Sort(f)
	if !slices.Equal(f, want) || c.Wait != 1 || c.New != 3 {
		t.Fatal("new files", f, c.Wait)
	}
	// The show comes along, and so does the movie a caption goes with. Other shows don't.
	if len(c.Items) != 2+2+1 {
		for _, it := range c.Items {
			t.Log(it.Path, it.Kind, it.New)
		}
		t.Fatal("with their shows", len(c.Items))
	}
	if _, again := check(); len(again) != 3 {
		t.Fatal("still new until they're dealt with", again)
	}

	// Renamed, then its folder is renamed in the same go.
	from := filepath.Join(tv, "Lantern Bay/S01/lantern.bay.s01e03.1080p.mkv")
	b, err := runBatch([]Move{{From: from, To: filepath.Join(filepath.Dir(from), "Lantern Bay - S01E03 - C.mkv")}}, []Move{{From: filepath.Dir(from), To: filepath.Join(tv, "Lantern Bay/Season 1")}}, func(int, int) {})
	if err != nil {
		t.Fatal(err)
	}
	seenAfter(b)
	if _, f = check(); len(f) != 2 {
		t.Fatal("after a rename", f)
	}
	srt := filepath.Join(films, "Low Tide (2002)/English.srt")
	markSeen([]string{srt, filepath.Join(films, "The.Glass.Canyon.2014.1080p.mkv")}, false)
	if _, f = check(); len(f) != 0 {
		t.Fatal("skipped", f)
	}
	markSeen([]string{srt}, true)
	if _, f = check(); len(f) != 1 {
		t.Fatal("skip undone", f)
	}

	// A folder that's out of reach doesn't make everything in it new later.
	os.Rename(films, films+" off")
	if c, _ := check(); len(c.Failed) != 1 {
		t.Fatal("out of reach", c.Failed)
	}
	os.Rename(films+" off", films)
	if c, f = check(); len(f) != 1 || c.First != 0 {
		t.Fatal("back again", f, c.First)
	}
	// A finished download is counted, with its captions.
	lay(time.Hour, "tv/My Rocket Show/S01/My Rocket Show - S01E01 - Fins.mkv", "tv/My Rocket Show/S01/My Rocket Show - S01E01 - Fins.en.srt")
	seenDownload(filepath.Join(tv, "My Rocket Show/S01/My Rocket Show - S01E01 - Fins.mkv"))
	if _, f = check(); len(f) != 1 {
		t.Fatal("download", f)
	}
	// Deleted and fetched again is new. Attaching another folder starts it as done.
	cfg.MediaFolders = []string{tv}
	check()
	cfg.MediaFolders = []string{tv, films}
	if c, f = check(); c.First != 3 || len(f) != 0 {
		t.Fatal("attached again", c.First, f)
	}
}
