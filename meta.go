package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Candidate struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Year    int    `json:"year"`
	Country string `json:"country"`
	URL     string `json:"url"`
	Source  string `json:"source"` // tvdb, tmdb or tvmaze
	Close   bool   `json:"close"`  // the name is near enough to choose without asking
	rank    float64
	known   bool // another of its names is an exact match
}

type Episode struct {
	Season int    `json:"season"`
	Number int    `json:"number"` // 0 for specials
	Title  string `json:"name"`
	Date   string `json:"airdate"`
}

var (
	tvmaze = env("SPOOL_TVMAZE", "https://api.tvmaze.com")
	omdb   = env("SPOOL_OMDB", "https://www.omdbapi.com")
	tmdb   = env("SPOOL_TMDB", "https://api.themoviedb.org/3")
	client = &http.Client{Timeout: 20 * time.Second}
	cache  sync.Map // url -> cached
	apiSem = make(chan struct{}, 4)
)

var errKey = errors.New("the key was refused")

type cached struct {
	at   time.Time
	body json.RawMessage
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

// getJSON fetches a page once and keeps it for an hour.
func getJSON(ctx context.Context, u, bearer string, out any) error {
	if c, ok := cache.Load(u); ok && time.Since(c.(cached).at) < time.Hour {
		return json.Unmarshal(c.(cached).body, out)
	}
	apiSem <- struct{}{}
	defer func() { <-apiSem }()
	for try := 0; ; try++ {
		req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", "Spool/"+version)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		res, err := client.Do(req)
		if err != nil {
			var ue *url.Error
			if errors.As(err, &ue) { // leaves the address out, since it can hold a key
				err = ue.Err
			}
			return fmt.Errorf("couldn't reach the lookup site: %w", err)
		}
		if (res.StatusCode == 429 || res.StatusCode >= 500) && try < 4 {
			res.Body.Close()
			select {
			case <-time.After(time.Duration(try+1) * 2 * time.Second):
				continue
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		defer res.Body.Close()
		if res.StatusCode == 401 {
			return errKey
		}
		if res.StatusCode != 200 {
			return fmt.Errorf("the lookup site answered with error %d", res.StatusCode)
		}
		var raw json.RawMessage
		if err := json.NewDecoder(res.Body).Decode(&raw); err != nil {
			return err
		}
		cache.Store(u, cached{time.Now(), raw})
		return json.Unmarshal(raw, out)
	}
}

// sources lists the episode sites to use, in order of preference when they tie.
// Release names tend to follow TheTVDB's numbering, so it goes first.
func sources() []string {
	s := settings()
	have := map[string]bool{"tvdb": strings.TrimSpace(s.TVDBKey) != "", "tmdb": strings.TrimSpace(s.TMDBKey) != "", "tvmaze": true, "anidb": strings.TrimSpace(s.AniDBClient) != ""}
	if have[s.ShowSource] {
		return []string{s.ShowSource}
	}
	var out []string
	for _, n := range []string{"tvdb", "tmdb", "tvmaze", "anidb"} {
		if have[n] {
			out = append(out, n)
		}
	}
	return out
}

func tmdbGet(ctx context.Context, path string, q url.Values, out any) error {
	key, bearer := strings.TrimSpace(settings().TMDBKey), ""
	if len(key) > 40 {
		bearer = key
	} else {
		q.Set("api_key", key)
	}
	err := getJSON(ctx, tmdb+path+"?"+q.Encode(), bearer, out)
	if errors.Is(err, errKey) {
		return errors.New("TheMovieDB didn't accept the key in Settings")
	}
	return err
}

func tmdbShows(ctx context.Context, name string, year int) ([]Candidate, error) {
	type result struct {
		ID           int
		Name         string
		OriginalName string   `json:"original_name"`
		FirstAirDate string   `json:"first_air_date"`
		Origin       []string `json:"origin_country"`
	}
	var res struct{ Results []result }
	if err := tmdbGet(ctx, "/search/tv", url.Values{"query": {name}}, &res); err != nil {
		return nil, err
	}
	base, country := splitCountry(name)
	if country != "" {
		var more struct{ Results []result }
		if err := tmdbGet(ctx, "/search/tv", url.Values{"query": {base}}, &more); err != nil {
			return nil, err
		}
		seen := map[int]bool{}
		for _, r := range res.Results {
			seen[r.ID] = true
		}
		for _, r := range more.Results {
			if !seen[r.ID] {
				res.Results = append(res.Results, r)
			}
		}
	}
	out := []Candidate{}
	for i, r := range res.Results {
		c := Candidate{ID: r.ID, Name: r.Name, Source: "tmdb", URL: "https://www.themoviedb.org/tv/" + strconv.Itoa(r.ID), rank: -float64(i) / 10}
		if len(r.FirstAirDate) >= 4 {
			c.Year = atoi(r.FirstAirDate[:4])
		}
		if len(r.Origin) > 0 {
			c.Country = r.Origin[0]
		}
		if n := norm(r.Name); n == norm(name) || n == norm(base) || norm(r.OriginalName) == norm(name) {
			c.rank += 2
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

// splitCountry reads "The Office US" as "The Office", "US".
func splitCountry(name string) (string, string) {
	if f := strings.Fields(name); len(f) > 1 {
		switch c := strings.ToUpper(f[len(f)-1]); c {
		case "US", "AU", "NZ", "CA", "GB", "UK":
			return strings.Join(f[:len(f)-1], " "), strings.Replace(c, "UK", "GB", 1)
		}
	}
	return name, ""
}

func tmdbEpisodes(ctx context.Context, id int) ([]Episode, error) {
	path := "/tv/" + strconv.Itoa(id)
	var show struct {
		Seasons []struct {
			Number int `json:"season_number"`
		}
	}
	if err := tmdbGet(ctx, path, url.Values{}, &show); err != nil {
		return nil, err
	}
	out := []Episode{}
	for i := 0; i < len(show.Seasons); i += 20 { // TheMovieDB sends up to 20 seasons at a time
		var want []string
		for _, s := range show.Seasons[i:min(i+20, len(show.Seasons))] {
			want = append(want, "season/"+strconv.Itoa(s.Number))
		}
		var raw map[string]json.RawMessage
		if err := tmdbGet(ctx, path, url.Values{"append_to_response": {strings.Join(want, ",")}}, &raw); err != nil {
			return nil, err
		}
		for _, k := range want {
			var sea struct {
				Episodes []struct {
					Season int    `json:"season_number"`
					Number int    `json:"episode_number"`
					Name   string `json:"name"`
					Date   string `json:"air_date"`
				}
			}
			if json.Unmarshal(raw[k], &sea) == nil {
				for _, e := range sea.Episodes {
					out = append(out, Episode{e.Season, e.Number, e.Name, e.Date})
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Season < out[j].Season || out[i].Season == out[j].Season && out[i].Number < out[j].Number
	})
	return out, nil
}

func searchShows(ctx context.Context, source, name string, year int) ([]Candidate, error) {
	switch source {
	case "tvdb":
		return tvdbShows(ctx, name, year)
	case "tmdb":
		return tmdbShows(ctx, name, year)
	case "anidb":
		return anidbShows(ctx, name)
	}
	var res []struct {
		Score float64
		Show  struct {
			ID        int
			Name      string
			URL       string
			Premiered string
			Weight    float64
			Network   *struct{ Country *struct{ Code string } }
		}
	}
	if err := getJSON(ctx, tvmaze+"/search/shows?q="+url.QueryEscape(name), "", &res); err != nil {
		return nil, err
	}
	base, country := splitCountry(name)
	want := norm(base)
	if country != "" && len(res) == 0 {
		if err := getJSON(ctx, tvmaze+"/search/shows?q="+url.QueryEscape(base), "", &res); err != nil {
			return nil, err
		}
	}
	out := []Candidate{}
	for _, r := range res {
		c := Candidate{ID: r.Show.ID, Name: r.Show.Name, URL: r.Show.URL, Source: "tvmaze", rank: r.Score + r.Show.Weight/200}
		if len(r.Show.Premiered) >= 4 {
			c.Year = atoi(r.Show.Premiered[:4])
		}
		if r.Show.Network != nil && r.Show.Network.Country != nil {
			c.Country = r.Show.Network.Country.Code
		}
		if n := norm(c.Name); n == norm(name) || n == want {
			c.rank += 2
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

// movies asks TheMovieDB, then OMDb if TheMovieDB has nothing that fits.
func movies(ctx context.Context, name string, year int) ([]Candidate, error) {
	s := settings()
	hasT, hasO := strings.TrimSpace(s.TMDBKey) != "" && s.MovieSource != "omdb", strings.TrimSpace(s.OMDbKey) != "" && s.MovieSource != "tmdb"
	out, near := []Candidate{}, false
	mark := func(l []Candidate) {
		for _, c := range l {
			c.Close = alike(words(name), words(c.Name)) >= 0.8 && (year == 0 || c.Year == 0 || max(year-c.Year, c.Year-year) <= 1)
			near = near || c.Close
			out = append(out, c)
		}
	}
	var first error
	if hasT {
		l, err := searchMovies(ctx, name, year)
		first = err
		mark(l)
	}
	if hasO && !near {
		l, err := omdbMovies(ctx, name, year)
		if err != nil && first == nil {
			first = err
		}
		mark(l)
	}
	if len(out) > 0 {
		first = nil
	}
	return out, first
}

func omdbMovies(ctx context.Context, name string, year int) ([]Candidate, error) {
	q := url.Values{"apikey": {strings.TrimSpace(settings().OMDbKey)}, "s": {name}, "type": {"movie"}}
	if year > 0 {
		q.Set("y", strconv.Itoa(year))
	}
	var res struct {
		Search []struct{ Title, Year, ImdbID string }
		Error  string
	}
	if err := getJSON(ctx, omdb+"/?"+q.Encode(), "", &res); err != nil {
		if errors.Is(err, errKey) {
			err = errors.New("OMDb didn't accept the key in Settings")
		}
		return nil, err
	}
	out := []Candidate{}
	for _, r := range res.Search {
		c := Candidate{ID: atoi(strings.TrimPrefix(r.ImdbID, "tt")), Name: r.Title, Source: "omdb", URL: "https://www.imdb.com/title/" + r.ImdbID}
		if len(r.Year) >= 4 {
			c.Year = atoi(r.Year[:4])
		}
		out = append(out, c)
	}
	return out, nil
}

func searchMovies(ctx context.Context, name string, year int) ([]Candidate, error) {
	if strings.TrimSpace(settings().TMDBKey) == "" {
		return []Candidate{}, nil
	}
	q := url.Values{"query": {name}}
	if year > 0 {
		q.Set("year", strconv.Itoa(year))
	}
	var res struct {
		Results []struct {
			ID          int
			Title       string
			ReleaseDate string `json:"release_date"`
			Popularity  float64
		}
	}
	if err := tmdbGet(ctx, "/search/movie", q, &res); err != nil {
		return nil, err
	}
	out := []Candidate{}
	for i, r := range res.Results {
		c := Candidate{ID: r.ID, Name: r.Title, Source: "tmdb", URL: "https://www.themoviedb.org/movie/" + strconv.Itoa(r.ID), rank: -float64(i) / 10}
		if len(r.ReleaseDate) >= 4 {
			c.Year = atoi(r.ReleaseDate[:4])
		}
		if norm(c.Name) == norm(name) {
			c.rank += 2
		}
		if year > 0 && c.Year == year {
			c.rank++
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].rank > out[j].rank })
	return out, nil
}

func episodes(ctx context.Context, c Candidate) ([]Episode, error) {
	switch c.Source {
	case "youtube":
		return ytSeasons(ctx, c.Name, c.URL)
	case "tvdb":
		return tvdbEpisodes(ctx, c.ID)
	case "tmdb":
		return tmdbEpisodes(ctx, c.ID)
	case "anidb":
		return anidbEpisodes(ctx, c.ID)
	}
	eps := []Episode{}
	err := getJSON(ctx, fmt.Sprintf("%s/shows/%d/episodes?specials=1", tvmaze, c.ID), "", &eps)
	return eps, err
}

// find returns the episodes a file holds, in order.
func find(it Item, eps []Episode) []Episode {
	var out []Episode
	switch {
	case it.Date != "":
		for _, e := range eps {
			if e.Date == it.Date && e.Number > 0 {
				return []Episode{e}
			}
		}
	case it.Abs > 0:
		n := 0
		for _, e := range eps {
			if e.Number > 0 && e.Season > 0 {
				if n++; n == it.Abs {
					return []Episode{e}
				}
			}
		}
	default:
		for _, want := range it.Eps {
			for _, e := range eps {
				if e.Season == it.Season && e.Number == want && want > 0 {
					out = append(out, e)
					break
				}
			}
		}
		if len(out) != len(it.Eps) {
			return nil
		}
	}
	return out
}
