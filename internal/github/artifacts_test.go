package github

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestBuildsOf(t *testing.T) {
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/repos/o/r/actions/workflows/build.yml/runs?head_sha=abc&per_page=40" {
			t.Error(r.URL)
		}
		fmt.Fprint(w, `{"workflow_runs":[{"id":4,"head_sha":"abc","event":"pull_request"},{"id":3,"head_sha":"other","event":"push"},
			{"id":2,"head_sha":"abc","event":"workflow_dispatch"},{"id":1,"head_sha":"abc","event":"push"}]}`)
	})
	builds, err := c.BuildsOf(t.Context(), repo, "build.yml", "abc")
	if err != nil || len(builds) != 2 || builds[0].ID != 2 || builds[1].ID != 1 {
		t.Errorf("%+v %v", builds, err)
	}
}

func TestStartBuild(t *testing.T) {
	branches, sent := `[{"name":"next/1"}]`, ""
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			fmt.Fprint(w, branches)
			return
		}
		body, _ := io.ReadAll(r.Body)
		sent = r.URL.Path + " " + string(body)
		w.WriteHeader(204)
	})
	if err := c.StartBuild(t.Context(), repo, "build.yml", "abc", "mac"); err != nil || sent != `/repos/o/r/actions/workflows/build.yml/dispatches {"inputs":{"system":"mac"},"ref":"next/1"}` {
		t.Error(err, sent)
	}
	branches, sent = `[]`, ""
	if err := c.StartBuild(t.Context(), repo, "build.yml", "abc", "mac"); err == nil || sent != "" {
		t.Error("started a build of something else", sent)
	}
}

func TestDownload(t *testing.T) {
	zipped := func(name string) []byte {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		f, _ := z.Create(name)
		f.Write([]byte("the app"))
		z.Close()
		return b.Bytes()
	}
	var data []byte
	store := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("sent the sign-in to another site")
		}
		w.Write(data)
	}))
	defer store.Close()
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, strings.Replace(store.URL, "127.0.0.1", "localhost", 1), http.StatusFound)
	})
	for _, tt := range []struct {
		what, name string
		data       []byte
		want       string // nothing if it is refused
	}{
		{"the file itself", "App.exe", []byte("the app"), "the app"},
		{"in a zip", "App.exe", zipped("App.exe"), "the app"},
		{"a zip that is the file", "App.zip", zipped("App.exe"), string(zipped("App.exe"))},
		{"a name that leaves the folder", "../App.exe", []byte("the app"), ""},
	} {
		data = tt.data
		a := Artifact{ID: 1, Name: tt.name, Size: int64(len(data)), Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(data))}
		dir := t.TempDir()
		path, err := c.Download(t.Context(), repo, a, dir, func(int) {})
		if tt.want == "" {
			if err == nil {
				t.Error("took", tt.what)
			}
			continue
		}
		got, _ := os.ReadFile(path)
		left, _ := os.ReadDir(dir)
		if err != nil || string(got) != tt.want || len(left) != 1 {
			t.Errorf("%s: %q %v %v", tt.what, got, err, left)
		}
		data = append([]byte("x"), data[1:]...)
		if _, err := c.Download(t.Context(), repo, a, t.TempDir(), func(int) {}); err == nil {
			t.Error("took a damaged one:", tt.what)
		}
	}
}
