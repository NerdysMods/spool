package main

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
)

// Fit says how well one show from one site suits a set of files.
type Fit struct {
	Candidate
	Total int `json:"total"`
	Found int `json:"found"` // files whose episode is in the list
	Agree int `json:"agree"` // files whose own title is in the list
	Moved int `json:"moved"` // of those, how many have another number there
	Named int `json:"named"` // files that have a title
	Doubt int `json:"doubt"` // files whose own title says otherwise
	whole int // files, if every season they're from is complete
	home  int // files already in the right season's folder
}

// compare puts the better fit first. When two lists have the same files, the one they
// make a complete set of wins, then the one whose seasons match your folders.
func (f Fit) compare(g Fit) int {
	return cmp.Or(g.score()-f.score(), g.whole-f.whole, g.home-f.home)
}

func (f Fit) score() int { return f.Found + 2*f.Agree - f.Moved - 3*f.Doubt }

type Match struct {
	List     []Candidate `json:"list"`
	Best     int         `json:"best"` // place in List, or -1
	Fits     []Fit       `json:"fits"` // the best show from each site, best site first
	Problems []string    `json:"problems"`
}

func isClose(name string, c Candidate) bool {
	n, _ := splitCountry(name)
	return max(alike(words(name), words(c.Name)), alike(words(n), words(c.Name))) >= 0.6
}

// matchShow asks every site in use for the show, then compares each episode list
// with the files themselves and picks the one that fits best.
func matchShow(ctx context.Context, name string, year int, items []Item) (Match, error) {
	src := sources()
	if len(src) > 1 {
		// AniDB only lists anime and dislikes extra questions, so it's asked only about likely anime.
		src = slices.DeleteFunc(src, func(s string) bool { return s == "anidb" })
		if animeLike(items) && strings.TrimSpace(settings().AniDBClient) != "" {
			src = append([]string{"anidb"}, src...)
		}
	}
	lists := make([][]Candidate, len(src))
	errs := make([]error, len(src))
	fits := make([][]Fit, len(src))
	var wg sync.WaitGroup
	for i, s := range src {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if lists[i], errs[i] = searchShows(ctx, s, name, year); errs[i] != nil {
				return
			}
			tried := 0
			for j := range lists[i] {
				c := &lists[i][j]
				if c.Close = c.known || isClose(name, *c); !c.Close || tried == 3 {
					continue
				}
				tried++
				eps, err := episodes(ctx, *c)
				if err != nil {
					errs[i] = err
					return
				}
				fits[i] = append(fits[i], fit(*c, eps, items))
			}
		}()
	}
	wg.Wait()
	m := Match{List: []Candidate{}, Best: -1, Fits: []Fit{}, Problems: []string{}}
	failed := 0
	for i := range src {
		if errs[i] != nil {
			failed++
			m.Problems = append(m.Problems, errs[i].Error())
		}
		m.List = append(m.List, lists[i]...)
		// Within a site, a later result has to fit better to win.
		if len(fits[i]) > 0 {
			best := fits[i][0]
			for _, f := range fits[i][1:] {
				if f.compare(best) < 0 {
					best = f
				}
			}
			m.Fits = append(m.Fits, best)
		}
	}
	saved := settings().ShowLinks[norm(name)]
	if failed == len(src) && saved == "" {
		return m, errors.New(m.Problems[0])
	}
	slices.SortStableFunc(m.Fits, Fit.compare)
	if len(m.Fits) > 0 {
		m.Best = slices.IndexFunc(m.List, func(c Candidate) bool { return c.Source == m.Fits[0].Source && c.ID == m.Fits[0].ID })
	}
	// A show you've tied to its YouTube playlists goes by those.
	if saved != "" && sources()[0] != "filebot" {
		c := ytCandidate(name, saved)
		eps, err := episodes(ctx, c)
		if err != nil {
			m.Problems = append(m.Problems, "YouTube playlists: "+err.Error())
		} else if n := len(matchTitles(name, items, eps)); n > 0 {
			m.List = append([]Candidate{c}, m.List...)
			m.Fits = append([]Fit{{Candidate: c, Total: len(items), Found: n}}, m.Fits...)
			m.Best = 0
		}
	}
	return m, nil
}

func fit(c Candidate, eps []Episode, items []Item) Fit {
	f := Fit{Candidate: c, Total: len(items)}
	x, have := indexTitles(c.Name, eps), map[[2]int]bool{}
	for _, it := range counted(items, eps) {
		if it.Title != "" {
			f.Named++
		}
		p := x.place(it, eps)
		if p.Eps == nil {
			continue
		}
		f.Found++
		for _, e := range p.Eps {
			have[[2]int{e.Season, e.Number}] = true
		}
		if it.Season == p.Eps[0].Season {
			f.home++
		}
		if it.Title == "" {
			continue
		}
		if p.Doubt != "" {
			f.Doubt++
			continue
		}
		f.Agree++
		if p.Moved {
			f.Moved++
		}
	}
	f.whole = setOf(have, eps).whole
	return f
}
