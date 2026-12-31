package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func box(kind string, body []byte) []byte {
	b := binary.BigEndian.AppendUint32(nil, uint32(8+len(body)))
	return append(append(b, kind...), body...)
}

func TestUnfinished(t *testing.T) {
	setup(t)
	root := t.TempDir()
	noise := bytes.Repeat([]byte{7, 31, 200, 5, 99}, 1<<20) // 5 MB of picture
	mkv := func(says int, body []byte) []byte {
		b := []byte{0x1A, 0x45, 0xDF, 0xA3, 0x84, 1, 2, 3, 4, 0x18, 0x53, 0x80, 0x67, 0x01}
		n := binary.BigEndian.AppendUint64(nil, uint64(says))
		return append(append(b, n[1:]...), body...)
	}
	hole := slices.Clone(noise)
	for i := 2 << 20; i < 3<<20; i++ {
		hole[i] = 0
	}
	ftyp, moov := box("ftyp", []byte("isom")), box("moov", bytes.Repeat([]byte{1}, 200))
	for name, x := range map[string]struct {
		b    []byte
		want bool
	}{
		"done.mkv":         {mkv(len(noise), noise), false},
		"cut.mkv":          {mkv(len(noise)*3, noise), true},
		"hole.mkv":         {mkv(len(noise), hole), true},
		"empty.mkv":        {make([]byte, 5<<20), true},
		"unknown size.mkv": {append([]byte{0x1A, 0x45, 0xDF, 0xA3, 0x84, 1, 2, 3, 4, 0x18, 0x53, 0x80, 0x67, 0xff}, noise...), false},
		"done.mp4":         {slices.Concat(ftyp, box("mdat", noise), moov), false},
		"fast.mp4":         {slices.Concat(ftyp, moov, box("mdat", noise)), false},
		"padded.mp4":       {slices.Concat(ftyp, moov, box("mdat", noise), make([]byte, 60000)), false},
		"no index.mp4":     {slices.Concat(ftyp, box("mdat", noise)), true},
		"cut.mp4":          {slices.Concat(ftyp, box("mdat", noise))[:3<<20], true},
		"hole.mp4":         {slices.Concat(ftyp, moov, box("mdat", hole)), true},
		"done.avi":         {noise, false},
		"hole.avi":         {hole, true},
	} {
		p := filepath.Join(root, name)
		os.WriteFile(p, x.b, 0o644)
		if got := unfinished(p, int64(len(x.b))); got != x.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestHoldBack(t *testing.T) {
	setup(t)
	root := t.TempDir()
	noise := bytes.Repeat([]byte{7, 31, 200, 5, 99}, 1<<20)
	file := func(name string, b []byte, age time.Duration) string {
		p := filepath.Join(root, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, b, 0o644)
		os.Chtimes(p, time.Now().Add(-age), time.Now().Add(-age))
		return p
	}
	day := 24 * time.Hour
	zero := make([]byte, 5<<20)
	file("Lantern Bay/S01/Lantern Bay - S01E01.avi", noise, day)
	file("Lantern Bay/S01/Lantern Bay - S01E02.avi", noise, time.Second) // being written
	stalled := file("Lantern Bay/S01/Lantern Bay - S01E03.avi", zero, 3*day)
	file("Lantern Bay/S01/Lantern Bay - S01E04.avi", zero, 90*day) // old, so it's only odd
	file("Lantern Bay/S01/Lantern Bay - S01E05.avi", noise, day)
	file("Lantern Bay/S01/Lantern Bay - S01E05.avi.aria2", nil, day)
	file("Saltwater.S01.1080p/saltwater.s01e01.avi", noise, day) // done, but its pack isn't
	file("Saltwater.S01.1080p/saltwater.s01e02.avi", zero, day)
	file("Low.Tide.2002.1080p/Low.Tide.2002.1080p.avi", zero, day)
	file("Low.Tide.2002.1080p/English.srt", []byte("x"), day)
	file("_UNPACK_Up.Hill.2009/Up.Hill.2009.avi", noise, day)
	look := func() (keep, held []string) {
		items, _ := scan([]string{root})
		movieCaptions(items)
		k, h := holdBack(items, 0)
		for _, x := range k {
			keep = append(keep, x.Name)
		}
		for _, x := range h {
			held = append(held, x.Name)
		}
		slices.Sort(keep)
		slices.Sort(held)
		return
	}
	keep, held := look()
	if want := []string{"Lantern Bay - S01E01.avi", "Lantern Bay - S01E04.avi"}; !slices.Equal(keep, want) {
		t.Error("kept", keep)
	}
	if want := []string{"Lantern Bay - S01E02.avi", "Lantern Bay - S01E03.avi", "Lantern Bay - S01E05.avi", "Low.Tide.2002.1080p.avi", "Up.Hill.2009.avi", "saltwater.s01e02.avi"}; !slices.Equal(held, want) {
		t.Error("held", held)
	}
	if ok := loadOK(); len(ok) != 2 { // E01 and Saltwater's first are remembered, the old one doesn't need it
		t.Error("remembered", ok)
	}
	sayOK([]string{stalled})
	if keep, _ = look(); !slices.Contains(keep, "Lantern Bay - S01E03.avi") {
		t.Error("said it's fine", keep)
	}
	// Finished now, so it comes back by itself.
	file("Saltwater.S01.1080p/saltwater.s01e02.avi", noise, time.Hour)
	if keep, _ = look(); !slices.Contains(keep, "saltwater.s01e01.avi") || !slices.Contains(keep, "saltwater.s01e02.avi") {
		t.Error("done downloading", keep)
	}
}

// Added by hand right after a download, a file that stays the same goes straight on the list.
func TestHoldFresh(t *testing.T) {
	setup(t)
	root := t.TempDir()
	noise := bytes.Repeat([]byte{7, 31, 200, 5, 99}, 1<<20)
	for n, b := range map[string][]byte{"done.2001.avi": noise, "growing.2002.avi": noise, "holes.2003.avi": make([]byte, 5<<20), "small.2004.avi": {1}} {
		p := filepath.Join(root, n)
		os.WriteFile(p, b, 0o644)
		at := time.Now().Add(-time.Duration(n[0]) * time.Millisecond) // so no two share a time
		os.Chtimes(p, at, at)
	}
	items, _ := scan([]string{root})
	go func() {
		time.Sleep(50 * time.Millisecond)
		f, _ := os.OpenFile(filepath.Join(root, "growing.2002.avi"), os.O_APPEND|os.O_WRONLY, 0)
		f.Write(noise)
		f.Close()
	}()
	keep, held := holdBack(items, 300*time.Millisecond)
	if len(keep) != 2 || keep[0].Name != "done.2001.avi" || keep[1].Name != "small.2004.avi" || len(held) != 2 {
		t.Error(keep, held)
	}
	if _, held = holdBack(items, 0); len(held) != 3 { // all but the one it remembers
		t.Error("looking by itself, it waits", held)
	}
}
