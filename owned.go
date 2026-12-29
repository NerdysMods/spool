package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Owned says which videos are already in the media folders.
type Owned struct {
	Folders []string          `json:"folders"` // the show's folders that were checked
	Files   int               `json:"files"`
	Found   map[string]string `json:"found"` // video id: the file that has it
	Failed  []string          `json:"failed"`
	Numbers map[string][2]int `json:"numbers"` // video id: the season and episode in that file's name
}

var reExtra = regexp.MustCompile(`\s*(\{[^}]*\}|\[[^\]]*\])`)

// sameShow compares a folder name such as "SolarBalls (2022) {tvdb-420}" with a show's name.
func sameShow(folder, show string) bool {
	n, _ := nameYear(reExtra.ReplaceAllString(folder, ""))
	a, b := norm(n), norm(show)
	return a != "" && b != "" && (a == b || alike(a, b) >= 0.92)
}

// showFolders finds the show inside the media folders, up to two levels down,
// so both "TV/SolarBalls" and "Media/TV/SolarBalls" work.
func showFolders(roots []string, show string) (out, failed []string) {
	seen := map[string]bool{}
	add := func(p string) {
		if k := strings.ToLower(filepath.Clean(p)); !seen[k] {
			seen[k] = true
			out = append(out, p)
		}
	}
	dirs := func(p string) (list []string, err error) {
		l, err := os.ReadDir(p)
		for _, e := range l {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && !strings.HasPrefix(e.Name(), "$") && !strings.HasPrefix(e.Name(), "@") {
				list = append(list, filepath.Join(p, e.Name()))
			}
		}
		return
	}
	for _, r := range roots {
		if sameShow(filepath.Base(r), show) {
			add(r)
			continue
		}
		top, err := dirs(r)
		if err != nil {
			failed = append(failed, r+": "+plain(err))
			continue
		}
		hit := false
		for _, d := range top {
			if sameShow(filepath.Base(d), show) {
				add(d)
				hit = true
			}
		}
		if hit || len(top) > 40 { // a folder this full already holds the shows themselves
			continue
		}
		deep := make([][]string, len(top))
		each(len(top), 12, func(i int) { deep[i], _ = dirs(top[i]) })
		for _, l := range deep {
			for _, d := range l {
				if sameShow(filepath.Base(d), show) {
					add(d)
				}
			}
		}
	}
	return
}

// owned compares videos with the files in the show's folders: by the YouTube id in
// the filename, then by title, then by episode number for files without a title.
func owned(show string, vids []Video) Owned {
	s := settings()
	o := Owned{Folders: []string{}, Found: map[string]string{}, Failed: []string{}, Numbers: map[string][2]int{}}
	roots := slices.Clone(s.MediaFolders)
	if s.YTFolder != "" {
		roots = append(roots, s.YTFolder)
	}
	f, failed := showFolders(roots, show)
	o.Folders, o.Failed = append(o.Folders, f...), append(o.Failed, failed...)
	if len(f) == 0 {
		return o
	}
	items, _ := scan(f)
	number := map[string][2]int{}
	var eps []Episode
	var names []string
	titles, codes := map[string]bool{}, map[[2]int]string{}
	for _, it := range items {
		if !isMedia(it.Name) || subExt[strings.TrimPrefix(filepath.Ext(strings.ToLower(it.Name)), ".")] {
			continue
		}
		o.Files++
		if len(it.Eps) > 0 {
			number[it.Name] = [2]int{it.Season, it.Eps[0]}
		}
		for _, v := range vids {
			if strings.Contains(it.Name, "["+v.ID+"]") {
				o.Found[v.ID] = it.Name
			}
		}
		title := it.Title
		if it.Kind != "show" || len(it.Eps) == 0 {
			title = strings.TrimSuffix(it.Name, filepath.Ext(it.Name))
		}
		title = reExtra.ReplaceAllString(title, "")
		if title == "" {
			for _, e := range it.Eps {
				codes[[2]int{it.Season, e}] = it.Name
			}
			continue
		}
		if k := words(title); !titles[k] { // two copies of one episode count once
			titles[k] = true
			eps, names = append(eps, Episode{Season: 1, Number: len(names) + 1, Title: title}), append(names, it.Name)
		}
	}
	var rest []Video
	for _, v := range vids {
		if o.Found[v.ID] == "" {
			rest = append(rest, v)
		}
	}
	for id, at := range byTitle(show, rest, eps) {
		o.Found[id] = names[at[1]-1]
	}
	for _, v := range rest {
		if n := codes[[2]int{v.Season, v.Ep}]; v.Ep > 0 && n != "" && o.Found[v.ID] == "" {
			o.Found[v.ID] = n
		}
	}
	for id, name := range o.Found {
		if n, ok := number[name]; ok {
			o.Numbers[id] = n
		}
	}
	return o
}
