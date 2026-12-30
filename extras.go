package main

import (
	"path/filepath"
	"regexp"
	"strings"
)

// Extras are the trailers, clips and songs kept in folders inside a show's own folder.
// They belong to the show, and aren't episodes or shows themselves.

var (
	// Folders that hold nothing but extras, and ones that could also hold real episodes.
	reExtraDir = regexp.MustCompile(`(?i)behind[\s._-]*the[\s._-]*scenes|deleted[\s._-]*scenes?|gag[\s._-]*reels?|making[\s._-]*of|music[\s._-]*videos?|\b(?:trailers?|teasers?|promos?|featurettes?|interviews?|bloopers?|visuali[sz]ers?|soundtracks?|ost|bts|edits?)\b`)
	reMaybeDir = regexp.MustCompile(`(?i)^(?:extras?|bonus.*|music|songs?|scenes?|shorts?|clips?|others?|misc)$`)
	// The names Plex uses, for a movie's folder.
	rePlexDir = regexp.MustCompile(`(?i)^(?:behind the scenes|deleted scenes|featurettes|interviews|scenes|shorts|trailers|other|extras)$`)
)

// markExtras finds the extras among files from one scan. Home is set to the folder of the
// show or movie each one belongs to.
func markExtras(items []Item) {
	type spot struct{ seasons, episodes, movies bool }
	spots := map[string]*spot{}
	at := func(d string) *spot {
		if spots[d] == nil {
			spots[d] = &spot{}
		}
		return spots[d]
	}
	for _, it := range items {
		if it.Dir == "" || isSub(it.Name) {
			continue
		}
		at(it.Dir).movies = at(it.Dir).movies || it.Kind == "movie"
		if it.Kind == "show" && len(it.Eps) > 0 && !it.Loose && (nameIn(it.Show, filepath.Base(it.Dir)) || ownSeason(it.Dir)) {
			at(it.Dir).episodes = true
		}
		for _, d := range chain(it.Root, it.Dir) {
			if d != it.Root && ownSeason(d) {
				show := filepath.Dir(d)
				at(show).seasons = true
				// "Show/Show/Season 1": extras can sit beside the inner folder.
				if up := filepath.Dir(show); show != it.Root && sameName(filepath.Base(up), filepath.Base(show)) {
					at(up).seasons = true
				}
			}
		}
	}
	is := func(d string) spot { return *at(d) }
	for i := range items {
		it := &items[i]
		up := chain(it.Root, it.Dir) // nearest first
		// The show's folder is the nearest one with season folders in it. A short show may
		// have none, and then it's the outermost one with episodes in it.
		own := -1
		for j, d := range up {
			if is(d).seasons {
				own = j
				break
			}
		}
		if own < 0 {
			for j, d := range up {
				if is(d).episodes {
					own = j
				}
			}
		}
		if own < 0 {
			if j := movieHome(up, func(d string) bool { return is(d).movies }); j >= 0 && (it.Kind != "movie" || it.Year == 0 || reExtraDir.MatchString(filepath.Base(up[j-1]))) {
				it.extra(up[j])
			}
			continue
		}
		// An outer show can hold this one: "Show/Trailers/Season 1", or
		// "Show/S01/Featurettes" with folders called Scenes and Specials in it.
		for j, inside := 1, false; j < len(up); j++ {
			d := up[j-1]
			_, one := episodeDir(filepath.Base(d))
			inside = inside || !one && reExtraDir.MatchString(filepath.Base(d))
			if j > own && inside && is(up[j]).seasons {
				own = j
			}
		}
		if extraIn(*it, up[:own], func(d string) bool { return is(d).episodes }) {
			it.extra(up[own])
		}
	}
}

func (it *Item) extra(home string) {
	it.Kind, it.Group, it.Home, it.Season, it.Eps, it.Abs, it.Loose = "extra", "", home, -1, []int{}, 0, false
}

// extraIn decides about one file, from the folders between it and its show's folder.
func extraIn(it Item, below []string, episodes func(string) bool) bool {
	if it.Kind == "music" {
		return true
	}
	plain, sure, maybe := false, false, false
	for _, d := range below { // nearest first
		name := filepath.Base(d)
		if _, ok := episodeDir(name); ok {
			return false // a folder made for one episode
		}
		if ownSeason(d) {
			// A folder inside a season folder counts when the episodes sit beside it.
			plain = plain && episodes(d)
			continue
		}
		plain = true
		sure = sure || reExtraDir.MatchString(name)
		maybe = maybe || reMaybeDir.MatchString(name)
	}
	if !plain && !sure && !maybe {
		return false
	}
	bare := parse(it.Name, nil)
	top := ""
	if len(below) > 0 {
		top = filepath.Base(filepath.Dir(below[len(below)-1]))
	}
	if sure { // unless it's one of the show's specials, kept in there
		return !ownSeason(below[0]) || len(bare.Eps) == 0 || bare.Show == "" || !nameIn(bare.Show, top)
	}
	switch {
	case bare.Season >= 0 && len(bare.Eps) > 0 && (bare.Show == "" || nameIn(bare.Show, top)):
		return false // one of the show's own episodes, whatever its folder is called
	case maybe:
		return true // a movie in a show's Extras is one of its extras
	case isSub(it.Name), it.Kind == "movie" && it.Year > 0:
		return false
	}
	return true
}

// movieHome finds the movie folder around a folder of extras.
func movieHome(up []string, movies func(string) bool) int {
	for j := 1; j < len(up); j++ {
		if rePlexDir.MatchString(filepath.Base(up[j-1])) && movies(up[j]) {
			return j
		}
	}
	return -1
}

// ownSeason spots a season folder kept in its show's folder, such as "S01" or
// "Season 1 (2008)". A download called "Other Show S02 1080p" isn't one.
func ownSeason(dir string) bool {
	name := filepath.Base(dir)
	if _, ok := seasonMark(name); !ok {
		return false
	}
	if reSpecial.MatchString(strings.TrimSpace(name)) {
		return true
	}
	m := reMark.FindStringIndex(name)
	return m != nil && strings.Trim(name[:m[0]], " ._-[(") == "" || nameIn(name, noYear(filepath.Base(filepath.Dir(dir))))
}

// nameIn tells whether one name is part of the other.
func nameIn(a, b string) bool {
	a, b = norm(a), norm(b)
	if len(a) > len(b) {
		a, b = b, a
	}
	return len(a) > 1 && strings.Contains(b, a)
}

// chain lists a file's folders up to the one that was added, nearest first.
func chain(root, dir string) []string {
	out := []string{}
	for d := dir; ; d = filepath.Dir(d) {
		out = append(out, d)
		if d == root || d == filepath.Dir(d) || len(out) > 12 {
			return out
		}
	}
}
