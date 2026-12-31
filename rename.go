package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const workers = 8 // network drives spend most of their time waiting, so overlap the waits

var (
	errExists = errors.New("a file with that name is already there")
	errDevice = errors.New("different drive")
)

// scan lists media files under the given paths. It only reads folder
// listings, never the files themselves.
func scan(paths []string) (items []Item, failed []string) {
	items, failed = []Item{}, []string{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 16)
	last := time.Now()
	add := func(root, dir, name string, size, mod int64, part bool) {
		var it Item
		switch {
		case isAudio(name):
			it = Item{Name: name, Kind: "music", Group: "music", Season: -1, Eps: []int{}, Ext: strings.ToLower(filepath.Ext(name))}
			it.Show = strings.TrimSuffix(name, filepath.Ext(name))
		case isMedia(name) && !reSample.MatchString(name):
			up := parents(dir)
			it = caption(parse(name, up), up)
		default:
			return
		}
		it.Path, it.Dir, it.Size, it.Root, it.mod, it.part = filepath.Join(dir, name), dir, size, root, mod, part
		mu.Lock()
		items = append(items, it)
		if time.Since(last) > 150*time.Millisecond {
			last = time.Now()
			emit("reading", len(items))
		}
		mu.Unlock()
	}
	var walk func(string, string)
	walk = func(root, dir string) {
		defer wg.Done()
		sem <- struct{}{}
		list, err := os.ReadDir(dir)
		<-sem
		if err != nil {
			mu.Lock()
			failed = append(failed, dir+": "+plain(err))
			mu.Unlock()
		}
		// Music next to videos is a theme song or an extra that belongs to them.
		video := slices.ContainsFunc(list, func(e os.DirEntry) bool { return isMedia(e.Name()) })
		going, unpack := map[string]bool{}, reUnpack.MatchString(filepath.Base(dir))
		for _, e := range list {
			if m := reGoing.FindStringIndex(e.Name()); m != nil && !e.IsDir() {
				going[strings.ToLower(e.Name()[:m[0]])] = true
			}
		}
		for _, e := range list {
			n := e.Name()
			if video && isAudio(n) {
				continue
			}
			if e.IsDir() {
				if !strings.HasPrefix(n, ".") && !strings.HasPrefix(n, "@") && !strings.HasPrefix(n, "$") && n != asideName && !strings.EqualFold(filepath.Join(dir, n), settings().Dupes) {
					wg.Add(1)
					go walk(root, filepath.Join(dir, n))
				}
			} else if e.Type().IsRegular() {
				var size, mod int64
				if fi, err := e.Info(); err == nil {
					size, mod = fi.Size(), fi.ModTime().UnixNano()
				}
				add(root, dir, n, size, mod, unpack || going[strings.ToLower(n)])
			}
		}
	}
	for _, p := range paths {
		p = filepath.Clean(strings.Trim(strings.TrimSpace(p), `"`))
		fi, err := os.Stat(p)
		switch {
		case err != nil:
			failed = append(failed, p+": "+plain(err))
		case fi.IsDir():
			wg.Add(1)
			go walk(p, p)
		default:
			add(p, filepath.Dir(p), filepath.Base(p), fi.Size(), fi.ModTime().UnixNano(), false)
		}
	}
	wg.Wait()
	sort.Slice(items, func(i, j int) bool { return natural(items[i].Path, items[j].Path) })
	return
}

func parents(dir string) []string {
	var out []string
	for i := 0; i < 4; i++ {
		b := filepath.Base(dir)
		if b == "." || b == string(filepath.Separator) || dir == filepath.Dir(dir) {
			break
		}
		out = append(out, b)
		dir = filepath.Dir(dir)
	}
	return out
}

func plain(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

// natural sorts "2" before "10".
func natural(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		da, db := digits(a), digits(b)
		if da > 0 && db > 0 {
			x, y := strings.TrimLeft(a[:da], "0"), strings.TrimLeft(b[:db], "0")
			if len(x) != len(y) {
				return len(x) < len(y)
			}
			if x != y {
				return x < y
			}
			a, b = a[da:], b[db:]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func digits(s string) int {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return i
}

var reToken = regexp.MustCompile(`\{(\w+)\}`)
var reGap = regexp.MustCompile(`\s+-(\s+-)+\s+`)
var reReserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com\d|lpt\d)(\.|$)`)

// safe drops characters Windows doesn't allow in names.
func safe(s string) string {
	s = regexp.MustCompile(`\s*:\s+`).ReplaceAllString(s, " - ")
	s = strings.NewReplacer(":", "-", "/", "-", "\\", "-", "|", "-", `"`, "'", "<", "", ">", "", "?", "", "*", "").Replace(s)
	s = strings.Map(func(r rune) rune {
		if r < 32 {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(reSpace.ReplaceAllString(s, " "))
}

// fill turns a naming pattern into a relative path.
func fill(pattern string, v map[string]string) string {
	s := reToken.ReplaceAllStringFunc(pattern, func(t string) string { return safe(v[t[1:len(t)-1]]) })
	var parts []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == '/' || r == '\\' }) {
		p = strings.NewReplacer("()", "", "[]", "").Replace(p)
		p = reGap.ReplaceAllString(p, " - ") // where a value was missing between dashes
		p = strings.TrimRight(strings.TrimSpace(reSpace.ReplaceAllString(safe(p), " ")), " .-")
		p = strings.TrimLeft(p, " -")
		if p == "" || p == ".." {
			continue
		}
		if reReserved.MatchString(p) {
			p = "_" + p
		}
		if r := []rune(p); len(r) > 200 {
			p = strings.TrimSpace(string(r[:200]))
		}
		parts = append(parts, p)
	}
	return filepath.Join(parts...)
}

type Row struct {
	Item
	NewName string `json:"newName"` // typed by hand
	Fixed   []int  `json:"fixed"`   // season and episode picked by hand
}

type PlanRequest struct {
	Keep     map[string]string    `json:"keep"`  // of two copies wanting one name, the one to keep
	Lift     bool                 `json:"lift"`  // take episodes out of folders of their own
	Shelf    string               `json:"shelf"` // how season folders are named, for one that has to be made
	Rows     []Row                `json:"rows"`
	Picks    map[string]Candidate `json:"picks"`
	Mode     string               `json:"mode"`
	Library  string               `json:"library"`
	Show     string               `json:"show"`
	Movie    string               `json:"movie"`
	Music    string               `json:"music"`
	Saved    bool                 `json:"saved"`    // only use what FileBot saved in the files
	MovieDir string               `json:"movieDir"` // how a movie's own folder is named, empty to leave them
	kinds    map[string]string    // and what each is for
	roots    []string             // the media folders, to put episodes in their show's folder
	showDir  string               // how a show's own folder is named
	sets     map[string]Set       // filled in for each show, if not nil
}

type Planned struct {
	Path   string `json:"path"`
	To     string `json:"to"`
	Rel    string `json:"rel"`
	Status string `json:"status"` // ready, doubt, same, clash, missing, unknown
	Note   string `json:"note"`

	Is     string `json:"is"`             // the episode it was matched to, such as S04E09
	Guess  bool   `json:"guess"`          // named from the file itself, as no site had it
	Season int    `json:"season"`         // -1 if there is none
	With   []Move `json:"with,omitempty"` // its .nfo and .txt files
	Moved  bool   `json:"moved"`          // numbered by its title instead of the number in its name

	Rival string `json:"rival,omitempty"` // another copy that wants this name
	Pair  string `json:"pair,omitempty"`  // the name they both want
	Aside bool   `json:"aside,omitempty"` // it's the copy that isn't kept
	First []Move `json:"first,omitempty"` // the other copy's move, if it isn't on the list
	Filed bool   `json:"filed,omitempty"` // it goes into its show's folder from outside it
	freed bool   // the name is taken now, but won't be by then
}

// ownNumbers names an episode by the season, episode and title already in its filename.
func ownNumbers(it Item, c Candidate) map[string]string {
	var eps []Episode
	for _, n := range it.Eps {
		eps = append(eps, Episode{Season: it.Season, Number: n})
	}
	v := values(it, c, eps)
	v["t"] = it.Title
	return v
}

// picked is the episode chosen by hand, if there is one.
func picked(r Row, all []Episode) []Episode {
	if len(r.Fixed) == 2 {
		for _, e := range all {
			if e.Season == r.Fixed[0] && e.Number == r.Fixed[1] {
				return []Episode{e}
			}
		}
	}
	return nil
}

// placeAll works out the episode for every file of one show, and which episodes are
// certainly taken, with the name of the file that has each.
func placeAll(rows []Row, group string, c Candidate, all []Episode) (map[string]Placed, map[string]string) {
	x := indexTitles(c.Name, all)
	at, taken := map[string]Placed{}, map[string]string{}
	var items []Item
	for _, r := range rows {
		if r.Group == group {
			items = append(items, r.Item)
		}
	}
	items = counted(items, all)
	n := -1
	for _, r := range rows {
		if r.Group != group {
			continue
		}
		n++
		p := x.place(items[n], all)
		if e := picked(r, all); e != nil {
			p = Placed{Eps: e, Moved: true, Why: "Picked by you"}
		}
		at[r.Path] = p
		if p.Doubt == "" && (r.Title != "" || len(r.Fixed) == 2) {
			for _, e := range p.Eps {
				taken[code([]Episode{e})] = r.Name
			}
		}
	}
	fillGaps(rows, group, all, at, taken)
	return at, taken
}

func values(it Item, c Candidate, eps []Episode) map[string]string {
	v := map[string]string{"n": it.Show, "y": ""}
	if c.Name != "" {
		v["n"] = c.Name
	}
	if y := max(c.Year, 0); y > 0 {
		v["y"] = fmt.Sprint(y)
	} else if it.Year > 0 {
		v["y"] = fmt.Sprint(it.Year)
	}
	// "The Office (2005)" already carries its year.
	if v["y"] != "" {
		v["n"] = strings.TrimSuffix(v["n"], " ("+v["y"]+")")
	}
	if len(eps) == 0 {
		return v
	}
	s, var1 := eps[0].Season, []string{}
	run := len(eps) > 2 // three or more in a row are written as the first and last
	for i, e := range eps {
		run = run && e.Season == s && e.Number == eps[0].Number+i
	}
	code := fmt.Sprintf("S%02dE%02d", s, eps[0].Number)
	x := fmt.Sprintf("%dx%02d", s, eps[0].Number)
	for i, e := range eps {
		if i > 0 && (!run || i == len(eps)-1) {
			code += fmt.Sprintf("-E%02d", e.Number)
			x += fmt.Sprintf("-%02d", e.Number)
		}
		var1 = append(var1, e.Title)
	}
	v["s"], v["s00"] = fmt.Sprint(s), fmt.Sprintf("%02d", s)
	v["e"], v["e00"] = fmt.Sprint(eps[0].Number), fmt.Sprintf("%02d", eps[0].Number)
	v["s00e00"], v["sxe"], v["date"] = code, x, eps[0].Date
	v["t"] = strings.Join(var1, " & ")
	if len(eps) > 3 && it.Title != "" { // a dozen titles don't fit in a filename
		v["t"] = it.Title
	}
	return v
}

func plan(ctx context.Context, q PlanRequest) ([]Planned, error) {
	out, _, err := planAll(ctx, q)
	return out, err
}

// planAll also gives the movie folders that need a new name.
func planAll(ctx context.Context, q PlanRequest) ([]Planned, []Folder, error) {
	out := make([]Planned, len(q.Rows))
	guides := map[string][]Episode{}
	byName := map[string]map[string][]Episode{} // for YouTube playlists: group, then file
	shelf := shelves{style: q.Shelf}
	away := newFiler(q.roots, q.showDir, &shelf, q.Rows)
	away.kinds = q.kinds
	mv := movieFolders{style: q.MovieDir, own: map[string]bool{}, ren: map[string]string{}, away: map[string]string{}, in: map[string][]os.DirEntry{}}
	if q.MovieDir != "" && q.Mode != "folders" {
		mv.readAhead(q.Rows)
	}
	quality := map[string]string{}
	if strings.Contains(q.Movie, "{quality}") {
		quality = movieQualities(ctx, q.Rows)
	}
	placed, taken := map[string]map[string]Placed{}, map[string]map[string]string{}
	tagged := q.Rows
	q.Rows = dropTags(q.Rows)
	called := map[string]string{} // one spelling for each show no site has
	for i, r := range q.Rows {
		if called[r.Group] == "" {
			called[r.Group] = r.Show
		}
		if q.Picks[r.Group].Source == "youtube" { // its titles are all there is to go by
			q.Rows[i].Title = tagged[i].Title
		}
	}
	for i, r := range q.Rows {
		p := &out[i]
		p.Path, p.Season = r.Path, r.Season
		c, picked := q.Picks[r.Group]
		var v map[string]string
		pattern, calm, sent := q.Show, "", ""
		here := r.Dir
		if q.Lift && q.Mode != "folders" {
			here = cmp.Or(lifted(r.Item), r.Dir)
		}
		switch {
		case r.NewName != "":
			p.To = filepath.Join(here, fill("{x}", map[string]string{"x": r.NewName})+r.Ext)
			if s := parse(r.NewName+r.Ext, nil).Season; s >= 0 {
				p.Season = s
			}
		case r.Kind == "music":
			if r.Track == nil || r.Track.Title == "" {
				p.Status, p.Note = "missing", "No song title in its tags"
				if r.Track != nil && r.Track.Problem != "" {
					p.Note = r.Track.Problem
				}
				continue
			}
			v, pattern = musicValues(*r.Track), q.Music
		case r.Known != nil && r.Known.Kind == "show":
			v = values(r.Item, Candidate{Name: r.Known.Name, Year: r.Known.Year}, r.Known.Eps)
		case r.Known != nil:
			v, pattern = values(r.Item, Candidate{Name: r.Known.Name, Year: r.Known.Year}, nil), q.Movie
		case r.Kind == "show" && !picked:
			r.Show = called[r.Group]
			v, p.Guess = guess(r.Item), true
			if q.Saved {
				calm = "FileBot saved nothing in this file, so this is a best guess from its name"
			}
		case r.Kind == "show":
			id := fmt.Sprint(c.Source, c.ID)
			if guides[id] == nil {
				eps, err := episodes(ctx, c)
				if err != nil {
					return nil, nil, err
				}
				guides[id] = eps
			}
			if c.Source == "youtube" {
				if byName[r.Group] == nil {
					var items []Item
					for _, x := range q.Rows {
						if x.Group == r.Group {
							items = append(items, x.Item)
						}
					}
					byName[r.Group] = matchTitles(c.Name, items, guides[id])
				}
				eps := byName[r.Group][r.Path]
				if eps == nil {
					p.Status, p.Note = "missing", "No video with this title in the season playlists"
					continue
				}
				v = values(r.Item, c, eps)
				break
			}
			if placed[r.Group] == nil {
				placed[r.Group], taken[r.Group] = placeAll(q.Rows, r.Group, c, guides[id])
				if q.sets != nil {
					have := map[[2]int]bool{}
					for _, at := range placed[r.Group] {
						for _, e := range at.Eps {
							have[[2]int{e.Season, e.Number}] = true
						}
					}
					q.sets[r.Group] = setOf(have, guides[id])
				}
			}
			at := placed[r.Group][r.Path]
			unlisted := "Not in the " + c.Name + " episode list"
			switch {
			case at.Eps == nil && (r.Season < 0 || len(r.Eps) == 0):
				p.Status, p.Note = "missing", unlisted
				continue
			case at.Eps == nil && at.Long:
				v, p.Guess = ownNumbers(r.Item, c), true
				p.Note = "Its number counts from the start of the show, and the " + c.Name + " list stops before that"
			case at.Eps == nil && r.Title == "":
				v, p.Guess = ownNumbers(r.Item, c), true
				calm = "Best guess from the file's name, since the " + c.Name + " list doesn't have this episode"
			case at.Eps == nil:
				v, calm = ownNumbers(r.Item, c), "Best guess from the file's name, since the "+c.Name+" list doesn't have this episode"
				p.Guess = true
			case at.Doubt != "" && !at.Moved && taken[r.Group][code(at.Eps[:1])] != "":
				// Giving it the list's title would be wrong: that episode is a different file here.
				v = ownNumbers(r.Item, c)
				p.Note = cmp.Or(at.Why, "This list has no such title, and another of your files is "+code(at.Eps[:1]))
			case at.Doubt != "" && !at.Moved:
				// The site and the file disagree on the title, and the file's own can't be a wrong one.
				v, p.Guess = ownNumbers(r.Item, c), true
				calm = fmt.Sprintf("Best guess from the file's name. This list calls %s \u201c%s\u201d", code(at.Eps), values(r.Item, c, at.Eps)["t"])
			default:
				v, p.Note, p.Moved = values(r.Item, c, at.Eps), at.Doubt, at.Moved
				v["t"] = unstarred(v["t"], tagged[i].Title)
				p.Is = code(at.Eps)
				if n, ok := folderSeason(here, c.Name); q.Lift && ok && at.Moved && p.Note != "" && n == at.Eps[0].Season && taken[r.Group][p.Is] == "" {
					// Its title is in the season of the folder it's in, so only its number is off.
					p.Note, calm = "", "Its title and its folder both say "+p.Is
				}
				if at.Moved && at.Doubt == "" {
					calm = cmp.Or(at.Why, "Numbered by its title, since this list has it as "+code(at.Eps))
				}
			}
		case r.Kind == "movie":
			v, pattern = values(r.Item, c, nil), q.Movie
			if !picked {
				p.Guess, calm = true, "Best guess from the file's name"
			}
		case r.Kind == "extra":
			p.Status = "extra"
			continue
		default:
			p.Status, p.Note = "unknown", "Couldn't tell what this is. Type the name you want."
			if r.Season >= 0 {
				p.Note = "An extra or half episode that no list covers, so it keeps its name"
			}
			continue
		}
		if v != nil {
			if r.Kind == "show" {
				keepCount(tagged[i].Item, v)
			}
			if v["s"] != "" {
				p.Season = atoi(v["s"])
			}
			root := here
			if pattern == q.Movie && v["s"] == "" && (r.Kind == "movie" || r.Known != nil && r.Known.Kind == "movie") {
				v["quality"] = quality[r.Path]
				want := ""
				if len(q.roots) > 0 {
					want = fill(cmp.Or(q.MovieDir, "{n} ({y})"), v)
				}
				if to, own := away.movie(&mv, r, c, picked, want); q.Mode != "folders" && to != "" {
					if own != "" {
						mv.away[own] = to
					} else {
						root, sent = to, to
					}
				} else if q.Mode != "folders" && q.MovieDir != "" {
					root = mv.place(r, movieName(r, c), v)
				}
			}
			if q.Mode == "folders" {
				root = q.Library
				if !filepath.IsAbs(root) {
					return nil, nil, errors.New("Choose the library folder to sort into")
				}
			} else if i := strings.LastIndexAny(pattern, `/\`); i >= 0 {
				pattern = pattern[i+1:]
			}
			name := fill(pattern, v)
			if name == "" {
				return nil, nil, errors.New("The naming pattern gives an empty name")
			}
			p.To = filepath.Join(root, name+r.Ext)
		}
		filed := ""
		if q.Mode != "folders" && r.Kind == "show" && r.NewName == "" {
			name, year, sure := cmp.Or(c.Name, r.Show), cmp.Or(c.Year, r.Year), picked
			if r.Known != nil {
				name, year, sure = r.Known.Name, r.Known.Year, true
			}
			if filed = away.place(q.Rows, r, here, name, year, p.Season, sure); filed != "" {
				p.To, p.Filed = filepath.Join(filed, filepath.Base(p.To)), true
			}
		}
		shelved := ""
		if n, ok := folderSeason(here, cmp.Or(c.Name, r.Show)); q.Lift && q.Mode != "folders" && r.Kind == "show" && ok && p.Season > 0 && n != p.Season {
			shelved = shelf.find(here, p.Season)
			p.To = filepath.Join(shelved, filepath.Base(p.To))
			if p.Guess && p.Note == "" {
				p.Note = fmt.Sprintf("Its name says season %d but it's in the season %d folder, and no list settles it", p.Season, n)
			}
		}
		p.Rel = filepath.Base(p.To)
		if r.Kind == "movie" && filepath.Dir(p.To) != r.Dir && r.NewName == "" {
			p.Rel = filepath.Join(filepath.Base(filepath.Dir(p.To)), p.Rel) // it gets a folder
		}
		if filed != "" {
			p.Rel = filepath.Join(filedIn(filed), p.Rel)
		}
		if sent != "" {
			p.Filed = true
			p.Rel = filepath.Join(filepath.Base(filepath.Dir(sent)), p.Rel)
			if p.Note == "" {
				calm = "A movie, so it moves to " + filepath.Base(filepath.Dir(sent))
			}
		}
		if q.Mode == "folders" && r.NewName == "" {
			p.Rel, _ = filepath.Rel(q.Library, p.To)
		}
		p.Status = "ready"
		if p.Note != "" {
			p.Status = "doubt" // shown, but only renamed if ticked by hand
		}
		if p.Note == "" {
			p.Note = calm // worth knowing, but not a reason to hold it back
		}
		if filed != "" {
			move := "Moves into " + filedIn(filed)
			if from := away.root(here); from != "" && !inside(filed, from) {
				move += " in " + filepath.Base(away.root(filed))
			}
			if p.Note != "" {
				move = p.Note + ". " + move
			}
			p.Note = move
		} else if here != r.Dir || shelved != "" {
			move := "Moves into " + filepath.Base(cmp.Or(shelved, here))
			if shelved != "" {
				move = fmt.Sprintf("Moves from %s to %s", filepath.Base(here), filepath.Base(shelved))
			}
			if here != r.Dir {
				move += ", and its old folder goes away"
			}
			if p.Note != "" {
				move = p.Note + ". " + move
			}
			p.Note = move
		}
		if p.To == r.Path {
			p.Status, p.Note, p.Guess = "same", "", false
		}
	}
	pairUp(q, out)
	bringAlong(q, out)
	checkClashes(out)
	return out, mv.renames(), nil
}

// checkClashes lists each target folder once, instead of asking the drive about every file.
func checkClashes(ps []Planned) {
	want, dirs := map[string]int{}, map[string]map[string]bool{}
	for _, p := range ps {
		if p.To != "" {
			want[strings.ToLower(p.To)]++
			dirs[filepath.Dir(p.To)] = nil
		}
	}
	var mu sync.Mutex
	var names []string
	for d := range dirs {
		names = append(names, d)
	}
	step := steps("Checking for names already in use", len(names))
	each(len(names), 16, func(i int) {
		defer step()
		m := map[string]bool{}
		if l, err := os.ReadDir(names[i]); err == nil {
			for _, e := range l {
				m[strings.ToLower(e.Name())] = true
			}
		}
		mu.Lock()
		dirs[names[i]] = m
		mu.Unlock()
	})
	for i := range ps {
		p := &ps[i]
		if p.To == "" {
			continue
		}
		low := strings.ToLower(p.To)
		if want[low] > 1 {
			p.Status, p.Note = "clash", "Two of your files would get this name"
		} else if !p.freed && (p.Status == "ready" || p.Status == "doubt") && low != strings.ToLower(p.Path) && dirs[filepath.Dir(p.To)][strings.ToLower(filepath.Base(p.To))] {
			p.Status, p.Note = "clash", "A file with this name is already there"
		}
	}
}

func each(n, par int, f func(int)) {
	var wg sync.WaitGroup
	var next int64 = -1
	for w := 0; w < min(par, n); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(atomic.AddInt64(&next, 1))
				if i >= n {
					return
				}
				f(i)
			}
		}()
	}
	wg.Wait()
}

type Move struct {
	From   string   `json:"from"`
	To     string   `json:"to"`
	Error  string   `json:"error,omitempty"`
	Aside  bool     `json:"aside,omitempty"` // a copy that isn't kept, moved out of the way first
	back   bool     // it's being undone
	Across bool     `json:"across,omitempty"` // a folder that went to another media folder
	Names  []string `json:"names,omitempty"`  // what moved up, for a folder that went into the one around it
	Filed  bool     `json:"filed,omitempty"`  // went into its show's folder, so the one it came in can go
	Show   string   `json:"show,omitempty"`   // the show or folder it was in, only filled in for History
}

type Batch struct {
	ID      string   `json:"id"`
	When    string   `json:"when"`
	Millis  int64    `json:"ms"`
	Moves   []Move   `json:"moves"`
	Gone    []Gone   `json:"gone,omitempty"`    // episode folders removed after their files moved up
	Folders []Move   `json:"folders,omitempty"` // season folders renamed after the files
	Dirs    []string `json:"dirs"`              // folders this batch created
	Undone  bool     `json:"undone"`
}

// moveAll moves files side by side and never replaces an existing file.
func moveAll(moves []Move, progress func(int)) (dirs []string) {
	var mu sync.Mutex
	made := map[string]bool{}
	var done int64
	each(len(moves), workers, func(i int) {
		m := &moves[i]
		mu.Lock()
		if d := filepath.Dir(m.To); d != filepath.Dir(m.From) && !made[d] {
			made[d] = true
			for p := d; ; p = filepath.Dir(p) {
				if _, err := os.Stat(p); err == nil || p == filepath.Dir(p) {
					break
				}
				dirs = append(dirs, p)
			}
			os.MkdirAll(d, 0o755)
		}
		mu.Unlock()
		nowOn(m.To)
		if err := moveFile(m.From, m.To); err != nil {
			m.Error = plain(err)
		}
		progress(int(atomic.AddInt64(&done, 1)))
	})
	return
}

func moveFile(from, to string) error {
	if !filepath.IsAbs(from) || !filepath.IsAbs(to) {
		return errors.New("not a full path")
	}
	err := renameNoReplace(from, to)
	if errors.Is(err, errDevice) {
		return copyAcross(from, to)
	}
	return err
}

// copyAcross moves between drives: copy, check the size, then remove the original.
func copyAcross(from, to string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	fi, err := src.Stat()
	if err != nil {
		return err
	}
	part := to + ".spool-part"
	dst, err := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	n, err := io.CopyBuffer(struct{ io.Writer }{dst}, struct{ io.Reader }{src}, make([]byte, 4<<20))
	if err == nil {
		err = dst.Sync()
	}
	if e := dst.Close(); err == nil {
		err = e
	}
	if err == nil && n != fi.Size() {
		err = errors.New("the copy came out a different size")
	}
	if err == nil {
		os.Chtimes(part, fi.ModTime(), fi.ModTime())
		err = renameNoReplace(part, to)
	}
	if err != nil {
		os.Remove(part)
		return err
	}
	src.Close()
	return os.Remove(from)
}

func historyDir() string { return filepath.Join(dataDir, "history") }

func runBatch(moves, folders []Move, progress func(done, total int)) (Batch, error) {
	start := time.Now()
	k := asideFirst(moves)
	b := Batch{ID: start.Format("20060102-150405.000"), When: start.Format(time.RFC3339), Moves: moves, Folders: folders}
	// Written first, so a crash halfway still leaves a record to undo from.
	if err := writeJSON(filepath.Join(historyDir(), b.ID+".json"), b); err != nil {
		return b, fmt.Errorf("couldn't write the undo history, so nothing was renamed: %w", err)
	}
	total, done := len(moves)+len(folders), len(moves)
	b.Dirs = moveAll(moves[:k], func(n int) { progress(n, total) })
	b.Dirs = append(b.Dirs, moveAll(moves[k:], func(n int) { progress(k+n, total) })...)
	b.Gone = clearLifted(b.ID, moves)
	moveFolders(folders, func() { done++; progress(done, total) })
	keepUp(folders)
	b.Millis = time.Since(start).Milliseconds()
	return b, writeJSON(filepath.Join(historyDir(), b.ID+".json"), b)
}

func loadBatch(id string) (Batch, error) {
	var b Batch
	if !regexp.MustCompile(`^[\d.-]+$`).MatchString(id) {
		return b, errors.New("unknown batch")
	}
	raw, err := os.ReadFile(filepath.Join(historyDir(), id+".json"))
	if err == nil {
		err = json.Unmarshal(raw, &b)
	}
	for i := range b.Moves { // 0.9.17 didn't write it down, but always used this folder
		if m := &b.Moves[i]; filepath.Base(filepath.Dir(filepath.Dir(m.To))) == asideName {
			m.Aside = true
		}
	}
	return b, err
}

// PutBack is what an undo did.
type PutBack struct {
	Moves   []Move `json:"moves"`
	Folders []Move `json:"folders"`
}

// undo puts a rename back. With only, just the shows in those folders, and the rest of it
// can still be undone later.
func undo(id string, only []string, progress func(done, total int)) (PutBack, error) {
	in := func(p string) bool { return only == nil || slices.Contains(only, showDir(p)) }
	out := PutBack{Moves: []Move{}, Folders: []Move{}}
	b, err := loadBatch(id)
	if err != nil {
		return out, err
	}
	if b.Undone {
		return out, errors.New("That batch was already undone")
	}
	file := filepath.Join(historyDir(), b.ID+".json")
	later := laterFolders(id)
	// Folders first, so the files are back where the record says they were.
	for i := len(b.Folders) - 1; i >= 0; i-- {
		f := &b.Folders[i]
		if f.Error != "" || only != nil && !slices.Contains(only, folderShow(f.From)) {
			continue
		}
		m := []Move{{From: nowAt(f.To, later), To: f.From, Names: f.Names, Across: f.Across, back: true}}
		if filepath.Dir(f.To) == filepath.Dir(f.From) { // the folder around it may have changed since
			m[0].To = filepath.Join(filepath.Dir(m[0].From), filepath.Base(f.From))
		}
		moveFolders(m, func() {})
		if m[0].Error != "" {
			writeJSON(file, b)
			keepUp(out.Folders)
			return out, fmt.Errorf("Couldn't put back the folder %s: %s. Its files weren't changed.", filepath.Base(f.From), m[0].Error)
		}
		f.Error = "undone"
		out.Folders = append(out.Folders, m[0])
		renamedSince(id, m[0])
	}
	keepUp(out.Folders)
	var idx []int
	for i, m := range b.Moves {
		if m.Error == "" && in(m.From) {
			out.Moves = append(out.Moves, Move{From: nowAt(m.To, later), To: nowAt(m.From, later), Aside: m.Aside})
			idx = append(idx, i)
		}
	}
	back, k := out.Moves, 0
	for k < len(back) && back[k].Aside {
		k++
	}
	moveAll(back[k:], func(n int) { progress(n, len(back)) }) // the copy that was kept gives up the name first
	moveAll(back[:k], func(n int) { progress(len(back)-k+n, len(back)) })
	for j, m := range back {
		if m.Error == "" {
			b.Moves[idx[j]].Error = "undone"
		}
	}
	for i := range b.Gone {
		if in(b.Gone[i].Dir) {
			b.Gone[i].restore(later)
		}
	}
	there := func(m Move) bool { return m.Error == "" }
	b.Undone = !slices.ContainsFunc(b.Moves, there) && !slices.ContainsFunc(b.Folders, there)
	// Only folders this batch made, and only if empty: Remove refuses otherwise.
	sort.Slice(b.Dirs, func(i, j int) bool { return len(b.Dirs[i]) > len(b.Dirs[j]) })
	for _, d := range b.Dirs {
		os.Remove(nowAt(d, later))
	}
	return out, writeJSON(file, b)
}

// undoAll undoes several batches, newest first, so files renamed more than once
// step back through each name in turn.
func undoAll(ids []string, only map[string][]string, progress func(done, total int)) (PutBack, error) {
	all := PutBack{Moves: []Move{}, Folders: []Move{}}
	ids = slices.Clone(ids)
	slices.SortFunc(ids, func(a, b string) int { return strings.Compare(b, a) })
	ids = slices.Compact(ids)
	total := 0
	for _, id := range ids {
		b, err := loadBatch(id)
		if err != nil {
			return all, err
		}
		for _, m := range b.Moves {
			if m.Error == "" && (only[id] == nil || slices.Contains(only[id], showDir(m.From))) {
				total++
			}
		}
	}
	before := 0
	for _, id := range ids {
		back, err := undo(id, only[id], func(n, _ int) { progress(before+n, total) })
		all.Moves, all.Folders = append(all.Moves, back.Moves...), append(all.Folders, back.Folders...)
		if err != nil {
			return all, err
		}
		before += len(back.Moves)
	}
	return all, nil
}

func history() []Batch {
	out := []Batch{}
	l, _ := os.ReadDir(historyDir())
	for i := len(l) - 1; i >= 0 && len(out) < 200; i-- {
		if id, ok := strings.CutSuffix(l[i].Name(), ".json"); ok {
			if b, err := loadBatch(id); err == nil && len(b.Moves)+len(b.Folders) > 0 {
				for i := range b.Moves {
					b.Moves[i].Show = showDir(b.Moves[i].From)
				}
				for i := range b.Folders {
					b.Folders[i].Show = folderShow(b.Folders[i].From)
				}
				out = append(out, b)
			}
		}
	}
	return out
}

// showDir is the show's own folder around a file or season folder, or just the folder a
// file was in if it wasn't part of a show's folders. History can be undone by these.
func showDir(p string) string {
	dir, top := p, ""
	for i := 0; i < 6 && filepath.Dir(dir) != dir; i++ {
		if ownSeason(dir) {
			top = filepath.Dir(dir)
		}
		dir = filepath.Dir(dir)
	}
	if top == "" {
		if top = filepath.Dir(p); reExtraDir.MatchString(filepath.Base(top)) || rePlexDir.MatchString(filepath.Base(top)) {
			top = filepath.Dir(top)
		}
	}
	if doubled(p) {
		top = p
	}
	if doubled(top) {
		top = filepath.Dir(top)
	}
	return top
}

// folderShow is showDir for a folder that was renamed: a season folder belongs to the show
// around it, and a show's or movie's own folder to itself.
func folderShow(dir string) string {
	if ownSeason(dir) || doubled(dir) {
		return showDir(dir)
	}
	return dir
}
