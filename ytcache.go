package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Lists from YouTube are kept on disk, so a channel opened before shows at once
// while the current list is fetched behind it.

func keptFile(kind, key string) string {
	h := sha256.Sum256([]byte("1 " + kind + " " + key))
	return filepath.Join(dataDir, "cache", "yt", hex.EncodeToString(h[:12])+".json")
}

func keep(kind, key string, v any) {
	p := keptFile(kind, key)
	os.MkdirAll(filepath.Dir(p), 0o755)
	writeJSON(p, v)
}

func kept(kind, key string, max time.Duration, v any) bool {
	p := keptFile(kind, key)
	fi, err := os.Stat(p)
	if err != nil || time.Since(fi.ModTime()) > max {
		return false
	}
	b, err := os.ReadFile(p)
	return err == nil && json.Unmarshal(b, v) == nil
}

const keepLists = 60 * 24 * time.Hour

func listKey(link string, limit int) string {
	return fmt.Sprint(limit, " ", strings.Replace(link, "://youtube.com/", "://www.youtube.com/", 1))
}

// listNow fetches a list and remembers it.
func listNow(ctx context.Context, link string, limit int) (Listing, error) {
	l, err := ytList(ctx, link, limit, true)
	if err == nil && l.Many && !l.partial {
		if u, e := cleanYT(link); e == nil {
			keep("list", listKey(u, limit), l)
		}
	}
	return l, err
}

// listSaved is the list as it was last time, or nil.
func listSaved(link string, limit int) *Listing {
	u, err := cleanYT(link)
	if err != nil {
		return nil
	}
	var l Listing
	if !kept("list", listKey(u, limit), keepLists, &l) {
		return nil
	}
	have := settings().Downloaded
	for i := range l.Videos {
		l.Videos[i].Have = slices.Contains(have, l.Videos[i].ID)
	}
	return &l
}

// warmTools gets the downloader ready while the window opens. The first run after
// Windows starts is the slowest, so it happens before anyone is waiting on it.
func warmTools() {
	old, _ := filepath.Glob(filepath.Join(dataDir, "cache", "yt", "*.json"))
	for _, p := range old {
		if fi, err := os.Stat(p); err == nil && time.Since(fi.ModTime()) > keepLists {
			os.Remove(p)
		}
	}
	if !toolsReady() {
		return
	}
	// Versions before 0.9.3 fetched the single-file downloader, which unpacks itself on every run.
	if runtime.GOOS == "windows" && !unpackedReady() {
		installQuietly(context.Background())
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	quiet(exec.CommandContext(ctx, tool("yt-dlp"), "--ignore-config", "--version")).Run()
}
