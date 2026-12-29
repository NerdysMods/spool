package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Episodes in the wrong season's folder go to the right one: "Cops/s36/Cops - S37E19"
// belongs in "Cops/s37", whatever that folder is called.

type shelves struct {
	style string
	dirs  map[string][]string // the season folders in each show folder
}

// folderSeason is the season of the folder a file is in, if that's a season folder of
// this show. Without the show's name above it, its neighbors could be another show's.
func folderSeason(dir, show string) (int, bool) {
	n, ok := seasonMark(filepath.Base(dir))
	s := norm(show)
	return n, ok && s != "" && strings.Contains(norm(filepath.Base(filepath.Dir(dir))), s)
}

// find is where a season's episodes go, next to the folder they're in now.
func (s *shelves) find(dir string, season int) string {
	up := filepath.Dir(dir)
	if s.dirs == nil {
		s.dirs = map[string][]string{}
	}
	if _, ok := s.dirs[up]; !ok {
		s.dirs[up] = []string{}
		l, _ := os.ReadDir(up)
		for _, e := range l {
			if e.IsDir() {
				s.dirs[up] = append(s.dirs[up], e.Name())
			}
		}
	}
	want, first := fill(s.style, map[string]string{"s": fmt.Sprint(season), "s00": fmt.Sprintf("%02d", season)}), ""
	for _, name := range s.dirs[up] {
		if n, ok := seasonMark(name); ok && n == season {
			if strings.EqualFold(name, want) {
				return filepath.Join(up, name)
			}
			if first == "" {
				first = name
			}
		}
	}
	if first == "" {
		first = want
	}
	if first == "" {
		return dir
	}
	return filepath.Join(up, first)
}

func seasonsIn(in map[int]bool) string {
	var out []string
	for n := 1; n < 10000 && len(out) < len(in); n++ {
		if in[n] {
			out = append(out, fmt.Sprint(n))
		}
	}
	if len(out) < 2 {
		return strings.Join(out, "")
	}
	return strings.Join(out[:len(out)-1], ", ") + " and " + out[len(out)-1]
}
