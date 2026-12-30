package main

import (
	"fmt"
	"slices"
	"strings"
)

// When a file's number and title disagree, the title says which episode it is: people
// number specials and double episodes differently, but they rarely mix up the titles.

type titleIndex struct {
	show string
	eps  []Episode
	is   []string // each title, reduced to what matters
}

func indexTitles(show string, all []Episode) *titleIndex {
	x := &titleIndex{show: words(show)}
	for _, e := range all {
		if e.Number > 0 {
			x.eps = append(x.eps, e)
			x.is = append(x.is, x.bare(e.Title))
		}
	}
	return x
}

// bare drops the show's own name, so "Survivor Back from the Outback" is "Back from the Outback".
func (x *titleIndex) bare(title string) string {
	w := words(title)
	if s := strings.TrimPrefix(w, x.show+" "); x.show != "" && s != "" {
		return s
	}
	return w
}

// run is the title of n episodes in a row starting at i, or nothing if they aren't in a row.
func (x *titleIndex) run(i, n int) string {
	if i+n > len(x.eps) {
		return ""
	}
	for k := 1; k < n; k++ {
		if x.eps[i+k].Season != x.eps[i].Season || x.eps[i+k].Number != x.eps[i].Number+k {
			return ""
		}
	}
	return strings.Join(x.is[i:i+n], " ")
}

// find returns the episodes with this file's title, only if there's no doubt which they are.
func (x *titleIndex) find(it Item) []Episode {
	have, n := x.bare(it.Title), max(len(it.Eps), 1)
	if it.Season < 0 || len(have) < 3 || reNoTitle.MatchString(have) {
		return nil
	}
	var here, special, other []int
	best, next, at := 0.0, 0.0, -1
	for i, e := range x.eps {
		t := x.run(i, n)
		if t == "" {
			continue
		}
		switch {
		case t == have && e.Season == it.Season:
			here = append(here, i)
		case t == have && e.Season == 0:
			special = append(special, i)
		case t == have:
			other = append(other, i)
		case e.Season == it.Season && numbers(t) == numbers(have):
			if s := alike(t, have); s > best {
				best, next, at = s, best, i
			} else {
				next = max(next, s)
			}
		}
	}
	for _, l := range [][]int{here, special} {
		if len(l) > 0 {
			if len(l) > 1 {
				return nil
			}
			return x.eps[l[0] : l[0]+n]
		}
	}
	if best >= 0.85 && next < 0.7 { // the same title, spelled a little differently
		return x.eps[at : at+n]
	}
	if len(other) == 1 {
		return x.eps[other[0] : other[0]+n]
	}
	return nil
}

func code(eps []Episode) string {
	s := fmt.Sprintf("S%02dE%02d", eps[0].Season, eps[0].Number)
	for _, e := range eps[1:] {
		s += fmt.Sprintf("-E%02d", e.Number)
	}
	return s
}

// Placed is the episode a file is, and how sure that is.
type Placed struct {
	Eps   []Episode
	Moved bool   // numbered by its title, not by the number in its name
	Doubt string // why it might be wrong
	Why   string // how it was worked out, if not by number or title
	Long  bool   // its number counts from the start of the show
}

// place finds a file's episode by its number, or by its title when those disagree.
func (x *titleIndex) place(it Item, all []Episode) Placed {
	if it.Abs > 0 && len(it.Eps) > 0 {
		p := x.placeOne(it, all)
		if p.Eps == nil || p.Doubt != "" {
			it.Abs = 0
			if q := x.placeOne(it, all); q.Eps != nil && q.Doubt == "" && it.Title != "" {
				p = q // its title settles it
			}
		}
		p.Long = true
		return p
	}
	return x.placeOne(it, all)
}

func (x *titleIndex) placeOne(it Item, all []Episode) Placed {
	eps := find(it, all)
	doubt := titleDoubt(it.Title, eps, all)
	if eps != nil && doubt == "" {
		return Placed{Eps: eps}
	}
	t := x.find(it)
	if t == nil {
		return Placed{Eps: eps, Doubt: doubt}
	}
	p := Placed{Eps: t, Moved: true}
	if s := t[0].Season; s != it.Season && s != 0 {
		if n := it.Eps; it.Loose && len(n) == 1 && len(t) == 1 && nth(all, n[0]) == code(t) {
			// "048" in the season 3 folder, where the show's 48th episode has this very title.
			p.Why = fmt.Sprintf("Its title and its number, %d counting from the start of the show, both say %s", n[0], code(t))
		} else {
			p.Doubt = fmt.Sprintf("Its title is in another season of this list, as %s", code(t))
		}
	}
	return p
}

// fillGaps places files like "Episode 08b Recap", which people squeeze in between two
// episodes. If the list has one episode between the files on either side, that's the one.
func fillGaps(rows []Row, group string, all []Episode, at map[string]Placed, taken map[string]string) {
	sure := func(r Row) bool {
		p := at[r.Path]
		return (r.Title != "" || len(r.Fixed) == 2) && p.Eps != nil && p.Doubt == ""
	}
	var extra []Row
	for _, r := range rows {
		if r.Group == group && r.Part != "" && len(r.Eps) == 1 && !sure(r) {
			extra = append(extra, r)
		}
	}
	slices.SortStableFunc(extra, func(a, b Row) int { return strings.Compare(a.Part, b.Part) })
	done := map[string]Placed{} // so a subtitle goes with its video
	for _, r := range extra {
		key := fmt.Sprint(r.Season, " ", r.Eps[0], r.Part)
		if p, ok := done[key]; ok {
			at[r.Path] = p
			continue
		}
		var before, after *Episode
		for _, o := range rows {
			if o.Group != group || o.Season != r.Season || len(o.Eps) == 0 || !sure(o) {
				continue
			}
			eps := at[o.Path].Eps
			if last := eps[len(eps)-1]; o.Eps[len(o.Eps)-1] == r.Eps[0] && o.Part < r.Part && last.Season == r.Season && (before == nil || last.Number > before.Number) {
				before = &last
			}
			if first := eps[0]; o.Eps[0] == r.Eps[0]+1 && o.Part <= "a" && first.Season == r.Season {
				after = &first
			}
		}
		if before == nil {
			continue
		}
		p := at[r.Path] // if nothing fits below, this says why
		p.Why = fmt.Sprintf("Comes after \u201c%s\u201d, the last one this list has for season %d", before.Title, before.Season)
		for _, e := range all {
			if e.Season != before.Season || e.Number != before.Number+1 {
				continue
			}
			is := code([]Episode{e})
			if f := taken[is]; f != "" {
				p.Why = fmt.Sprintf("Can't be %s: this list has that as \u201c%s\u201d, which is your file \u201c%s\u201d", is, e.Title, f)
				break
			}
			p = Placed{Eps: []Episode{e}, Moved: true}
			if own := strings.Fields(r.Title); len(own) > 1 && titleDoubt(r.Title, p.Eps, all) != "" {
				p.Doubt = fmt.Sprintf("The number after \u201c%s\u201d is %s, but this list calls that \u201c%s\u201d", before.Title, is, e.Title)
			} else if after != nil && after.Number == e.Number+1 {
				p.Why = fmt.Sprintf("The only episode between your \u201c%s\u201d and \u201c%s\u201d", before.Title, after.Title)
				taken[is] = r.Name
			} else {
				p.Doubt = fmt.Sprintf("A guess: it follows \u201c%s\u201d, and none of your files is %s", before.Title, is)
			}
			break
		}
		at[r.Path], done[key] = p, p
	}
}
