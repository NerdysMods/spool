package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Episodes that sit in a folder of their own inside a season folder, such as
// "S51/Survivor.S51E13.1080p/file.mkv", move up into the season folder.

// lifted is the season folder a file should move up into, or nothing.
func lifted(it Item) string {
	top := home(it.Dir)
	up := filepath.Dir(top)
	own, ok := episodeDir(filepath.Base(top))
	if it.Kind != "show" || !ok || own.Season != it.Season || up == top {
		return ""
	}
	if _, ok := seasonMark(filepath.Base(up)); !ok {
		return ""
	}
	return up // if that's another season's folder, plan moves it on from there
}

// Gone is an episode folder that was removed once its files had moved up. Its small
// extras, if any, are kept in Spool's history so an undo can bring them back.
type Gone struct {
	Dir   string   `json:"dir"`
	Extra []string `json:"extra,omitempty"`
	Kept  string   `json:"kept,omitempty"`
	Why   string   `json:"why,omitempty"` // why it's still there, if it is
	Back  bool     `json:"back,omitempty"`
}

var extras = set("nfo txt sfv srr md5 url website htm html jpg jpeg png gif db ini ds_store")

const (
	extraMax = 5 << 20
	extraAll = 20 << 20
)

// leaves tells whether a file that went to a folder came up out of dir: into the season
// folder around it, or into another season's folder next to that one.
func leaves(dir, to string) bool {
	up := filepath.Dir(dir)
	if to == up {
		return true
	}
	_, a := seasonMark(filepath.Base(up))
	_, b := seasonMark(filepath.Base(to))
	return a && b && filepath.Dir(to) == filepath.Dir(up)
}

// clearLifted removes the folders these moves emptied.
func clearLifted(id string, moves []Move) (out []Gone) {
	seen := map[string]bool{}
	for _, m := range moves {
		dir := filepath.Dir(m.From)
		if reSubs.MatchString(filepath.Base(dir)) && filepath.Dir(dir) == filepath.Dir(m.To) && !seen[dir] { // captions left their Subs folder for the video's
			seen[dir] = true
			os.Remove(dir) // only works if it's empty
			continue
		}
		if m.Filed && m.Error == "" {
			if dir = emptied(m.From, m.To); dir == "" || seen[dir] {
				continue
			}
			seen[dir] = true
			g := Gone{Dir: dir, Kept: filepath.Join(historyDir(), id, fmt.Sprint(len(out)))}
			if err := g.clear(); err != nil {
				g.Why = plain(err)
			}
			out = append(out, g)
			continue
		}
		dir = home(dir)
		if m.Error != "" || !leaves(dir, filepath.Dir(m.To)) || seen[dir] {
			continue
		}
		seen[dir] = true
		if _, ok := episodeDir(filepath.Base(dir)); !ok {
			continue
		}
		g := Gone{Dir: dir, Kept: filepath.Join(historyDir(), id, fmt.Sprint(len(out)))}
		if err := g.clear(); err != nil {
			g.Why = plain(err)
		}
		out = append(out, g)
	}
	return
}

func (g *Gone) clear() error {
	var files, dirs []string
	var total int64
	err := filepath.WalkDir(g.Dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		total += fi.Size()
		if !fi.Mode().IsRegular() || !extras[strings.ToLower(strings.TrimPrefix(filepath.Ext(p), "."))] || fi.Size() > extraMax || total > extraAll {
			return fmt.Errorf("it still has %s in it", d.Name())
		}
		rel, err := filepath.Rel(g.Dir, p)
		files = append(files, rel)
		return err
	})
	if err != nil {
		return err
	}
	for _, f := range files { // copy every one before deleting any
		if err := copySmall(filepath.Join(g.Dir, f), filepath.Join(g.Kept, f)); err != nil {
			return errors.New("couldn't keep a copy of " + f)
		}
	}
	g.Extra = files
	for _, f := range files {
		if err := os.Remove(filepath.Join(g.Dir, f)); err != nil {
			return errors.New("couldn't remove " + f)
		}
	}
	for i := len(dirs) - 1; i >= 0; i-- { // deepest first, and only ever an empty one
		if err := os.Remove(dirs[i]); err != nil {
			return errors.New("something is using it")
		}
	}
	return nil
}

func copySmall(from, to string) error {
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	n, err := f.Write(b)
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil && n != len(b) {
		err = errors.New("short copy")
	}
	return err
}

// restore puts the extras back, never over a file that's there.
func (g *Gone) restore(later []Move) {
	if g.Back {
		return
	}
	dir := nowAt(g.Dir, later)
	if g.Why == "" {
		os.MkdirAll(dir, 0o755)
	}
	g.Back = true
	for _, f := range g.Extra {
		if err := copySmall(filepath.Join(g.Kept, f), filepath.Join(dir, f)); err != nil && !exists(filepath.Join(dir, f)) {
			g.Back = false
		}
	}
}
