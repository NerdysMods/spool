package main

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Files that belong to an episode take its new name and go where it goes: captions
// called just "English.srt" or kept in a Subs folder, and .nfo and .txt files.

var (
	reSubs    = regexp.MustCompile(`(?i)^(?:subs?|subtitles?|captions?)$`)
	reNotWord = regexp.MustCompile(`[^\pL]+`)
	along     = set("nfo txt")
	spoke     = map[string]string{"english": "en", "spanish": "es", "french": "fr", "german": "de", "italian": "it", "portuguese": "pt", "dutch": "nl", "swedish": "sv", "norwegian": "no", "danish": "da", "finnish": "fi", "polish": "pl", "russian": "ru", "japanese": "ja", "korean": "ko", "chinese": "zh", "arabic": "ar", "hebrew": "he", "hindi": "hi", "turkish": "tr", "czech": "cs", "greek": "el", "hungarian": "hu", "romanian": "ro", "ukrainian": "uk", "vietnamese": "vi", "thai": "th", "indonesian": "id", "lithuanian": "lt", "latvian": "lv", "estonian": "et", "bulgarian": "bg", "croatian": "hr", "serbian": "sr", "slovak": "sk", "slovenian": "sl", "icelandic": "is", "malay": "ms", "persian": "fa", "tamil": "ta", "telugu": "te", "catalan": "ca"}
)

func isSub(name string) bool {
	return subExt[strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))]
}

func isVideo(name string) bool {
	return videoExt[strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))]
}

// episodeDir reads a folder made for one episode, such as "Survivor.S51E13.1080p".
func episodeDir(name string) (Item, bool) {
	it := parse(name+".mkv", nil)
	return it, it.Kind == "show" && it.Season >= 0 && len(it.Eps) > 0
}

// caption gives a caption with no number of its own the episode of the folder it's in.
func caption(it Item, dirs []string) Item {
	if !isSub(it.Name) || it.Kind == "show" && len(it.Eps) > 0 || len(dirs) == 0 {
		return it
	}
	d := dirs[0]
	if reSubs.MatchString(d) && len(dirs) > 1 {
		d = dirs[1]
	}
	ep, ok := episodeDir(d)
	if !ok {
		return it
	}
	base, ext := splitExt(it.Name)
	if strings.Count(ext, ".") == 1 { // no language read yet
		ext = spokenIn(base, "") + ext
	}
	ep.Name, ep.Ext, ep.Title = it.Name, ext, ""
	return ep
}

// spokenIn reads the language of a caption called "2_English" or "eng", leaving out the
// words of its movie's title. It gives what goes before ".srt", such as ".en.sdh".
func spokenIn(base, title string) string {
	lang, more := "", ""
	var words []string
	skip := strings.Fields(strings.ToLower(tidy(title)))
	for _, w := range reNotWord.Split(strings.ToLower(base), -1) {
		if w != "" && !slices.Contains(skip, w) {
			words = append(words, w)
		}
	}
	for _, w := range words {
		switch {
		case w == "sdh" || w == "cc" || w == "forced":
			more = "." + w
		case spoke[w] != "":
			lang = "." + spoke[w]
		}
	}
	words = slices.DeleteFunc(words, func(w string) bool { return "."+w == more })
	if lang == "" && len(words) == 1 && (langs[words[0]] || moreLangs[words[0]]) {
		lang = "." + words[0]
	}
	return lang + more
}

// movieCaptions gives a movie every caption in its folder or its Subs folder, whatever
// they're called, as long as it's the only movie there.
func movieCaptions(items []Item) {
	video, many := map[string]int{}, map[string]bool{}
	for i, it := range items {
		if it.Kind == "extra" || !isVideo(it.Name) {
			continue
		}
		_, two := video[it.Dir]
		video[it.Dir], many[it.Dir] = i, two || it.Kind != "movie"
		if it.Root == it.Path && !two { // added by itself, so look at what else is there
			n := 0
			l, _ := os.ReadDir(it.Dir)
			for _, e := range l {
				if !e.IsDir() && isVideo(e.Name()) && !reSample.MatchString(e.Name()) {
					n++
				}
			}
			many[it.Dir] = many[it.Dir] || n > 1
		}
	}
	for i := range items {
		it := &items[i]
		if !isSub(it.Name) || it.Kind == "extra" || it.Kind == "show" {
			continue
		}
		dir := it.Dir
		for _, d := range []string{dir, filepath.Dir(dir)} {
			if reSubs.MatchString(filepath.Base(d)) {
				dir = filepath.Dir(d)
			}
		}
		v, ok := video[dir]
		if !ok || many[dir] {
			continue
		}
		m := items[v]
		same := it.Kind == "movie" && norm(it.Show) == norm(m.Show)
		if it.Kind == "movie" && !same && it.Year > 0 && !alikeMovie(filepath.Base(dir), m.Show) {
			continue // another movie's, loose in a shared folder
		}
		if base, ext := splitExt(it.Name); !same && strings.Count(ext, ".") == 1 {
			it.Ext = spokenIn(base, m.Show) + ext
		}
		it.Kind, it.Show, it.Year, it.Group, it.Season, it.Of = "movie", m.Show, m.Year, m.Group, -1, m.Path
	}
}

// home is the outermost folder made for a file's episode. Downloads often come with
// one inside another of the same name, or a Subs folder inside that.
func home(dir string) string {
	top, first := "", Item{}
	for d, i := dir, 0; i < 5; d, i = filepath.Dir(d), i+1 {
		ep, ok := episodeDir(filepath.Base(d))
		if !ok && !reSubs.MatchString(filepath.Base(d)) || ok && top != "" && (ep.Season != first.Season || ep.Eps[0] != first.Eps[0]) {
			break
		}
		if ok {
			top, first = d, ep
		}
	}
	if top != "" {
		return top
	}
	if reSubs.MatchString(filepath.Base(dir)) {
		return filepath.Dir(dir)
	}
	return dir
}

// upTo lists a folder and the ones around it, as far as top.
func upTo(dir, top string) []string {
	out := []string{dir}
	for d := dir; d != top && len(out) < 5; {
		d = filepath.Dir(d)
		out = append(out, d)
	}
	return out
}

// bringAlong names captions after their video, then adds the .nfo and .txt files.
func bringAlong(q PlanRequest, out []Planned) {
	key := func(r Row) string {
		if r.Kind == "movie" {
			return "movie|" + strings.ToLower(cmp.Or(r.Of, r.Path))
		}
		return strings.ToLower(fmt.Sprint(home(r.Dir), "|", r.Group, r.Season, r.Eps, r.Part))
	}
	video, inDir := map[string][]int{}, map[string]int{}
	for i, r := range q.Rows {
		if isVideo(r.Name) {
			inDir[home(r.Dir)]++
			if r.Kind == "show" && len(r.Eps) > 0 || r.Kind == "movie" {
				video[key(r)] = append(video[key(r)], i)
			}
		}
	}
	used := map[string]bool{}
	for i, r := range q.Rows {
		if !isSub(r.Name) && out[i].To != "" {
			used[strings.ToLower(out[i].To)] = true
		}
	}
	free := func(stem, mid, ext string) string {
		for n := 1; n < 20; n++ {
			to := stem + mid + ext
			if n > 1 {
				to = fmt.Sprintf("%s%s.%d%s", stem, mid, n, ext)
			}
			if !used[strings.ToLower(to)] {
				return to
			}
		}
		return ""
	}
	var subs, rest []int // the ones already named right go first, so they keep their names
	for i, r := range q.Rows {
		if v := video[key(r)]; isSub(r.Name) && len(v) == 1 && strings.TrimSuffix(out[v[0]].To, q.Rows[v[0]].Ext)+r.Ext == r.Path {
			subs = append(subs, i)
		} else {
			rest = append(rest, i)
		}
	}
	for _, i := range append(subs, rest...) {
		r := q.Rows[i]
		v := video[key(r)]
		if !isSub(r.Name) || r.Of == "" && (r.Kind != "show" || len(r.Eps) == 0) || r.NewName != "" || len(v) != 1 || out[v[0]].To == "" {
			continue
		}
		from, p := out[v[0]], &out[i]
		stem := strings.TrimSuffix(from.To, q.Rows[v[0]].Ext)
		if q.Mode != "folders" && !q.Lift && r.Of == "" && !from.Filed {
			stem = filepath.Join(r.Dir, filepath.Base(stem))
		}
		to := free(stem, "", r.Ext)
		if to == "" {
			continue
		}
		used[strings.ToLower(to)] = true
		p.To, p.Rel, p.Season, p.Is, p.Guess, p.Moved = to, filepath.Base(to), from.Season, from.Is, false, false
		if q.Mode == "folders" {
			p.Rel, _ = filepath.Rel(q.Library, to)
		}
		p.Status, p.Note = "ready", "Goes with its episode"
		if r.Of != "" {
			p.Note = "Goes with its movie"
			switch at := filepath.Dir(to); {
			case q.Mode == "folders" || at == r.Dir:
			case at == filepath.Dir(r.Of):
				p.Note = "Moves out of " + filepath.Base(r.Dir) + ", next to its movie"
			default:
				p.Rel = filepath.Join(filepath.Base(at), p.Rel)
			}
		}
		if p.Filed = from.Filed; p.Filed && r.Of == "" {
			p.Rel = filepath.Join(filedIn(filepath.Dir(to)), p.Rel)
		}
		if from.Status == "doubt" {
			p.Status, p.Note = "doubt", from.Note
		}
		p.Aside = from.Aside
		if to == r.Path {
			p.Status, p.Note = "same", ""
		}
	}

	lists := map[string][]string{}
	var dirs []string
	for i, r := range q.Rows {
		if p := out[i]; !isVideo(r.Name) || p.To == "" || p.Status == "same" {
			continue
		}
		for _, d := range upTo(r.Dir, home(r.Dir)) {
			if lists[d] == nil {
				lists[d] = []string{}
				dirs = append(dirs, d)
			}
		}
	}
	var mu sync.Mutex
	step := steps("Looking for captions and notes", len(dirs))
	each(len(dirs), 16, func(i int) {
		defer step()
		var names []string
		l, _ := os.ReadDir(dirs[i])
		for _, e := range l {
			if e.Type().IsRegular() && along[strings.ToLower(strings.TrimPrefix(filepath.Ext(e.Name()), "."))] {
				names = append(names, filepath.Join(dirs[i], e.Name()))
			}
		}
		mu.Lock()
		lists[dirs[i]] = names
		mu.Unlock()
	})
	for i, r := range q.Rows {
		p := &out[i]
		if !isVideo(r.Name) || p.To == "" || p.Status == "same" {
			continue
		}
		stem := strings.TrimSuffix(p.To, r.Ext)
		_, own := episodeDir(filepath.Base(home(r.Dir)))
		own = own && inDir[home(r.Dir)] == 1
		var near []string
		for _, d := range upTo(r.Dir, home(r.Dir)) {
			near = append(near, lists[d]...)
		}
		for _, from := range near {
			ext := filepath.Ext(from)
			was := strings.TrimSuffix(filepath.Base(from), ext)
			if !own && !strings.EqualFold(was, strings.TrimSuffix(r.Name, filepath.Ext(r.Name))) {
				continue
			}
			to := stem + strings.ToLower(ext)
			if used[strings.ToLower(to)] {
				to = free(stem, "."+was, strings.ToLower(ext))
			}
			if to == "" || to == from || exists(to) && !strings.EqualFold(to, from) {
				continue
			}
			used[strings.ToLower(to)] = true
			p.With = append(p.With, Move{From: from, To: to})
		}
		if n := len(p.With); n > 0 {
			s := filepath.Base(p.With[0].From) + " goes along"
			if n > 1 {
				s = fmt.Sprintf("%s and %d more go along", filepath.Base(p.With[0].From), n-1)
			}
			if p.Note != "" {
				s = p.Note + ". " + s
			}
			p.Note = s
		}
	}
}
