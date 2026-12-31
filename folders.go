package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Season folders: "S07. Survivor Pearl Islands" becomes "S07", going by the
// episodes inside. Only folders that already say they're one season are touched.

type SeasonFile struct {
	Dir    string `json:"dir"`
	Show   string `json:"show"`
	Season int    `json:"season"`
	Year   int    `json:"year"`
	Sure   bool   `json:"sure"` // a site has the show, and the file says which episode it is
}

type Folder struct {
	From string `json:"from"`
	To   string `json:"to"`
	Note string `json:"note"` // why it's left alone

	Across bool `json:"across,omitempty"` // it moves to another media folder
}

var (
	reMark = regexp.MustCompile(`(?i)\b(?:season|series|s)[\s.-]*(\d{1,4})\b`)
	reMore = regexp.MustCompile(`(?i)^\s*(?:-|–|to|&|and|,|\+)\s*(?:season|s)?\s*\d{1,3}\b`)
)

// seasonMark reads the one season a folder's name gives. "S01-S21" gives none.
func seasonMark(name string) (int, bool) {
	if reSE.MatchString(name) || reWords.MatchString(name) || reX.MatchString(name) {
		return 0, false // one episode, not a season
	}
	name = strings.ReplaceAll(name, "_", " ")
	if reSpecial.MatchString(strings.TrimSpace(name)) {
		return 0, true
	}
	ms := reMark.FindAllStringSubmatchIndex(name, -1)
	if len(ms) == 0 {
		return 0, false
	}
	n := atoi(name[ms[0][2]:ms[0][3]])
	for _, m := range ms {
		if atoi(name[m[2]:m[3]]) != n || reMore.MatchString(name[m[1]:]) {
			return 0, false
		}
	}
	return n, true
}

// planFolders works out new names for season folders, then for the shows' own folders.
func planFolders(files []SeasonFile, style, showStyle string) []Folder {
	out := []Folder{}
	if style != "" { // empty leaves season folders as they are
		out = planSeasons(files, style)
	}
	// Outer folders come last, so what's inside has its name by then.
	nested := planNested(files, out)
	return append(append(out, nested...), planShows(files, showStyle, out, nested)...)
}

func planSeasons(files []SeasonFile, style string) []Folder {
	seasons, show := map[string]map[int]bool{}, map[string]string{}
	for _, f := range files {
		if seasons[f.Dir] == nil {
			seasons[f.Dir] = map[int]bool{}
		}
		if f.Season > 0 { // a special can sit in the season it aired with
			seasons[f.Dir][f.Season] = true
		}
		show[f.Dir] = f.Show
	}
	out, want := []Folder{}, map[string]int{}
	for dir, in := range seasons {
		name, up := filepath.Base(dir), filepath.Dir(dir)
		mark, ok := seasonMark(name)
		if !ok || up == dir {
			continue
		}
		f := Folder{From: dir}
		if len(in) > 1 {
			f.Note = "Has episodes from seasons " + seasonsIn(in) + ", so it's left alone"
			out = append(out, f)
			continue
		}
		n := 0
		for s := range in {
			n = s
		}
		if len(in) == 0 && (mark != 0 || reSpecial.MatchString(strings.TrimSpace(name))) {
			continue
		}
		to := fill(style, map[string]string{"s": fmt.Sprint(n), "s00": fmt.Sprintf("%02d", n)})
		if to == "" || to == name {
			continue
		}
		f.To = filepath.Join(up, to)
		if s := norm(show[dir]); s != "" && strings.Contains(norm(name), s) && !strings.Contains(norm(filepath.Base(up)), s) {
			f.To, f.Note = "", fmt.Sprintf("It isn't inside a %s folder, so \u201c%s\u201d alone wouldn't say which show it is", show[dir], to)
		} else if _, err := os.Stat(f.To); err == nil && !strings.EqualFold(f.To, dir) {
			f.To, f.Note = "", fmt.Sprintf("There's already a folder called %s", to)
		} else {
			want[strings.ToLower(f.To)]++
		}
		out = append(out, f)
	}
	for i := range out {
		if f := &out[i]; want[strings.ToLower(f.To)] > 1 {
			f.Note = fmt.Sprintf("Two of your folders would be called %s", filepath.Base(f.To))
			f.To = ""
		}
	}
	sort.Slice(out, func(i, j int) bool { return natural(out[i].From, out[j].From) })
	return out
}

// moveFolders renames folders one at a time, once the files inside have their names.
func moveFolders(fs []Move, step func()) {
	for i := range fs {
		f := &fs[i]
		nowOn(f.To)
		err := errors.New("not a folder next to the old one")
		switch {
		case !filepath.IsAbs(f.From) || !filepath.IsAbs(f.To):
		case f.Across:
			err = moveAcross(f.From, f.To, f.back)
		case filepath.Dir(f.From) == filepath.Dir(f.To):
			err = renameDir(f.From, f.To)
		case f.To == filepath.Dir(f.From):
			err = moveUp(f)
		case f.From == filepath.Dir(f.To):
			err = moveDown(f)
		}
		if err != nil {
			f.Error = plain(err)
			if errors.Is(err, os.ErrPermission) || strings.Contains(f.Error, "in use by another program") {
				f.Error = "something is using this folder. Close any window or video that has it open, then try again"
			}
		}
		step()
	}
}

// nowAt gives where a path is now, after these folders were renamed.
func nowAt(p string, fs []Move) string {
	for _, f := range fs {
		if f.Error == "" && f.From == filepath.Dir(f.To) { // back down into the inner folder
			for _, n := range f.Names {
				if old := filepath.Join(f.From, n); len(p) >= len(old) && strings.EqualFold(p[:len(old)], old) && (len(p) == len(old) || os.IsPathSeparator(p[len(old)])) {
					p = filepath.Join(f.To, n) + p[len(old):]
					break
				}
			}
			continue
		}
		if n := len(f.From); f.Error == "" && len(p) >= n && strings.EqualFold(p[:n], f.From) && (len(p) == n || os.IsPathSeparator(p[n])) {
			p = f.To + p[n:]
		}
	}
	return p
}

// laterFolders lists folder renames made after a batch, oldest first, so its files
// can still be found when it's undone by itself.
func laterFolders(id string) (out []Move) {
	l, _ := os.ReadDir(historyDir())
	for _, e := range l {
		if x, ok := strings.CutSuffix(e.Name(), ".json"); ok && x > id {
			if b, err := loadBatch(x); err == nil {
				for _, f := range b.Folders {
					if f.Error == "" {
						out = append(out, f)
					}
				}
			}
		}
	}
	return out
}

// keepUp points Spool's own settings at folders that were just renamed.
func keepUp(fs []Move) {
	if len(fs) == 0 {
		return
	}
	editSettings(func(s *Settings) {
		m := make([]string, len(s.MediaFolders))
		for i, p := range s.MediaFolders {
			m[i] = nowAt(p, fs)
		}
		s.Dupes = nowAt(s.Dupes, fs)
		s.MediaFolders, s.LastFolder, s.Library, s.YTFolder = m, nowAt(s.LastFolder, fs), nowAt(s.Library, fs), nowAt(s.YTFolder, fs)
	})
}
