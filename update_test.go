package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestNewerThan(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"0.2.0", "0.1.9", true}, {"0.10.0", "0.9.0", true}, {"v1.0.0", "0.9.9", true},
		{"0.1.0", "0.1.0", false}, {"0.1.0", "0.2.0", false},
		{"", "0.1.0", false}, {"1.0", "0.1.0", false}, {"1.0.0-beta", "0.1.0", false}, {"9.0.0", "", false},
	} {
		if got := newerThan(c.a, c.b); got != c.want {
			t.Errorf("newerThan(%q, %q) = %v", c.a, c.b, got)
		}
	}
	if _, ok := versionParts(appVersion()); !ok {
		t.Errorf("the app's own version, %q, can't be compared", appVersion())
	}
}

func TestUpdateDownload(t *testing.T) {
	content := strings.Repeat("installer", 50_000)
	sum := sha256.Sum256([]byte(content))
	digest := "sha256:" + hex.EncodeToString(sum[:])
	status, feedDigest, feedSize := 200, digest, len(content)
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/latest" {
			fmt.Fprint(w, content)
			return
		}
		w.WriteHeader(status)
		fmt.Fprintf(w, `{"tag_name":"v9.1.0","assets":[{"name":"other.zip"},{"name":"Slipstream-Setup.exe","browser_download_url":"%s/files/v9.1.0/Slipstream-Setup.exe","digest":"%s","size":%d}]}`,
			server.URL, feedDigest, feedSize)
	}))
	defer server.Close()
	oldFeed, oldFiles := updateFeed, updateFiles
	defer func() { updateFeed, updateFiles = oldFeed, oldFiles }()
	updateFeed, updateFiles = server.URL+"/latest", server.URL+"/files/"

	try := func() (string, error) {
		found, err := latestRelease(context.Background())
		if err != nil {
			return "", err
		}
		if found.version != "9.1.0" {
			t.Fatalf("found %+v", found)
		}
		last := 0
		path, err := found.download(context.Background(), t.TempDir(), func(p int) { last = p })
		if err == nil && last != 100 {
			t.Errorf("progress stopped at %d", last)
		}
		return path, err
	}
	path, err := try()
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != content {
		t.Error("the file is not what was published")
	}

	feedDigest = "sha256:" + strings.Repeat("0", 64)
	if _, err := try(); err == nil || !strings.Contains(err.Error(), "fingerprint") {
		t.Errorf("a changed file gave %v", err)
	}
	feedDigest = ""
	if _, err := try(); err == nil {
		t.Error("accepted a release without a fingerprint")
	}
	feedDigest, feedSize = digest, len(content)-1
	if _, err := try(); err == nil {
		t.Error("accepted a file longer than published")
	}
	feedSize = len(content)
	updateFiles = "https://github.com/vxpzr/slipstream/releases/download/"
	if _, err := try(); err == nil {
		t.Error("downloaded from somewhere else")
	}

	service := &UpdateService{}
	if got := service.Check(context.Background()); got.Step != "available" || got.Version != "9.1.0" {
		t.Errorf("a copy that wasn't installed gave %+v", got)
	}
	status = 404
	if got := service.Check(context.Background()); got.Step != "current" {
		t.Errorf("no releases yet gave %+v", got)
	}
	status = 500
	if got := service.Check(context.Background()); got.Step != "problem" {
		t.Errorf("a broken answer gave %+v", got)
	}
}
