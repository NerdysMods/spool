package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var (
	tvdb     = env("SPOOL_TVDB", "https://api4.thetvdb.com/v4")
	tvdbMu   sync.Mutex
	tvdbTok  string
	tvdbUsed string // the key and PIN the token belongs to
)

// tvdbToken signs in once and reuses the token, which lasts a month.
func tvdbToken(ctx context.Context, fresh bool) (string, error) {
	s := settings()
	key, pin := strings.TrimSpace(s.TVDBKey), strings.TrimSpace(s.TVDBPin)
	tvdbMu.Lock()
	defer tvdbMu.Unlock()
	if tvdbTok != "" && tvdbUsed == key+"|"+pin && !fresh {
		return tvdbTok, nil
	}
	body := map[string]string{"apikey": key}
	if pin != "" {
		body["pin"] = pin
	}
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, "POST", tvdb+"/login", bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Spool/"+version)
	res, err := client.Do(req)
	if err != nil {
		return "", errors.New("couldn't reach TheTVDB")
	}
	defer res.Body.Close()
	var out struct{ Data struct{ Token string } }
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&out) != nil || out.Data.Token == "" {
		return "", errors.New("TheTVDB didn't accept the key in Settings")
	}
	tvdbTok, tvdbUsed = out.Data.Token, key+"|"+pin
	return tvdbTok, nil
}

func tvdbGet(ctx context.Context, path string, out any) error {
	tok, err := tvdbToken(ctx, false)
	if err != nil {
		return err
	}
	err = getJSON(ctx, tvdb+path, tok, out)
	if errors.Is(err, errKey) { // the token ran out
		if tok, err = tvdbToken(ctx, true); err == nil {
			err = getJSON(ctx, tvdb+path, tok, out)
		}
	}
	return err
}

var tvdbCountry = map[string]string{"usa": "US", "gbr": "GB", "aus": "AU", "nzl": "NZ", "can": "CA"}

func tvdbShows(ctx context.Context, name string, year int) ([]Candidate, error) {
	type result struct {
		ID           string `json:"tvdb_id"`
		Name         string
		Year         string
		Country      string
		Slug         string
		Aliases      []string
		Translations map[string]string
	}
	base, country := splitCountry(name)
	var found []result
	seen := map[string]bool{}
	for _, q := range []string{name, base} {
		var res struct{ Data []result }
		if q == base && base == name && len(found) > 0 {
			break
		}
		if err := tvdbGet(ctx, "/search?"+url.Values{"query": {q}, "type": {"series"}, "limit": {"15"}}.Encode(), &res); err != nil {
			return nil, err
		}
		for _, r := range res.Data {
			if !seen[r.ID] {
				seen[r.ID] = true
				found = append(found, r)
			}
		}
		if base == name {
			break
		}
	}
	out := []Candidate{}
	for i, r := range found {
		id := atoi(r.ID)
		if id == 0 {
			continue
		}
		c := Candidate{ID: id, Name: r.Name, Year: atoi(r.Year), Source: "tvdb", URL: "https://thetvdb.com/series/" + r.Slug, rank: -float64(i) / 10}
		if t := r.Translations["eng"]; t != "" {
			c.Name = t
		}
		if c.Country = tvdbCountry[r.Country]; c.Country == "" {
			c.Country = strings.ToUpper(r.Country)
		}
		// TheTVDB writes some names as "Survivor (AU)" or "The Office (2005)".
		if n, y := nameYear(c.Name); y > 0 {
			c.Name = n
			c.Year = y
		}
		same := norm(c.Name) == norm(name) || norm(c.Name) == norm(base)
		for _, a := range r.Aliases {
			same = same || norm(a) == norm(name)
		}
		if same {
			c.rank += 2
			c.known = true
		}
		if year > 0 && c.Year == year {
			c.rank += 3
		}
		if country != "" && c.Country == country {
			c.rank += 1.5
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].rank > out[j].rank })
	return out, nil
}

func tvdbEpisodes(ctx context.Context, id int) ([]Episode, error) {
	type ep struct {
		ID     int
		Season int `json:"seasonNumber"`
		Number int
		Name   string
		Aired  string
	}
	type page struct {
		Data struct {
			Episodes []ep
			Series   struct{ Episodes []ep }
		}
		Links *struct{ Next *string }
	}
	read := func(lang string) ([]Episode, error) {
		out, seen := []Episode{}, map[int]bool{}
		for n := 0; n < 60; n++ {
			var p page
			if err := tvdbGet(ctx, fmt.Sprintf("/series/%d/episodes/default%s?page=%d", id, lang, n), &p); err != nil {
				return nil, err
			}
			fresh := 0
			for _, e := range append(p.Data.Episodes, p.Data.Series.Episodes...) {
				if !seen[e.ID] {
					seen[e.ID] = true
					fresh++
					out = append(out, Episode{e.Season, e.Number, e.Name, e.Aired})
				}
			}
			if fresh == 0 || p.Links != nil && (p.Links.Next == nil || *p.Links.Next == "") {
				break
			}
		}
		return out, nil
	}
	out, err := read("/eng")
	if err != nil || len(out) == 0 {
		if out, err = read(""); err != nil {
			return nil, err
		}
	}
	for i := range out {
		if out[i].Title == "" {
			out[i].Title = "Episode " + strconv.Itoa(out[i].Number)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Season < out[j].Season || out[i].Season == out[j].Season && out[i].Number < out[j].Number
	})
	return out, nil
}
