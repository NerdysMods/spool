package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func zipped(t *testing.T, files map[string]string) *zip.ReadCloser {
	p := filepath.Join(t.TempDir(), "a.zip")
	f, _ := os.Create(p)
	w := zip.NewWriter(f)
	for n, s := range files {
		e, _ := w.Create(n)
		e.Write([]byte(s))
	}
	w.Close()
	f.Close()
	z, err := zip.OpenReader(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { z.Close() })
	return z
}

func TestUnpack(t *testing.T) {
	setup(t)
	write(t, filepath.Join(toolsDir(), "yt-dlp"+".exe"), "single file")
	for _, v := range []string{"one", "two"} {
		if err := unpack(zipped(t, map[string]string{"yt-dlp.exe": v, "_internal/a/b.dll": v}), "yt-dlp"); err != nil {
			t.Fatal(err)
		}
		if read(filepath.Join(toolsDir(), "yt-dlp", "yt-dlp.exe")) != v || read(filepath.Join(toolsDir(), "yt-dlp", "_internal", "a", "b.dll")) != v {
			t.Error("not unpacked", v)
		}
	}
	if left, _ := os.ReadDir(toolsDir()); len(left) != 1 {
		t.Error("left behind", left)
	}
	if unpack(zipped(t, map[string]string{"../evil": "x"}), "yt-dlp") == nil || read(filepath.Join(toolsDir(), "yt-dlp", "yt-dlp.exe")) != "two" {
		t.Error("a bad zip must change nothing")
	}
}

func TestSavedList(t *testing.T) {
	setup(t)
	link := "https://www.youtube.com/@a/videos"
	if listSaved(link, 30) != nil {
		t.Error("nothing saved yet")
	}
	keep("list", listKey(link, 30), Listing{Name: "A", Many: true, Videos: []Video{{ID: "x"}, {ID: "y"}}})
	cfg.Downloaded = []string{"y"}
	l := listSaved("youtube.com/@a", 30)
	if l == nil || l.Videos[0].Have || !l.Videos[1].Have || listSaved(link, 0) != nil {
		t.Error(l)
	}
	old := time.Now().Add(-90 * 24 * time.Hour)
	os.Chtimes(keptFile("list", listKey(link, 30)), old, old)
	if listSaved(link, 30) != nil {
		t.Error("too old")
	}
}
