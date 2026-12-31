package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// dataDir holds settings, history and the YouTube tools.
var dataDir = func() string {
	if d := os.Getenv("SPOOL_DATA"); d != "" {
		return d
	}
	d, err := os.UserConfigDir()
	if err != nil {
		d = "."
	}
	return filepath.Join(d, "Spool")
}()

type Channel struct {
	URL   string   `json:"url"`
	Name  string   `json:"name"`
	Seen  []string `json:"seen"` // video ids that existed when followed, or were fetched since
	Added string   `json:"added"`
	// For a playlist followed as one season of a show.
	Season  int  `json:"season"`
	Reverse bool `json:"reverse"`

	Verified bool `json:"verified"` // has YouTube's check mark
}

type Settings struct {
	ShowLinks    map[string]string `json:"showLinks"`    // shows numbered by their YouTube playlists
	MediaFolders []string          `json:"mediaFolders"` // where finished shows, movies and music live
	MediaKinds   map[string]string `json:"mediaKinds"`   // what each is for, if picked by hand: tv, movie or mixed
	Watch        bool              `json:"watch"`        // look there for new files when Spool opens
	Tidy         bool              `json:"tidy"`         // put episodes in their show's folder there
	Dupes        string            `json:"dupes"`        // where copies that aren't kept go
	LastFolder   string            `json:"lastFolder"`
	Mode         string            `json:"mode"` // same, folders
	Library      string            `json:"library"`
	ShowFmt      string            `json:"showFmt"`
	ShowTree     string            `json:"showTree"`
	SeasonDirs   string            `json:"seasonDirs"` // how to name season folders, empty to leave them
	ShowDirs     string            `json:"showDirs"`   // how to name a show's own folder, empty to leave it
	View         string            `json:"view"`       // which files the rename list shows: all or rename
	MovieFmt     string            `json:"movieFmt"`
	MovieTree    string            `json:"movieTree"`
	MovieDirs    string            `json:"movieDirs"` // how to name a movie's own folder, empty to leave them
	TMDBKey      string            `json:"tmdbKey"`
	TVDBKey      string            `json:"tvdbKey"`
	TVDBPin      string            `json:"tvdbPin"`
	OMDbKey      string            `json:"omdbKey"`
	AcoustID     string            `json:"acoustidKey"`
	AcoustIDUser string            `json:"acoustidUser"`
	AniDBClient  string            `json:"anidbClient"`
	AniDBVersion string            `json:"anidbVersion"`
	MovieSource  string            `json:"movieSource"` // auto, tmdb or omdb
	MusicFmt     string            `json:"musicFmt"`
	MusicTree    string            `json:"musicTree"`
	ShowSource   string            `json:"episodeSource"` // auto, tvdb, tmdb, tvmaze, anidb or filebot
	YTFolder     string            `json:"ytFolder"`
	YTQuality    string            `json:"ytQuality"`
	YTThumb      bool              `json:"ytThumb"`
	YTSubs       bool              `json:"ytSubs"`
	YTOK         bool              `json:"ytOK"`    // has read the note on what may be downloaded
	Updates      bool              `json:"updates"` // look for new versions on GitHub
	YTPause      bool              `json:"ytPause"` // wait between downloads
	YTPauseSecs  int               `json:"ytPauseSecs"`
	Channels     []Channel         `json:"channels"`
	Downloaded   []string          `json:"downloaded"`
}

var (
	cfg   Settings
	cfgMu sync.Mutex
)

func defaults() Settings {
	return Settings{
		Mode: "same", Tidy: true, ShowSource: "auto", SeasonDirs: "S{s00}",
		ShowFmt:     "{n} - {s00e00} - {t}",
		ShowTree:    "{n}/S{s00}/{n} - {s00e00} - {t}",
		MovieFmt:    "{n} ({y}) - {quality}",
		MovieDirs:   "{n} ({y})",
		MovieSource: "auto", AniDBVersion: "1",
		MusicFmt: "{track} - {artist} - {t}", MusicTree: "Music/{albumartist}/{album} ({y})/{track} - {t}",
		MovieTree: "{n} ({y})/{n} ({y}) - {quality}",
		YTQuality: "1080", YTThumb: true, YTPause: true, YTPauseSecs: 7, Updates: true,
		Channels: []Channel{}, Downloaded: []string{}, MediaFolders: []string{}, ShowLinks: map[string]string{},
	}
}

func loadSettings() {
	cfg = defaults()
	if b, err := os.ReadFile(filepath.Join(dataDir, "settings.json")); err == nil {
		json.Unmarshal(b, &cfg)
		newDefaults(b, &cfg)
	}
}

// useDefaults puts every choice back to how Spool comes. Keys, folders, channels and
// history aren't choices, so they stay.
func useDefaults(s *Settings) {
	d := defaults()
	s.Mode, s.View, s.ShowSource, s.MovieSource = d.Mode, d.View, d.ShowSource, d.MovieSource
	s.ShowFmt, s.ShowTree, s.SeasonDirs, s.ShowDirs = d.ShowFmt, d.ShowTree, d.SeasonDirs, d.ShowDirs
	s.MovieFmt, s.MovieTree, s.MovieDirs = d.MovieFmt, d.MovieTree, d.MovieDirs
	s.MusicFmt, s.MusicTree, s.Tidy = d.MusicFmt, d.MusicTree, d.Tidy
	s.YTQuality, s.YTThumb, s.YTSubs, s.YTPause, s.YTPauseSecs, s.Updates = d.YTQuality, d.YTThumb, d.YTSubs, d.YTPause, d.YTPauseSecs, d.Updates
}

// newDefaults moves settings saved before 1.5 to the new defaults, where they were still
// on the old ones. Anything picked or typed by hand stays.
func newDefaults(saved []byte, s *Settings) {
	if strings.Contains(string(saved), `"movieDirs"`) {
		return
	}
	d := defaults()
	for _, x := range []struct {
		now       *string
		old, next string
	}{
		{&s.MovieFmt, "{n} ({y})", d.MovieFmt},
		{&s.MovieTree, "{n} ({y})/{n} ({y})", d.MovieTree},
		{&s.ShowTree, "{n} ({y})/Season {s00}/{n} ({y}) - {s00e00} - {t}", d.ShowTree},
	} {
		if *x.now == x.old {
			*x.now = x.next
		}
	}
}

// editSettings changes settings and saves them.
func editSettings(f func(*Settings)) error {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	f(&cfg)
	return writeJSON(filepath.Join(dataDir, "settings.json"), cfg)
}

func settings() Settings {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	return cfg
}

// writeJSON replaces a file in one step so a crash can't leave half of it.
func writeJSON(p string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
