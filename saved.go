package main

import (
	"encoding/json"
	"strings"
	"sync"
)

// Known is what FileBot wrote into a file's hidden attributes when it renamed it.
type Known struct {
	Kind   string    `json:"kind"` // show or movie
	Name   string    `json:"name"`
	Year   int       `json:"year"`
	Eps    []Episode `json:"eps"`
	Before string    `json:"-"`
}

type savedObject struct {
	Type       string `json:"@type"`
	Name       string
	Year       int
	SeriesName string
	Season     *int
	Episode    *int
	Special    *int
	Title      string
	SeriesInfo struct {
		StartDate struct{ Year int }
	}
	Episodes []savedObject
}

func readKnown(raw []byte) *Known {
	var o savedObject
	if json.Unmarshal(raw, &o) != nil {
		return nil
	}
	kind := o.Type[strings.LastIndex(o.Type, ".")+1:]
	if kind == "Movie" || kind == "MoviePart" {
		if o.Name == "" {
			return nil
		}
		return &Known{Kind: "movie", Name: o.Name, Year: o.Year, Eps: []Episode{}}
	}
	list := o.Episodes
	if len(list) == 0 {
		list = []savedObject{o}
	}
	k := &Known{Kind: "show", Eps: []Episode{}}
	for _, e := range list {
		ep := Episode{Season: 1, Title: e.Title}
		switch {
		case e.Special != nil:
			ep.Season, ep.Number = 0, *e.Special
		case e.Episode != nil:
			ep.Number = *e.Episode
			if e.Season != nil {
				ep.Season = *e.Season
			}
		default:
			return nil
		}
		k.Name, k.Eps = e.SeriesName, append(k.Eps, ep)
		if y := e.SeriesInfo.StartDate.Year; y > 0 {
			k.Year = y
		}
	}
	if k.Name == "" {
		return nil
	}
	return k
}

func savedInfo(paths []string, progress func(int, int)) map[string]*Known {
	out, done := map[string]*Known{}, 0
	var mu sync.Mutex
	each(len(paths), 12, func(i int) {
		var k *Known
		if b, err := readAttr(paths[i], "net.filebot.metadata"); err == nil {
			k = readKnown(b)
		}
		mu.Lock()
		out[paths[i]] = k
		done++
		progress(done, len(paths))
		mu.Unlock()
	})
	return out
}
