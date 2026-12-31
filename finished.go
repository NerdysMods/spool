package main

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Files that are still downloading are left off the list. Their dates and names tell most
// of them, at no cost. A video changed in the last month is also looked into once, for a
// download that stalled, and Spool remembers the ones that were fine.

const (
	settleTime = 2 * time.Minute
	oldEnough  = 30 * 24 * time.Hour // nothing has written to it for so long, so it isn't downloading
	peekFrom   = 1 << 20
	peeks      = 12
)

// Held is a file that was left off the list because it isn't finished.
type Held struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Why  string `json:"why"`
}

// What download programs add to a name, or keep beside the file, until it's done.
var reGoing = regexp.MustCompile(`(?i)\.(?:part|partial|!qb|!ut|aria2|crdownload|filepart|bc!|opdownload|download|tmp)$`)

// A folder that's being unpacked, by SABnzbd or NZBGet.
var reUnpack = regexp.MustCompile(`(?i)^(?:_unpack_|__admin__|_unpack$)`)

var okMu sync.Mutex

func okFile() string { return filepath.Join(dataDir, "finished.json") }

func loadOK() map[string]bool {
	var l []string
	if b, err := os.ReadFile(okFile()); err == nil {
		json.Unmarshal(b, &l)
	}
	out := map[string]bool{}
	for _, k := range l {
		out[k] = true
	}
	return out
}

// addOK remembers files that are finished, and forgets the ones old enough not to need it.
func addOK(keys []string) {
	if len(keys) == 0 {
		return
	}
	okMu.Lock()
	defer okMu.Unlock()
	all := loadOK()
	for _, k := range keys {
		all[k] = true
	}
	list := []string{}
	for k := range all {
		_, rest, _ := strings.Cut(k, "-")
		hex, _, _ := strings.Cut(rest, ".")
		if mod, err := strconv.ParseInt(hex, 16, 64); err == nil && time.Since(time.Unix(0, mod)).Abs() < oldEnough {
			list = append(list, k)
		}
	}
	slices.Sort(list)
	writeJSON(okFile(), list)
}

// sayOK is for files the person says are fine.
func sayOK(paths []string) {
	keys := []string{}
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil {
			keys = append(keys, fileKey(p, fi.Size(), fi.ModTime().UnixNano()))
		}
	}
	addOK(keys)
}

// holdBack splits off the files that are still downloading, with whatever came in the same
// download, since renaming part of one can break the rest. A file that changed a moment ago
// is watched for that long, or waits for a later look if watch is 0.
func holdBack(items []Item, watch time.Duration) (keep []Item, held []Held) {
	why := make([]string, len(items))
	ok, ask, now := loadOK(), []int{}, []int{}
	for i, it := range items {
		age := time.Since(time.Unix(0, it.mod)).Abs()
		switch {
		case ok[fileKey(it.Name, it.Size, it.mod)]:
		case it.part:
			why[i] = "Still downloading"
		case age < settleTime && watch == 0:
			why[i] = "Still downloading"
		case age < settleTime:
			now = append(now, i)
		case age < oldEnough && it.Size >= peekFrom && isVideo(it.Name):
			ask = append(ask, i)
		}
	}
	if len(now) > 0 {
		time.Sleep(watch)
		each(len(now), 16, func(k int) {
			it := &items[now[k]]
			fi, err := os.Stat(it.Path)
			if err == nil && (fi.Size() != it.Size || fi.ModTime().UnixNano() != it.mod) {
				why[now[k]] = "Still downloading"
			}
		})
		for _, i := range now {
			if why[i] == "" && items[i].Size >= peekFrom && isVideo(items[i].Name) {
				ask = append(ask, i)
			}
		}
	}
	if len(ask) > 0 {
		step := steps("Checking for unfinished downloads", len(ask))
		good := make([]string, len(ask))
		each(len(ask), 12, func(k int) {
			defer step()
			it := items[ask[k]]
			if unfinished(it.Path, it.Size) {
				why[ask[k]] = "Still downloading. Parts of it are missing"
			} else {
				good[k] = fileKey(it.Name, it.Size, it.mod)
			}
		})
		addOK(slices.DeleteFunc(good, func(k string) bool { return k == "" }))
	}
	whole, of := map[string]bool{}, map[string]bool{}
	for i, it := range items {
		if why[i] == "" {
			continue
		}
		of[it.Path] = true
		held = append(held, Held{Path: it.Path, Name: it.Name, Why: why[i]})
		for d := it.Dir; inside(d, it.Root) && !strings.EqualFold(d, it.Root); d = filepath.Dir(d) {
			if film := parse(filepath.Base(d)+".mkv", nil); cameIn(d) || film.Kind == "movie" && film.Year > 0 {
				whole[d] = true
			}
		}
	}
	keep = make([]Item, 0, len(items))
	for i, it := range items {
		if why[i] != "" || of[it.Of] {
			continue
		}
		with := false
		for d := it.Dir; len(whole) > 0 && inside(d, it.Root) && !strings.EqualFold(d, it.Root); d = filepath.Dir(d) {
			with = with || whole[d]
		}
		if !with {
			keep = append(keep, it)
		}
	}
	return
}

// unfinished looks into a video for missing parts: one that ends before it says it does, or
// has a stretch of nothing where there should be picture.
func unfinished(path string, size int64) bool {
	f, err := os.Open(path)
	if err != nil {
		return false // it can't be read, so there's no telling
	}
	defer f.Close()
	head := make([]byte, 4096)
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	if blank(head) {
		return true
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mkv", ".webm":
		if end := mkvEnd(head); end > size+peekFrom {
			return true
		}
	case ".mp4", ".m4v", ".mov":
		if mp4Short(f, size) {
			return true
		}
	}
	b := make([]byte, 16<<10)
	for i := int64(0); i < peeks; i++ {
		at := size / peeks * i
		if at += size / peeks / 2; at+int64(len(b)) > size {
			break
		}
		if n, err := f.ReadAt(b, at); err != nil || n < len(b) {
			return false
		}
		if blank(b) {
			return true
		}
	}
	return false
}

func blank(b []byte) bool {
	for _, x := range b {
		if x != 0 {
			return false
		}
	}
	return len(b) > 0
}

// vint reads one of Matroska's numbers, whose first byte says how long it is.
func vint(b []byte, id bool) (v int64, n int) {
	if len(b) == 0 || b[0] == 0 {
		return 0, 0
	}
	n = 1
	for m := byte(0x80); b[0]&m == 0; m >>= 1 {
		n++
	}
	if len(b) < n {
		return 0, 0
	}
	first, ones := b[0], true
	if !id {
		first &= byte(0xff >> n)
		ones = first == byte(0xff>>n)
	}
	v = int64(first)
	for _, x := range b[1:n] {
		v = v<<8 | int64(x)
		ones = ones && x == 0xff
	}
	if !id && ones {
		return -1, n // the length isn't known
	}
	return v, n
}

// mkvEnd is where a Matroska file says it ends, or 0 if it doesn't say.
func mkvEnd(b []byte) int64 {
	id, n := vint(b, true)
	if id != 0x1A45DFA3 {
		return 0
	}
	size, m := vint(b[n:], false)
	at := int64(n+m) + size
	if m == 0 || size < 0 || at >= int64(len(b)) {
		return 0
	}
	id, n = vint(b[at:], true)
	if id != 0x18538067 {
		return 0
	}
	size, m = vint(b[at+int64(n):], false)
	if m == 0 || size < 0 {
		return 0
	}
	return at + int64(n+m) + size
}

// mp4Short walks an MP4's sections. A finished one has an index, and every section fits.
func mp4Short(f io.ReaderAt, size int64) bool {
	index := false
	b := make([]byte, 16)
	for at, i := int64(0), 0; at+8 <= size && i < 4000; i++ {
		n, _ := f.ReadAt(b, at)
		if n < 8 {
			return false
		}
		kind, long := string(b[4:8]), int64(binary.BigEndian.Uint32(b))
		if blank(b[:8]) {
			return !index // what comes next hasn't arrived, unless it's padding after everything
		}
		if i == 0 && kind != "ftyp" && kind != "moov" && kind != "mdat" && kind != "wide" && kind != "free" && kind != "skip" {
			return false // not one this can read
		}
		index = index || kind == "moov"
		switch {
		case long == 1 && n == 16:
			long = int64(binary.BigEndian.Uint64(b[8:]))
		case long == 0: // the last section, up to the end
			return !index
		}
		if long < 8 {
			return false
		}
		if at += long; at > size+peekFrom {
			return true
		}
	}
	return !index
}
