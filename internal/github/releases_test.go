package github

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sha = "0123456789012345678901234567890123456789"

func TestReleases(t *testing.T) {
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.RequestURI() {
		case "/repos/o/r":
			fmt.Fprint(w, `{"permissions":{"push":true}}`)
		case "/repos/o/r/releases/latest":
			fmt.Fprint(w, `{"id":2}`)
		case "/repos/o/r/releases?per_page=50":
			if !strings.Contains(r.Header.Get("Accept"), "full") {
				t.Error("the notes come without HTML")
			}
			fmt.Fprint(w, `[{"id":3,"tag_name":"v2","name":"","body":"a\r\nb","body_html":"<p>a</p>","draft":true,"target_commitish":"main","published_at":null,"author":null,
				"assets":[{"id":7,"name":"a.zip","size":5,"state":"starter"}]},{"id":2,"tag_name":"v1","name":"One","prerelease":true,"assets":[]}]`)
		default:
			t.Error(r.URL)
		}
	})
	list, err := c.Releases(t.Context(), repo)
	if err != nil || !list.CanWrite || list.More || len(list.Releases) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	a, b := list.Releases[0], list.Releases[1]
	if a.Title != "v2" || a.Notes != "a\nb" || !a.Draft || a.Latest || a.Commit != "main" || a.Files[0].Whole || !a.Published.IsZero() {
		t.Errorf("%+v", a)
	}
	if !b.Latest || !b.Early || b.Files == nil {
		t.Errorf("%+v", b)
	}
}

func TestChangeRelease(t *testing.T) {
	var got []string
	draft, body := true, "notes"
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		sent, _ := io.ReadAll(r.Body)
		if r.Method != "GET" {
			got = append(got, r.Method+" "+r.URL.Path+" "+string(sent))
		}
		if strings.HasSuffix(r.URL.Path, "/git/commits/"+strings.Repeat("f", 40)) {
			w.WriteHeader(404)
			return
		}
		if r.Method == "DELETE" {
			w.WriteHeader(204)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"id": 3, "tag_name": "v2", "name": "Two", "body": body, "draft": draft, "target_commitish": sha,
			"assets": []any{map[string]any{"id": 7, "name": "a.zip", "state": "uploaded"}}})
	})
	ctx := t.Context()
	refused := func(err error, want string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("wanted %q, got %v", want, err)
		}
	}
	made, err := c.SaveRelease(ctx, repo, ReleaseEdit{Tag: "v2", Commit: sha, Title: "Two", Notes: "notes"})
	if err != nil || made.ID != 3 {
		t.Fatal(made, err)
	}
	for _, tag := range []string{"", "-v2", "a b", "v2~1", "v:2"} {
		_, err = c.SaveRelease(ctx, repo, ReleaseEdit{Tag: tag, Commit: sha})
		refused(err, "can't be used")
	}
	_, err = c.SaveRelease(ctx, repo, ReleaseEdit{Tag: "v2"})
	refused(err, "Choose which commit")
	_, err = c.SaveRelease(ctx, repo, ReleaseEdit{Tag: "v2", Commit: strings.Repeat("f", 40)})
	refused(err, "Push it first")
	if _, err = c.SaveRelease(ctx, repo, ReleaseEdit{ID: 3, Tag: "v3", Commit: sha, Early: true}); err != nil {
		t.Error(err)
	}
	seen := *made
	body = "someone else's"
	refused(c.PublishRelease(ctx, repo, seen), "changed on GitHub")
	body = "notes"
	fewer := seen
	fewer.Files = nil
	refused(c.PublishRelease(ctx, repo, fewer), "changed on GitHub")
	if err := c.PublishRelease(ctx, repo, seen); err != nil {
		t.Error(err)
	}
	if err := c.DeleteDraft(ctx, repo, 3); err != nil {
		t.Error(err)
	}
	draft = false
	refused(c.PublishRelease(ctx, repo, seen), "already published")
	refused(c.DeleteDraft(ctx, repo, 3), "only be deleted on GitHub")
	_, err = c.SaveRelease(ctx, repo, ReleaseEdit{ID: 3, Tag: "v3"})
	refused(err, "can't be changed")
	want := `POST /repos/o/r/releases {"body":"notes","draft":true,"name":"Two","prerelease":false,"tag_name":"v2","target_commitish":"` + sha + `"}
PATCH /repos/o/r/releases/3 {"body":"","name":"","prerelease":true,"tag_name":"v3","target_commitish":"` + sha + `"}
PATCH /repos/o/r/releases/3 {"draft":false,"make_latest":"legacy","tag_name":"v2"}
DELETE /repos/o/r/releases/3 `
	if strings.Join(got, "\n") != want {
		t.Error(strings.Join(got, "\n"))
	}
}

func TestUploadFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "my app.zip")
	data := strings.Repeat("slipstream", 50_000)
	os.WriteFile(path, []byte(data), 0o600)
	var files []map[string]any
	var removed []string
	digest, status := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(data))), 201
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "GET":
			json.NewEncoder(w).Encode(map[string]any{"id": 3, "assets": files})
		case "DELETE":
			removed = append(removed, r.URL.Path)
			w.WriteHeader(204)
		default:
			sent, _ := io.ReadAll(r.Body)
			if r.URL.RequestURI() != "/up/repos/o/r/releases/3/assets?name=my+app.zip" || string(sent) != data || r.ContentLength != int64(len(data)) {
				t.Error(r.URL, len(sent), r.ContentLength)
			}
			w.WriteHeader(status)
			json.NewEncoder(w).Encode(map[string]any{"id": 9, "size": len(sent), "digest": digest, "message": "no"})
		}
	})
	c.UploadURL = c.APIURL + "/up"
	last := 0
	send := func(path string) error {
		return c.UploadFile(t.Context(), repo, 3, path, func(p int) {
			if p <= last {
				t.Error("went back from", last, "to", p)
			}
			last = p
		})
	}
	if err := send(path); err != nil || last != 100 {
		t.Fatal(err, last)
	}
	refused := func(path, want string) {
		t.Helper()
		last = 0
		if err := send(path); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("wanted %q, got %v", want, err)
		}
	}
	files = []map[string]any{{"id": 5, "name": "my.app.zip", "state": "uploaded"}}
	refused(path, "already a file")
	files[0]["state"] = "starter" // half of an earlier try
	digest = "sha256:0"
	refused(path, "damaged")
	files, status = nil, 500
	refused(path, "500")
	os.WriteFile(filepath.Join(dir, "none"), nil, 0o600)
	refused(filepath.Join(dir, "none"), "empty")
	refused(dir, "isn't a file")
	refused(filepath.Join(dir, "gone"), "could not be opened")
	if got := strings.Join(removed, " "); got != "/repos/o/r/releases/assets/5 /repos/o/r/releases/assets/9" {
		t.Error(got)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := c.UploadFile(ctx, repo, 3, path, func(int) {}); err != context.Canceled {
		t.Error(err)
	}
}

func TestTagCommit(t *testing.T) {
	for body, want := range map[string]string{
		`{"data":{"repository":{"ref":null}}}`:                                        "",
		`{"data":{"repository":{"ref":{"target":{"oid":"a"}}}}}`:                      "a",
		`{"data":{"repository":{"ref":{"target":{"oid":"a","target":{"oid":"b"}}}}}}`: "b",
	} {
		if got, err := signedIn(t, reply(body)).TagCommit(t.Context(), repo, "v1"); err != nil || got != want {
			t.Error(got, err)
		}
	}
}
