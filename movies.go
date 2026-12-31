package main

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Movies get their quality in the name, and a folder each: "Show Boat (1951)" holds
// "Show Boat (1951) - 1080p.mkv".

var reQuality = regexp.MustCompile(`(?i)(?:^|[\s._\[(-])(2160p|1440p|1080[pi]|720p|576[pi]|480[pi]|4k|uhd)(?:[\s._\])-]|$)`)

// qualityIn reads "1080p" from a name.
func qualityIn(name string) string {
	m := reQuality.FindStringSubmatch(name)
	if m == nil {
		return ""
	}
	switch q := strings.ToLower(m[1]); q {
	case "4k", "uhd":
		return "2160p"
	default:
		return q
	}
}

// qualityOf goes by the picture's size. Wide movies have fewer lines than their quality
// says, so the width counts too.
func qualityOf(w, h int, lines bool) string {
	for _, s := range []struct {
		w, h int
		say  string
	}{{3200, 1800, "2160"}, {2300, 1300, "1440"}, {1700, 900, "1080"}, {1100, 650, "720"}, {0, 560, "576"}, {1, 1, "480"}} {
		if s.w > 0 && w >= s.w || h >= s.h {
			if lines {
				return s.say + "i"
			}
			return s.say + "p"
		}
	}
	return ""
}

// movieQualities gives each movie file its quality: from its name, then its own folder's
// name, then the video itself. Captions get their video's.
func movieQualities(ctx context.Context, rows []Row) map[string]string {
	out, ask := map[string]string{}, []int{}
	for i, r := range rows {
		if r.Kind != "movie" {
			continue
		}
		q := qualityIn(r.Name)
		if q == "" && alikeMovie(filepath.Base(r.Dir), r.Show) {
			q = qualityIn(filepath.Base(r.Dir))
		}
		if out[r.Path] = q; q == "" && isVideo(r.Name) {
			ask = append(ask, i)
		}
	}
	if len(ask) > 0 && exists(tool("ffprobe")) {
		got := make([]string, len(ask))
		step := steps("Checking video quality", len(ask))
		each(len(ask), workers, func(k int) {
			defer step()
			if v := look(ctx, rows[ask[k]].Path); v.Bad == "" {
				got[k] = qualityOf(v.Width, v.Height, v.Lines)
			}
		})
		for k, i := range ask {
			out[rows[i].Path] = got[k]
		}
	}
	videos := map[string][]string{}
	for _, r := range rows {
		if r.Kind == "movie" && isVideo(r.Name) {
			videos[r.Group] = append(videos[r.Group], out[r.Path])
		}
	}
	for _, r := range rows {
		if r.Kind == "movie" && isSub(r.Name) && out[r.Path] == "" && len(videos[r.Group]) == 1 {
			out[r.Path] = videos[r.Group][0]
		}
	}
	return out
}

// alikeMovie tells whether a folder is named for a movie: "Up", "Up (2009)" or
// "Up.2009.1080p.BluRay", but not "Pickup Trucks".
func alikeMovie(folder, movie string) bool {
	return movie != "" && (norm(folder) == norm(movie) || norm(parse(folder+".mkv", nil).Show) == norm(movie))
}

// movieFolders works out where movies go when each gets a folder.
type movieFolders struct {
	style string
	own   map[string]bool // folders that hold one movie and nothing else
	ren   map[string]string
	away  map[string]string        // folders that move to the movies library, and where to
	in    map[string][]os.DirEntry // what's in each folder, read once
}

func (m *movieFolders) list(dir string) []os.DirEntry {
	l, ok := m.in[dir]
	if !ok {
		l, _ = os.ReadDir(dir)
		m.in[dir] = l
	}
	return l
}

// readAhead reads the movies' folders many at a time, since a network drive is slow to
// answer each one.
func (m *movieFolders) readAhead(rows []Row) {
	var dirs []string
	seen := map[string]bool{}
	for _, r := range rows {
		if r.Kind == "movie" && !seen[r.Dir] {
			seen[r.Dir] = true
			dirs = append(dirs, r.Dir)
		}
	}
	got := make([][]os.DirEntry, len(dirs))
	step := steps("Checking movie folders", len(dirs))
	each(len(dirs), 16, func(i int) {
		got[i], _ = os.ReadDir(dirs[i])
		step()
	})
	for i, d := range dirs {
		m.in[d] = got[i]
	}
}

// place returns the folder for one movie file. A movie in a folder of its own stays there,
// and that folder gets the right name afterwards.
func (m *movieFolders) place(r Row, name string, v map[string]string) string {
	want := fill(m.style, v)
	if want == "" || strings.ContainsAny(want, `/\`) {
		return r.Dir
	}
	if isSub(r.Name) && reSubs.MatchString(filepath.Base(r.Dir)) {
		return r.Dir // captions kept in a Subs folder
	}
	for _, d := range []string{r.Dir, filepath.Dir(r.Dir)} {
		if !alikeMovie(filepath.Base(d), r.Show) && !alikeMovie(filepath.Base(d), name) && !strings.EqualFold(filepath.Base(d), want) {
			continue
		}
		if m.single(d, r, name) {
			if filepath.Base(d) != want {
				m.ren[d] = want
			}
			return r.Dir
		}
		if d == r.Dir && filepath.Base(d) == want {
			return r.Dir
		}
	}
	return filepath.Join(r.Dir, want)
}

// single checks on the drive that a folder holds just this movie.
func (m *movieFolders) single(dir string, r Row, name string) bool {
	if ok, seen := m.own[dir]; seen {
		return ok
	}
	other := func(n string) bool {
		if !isVideo(n) || reSample.MatchString(n) {
			return false
		}
		it := parse(n, []string{filepath.Base(dir)})
		return !alikeMovie(n[:len(n)-len(filepath.Ext(n))], r.Show) && norm(it.Show) != norm(r.Show) && norm(it.Show) != norm(name) || it.Year > 0 && r.Year > 0 && it.Year != r.Year
	}
	ok := filepath.Dir(dir) != dir
	for _, e := range m.list(dir) {
		if !e.IsDir() {
			ok = ok && !other(e.Name())
			continue
		}
		if rePlexDir.MatchString(e.Name()) || reExtraDir.MatchString(e.Name()) || reMaybeDir.MatchString(e.Name()) || reSubs.MatchString(e.Name()) {
			continue
		}
		for _, x := range m.list(filepath.Join(dir, e.Name())) {
			ok = ok && !(!x.IsDir() && other(x.Name()))
		}
	}
	m.own[dir] = ok
	return ok
}

// renames lists the movie folders that need their name fixed.
func (m *movieFolders) renames() []Folder {
	out, want := []Folder{}, map[string]int{}
	for d, to := range m.away {
		delete(m.ren, d)
		want[strings.ToLower(to)]++
		out = append(out, Folder{From: d, To: to, Across: true, Note: "A movie, so it moves to " + filepath.Base(filepath.Dir(to))})
	}
	for d, name := range m.ren {
		f := Folder{From: d, To: filepath.Join(filepath.Dir(d), name)}
		taken := slices.ContainsFunc(m.list(filepath.Dir(d)), func(e os.DirEntry) bool { return strings.EqualFold(e.Name(), name) })
		if taken && !strings.EqualFold(f.To, d) {
			f.To, f.Note = "", "There's already a folder called "+name
		} else {
			want[strings.ToLower(f.To)]++
		}
		out = append(out, f)
	}
	for i := range out {
		if f := &out[i]; f.To != "" && want[strings.ToLower(f.To)] > 1 {
			f.To, f.Note = "", "Two of your folders would be called "+filepath.Base(f.To)
		}
	}
	sort.Slice(out, func(i, j int) bool { return natural(out[i].From, out[j].From) })
	return out
}

// movieName is the name a movie was matched to, or the one read from its file.
func movieName(r Row, c Candidate) string { return cmp.Or(c.Name, r.Show) }
