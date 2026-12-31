package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// A new version waits in Spool-source/update, out of the way, or next to the app as
// "Spool.new.exe", which is where versions before 0.9.13 look. Windows won't let a
// running program be replaced, but it can be renamed, so the two swap names.

func updatePaths() (exe, fresh, old string, err error) {
	exe, err = os.Executable()
	stem := strings.TrimSuffix(exe, ".exe")
	ext := strings.TrimPrefix(exe, stem)
	fresh, old = stem+".new"+ext, stem+".old"+ext
	if away := filepath.Join(filepath.Dir(exe), "Spool-source", "update", filepath.Base(fresh)); !exists(fresh) && exists(away) {
		fresh = away
	}
	return
}

// settle runs when the waiting version was opened directly: it takes the app's name.
func settle() bool {
	exe, err := os.Executable()
	stem := strings.TrimSuffix(exe, ".exe")
	ext := strings.TrimPrefix(exe, stem)
	real, ok := strings.CutSuffix(stem, ".new")
	if err != nil || !ok || filepath.Base(filepath.Dir(exe)) == "update" {
		return false
	}
	old := real + ".old" + ext
	os.Remove(old)
	if exists(real+ext) && os.Rename(real+ext, old) != nil {
		return false
	}
	if os.Rename(exe, real+ext) != nil {
		os.Rename(old, real+ext)
		return false
	}
	return exec.Command(real+ext).Start() == nil
}

// tidyFolder puts early numbered copies and the source zip in Spool-source/old, so
// there's one program to open. Nothing is deleted, and only these names are touched.
func tidyFolder() {
	exe, err := os.Executable()
	dir := filepath.Dir(exe)
	if src := filepath.Join(dir, "Spool-source"); err != nil || !exists(filepath.Join(src, "spool", "main.go")) {
		return
	}
	ext := filepath.Ext(exe)
	if ext != ".exe" {
		ext = ""
	}
	away := filepath.Join(dir, "Spool-source", "old")
	for _, n := range []string{"Spool 0.2" + ext, "Spool 0.3" + ext, "Spool 0.4" + ext, "Spool-source.zip"} {
		if from := filepath.Join(dir, n); exists(from) && os.MkdirAll(away, 0o755) == nil {
			renameNoReplace(from, filepath.Join(away, n))
		}
	}
}

// updateReady is true once a whole program file is waiting.
func updateReady(last *int64) bool {
	exe, fresh, _, err := updatePaths()
	if err != nil {
		return false
	}
	fi, err := os.Stat(fresh)
	if err != nil {
		*last = 0
		return false
	}
	same := fi.Size() == *last && fi.Size() > 1<<20 // two looks the same size means it's done copying
	*last = fi.Size()
	return same && header(fresh) == header(exe)
}

func header(p string) string {
	f, err := os.Open(p)
	if err != nil {
		return p
	}
	defer f.Close()
	b := make([]byte, 2)
	io.ReadFull(f, b)
	return string(b)
}

// applyUpdate swaps in the waiting version and opens it. closing is true when this copy
// is the open one and shuts down right after.
func applyUpdate(closing bool) error {
	exe, fresh, old, err := updatePaths()
	if err != nil {
		return err
	}
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		return errors.New("Couldn't swap in the new version: " + plain(err))
	}
	if err := os.Rename(fresh, exe); err != nil {
		os.Rename(old, exe) // back to how it was
		return errors.New("Couldn't swap in the new version: " + plain(err))
	}
	if closing { // or a new copy with the same version number would show this one's window
		os.Remove(filepath.Join(dataDir, "running.json"))
	}
	return exec.Command(exe).Start()
}

func watchUpdates() {
	var last int64
	for told := false; ; time.Sleep(3 * time.Second) {
		ready := updateReady(&last)
		if ready && !told {
			emit("update", nil)
		}
		told = ready
	}
}
