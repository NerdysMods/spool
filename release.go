package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// New versions come from Spool's own GitHub page and nowhere else.
var (
	releaseInfo  = env("SPOOL_RELEASE", "https://api.github.com/repos/NerdysMods/spool/releases/latest")
	releaseFiles = env("SPOOL_RELEASE_FILES", "https://github.com/NerdysMods/spool/releases/download/")
)

const releasePage = "https://github.com/NerdysMods/spool/releases"

type Release struct {
	Version string `json:"version"`
	Notes   string `json:"notes"`
	file    string
	sum     string
	size    int64
}

var (
	newestMu sync.Mutex
	newest   *Release // only set when it's newer than this one
	getMu    sync.Mutex
)

// newer compares versions part by part, so 1.10 comes after 1.9.
func newer(a, b string) bool {
	split := func(s string) (n [3]int, ok bool) {
		for i, p := range strings.SplitN(strings.TrimPrefix(strings.TrimSpace(s), "v"), ".", 3) {
			v, err := strconv.Atoi(p)
			if err != nil || v < 0 {
				return n, false
			}
			n[i] = v
		}
		return n, true
	}
	x, ok := split(a)
	y, fine := split(b)
	if !ok || !fine {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}

// checkRelease asks GitHub for the latest version, and returns nil if this one is current.
func checkRelease(ctx context.Context) (*Release, error) {
	ctx, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, "GET", releaseInfo, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Spool/"+version)
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, errors.New("Couldn't reach GitHub. Check your internet connection.")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 200:
	case 403, 429:
		return nil, errors.New("GitHub is limiting requests. Try again in an hour.")
	default:
		return nil, errors.New("GitHub answered with error " + strconv.Itoa(res.StatusCode) + ".")
	}
	var g struct {
		Tag    string `json:"tag_name"`
		Body   string
		Assets []struct {
			Name   string
			URL    string `json:"browser_download_url"`
			Digest string
			Size   int64
		}
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&g); err != nil {
		return nil, errors.New("GitHub's answer couldn't be read.")
	}
	var r *Release
	if newer(g.Tag, version) {
		for _, a := range g.Assets {
			sum, ok := strings.CutPrefix(a.Digest, "sha256:")
			if a.Name == "Spool.zip" && ok && len(sum) == 64 && strings.HasPrefix(a.URL, releaseFiles) {
				r = &Release{Version: strings.TrimPrefix(g.Tag, "v"), Notes: g.Body, file: a.URL, sum: strings.ToLower(sum), size: a.Size}
			}
		}
	}
	newestMu.Lock()
	newest = r
	newestMu.Unlock()
	return r, nil
}

func newestNow() *Release {
	newestMu.Lock()
	defer newestMu.Unlock()
	return newest
}

// getRelease downloads the new version, checks it, and leaves it where applyUpdate looks.
func getRelease(ctx context.Context) error {
	if !getMu.TryLock() {
		return errors.New("The update is already downloading")
	}
	defer getMu.Unlock()
	r := newestNow()
	if r == nil {
		return errors.New("There's no newer version to get")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	stem := strings.TrimSuffix(exe, ".exe")
	fresh := stem + ".new" + strings.TrimPrefix(exe, stem)
	byHand := " Get it from " + releasePage + " instead."

	res, err := fetch(ctx, r.file)
	if err != nil {
		return errors.New("The update didn't download. Try again in a minute.")
	}
	defer res.Body.Close()
	tmp, err := os.CreateTemp(dataDir, "update-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	h, got, last := sha256.New(), int64(0), time.Now()
	body, buf := io.LimitReader(res.Body, 200<<20), make([]byte, 256<<10)
	for {
		n, rerr := body.Read(buf)
		h.Write(buf[:n])
		if _, err := tmp.Write(buf[:n]); err != nil {
			return errors.New("Couldn't save the update: " + plain(err))
		}
		if got += int64(n); r.size > 0 && time.Since(last) > 200*time.Millisecond {
			last = time.Now()
			emit("getting", min(100, 100*got/r.size))
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return errors.New("The update didn't finish downloading. Try again in a minute.")
		}
	}
	if hex.EncodeToString(h.Sum(nil)) != r.sum {
		return errors.New("The download didn't match the one on GitHub, so it wasn't installed. Try again in a minute.")
	}
	z, err := zip.NewReader(tmp, got)
	if err != nil {
		return errors.New("The update couldn't be opened." + byHand)
	}
	for _, f := range z.File {
		if path.Base(f.Name) != "Spool.exe" {
			continue
		}
		part := stem + ".part"
		defer os.Remove(part)
		if err := unpackOne(f, part); err != nil {
			return errors.New("Spool can't save the update in its own folder, " + filepath.Dir(exe) + "." + byHand)
		}
		if header(part) != header(exe) {
			return errors.New("The update isn't a program this computer can run." + byHand)
		}
		os.Remove(fresh)
		return os.Rename(part, fresh)
	}
	return errors.New("The update has no program in it." + byHand)
}

func unpackOne(f *zip.File, to string) error {
	in, err := f.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(in, 500<<20)) // the zip checks its own contents at the end
	return errors.Join(err, out.Close())
}

// watchReleases looks once when Spool opens, then once a day while it stays open.
func watchReleases() {
	for wait := 3 * time.Second; ; wait = 24 * time.Hour {
		time.Sleep(wait)
		if settings().Updates {
			if r, _ := checkRelease(context.Background()); r != nil { // offline is fine; it looks again later
				emit("release", r)
			}
		}
	}
}
