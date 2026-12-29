package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Three sites list the same show in different orders. The one whose titles agree
// with the files has to win, whatever the order of preference.
func TestPicksBestSite(t *testing.T) {
	logins := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		switch p := r.URL.Path; {
		case p == "/login":
			logins++
			var b map[string]string
			json.NewDecoder(r.Body).Decode(&b)
			if b["apikey"] != "good" {
				w.WriteHeader(401)
				return
			}
			fmt.Fprint(w, `{"status":"success","data":{"token":"tok"}}`)
		case p == "/search":
			if auth != "Bearer tok" {
				w.WriteHeader(401)
				return
			}
			fmt.Fprint(w, `{"data":[{"tvdb_id":"74709","name":"Cops","year":"1989","country":"usa","slug":"cops","translations":{"eng":"Cops"}}]}`)
		case strings.HasPrefix(p, "/series/74709/episodes/default/eng"):
			if r.URL.Query().Get("page") == "0" {
				fmt.Fprint(w, `{"data":{"episodes":[{"id":1,"seasonNumber":6,"number":27,"name":"Little Rock, AR 1","aired":"1994-02-05"}]},"links":{"next":"more"}}`)
			} else {
				fmt.Fprint(w, `{"data":{"episodes":[{"id":2,"seasonNumber":6,"number":28,"name":"El Paso, TX 4"},{"id":3,"seasonNumber":6,"number":29,"name":"Cleveland, OH 8"}]},"links":{"next":null}}`)
			}
		case p == "/search/tv":
			fmt.Fprint(w, `{"results":[{"id":9,"name":"Cops","first_air_date":"1989-03-11","origin_country":["US"]}]}`)
		case p == "/tv/9" && r.URL.Query().Get("append_to_response") == "":
			fmt.Fprint(w, `{"seasons":[{"season_number":6}]}`)
		case p == "/tv/9":
			fmt.Fprint(w, `{"season/6":{"episodes":[{"season_number":6,"episode_number":27,"name":"El Paso, TX #4"},{"season_number":6,"episode_number":28,"name":"Cleveland, OH #8"},{"season_number":6,"episode_number":29,"name":"El Paso, TX #5"}]}}`)
		case p == "/search/shows":
			fmt.Fprint(w, `[{"score":1,"show":{"id":5,"name":"Cops","premiered":"1989-03-11"}}]`)
		case p == "/shows/5/episodes":
			fmt.Fprint(w, `[{"season":6,"number":27,"name":"El Paso, TX #4"}]`)
		default:
			t.Error("unexpected", p)
		}
	}))
	defer srv.Close()
	dataDir, cfg = t.TempDir(), defaults()
	cache.Clear()
	tvdbTok = ""
	tvdb, tmdb, tvmaze = srv.URL, srv.URL, srv.URL
	cfg.TVDBKey, cfg.TMDBKey = "good", "k"
	var items []Item
	for _, n := range []string{"Cops - S06E27 - Little Rock, AR 1.ts", "Cops - S06E28 - El Paso, TX 4.mkv", "Cops - S06E29 - Cleveland, OH 8.mkv"} {
		items = append(items, parse(n, nil))
	}
	m, err := matchShow(context.Background(), "Cops", 0, items)
	if err != nil || len(m.Problems) > 0 {
		t.Fatal(err, m.Problems)
	}
	if c := m.List[m.Best]; c.Source != "tvdb" || c.ID != 74709 || m.Fits[0].Agree != 3 || m.Fits[1].Doubt == 0 {
		t.Errorf("%+v", m)
	}
	if logins != 1 {
		t.Error("signed in", logins, "times")
	}
	// A refused key is reported, and the other sites still work.
	cfg.TVDBKey, tvdbTok = "bad", ""
	cache.Clear()
	if m, err = matchShow(context.Background(), "Cops", 0, items); err != nil || len(m.Problems) != 1 || m.Best < 0 {
		t.Error(err, m)
	}
}
