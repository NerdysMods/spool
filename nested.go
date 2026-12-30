package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// A show can end up in a folder inside another of the same name: "Show/Show/Season 1".
// Everything in the inner folder then moves up one, and the inner folder goes away.

// sameName compares two folder names without a year: "Show" and "Show (2008)" are the same.
func sameName(a, b string) bool {
	a, b = norm(noYear(a)), norm(noYear(b))
	return a != "" && a == b
}

// noYear takes the year off the end of a folder's name.
func noYear(s string) string {
	if m := reYearEnd.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return s
}

// doubled tells whether dir is a show's folder inside another one for the same show.
func doubled(dir string) bool {
	up, name := filepath.Dir(dir), filepath.Base(dir)
	if _, ok := episodeDir(name); ok {
		return false // a download's folder, for one episode
	}
	if _, ok := seasonMark(name); ok {
		return false
	}
	return up != dir && filepath.Dir(up) != up && sameName(name, filepath.Base(up))
}

// planNested offers to move up each inner folder that holds any of these files. was gives
// the names its season folders are about to get.
func planNested(files []SeasonFile, was []Folder) []Folder {
	out, seen := []Folder{}, map[string]bool{}
	for _, f := range files {
		dir := f.Dir
		if ownSeason(dir) {
			dir = filepath.Dir(dir)
		}
		if seen[dir] || !doubled(dir) {
			continue
		}
		seen[dir] = true
		up := filepath.Dir(dir)
		if collection(up, dir) {
			continue
		}
		n := Folder{From: dir, To: up, Note: "It's in two folders with the same name. Everything in the inner one moves up"}
		if both := clash(dir, up, was); both != "" {
			n.To, n.Note = "", fmt.Sprintf("It's in two folders with the same name, but both have \u201c%s\u201d in them, so it's left alone", both)
		}
		out = append(out, n)
	}
	return out
}

// collection spots a folder that also holds other shows, such as spin-offs. The inner
// folder is then right where it should be.
func collection(up, inner string) bool {
	l, _ := os.ReadDir(up)
	for _, e := range l {
		p := filepath.Join(up, e.Name())
		if !e.IsDir() || strings.EqualFold(p, inner) || ownSeason(p) || reExtraDir.MatchString(e.Name()) || reMaybeDir.MatchString(e.Name()) {
			continue
		}
		in, _ := os.ReadDir(p)
		for _, x := range in {
			if _, ok := seasonMark(x.Name()); ok && x.IsDir() {
				return true
			}
			if it := parse(x.Name(), nil); !x.IsDir() && isVideo(x.Name()) && it.Season >= 0 && len(it.Eps) > 0 && !nameIn(it.Show, filepath.Base(up)) {
				return true
			}
		}
	}
	return false
}

// clash names something the inner folder would land on top of.
func clash(inner, up string, was []Folder) string {
	have := map[string]bool{}
	l, _ := os.ReadDir(up)
	for _, e := range l {
		have[strings.ToLower(e.Name())] = true
	}
	l, _ = os.ReadDir(inner)
	for _, e := range l {
		name := e.Name()
		for _, f := range was {
			if f.To != "" && strings.EqualFold(f.From, filepath.Join(inner, name)) {
				name = filepath.Base(f.To)
			}
		}
		if have[strings.ToLower(name)] {
			return name
		}
	}
	return ""
}

// moveUp empties a folder into the one around it and removes it. It checks every name
// first, and puts back what it moved if any of it fails.
func moveUp(f *Move) error {
	if !doubled(f.From) || f.To != filepath.Dir(f.From) {
		return errors.New("not a folder inside another of the same name")
	}
	l, err := os.ReadDir(f.From)
	if err != nil {
		return err
	}
	if both := clash(f.From, f.To, nil); both != "" {
		return fmt.Errorf("both folders have \u201c%s\u201d in them", both)
	}
	f.Names = []string{}
	for _, e := range l {
		f.Names = append(f.Names, e.Name())
	}
	if err := carry(f.From, f.To, f.Names); err != nil {
		return err
	}
	if err := os.Remove(f.From); err != nil { // only works on an empty folder
		if e := carry(f.To, f.From, f.Names); e != nil {
			return fmt.Errorf("the inner folder couldn't be removed: %w", e)
		}
		return err
	}
	return nil
}

// moveDown undoes moveUp.
func moveDown(f *Move) error {
	if !doubled(f.To) || f.From != filepath.Dir(f.To) {
		return errors.New("not a folder that was moved up")
	}
	if err := os.Mkdir(f.To, 0o755); err != nil {
		return err
	}
	if err := carry(f.From, f.To, f.Names); err != nil {
		os.Remove(f.To)
		return err
	}
	return nil
}

// carry moves these names from one folder to another: all of them, or none.
func carry(from, to string, names []string) error {
	for i, n := range names {
		err := errors.New("bad name in the history")
		if n == filepath.Base(n) && n != "." && n != ".." {
			err = renameDir(filepath.Join(from, n), filepath.Join(to, n))
		}
		if err != nil {
			for _, back := range slices.Backward(names[:i]) {
				renameDir(filepath.Join(to, back), filepath.Join(from, back))
			}
			return fmt.Errorf("%s: %s", n, plain(err))
		}
	}
	return nil
}

// renamedSince keeps later records right when an older folder rename is undone by itself:
// a folder that has since moved up is now called something else.
func renamedSince(id string, m Move) {
	if filepath.Dir(m.From) != filepath.Dir(m.To) {
		return
	}
	l, _ := os.ReadDir(historyDir())
	for _, e := range l {
		x, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || x <= id {
			continue
		}
		b, err := loadBatch(x)
		if err != nil {
			continue
		}
		changed := false
		for i := range b.Folders {
			f := &b.Folders[i]
			for j, n := range f.Names {
				if f.Error == "" && strings.EqualFold(filepath.Join(f.To, n), m.From) {
					f.Names[j], changed = filepath.Base(m.To), true
				}
			}
		}
		if changed {
			writeJSON(filepath.Join(historyDir(), e.Name()), b)
		}
	}
}

// planShows renames each show's own folder. It has to be named for the show already, in
// some way, and hold nothing else: a folder of several shows keeps its name.
func planShows(files []SeasonFile, style string, seasons, nested []Folder) []Folder {
	out, seen, want := []Folder{}, map[string]bool{}, map[string]int{}
	if style == "" {
		return out
	}
	type own struct {
		SeasonFile
		alone bool // nothing but this show is in there
	}
	var shows []own
	season := map[string]bool{} // a folder that's getting a season's name isn't the show's
	for _, s := range seasons {
		season[s.From] = s.To != ""
	}
	for _, f := range files {
		if ownSeason(f.Dir) || season[f.Dir] {
			f.Dir = filepath.Dir(f.Dir)
		}
		for _, n := range nested {
			if n.From == f.Dir && n.To != "" {
				f.Dir = n.To
			}
		}
		if !seen[f.Dir] && filepath.Dir(f.Dir) != f.Dir && nameIn(filepath.Base(f.Dir), f.Show) {
			seen[f.Dir] = true
			shows = append(shows, own{SeasonFile: f})
		}
	}
	// A network drive is slow to answer, so ask about many shows at once.
	step := steps("Checking show folders", len(shows))
	each(len(shows), 16, func(i int) {
		defer step()
		s := &shows[i]
		s.alone = !collection(s.Dir, "") && !mixed(s.Dir, s.Show)
	})
	for _, f := range shows {
		dir := f.Dir
		if !f.alone {
			continue
		}
		name := fill(style, values(Item{}, Candidate{Name: f.Show, Year: f.Year}, nil))
		if name == "" || name == filepath.Base(dir) || strings.ContainsAny(name, `/\`) {
			continue
		}
		x := Folder{From: dir, To: filepath.Join(filepath.Dir(dir), name)}
		if exists(x.To) && !strings.EqualFold(x.To, dir) {
			x.To, x.Note = "", fmt.Sprintf("There's already a folder called %s", name)
		} else {
			want[strings.ToLower(x.To)]++
		}
		out = append(out, x)
	}
	for i := range out {
		if x := &out[i]; x.To != "" && want[strings.ToLower(x.To)] > 1 {
			x.To, x.Note = "", fmt.Sprintf("Two of your folders would be called %s", filepath.Base(x.To))
		}
	}
	return out
}

// mixed spots a folder with another show's episodes loose in it.
func mixed(dir, show string) bool {
	l, _ := os.ReadDir(dir)
	return slices.ContainsFunc(l, func(e os.DirEntry) bool {
		it := parse(e.Name(), nil)
		return !e.IsDir() && isVideo(e.Name()) && it.Kind == "show" && it.Show != "" && !nameIn(it.Show, show)
	})
}
