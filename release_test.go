package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"v1.1", "1.0.0", true}, {"v1.10", "1.9.3", true}, {"2.0", "1.99.99", true}, {"v1.0.1", "1.0.0", true},
		{"v1.0", "1.0.0", false}, {"1.0.0", "1.1.0", false}, {"0.9.20", "1.0.0", false},
		{"", "1.0.0", false}, {"latest", "1.0.0", false}, {"v2.0-beta", "1.0.0", false}, {"v-2", "1.0.0", false},
	} {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestReleaseChecks(t *testing.T) {
	setup(t)
	var zipped bytes.Buffer
	z := zip.NewWriter(&zipped)
	exe, _ := os.Executable()
	self, _ := os.ReadFile(exe)
	w, _ := z.Create("Spool.exe")
	w.Write(self)
	z.Close()
	sum := sha256.Sum256(zipped.Bytes())
	good := "sha256:" + hex.EncodeToString(sum[:])
	tag, digest, host, status := "v99.0", good, "", 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/files/") {
			w.Write(zipped.Bytes())
			return
		}
		w.WriteHeader(status)
		fmt.Fprintf(w, `{"tag_name":%q,"body":"- New","assets":[{"name":"Spool.zip","browser_download_url":%q,"digest":%q,"size":%d}]}`, tag, host+"/files/Spool.zip", digest, zipped.Len())
	}))
	defer srv.Close()
	info, files := releaseInfo, releaseFiles
	releaseInfo, releaseFiles, host = srv.URL+"/latest", srv.URL+"/files/", srv.URL
	stem := strings.TrimSuffix(exe, ".exe")
	fresh := stem + ".new" + strings.TrimPrefix(exe, stem)
	defer func() { releaseInfo, releaseFiles, newest = info, files, nil; os.Remove(fresh) }()
	ctx := context.Background()

	if r, err := checkRelease(ctx); err != nil || r == nil || r.Version != "99.0" {
		t.Fatal("should offer it", r, err)
	}
	if err := getRelease(ctx); err != nil || !exists(fresh) {
		t.Fatal("should fetch it", err)
	}
	if b, _ := os.ReadFile(fresh); !bytes.Equal(b, self) {
		t.Error("it should arrive whole")
	}
	os.Remove(fresh)

	digest = "sha256:" + strings.Repeat("0", 64)
	checkRelease(ctx)
	if err := getRelease(ctx); err == nil || exists(fresh) {
		t.Error("a file that doesn't match must not be kept", err)
	}
	digest = ""
	if r, _ := checkRelease(ctx); r != nil {
		t.Error("nothing to check it against, so it isn't offered")
	}
	digest, host = good, "https://example.com"
	if r, _ := checkRelease(ctx); r != nil {
		t.Error("only files on Spool's own page")
	}
	host, tag = srv.URL, "v"+version
	if r, err := checkRelease(ctx); r != nil || err != nil {
		t.Error("the same version isn't an update", r, err)
	}
	status = 403
	if _, err := checkRelease(ctx); err == nil {
		t.Error("should say why")
	}
	if left, _ := filepath.Glob(filepath.Join(dataDir, "update-*")); len(left) > 0 || exists(stem+".part") {
		t.Error("left something behind", left)
	}
}
