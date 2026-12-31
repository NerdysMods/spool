package main

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// With the library attached, an episode that sits outside its show's folder goes into it:
// "TV/Lantern.Bay.S02E05.1080p/file.mkv" belongs in "TV/Lantern Bay/S02". A show that has no
// folder yet gets one.

type filer struct {
	roots []string          // the media folders; empty when this is off
	kinds map[string]string // what each one is for: tv, movie or mixed
	style string            // how a show's own folder is named
	shelf *shelves
	homes map[string]string
	mine  map[string]bool // the files being named now, not counting ones that only came along
}

var (
	reDigits = regexp.MustCompile(`\d+`)
	// Folders that hold shows, and never are one.
	reHolds = regexp.MustCompile(`(?i)^(?:(?:my |new |tv |anime |kids |complete[d]? )*(?:tv|shows?|series|television|anime|cartoons?|kids|media|videos?|downloads?|incoming|new|unsorted|completed?|torrents?|temp|plex|library|imports?))$`)
	// Of those, the ones files only pass through.
	reInbox = regexp.MustCompile(`(?i)^(?:(?:my |new |tv )*(?:downloads?|incoming|unsorted|completed?|torrents?|temp|imports?)|new)$`)
)

func newFiler(roots []string, style string, shelf *shelves, rows []Row) *filer {
	f := &filer{roots: roots, style: style, shelf: shelf, homes: map[string]string{}, mine: map[string]bool{}}
	if len(roots) > 0 {
		for _, r := range rows {
			if !r.Old {
				f.mine[strings.ToLower(r.Path)] = true
			}
		}
	}
	return f
}

// cameIn tells whether a folder came with a file, for one episode or one season, instead
// of being a season folder in a show's folder.
func cameIn(dir string) bool {
	name := filepath.Base(dir)
	_, ep := episodeDir(name)
	_, season := seasonMark(name)
	return ep || season && !ownSeason(dir)
}

// outside climbs out of the folders a file was downloaded in.
func outside(dir, root string) string {
	for d := dir; len(d) > len(root); d = filepath.Dir(d) {
		if cameIn(d) {
			dir = filepath.Dir(d)
		}
	}
	return dir
}

func (f *filer) root(p string) string {
	for _, r := range f.roots {
		if inside(p, r) {
			return p[:len(r)]
		}
	}
	return ""
}

// look finds the show in one media folder, and remembers it.
func (f *filer) look(rows []Row, r Row, root, name string, year int) string {
	key := root + "|" + r.Group
	home, ok := f.homes[key]
	if !ok {
		home = f.find(rows, r, root, name, year)
		f.homes[key] = home
	}
	return home
}

// place gives the folder an episode belongs in, or nothing if it's fine where it is.
// sure is false when no site had the show, and then no new folder is made for it.
func (f *filer) place(rows []Row, r Row, here, name string, year, season int, sure bool) string {
	root := f.root(here)
	if root == "" || r.Old || r.Kind != "show" || season < 0 || name == "" {
		return ""
	}
	inSeason := len(here) > len(root) && ownSeason(here)
	home, spot, base := "", outside(here, root), ""
	if f.kinds[strings.ToLower(root)] == "movie" {
		// A show among the movies goes to the shows, if there's no doubt that it is one.
		if !sure || !numbered(r) {
			return ""
		}
		own, around := showSpot(here, root, name)
		if !holds(around, root) {
			return ""
		}
		for _, o := range f.roots {
			if f.kinds[strings.ToLower(o)] == "tv" && home == "" {
				home = f.look(rows, r, o, name, year)
			}
		}
		if home == "" && own != "" && f.other("tv", root, "") != "" {
			// Its whole folder moves afterwards, extras and all. See acrossShows.
			if inSeason {
				return ""
			}
			home = own
		} else if base = f.other("tv", root, ""); base == "" {
			return ""
		}
	} else {
		if inSeason {
			return ""
		}
		home = f.look(rows, r, root, name, year)
		// "TV Shows" and "TV Shows 2" are one library on two folders, so the show may be in the
		// other one. With the show in both, the one that has this season gets it.
		if home == "" || !inside(here, home) && !hasSeason(home, season) {
			for _, other := range f.roots {
				if strings.EqualFold(other, root) || !twins(other, root) {
					continue
				}
				if h := f.look(rows, r, other, name, year); h != "" && (home == "" || hasSeason(h, season)) {
					home = h
					break
				}
			}
		}
	}
	if home == "" {
		at := filepath.Base(spot)
		switch {
		case base == "" && len(spot) > len(root) && nameIn(at, name):
			home = spot // its own folder already
		case !sure:
			return ""
		case base == "" && len(spot) > len(root) && !reHolds.MatchString(at) && !shared(spot, rows, r.Group):
			return "" // could be the show's folder under another name, so leave it
		default:
			for len(spot) > len(root) && reInbox.MatchString(filepath.Base(spot)) {
				spot = filepath.Dir(spot)
			}
			y := ""
			if year > 0 {
				y = fmt.Sprint(year)
			}
			home = filepath.Join(cmp.Or(base, spot), fill(cmp.Or(f.style, "{n}"), map[string]string{"n": name, "y": y}))
		}
	}
	if inside(spot, home) && !strings.EqualFold(spot, home) {
		return "" // sorted by hand into a folder of its own, such as a story arc
	}
	l, err := os.ReadDir(home)
	seasons, flat := "", false
	for _, e := range l {
		if e.IsDir() {
			if _, ok := seasonMark(e.Name()); ok && ownSeason(filepath.Join(home, e.Name())) {
				seasons = e.Name()
			}
		} else {
			flat = flat || isVideo(e.Name()) && !f.mine[strings.ToLower(filepath.Join(home, e.Name()))]
		}
	}
	to := home // a show without season folders stays that way
	if err != nil || seasons != "" || !flat {
		s := shelves{style: f.shelf.style, dirs: f.shelf.dirs}
		if s.style == "" { // not renaming season folders, so follow the ones that are there
			s.style = "S{s00}"
			if d := reDigits.FindString(seasons); len(d) == 1 {
				s.style = strings.Replace(seasons, d, "{s}", 1)
			} else if len(d) == 2 {
				s.style = strings.Replace(seasons, d, "{s00}", 1)
			}
		}
		to = s.find(filepath.Join(home, "x"), season)
		f.shelf.dirs = s.dirs
	}
	if strings.EqualFold(to, here) {
		return ""
	}
	return to
}

var reCount = regexp.MustCompile(`(?i)\b(?:folder|disk|drive|part|vol(?:ume)?|\d+|ii|iii)\b|[\W_]+`)

// twins tells whether two media folders are named as one library, on the same drive.
func twins(a, b string) bool {
	bare := func(p string) string { return strings.ToLower(reCount.ReplaceAllString(filepath.Base(p), "")) }
	return bare(a) != "" && bare(a) == bare(b) && strings.EqualFold(filepath.VolumeName(a), filepath.VolumeName(b))
}

func hasSeason(home string, season int) bool {
	l, _ := os.ReadDir(home)
	for _, e := range l {
		if n, ok := seasonMark(e.Name()); ok && n == season && e.IsDir() && ownSeason(filepath.Join(home, e.Name())) {
			return true
		}
	}
	return false
}

// emptied is the folder a file came in, once the file has been put away: the one it was
// downloaded in, or its show's or movie's old folder. It's never a media folder itself.
func emptied(from, to string) (top string) {
	roots, was := libraryRoots(), ""
	for d, i := filepath.Dir(from), 0; i < 5; d, i = filepath.Dir(d), i+1 {
		if inside(to, d) || slices.ContainsFunc(roots, func(r string) bool { return inside(r, d) }) {
			break
		}
		film := parse(filepath.Base(d)+".mkv", nil)
		switch {
		case cameIn(d), ownSeason(d), was != "" && ownSeason(was), film.Kind == "movie" && film.Year > 0, nameIn(filepath.Base(d), parse(filepath.Base(to), nil).Show):
			top = d
		case !reSubs.MatchString(filepath.Base(d)):
			return
		}
		was = d
	}
	return
}

// filedIn says which folder that is, such as "Lantern Bay\S02".
func filedIn(dir string) string {
	if ownSeason(dir) {
		return filepath.Join(filepath.Base(filepath.Dir(dir)), filepath.Base(dir))
	}
	return filepath.Base(dir)
}

// find looks for the show's own folder: where its other files are, or by its name.
func (f *filer) find(rows []Row, r Row, root, name string, year int) string {
	votes, best := map[string]int{}, ""
	for _, x := range rows {
		if x.Group != r.Group || x.Kind != "show" || !inside(x.Path, root) {
			continue
		}
		if d := showDir(x.Path); len(d) > len(root) && !cameIn(d) && (ownSeason(x.Dir) || sameShow(filepath.Base(d), name)) {
			if votes[d]++; votes[d] > votes[best] || votes[d] == votes[best] && d < best {
				best = d
			}
		}
	}
	if best != "" {
		return best
	}
	dirs, _ := showFolders([]string{root}, name)
	var hits []string
	for _, d := range dirs {
		_, y := nameYear(reExtra.ReplaceAllString(filepath.Base(d), ""))
		if strings.EqualFold(d, root) || cameIn(d) || y > 0 && year > 0 && y != year {
			continue
		}
		if y > 0 && y == year {
			return d
		}
		hits = append(hits, d)
	}
	if len(hits) == 1 {
		return hits[0]
	}
	return ""
}

// shared tells whether a folder holds other things too, such as "TV" or "Downloads".
func shared(dir string, rows []Row, group string) bool {
	for _, r := range rows {
		if r.Group != group && r.Kind != "extra" && r.Kind != "unknown" && inside(r.Path, dir) {
			return true
		}
	}
	l, _ := os.ReadDir(dir)
	for _, e := range l {
		p := filepath.Join(dir, e.Name())
		if _, season := seasonMark(e.Name()); e.IsDir() && !season && !cameIn(p) && !reSubs.MatchString(e.Name()) && !reExtraDir.MatchString(e.Name()) && !reMaybeDir.MatchString(e.Name()) && !strings.EqualFold(e.Name(), "sample") {
			return true
		}
	}
	return false
}
