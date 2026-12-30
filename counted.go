package main

import "slices"

// Some shows are numbered straight through: "Show - 019" in the Season 2 folder is the
// 19th episode of the show, not of the season. counted spots that from the files around
// it, and gives those files their place in the whole show.
func counted(items []Item, all []Episode) []Item {
	if !countsOn(items, all) {
		return items
	}
	out := slices.Clone(items)
	for i := range out {
		if it := &out[i]; it.Loose && it.Season > 0 && len(it.Eps) == 1 {
			it.Abs = it.Eps[0]
		}
	}
	return out
}

func countsOn(items []Item, all []Episode) bool {
	lo, hi, seasons := map[int]int{}, map[int]int{}, []int{}
	for _, it := range items {
		if !it.Loose || it.Season < 1 || len(it.Eps) != 1 {
			continue
		}
		n := it.Eps[0]
		if hi[it.Season] == 0 {
			lo[it.Season] = n
			seasons = append(seasons, it.Season)
		}
		lo[it.Season], hi[it.Season] = min(lo[it.Season], n), max(hi[it.Season], n)
	}
	slices.Sort(seasons)
	if len(seasons) == 0 || seasons[len(seasons)-1] == 1 {
		return false
	}
	first, listed, order := map[int]int{}, map[[2]int]bool{}, []Episode{}
	for _, e := range all {
		if e.Season > 0 && e.Number > 0 {
			if first[e.Season] == 0 || e.Number < first[e.Season] {
				first[e.Season] = e.Number
			}
			listed[[2]int{e.Season, e.Number}] = true
			order = append(order, e)
		}
	}
	runs, fits := false, true
	for i, s := range seasons {
		if i > 0 && lo[s] <= hi[seasons[i-1]] || s > 1 && lo[s] == 1 {
			return false // the numbers start over
		}
		if s > 1 && first[s] == lo[s] {
			return false // the list numbers them this way too
		}
		if i > 0 && s == seasons[i-1]+1 && lo[s] == hi[seasons[i-1]]+1 {
			runs = true // one season picks up right where the last one stopped
		}
		if s > 1 && (lo[s] > len(order) || order[lo[s]-1].Season != s) {
			fits = false
		}
	}
	if runs {
		return true
	}
	// With a gap, or only one season to go by, the list has to back it up.
	return fits && slices.ContainsFunc(items, func(it Item) bool {
		return it.Loose && it.Season > 1 && len(it.Eps) == 1 && !listed[[2]int{it.Season, it.Eps[0]}]
	})
}

// nth gives the show's nth episode, counting through every season but the specials.
func nth(all []Episode, n int) string {
	for _, e := range all {
		if e.Season > 0 && e.Number > 0 {
			if n--; n == 0 {
				return code([]Episode{e})
			}
		}
	}
	return ""
}
