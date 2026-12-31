package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// With the library attached, Spool looks through the media folders when it opens and puts
// only the new files on the list. A file is known by its size and date, which stay the same
// when it's renamed or moved, by Spool or by hand.

type library struct {
	Roots []string `json:"roots"` // folders that were read once; what was in them then counts as done
	Shut  []string `json:"shut"`  // folders that couldn't be opened at that time
	Seen  []string `json:"seen"`
}

// Check is what a look through the library found.
type Check struct {
	Files  int      `json:"files"`
	New    int      `json:"new"`
	First  int      `json:"first"` // files in folders attached just now
	Wait   int      `json:"wait"`  // new, but still downloading
	Held   []Held   `json:"held"`
	Millis int64    `json:"ms"`
	Items  []Item   `json:"items"`  // the new files, with the rest of their shows
	Failed []string `json:"failed"` // folders that couldn't be opened
}

var libMu sync.Mutex

func libraryFile() string { return filepath.Join(dataDir, "library.json") }

func fileKey(name string, size, mod int64) string {
	return fmt.Sprintf("%x-%x%s", size, mod, strings.ToLower(filepath.Ext(name)))
}

func inside(p, dir string) bool {
	n := len(dir)
	return len(p) >= n && strings.EqualFold(p[:n], dir) && (len(p) == n || os.IsPathSeparator(p[n]) || os.IsPathSeparator(dir[n-1]))
}

// libraryRoots are the media folders, without any that sit inside another one.
func libraryRoots() (out []string) {
	all := []string{}
	for _, p := range settings().MediaFolders {
		if p = strings.Trim(strings.TrimSpace(p), `"`); p != "" {
			all = append(all, filepath.Clean(p))
		}
	}
	for i, p := range all {
		if !slices.ContainsFunc(all, func(q string) bool { return !strings.EqualFold(p, q) && inside(p, q) }) &&
			!slices.ContainsFunc(all[:i], func(q string) bool { return strings.EqualFold(p, q) }) {
			out = append(out, p)
		}
	}
	return
}

func loadLibrary() (l library, err error) {
	b, err := os.ReadFile(libraryFile())
	if os.IsNotExist(err) {
		return l, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &l)
	}
	return
}

func checkLibrary() (Check, error) {
	libMu.Lock()
	defer libMu.Unlock()
	start := time.Now()
	c := Check{Items: []Item{}, Failed: []string{}, Held: []Held{}}
	lib, err := loadLibrary()
	if err != nil {
		return c, fmt.Errorf("Couldn't read which files are done: %s", plain(err))
	}
	roots := libraryRoots()
	items, failed := scan(roots)
	markExtras(items)
	movieCaptions(items)
	c.Files = len(items)
	var shut []string
	for _, f := range failed {
		dir, _, _ := strings.Cut(f, ": ")
		if shut = append(shut, dir); slices.Contains(roots, dir) {
			c.Failed = append(c.Failed, f)
		}
	}
	under := func(p string, dirs []string) bool {
		return slices.ContainsFunc(dirs, func(d string) bool { return inside(p, d) })
	}
	known := map[string]bool{}
	for _, k := range lib.Seen {
		known[k] = true
	}
	here, fresh := map[string]bool{}, []int{}
	for i, it := range items {
		k := fileKey(it.Name, it.Size, it.mod)
		here[k] = true
		switch {
		case known[k]:
		case !slices.Contains(lib.Roots, it.Root):
			known[k] = true
			c.First++
		case under(it.Path, lib.Shut), it.Kind == "extra": // extras keep their names
			known[k] = true
		default:
			fresh = append(fresh, i)
		}
	}
	// Of the new ones, those still downloading wait for a later look.
	some := []Item{}
	for _, i := range fresh {
		some = append(some, items[i])
	}
	some, c.Held = holdBack(some, 0)
	c.Wait = len(c.Held)
	ready, wait := map[string]bool{}, map[int]bool{}
	for _, it := range some {
		ready[it.Path] = true
	}
	fresh = slices.DeleteFunc(fresh, func(i int) bool {
		wait[i] = !ready[items[i].Path]
		return wait[i]
	})
	c.New = len(fresh)
	c.Items = append(c.Items, withShows(items, fresh, wait)...)
	// What was shut when its folder was attached counts as done once it opens.
	old := slices.DeleteFunc(slices.Clone(lib.Shut), func(d string) bool { return !under(d, roots) || !slices.Contains(shut, d) })
	next := library{Roots: []string{}, Shut: old, Seen: []string{}}
	for _, r := range roots {
		attached := slices.Contains(lib.Roots, r)
		if !attached && slices.Contains(shut, r) {
			continue // try again next time
		}
		if next.Roots = append(next.Roots, r); !attached {
			for _, d := range shut {
				if inside(d, r) {
					next.Shut = append(next.Shut, d)
				}
			}
		}
	}
	for k := range known {
		if here[k] || len(failed) > 0 { // forget files that are gone, unless a folder was just out of reach
			next.Seen = append(next.Seen, k)
		}
	}
	slices.Sort(next.Seen)
	c.Millis = time.Since(start).Milliseconds()
	return c, writeJSON(libraryFile(), next)
}

// withShows gives the new files with the rest of their shows, so missing episodes, second
// copies and numbering come out the same as with the whole show on the list. Files that
// may still be copying stay off it.
func withShows(items []Item, fresh []int, wait map[int]bool) (out []Item) {
	groups, dirs, movies := map[string]bool{}, map[string]bool{}, map[string]bool{}
	isNew := map[int]bool{}
	for _, i := range fresh {
		it := items[i]
		isNew[i] = true
		switch it.Kind {
		case "show":
			groups[it.Group] = true
			if d := showDir(it.Path); d != it.Root && inside(d, it.Root) {
				dirs[d] = true
			}
		case "movie":
			movies[it.Group+"|"+it.Dir] = true
			if it.Of != "" {
				movies[it.Group+"|"+filepath.Dir(it.Of)] = true
			}
		}
	}
	for i, it := range items {
		if wait[i] {
			continue
		}
		it.New = isNew[i]
		if it.New || it.Kind == "show" && (groups[it.Group] || dirs[showDir(it.Path)]) || it.Kind == "movie" && movies[it.Group+"|"+it.Dir] {
			out = append(out, it)
		}
	}
	return
}

// markSeen counts files as done, or with undo as new again. Files outside the library
// don't matter.
func markSeen(paths []string, undo bool) error {
	libMu.Lock()
	defer libMu.Unlock()
	lib, err := loadLibrary()
	if err != nil || len(lib.Roots) == 0 {
		return err
	}
	paths = slices.DeleteFunc(slices.Clone(paths), func(p string) bool {
		return !slices.ContainsFunc(lib.Roots, func(r string) bool { return inside(p, r) })
	})
	keys := make([]string, len(paths))
	each(len(paths), 16, func(i int) {
		if fi, err := os.Stat(paths[i]); err == nil {
			keys[i] = fileKey(paths[i], fi.Size(), fi.ModTime().UnixNano())
		}
	})
	keys = slices.DeleteFunc(keys, func(k string) bool { return k == "" })
	if len(keys) == 0 {
		return nil
	}
	if undo {
		gone := map[string]bool{}
		for _, k := range keys {
			gone[k] = true
		}
		lib.Seen = slices.DeleteFunc(lib.Seen, func(k string) bool { return gone[k] })
	} else {
		lib.Seen = append(lib.Seen, keys...)
		slices.Sort(lib.Seen)
		lib.Seen = slices.Compact(lib.Seen)
	}
	return writeJSON(libraryFile(), lib)
}

// seenAfter counts the files a rename touched as done.
func seenAfter(b Batch) {
	var paths []string
	for _, m := range b.Moves {
		if m.Error == "" {
			paths = append(paths, nowAt(m.To, b.Folders))
		}
	}
	markSeen(paths, false)
}

// seenDownload does the same for a finished download and the captions saved with it.
func seenDownload(file string) {
	stem := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	paths := []string{}
	l, _ := os.ReadDir(filepath.Dir(file))
	for _, e := range l {
		if !e.IsDir() && strings.HasPrefix(e.Name(), stem) {
			paths = append(paths, filepath.Join(filepath.Dir(file), e.Name()))
		}
	}
	markSeen(paths, false)
}
