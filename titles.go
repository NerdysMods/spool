package main

import (
	"fmt"
	"regexp"
	"strings"
)

var states = func() map[string]string {
	m := map[string]string{}
	for _, p := range strings.Split("alabama al,alaska ak,arizona az,arkansas ar,california ca,colorado co,connecticut ct,delaware de,florida fl,georgia ga,hawaii hi,idaho id,illinois il,indiana in,iowa ia,kansas ks,kentucky ky,louisiana la,maine me,maryland md,massachusetts ma,michigan mi,minnesota mn,mississippi ms,missouri mo,montana mt,nebraska ne,nevada nv,ohio oh,oklahoma ok,oregon or,pennsylvania pa,tennessee tn,texas tx,utah ut,vermont vt,virginia va,washington wa,wisconsin wi,wyoming wy", ",") {
		f := strings.Fields(p)
		m[f[0]] = f[1]
	}
	return m
}()

var reWord = regexp.MustCompile(`[\p{L}]+|\d+`)
var dull = set("the a an and of no part pt")

// words reduces a title to what matters when comparing two spellings of it.
func words(s string) string {
	var out []string
	s = strings.ToLower(strings.NewReplacer("'", "", "\u2019", "").Replace(s))
	for _, w := range reWord.FindAllString(s, -1) {
		if a := states[w]; a != "" {
			w = a
		}
		if !dull[w] {
			out = append(out, strings.TrimLeft(w, "0"))
		}
	}
	return strings.Join(out, " ")
}

// alike scores two titles from 0 to 1 by the letter pairs they share.
func alike(a, b string) float64 {
	if a == b {
		return 1
	}
	if len(a) < 2 || len(b) < 2 {
		return 0
	}
	pairs := map[string]int{}
	for i := 0; i+2 <= len(a); i++ {
		pairs[a[i:i+2]]++
	}
	hit := 0
	for i := 0; i+2 <= len(b); i++ {
		if pairs[b[i:i+2]] > 0 {
			pairs[b[i:i+2]]--
			hit++
		}
	}
	return 2 * float64(hit) / float64(len(a)+len(b)-2)
}

// numbers keeps only the numbers, which tell "Houston, TX 2" from "Houston, TX 3".
func numbers(s string) string {
	return strings.Join(regexp.MustCompile(`\d+`).FindAllString(s, -1), " ")
}

// titleDoubt explains why the title already in a filename doesn't fit the episode
// it was matched to. Empty means it fits, or the filename had no title.
func titleDoubt(old string, got, all []Episode) string {
	if old == "" || len(got) == 0 {
		return ""
	}
	var names []string
	for _, e := range got {
		names = append(names, e.Title)
	}
	have := words(old)
	fit := 0.0
	for _, n := range append(names, strings.Join(names, " ")) {
		w := words(n)
		s := alike(have, w)
		if numbers(have) != numbers(w) {
			s = min(s, 0.45)
		}
		fit = max(fit, s)
	}
	if fit >= 0.999 {
		return ""
	}
	for _, e := range all {
		if w := words(e.Title); w != "" && w == have {
			return fmt.Sprintf("The list has \u201c%s\u201d as S%02dE%02d, not this episode", old, e.Season, e.Number)
		}
	}
	if fit < 0.5 {
		return "The title in this name is different from the one in the list"
	}
	return ""
}
