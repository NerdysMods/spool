package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// A movie among the shows goes to the movies folder, and a show among the movies goes to
// the shows folder. One in a folder of its own takes the whole folder along.

var (
	reTV    = regexp.MustCompile(`(?i)(?:^|[^a-z])(?:tv|shows?|series|television|anime|cartoons?)(?:[^a-z]|$)`)
	reFilms = regexp.MustCompile(`(?i)(?:^|[^a-z])(?:movies?|films?|cinema)(?:[^a-z]|$)`)
	reTail  = regexp.MustCompile(`\d+$`)
)

// libraryKinds says what each media folder is for: what was picked in Settings, or else what
// its name says. A folder for both, or one that doesn't say, is mixed, and nothing leaves it.
func libraryKinds() map[string]string {
	out, picked := map[string]string{}, settings().MediaKinds
	for _, p := range settings().MediaFolders {
		p = filepath.Clean(strings.Trim(strings.TrimSpace(p), `"`))
		k := ""
		for q, v := range picked {
			if strings.EqualFold(filepath.Clean(strings.Trim(strings.TrimSpace(q), `"`)), p) {
				k = v
			}
		}
		if k == "" {
			tv, film := reTV.MatchString(filepath.Base(p)), reFilms.MatchString(filepath.Base(p))
			switch {
			case tv && !film:
				k = "tv"
			case film && !tv:
				k = "movie"
			default:
				k = "mixed"
			}
		}
		out[strings.ToLower(p)] = k
	}
	return out
}

// other picks the media folder of a kind to move something to: one that already has it,
// then one on the same drive with the same number, so "TV 2" goes with "Movies 2".
func (f *filer) other(kind, from, name string) (best string) {
	score := -1
	for _, r := range f.roots {
		if f.kinds[strings.ToLower(r)] != kind {
			continue
		}
		n := 0
		if name != "" && exists(filepath.Join(r, name)) {
			n += 4
		}
		if strings.EqualFold(filepath.VolumeName(r), filepath.VolumeName(from)) {
			n += 2
		}
		if reTail.FindString(r) == reTail.FindString(from) {
			n++
		}
		if n > score {
			best, score = r, n
		}
	}
	return
}

// holds tells whether every folder from dir up to the media folder only holds other things,
// so what's in dir isn't part of a show or a collection.
func holds(dir, root string) bool {
	for d := dir; len(d) > len(root); d = filepath.Dir(d) {
		if n := filepath.Base(d); !reHolds.MatchString(n) && !strings.EqualFold(strings.TrimSpace(reFilms.FindString(n)), n) {
			return false
		}
	}
	return true
}

// numbered tells whether a file's own name says which episode it is, such as S01E02.
func numbered(r Row) bool {
	it := parse(r.Name, nil)
	return !r.Loose && it.Kind == "show" && it.Season >= 0 && len(it.Eps) > 0 && !it.Loose
}

// showSpot finds a show's own folder around a file, if it has one, and what's around that.
func showSpot(dir, root, name string) (own, around string) {
	if len(dir) > len(root) && ownSeason(dir) {
		dir = filepath.Dir(dir)
	}
	dir = outside(dir, root)
	if len(dir) > len(root) && nameIn(filepath.Base(dir), name) {
		return dir, filepath.Dir(dir)
	}
	return "", dir
}

// movie gives the folder in the movies library that a movie among the shows goes to. own is
// the movie's own folder, when that's what moves.
func (f *filer) movie(mv *movieFolders, r Row, c Candidate, picked bool, want string) (to, own string) {
	root := f.root(r.Dir)
	if root == "" || r.Old || f.kinds[strings.ToLower(root)] != "tv" || !picked || r.Year == 0 || c.Year < r.Year-1 || c.Year > r.Year+1 || want == "" {
		return "", ""
	}
	dir := r.Dir
	if reSubs.MatchString(filepath.Base(dir)) {
		dir = filepath.Dir(dir)
	}
	around := dir
	if len(dir) > len(root) && (alikeMovie(filepath.Base(dir), r.Show) || alikeMovie(filepath.Base(dir), c.Name)) && mv.single(dir, r, c.Name) {
		own, around = dir, filepath.Dir(dir)
	}
	if !holds(around, root) {
		return "", ""
	}
	dest := f.other("movie", root, want)
	if dest == "" {
		return "", ""
	}
	if to = filepath.Join(dest, want); exists(to) {
		own = "" // there's a folder for it already, so only the files go
	}
	return
}

// acrossShows sends a show's own folder from the movies to the shows, once what's in it has
// its names.
func acrossShows(files []SeasonFile, was []Folder, f *filer) []Folder {
	seen := map[string]bool{}
	for _, x := range files {
		root := f.root(x.Dir)
		if !x.Sure || root == "" || f.kinds[strings.ToLower(root)] != "movie" {
			continue
		}
		own, around := showSpot(x.Dir, root, x.Show)
		if own == "" || seen[own] || !holds(around, root) {
			continue
		}
		seen[own] = true
		if collection(own, "") || mixed(own, x.Show) || hasMovie(own) {
			continue
		}
		i := slices.IndexFunc(was, func(w Folder) bool { return strings.EqualFold(w.From, own) })
		name := filepath.Base(own)
		if i >= 0 && was[i].To == "" {
			continue // it can't have the name it should
		}
		if i >= 0 {
			name = filepath.Base(was[i].To)
		}
		dest := f.other("tv", root, "")
		if dest == "" || exists(filepath.Join(dest, name)) {
			continue
		}
		m := Folder{From: own, To: filepath.Join(dest, name), Across: true, Note: "A show, so it moves to " + filepath.Base(dest)}
		if i >= 0 {
			was[i] = m
		} else {
			was = append(was, m)
		}
	}
	return was
}

func hasMovie(dir string) bool {
	l, _ := os.ReadDir(dir)
	return slices.ContainsFunc(l, func(e os.DirEntry) bool {
		it := parse(e.Name(), nil)
		return !e.IsDir() && isVideo(e.Name()) && it.Kind == "movie" && it.Year > 0
	})
}

// moveAcross moves a folder to another media folder. On another drive its files are copied
// one at a time, and all put back if one fails.
func moveAcross(from, to string, back bool) error {
	roots := libraryRoots()
	in := func(p string) bool {
		return slices.ContainsFunc(roots, func(r string) bool { return inside(p, r) && !strings.EqualFold(p, r) })
	}
	if !back && (!in(from) || !in(to)) || inside(to, from) {
		return errors.New("it isn't in your media folders")
	}
	if exists(to) {
		return fmt.Errorf("there's already a folder called %s", filepath.Base(to))
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	err := renameDir(from, to)
	if !errors.Is(err, errDevice) {
		return err
	}
	var files, dirs []string
	err = filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, p)
		if d.IsDir() {
			dirs = append(dirs, rel)
		} else if files = append(files, rel); !d.Type().IsRegular() {
			return errors.New("it has a shortcut in it")
		}
		return err
	})
	if err != nil {
		return err
	}
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(to, d), 0o755); err != nil {
			return err
		}
	}
	clear := func(top string) {
		for i := len(dirs) - 1; i >= 0; i-- {
			os.Remove(filepath.Join(top, dirs[i])) // only ever an empty one
		}
	}
	for i, x := range files {
		nowOn(x)
		if err := moveFile(filepath.Join(from, x), filepath.Join(to, x)); err != nil {
			for _, y := range files[:i] {
				moveFile(filepath.Join(to, y), filepath.Join(from, y))
			}
			clear(to)
			return err
		}
	}
	clear(from)
	return nil
}
