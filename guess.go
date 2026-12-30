package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Best guesses: when no site has a match, a file is named from what its own name says.

var (
	reNoTitle = regexp.MustCompile(`^(?:episode |chapter )?\d*$`)
	reCounted = regexp.MustCompile(`(?i)^(?:episode|chapter) (\d+)$`)
	small     = set("a an and as at but by for from in nor of on or the to vs with")
	capitals  = set("ii iii iv vi vii viii ix uk tv fbi cia csi ncis nyc dc bbc ufo")
)

// nice gives "survivor" and "the_big_one" their capitals. A name that has any is left alone.
func nice(s string) string {
	if strings.ContainsFunc(s, unicode.IsUpper) {
		return s
	}
	ws := strings.Fields(s)
	for i, w := range ws {
		switch {
		case capitals[w]:
			ws[i] = strings.ToUpper(w)
		case small[w] && i > 0 && i < len(ws)-1:
		default:
			start := true
			ws[i] = strings.Map(func(r rune) rune {
				up := start && unicode.IsLetter(r)
				start = r == '-' || start && !unicode.IsLetter(r) && !unicode.IsDigit(r)
				if up {
					return unicode.ToUpper(r)
				}
				return r
			}, w)
		}
	}
	return strings.Join(ws, " ")
}

// dropTags clears titles that aren't titles: "Episode 5", "WEB", or something repeated on
// three or more episodes of a season, such as the name of whoever made the files.
func dropTags(rows []Row) []Row {
	key := func(r Row) string { return fmt.Sprint(r.Group, " ", r.Season, " ", words(r.Title)) }
	eps := map[string]map[int]bool{}
	for _, r := range rows {
		if r.Title != "" && len(r.Eps) > 0 && r.Season >= 0 {
			if eps[key(r)] == nil {
				eps[key(r)] = map[int]bool{}
			}
			eps[key(r)][r.Eps[0]] = true
		}
	}
	out := append([]Row{}, rows...)
	for i, r := range out {
		if w := words(r.Title); r.Kind == "show" && (reNoTitle.MatchString(w) || w == "web" || len(eps[key(r)]) > 2) {
			out[i].Title = ""
		}
	}
	return out
}

// keepCount keeps a title like "Episode 100" when it isn't the file's own number, since
// it's the only thing that says which episode a special is.
func keepCount(it Item, v map[string]string) {
	if m := reCounted.FindStringSubmatch(it.Title); m != nil && v["t"] == "" && len(it.Eps) > 0 && !slices.Contains(it.Eps, atoi(m[1])) {
		v["t"] = it.Title
	}
}

// guess names an episode entirely from its filename.
func guess(it Item) map[string]string {
	v := ownNumbers(it, Candidate{})
	if len(it.Eps) == 0 { // a daily show goes by date, and some anime by one long count
		n := it.Date
		if n == "" {
			n = fmt.Sprintf("%02d", it.Abs)
		}
		v["s00e00"], v["sxe"], v["date"] = n, n, it.Date
	}
	return v
}

// unstarred uses the file's own title when a list only hides a letter of it, as in "D*mn".
// Windows doesn't allow the star in a name, so the letter would just be gone.
func unstarred(list, own string) string {
	if !strings.Contains(list, "*") || own == "" {
		return list
	}
	var b strings.Builder
	for _, part := range strings.SplitAfter(list, "*") {
		b.WriteString(regexp.QuoteMeta(norm(part)))
		if strings.HasSuffix(part, "*") {
			b.WriteString(`\pL`)
		}
	}
	if ok, _ := regexp.MatchString("^"+b.String()+"$", norm(own)); ok {
		return own
	}
	return list
}
