package github

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/vxpzr/slipstream/internal/git"
)

const (
	releasesShown = 50
	maxFile       = 2 << 30 // GitHub takes files smaller than this
)

// Release is one version of a project, or a draft of one that only its owners can see.
type Release struct {
	ID        int64         `json:"id"`
	Tag       string        `json:"tag"`
	Title     string        `json:"title"`
	Notes     string        `json:"notes"` // as written
	HTML      string        `json:"html"`  // as shown
	Draft     bool          `json:"draft"`
	Early     bool          `json:"early"` // what GitHub calls a pre-release
	Latest    bool          `json:"latest"`
	Commit    string        `json:"commit"` // what a draft's tag will be put on: a commit, or a branch
	Author    Person        `json:"author"`
	Created   time.Time     `json:"created"`
	Published time.Time     `json:"published"`
	URL       string        `json:"url"`
	Files     []ReleaseFile `json:"files"`
}

type ReleaseFile struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Downloads int    `json:"downloads"`
	URL       string `json:"url"`
	Whole     bool   `json:"whole"` // it has arrived completely
}

type ReleaseList struct {
	Releases []Release `json:"releases"`
	CanWrite bool      `json:"canWrite"`
	More     bool      `json:"more"` // there are older ones
}

// ReleaseEdit is what the user can write in a release. An ID of 0 makes a new draft.
type ReleaseEdit struct {
	ID     int64  `json:"id"`
	Tag    string `json:"tag"`
	Commit string `json:"commit"` // only for a draft
	Title  string `json:"title"`
	Notes  string `json:"notes"`
	Early  bool   `json:"early"`
}

type restFile struct {
	ID        int64
	Name      string
	Size      int64
	State     string
	Digest    string
	Downloads int    `json:"download_count"`
	URL       string `json:"browser_download_url"`
}

func (f restFile) file() ReleaseFile {
	return ReleaseFile{ID: f.ID, Name: f.Name, Size: f.Size, Downloads: f.Downloads, URL: f.URL, Whole: f.State == "uploaded"}
}

type restRelease struct {
	ID         int64
	Tag        string `json:"tag_name"`
	Name       string
	Body       string
	BodyHTML   string `json:"body_html"`
	Draft      bool
	Prerelease bool
	Commit     string    `json:"target_commitish"`
	Created    time.Time `json:"created_at"`
	Published  time.Time `json:"published_at"`
	URL        string    `json:"html_url"`
	Author     *struct {
		Login  string
		Avatar string `json:"avatar_url"`
	}
	Assets []restFile
}

func (r restRelease) release() Release {
	out := Release{ID: r.ID, Tag: r.Tag, Title: r.Name, Notes: strings.ReplaceAll(r.Body, "\r\n", "\n"), HTML: r.BodyHTML, Draft: r.Draft, Early: r.Prerelease,
		Commit: r.Commit, Created: r.Created, Published: r.Published, URL: r.URL, Files: []ReleaseFile{}}
	if out.Title == "" {
		out.Title = r.Tag
	}
	if r.Author != nil {
		out.Author = Person{Login: r.Author.Login, Avatar: r.Author.Avatar}
	}
	for _, f := range r.Assets {
		out.Files = append(out.Files, f.file())
	}
	return out
}

// Releases lists the newest releases, drafts included if the user may change them.
func (c *Client) Releases(ctx context.Context, repo git.Slug) (*ReleaseList, error) {
	var (
		found  []restRelease
		about  struct{ Permissions struct{ Push bool } }
		latest struct{ ID int64 }
	)
	errs := make(chan error, 2)
	go func() { errs <- c.Get(ctx, repoPath(repo), &about) }()
	go func() {
		_ = c.Get(ctx, repoPath(repo)+"/releases/latest", &latest) // refused when nothing is published
		errs <- nil
	}()
	err := c.Get(ctx, fmt.Sprintf("%s/releases?per_page=%d", repoPath(repo), releasesShown), &found)
	if err := errors.Join(err, <-errs, <-errs); err != nil {
		return nil, err
	}
	out := &ReleaseList{Releases: []Release{}, CanWrite: about.Permissions.Push, More: len(found) == releasesShown}
	for _, r := range found {
		next := r.release()
		next.Latest = r.ID == latest.ID
		out.Releases = append(out.Releases, next)
	}
	return out, nil
}

// Draft gets a release as it is now, and refuses one that is published.
func (c *Client) Draft(ctx context.Context, repo git.Slug, id int64) (*Release, error) {
	now, err := c.release(ctx, repo, id)
	if err != nil {
		return nil, err
	}
	if !now.Draft {
		return nil, errors.New("This is already published.")
	}
	out := now.release()
	return &out, nil
}

func (c *Client) release(ctx context.Context, repo git.Slug, id int64) (*restRelease, error) {
	var r restRelease
	if err := c.Get(ctx, fmt.Sprintf("%s/releases/%d", repoPath(repo), id), &r); err != nil {
		return nil, err
	}
	return &r, nil
}

var (
	tagName  = regexp.MustCompile(`^[^\s~^:?*\[\\\-][^\s~^:?*\[\\]*$`)
	commitID = regexp.MustCompile(`^[0-9a-f]{40}$`)
	// oddLetters are what GitHub turns into dots in the names of files.
	oddLetters = regexp.MustCompile(`[^\w.+-]+`)
)

// SaveRelease changes a release, or makes a new draft. It never publishes anything.
func (c *Client) SaveRelease(ctx context.Context, repo git.Slug, e ReleaseEdit) (*Release, error) {
	if !tagName.MatchString(e.Tag) {
		return nil, errors.New("That version can't be used. It should look like v1.2.0.")
	}
	// GitHub forgets the tag of a draft when it isn't told again.
	fields := map[string]any{"tag_name": e.Tag, "name": e.Title, "body": e.Notes, "prerelease": e.Early}
	method, path := http.MethodPost, "releases"
	if e.ID != 0 {
		method, path = http.MethodPatch, fmt.Sprintf("releases/%d", e.ID)
		now, err := c.release(ctx, repo, e.ID)
		if err != nil {
			return nil, err
		}
		if !now.Draft && now.Tag != e.Tag {
			return nil, errors.New("The version of a published release can't be changed.")
		}
		if !now.Draft {
			e.Commit = ""
		}
	} else {
		fields["draft"] = true
		if e.Commit == "" {
			return nil, errors.New("Choose which commit to release.")
		}
	}
	if e.Commit != "" {
		if commitID.MatchString(e.Commit) {
			if err := c.Get(ctx, repoPath(repo)+"/git/commits/"+e.Commit, nil); err != nil {
				return nil, fmt.Errorf("GitHub doesn't have commit %s yet. Push it first.", e.Commit[:7])
			}
		}
		fields["target_commitish"] = e.Commit
	}
	var saved restRelease
	if err := c.write(ctx, method, repo, path, fields, &saved); err != nil {
		return nil, err
	}
	out := saved.release()
	return &out, nil
}

// PublishRelease lets everybody see a draft. GitHub puts its tag on the commit if there
// is no such tag yet. It refuses if the draft isn't what the user was looking at.
func (c *Client) PublishRelease(ctx context.Context, repo git.Slug, seen Release) error {
	now, err := c.release(ctx, repo, seen.ID)
	if err != nil {
		return err
	}
	if !now.Draft {
		return errors.New("This is already published.")
	}
	current := now.release()
	same := current.Tag == seen.Tag && current.Commit == seen.Commit && current.Title == seen.Title && current.Notes == seen.Notes &&
		current.Early == seen.Early && len(current.Files) == len(seen.Files)
	for i := range current.Files {
		if !current.Files[i].Whole {
			return fmt.Errorf("%s hasn't arrived completely. Remove it, then add it again.", current.Files[i].Name)
		}
		same = same && current.Files[i].ID == seen.Files[i].ID
	}
	if !same {
		return errors.New("This draft was changed on GitHub since you opened it. Look it over again, then publish.")
	}
	return c.write(ctx, http.MethodPatch, repo, fmt.Sprintf("releases/%d", seen.ID),
		map[string]any{"tag_name": seen.Tag, "draft": false, "make_latest": "legacy"}, nil) // the newest version becomes the latest
}

// DeleteDraft removes a draft with its files. Published releases are left alone.
func (c *Client) DeleteDraft(ctx context.Context, repo git.Slug, id int64) error {
	now, err := c.release(ctx, repo, id)
	if err != nil {
		return err
	}
	if !now.Draft {
		return errors.New("This has been published, so it can only be deleted on GitHub.")
	}
	return c.call(ctx, http.MethodDelete, fmt.Sprintf("%s/releases/%d", repoPath(repo), id), nil, nil)
}

func (c *Client) DeleteReleaseFile(ctx context.Context, repo git.Slug, file int64) error {
	return c.call(ctx, http.MethodDelete, fmt.Sprintf("%s/releases/assets/%d", repoPath(repo), file), nil, nil)
}

// TagCommit is the commit a tag is on at GitHub, or nothing if there is no such tag.
func (c *Client) TagCommit(ctx context.Context, repo git.Slug, tag string) (string, error) {
	var data struct {
		Repository *struct {
			Ref *struct {
				Target struct {
					OID    string
					Target *struct{ OID string }
				}
			}
		}
	}
	err := c.query(ctx, `query($owner: String!, $name: String!, $ref: String!) {
  repository(owner: $owner, name: $name) { ref(qualifiedName: $ref) { target { oid ... on Tag { target { oid } } } } }
}`, map[string]any{"owner": repo.Owner, "name": repo.Name, "ref": "refs/tags/" + tag}, &data)
	if err != nil {
		return "", err
	}
	if data.Repository == nil || data.Repository.Ref == nil {
		return "", nil
	}
	if inner := data.Repository.Ref.Target.Target; inner != nil {
		return inner.OID, nil
	}
	return data.Repository.Ref.Target.OID, nil
}

// counted reports how much of a file has been read, and adds up its checksum.
type counted struct {
	io.Reader
	done, size int64
	last       int
	tell       func(percent int)
}

func (r *counted) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.done += int64(n)
	if percent := int(r.done * 100 / r.size); percent != r.last {
		r.last = percent
		r.tell(percent)
	}
	return n, err
}

// UploadFile adds a file to a release, and checks that GitHub got all of it.
func (c *Client) UploadFile(ctx context.Context, repo git.Slug, release int64, path string, tell func(percent int)) error {
	name := filepath.Base(path)
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("%s could not be opened.", name)
	}
	defer file.Close()
	info, err := file.Stat()
	switch {
	case err != nil || !info.Mode().IsRegular():
		return fmt.Errorf("%s isn't a file.", name)
	case info.Size() == 0:
		return fmt.Errorf("%s is empty.", name)
	case info.Size() >= maxFile:
		return fmt.Errorf("%s is too big. GitHub takes files up to 2 GB.", name)
	}
	if err := c.makeRoom(ctx, repo, release, name); err != nil {
		return err
	}
	token, err := c.token(ctx, "")
	if err != nil {
		return err
	}
	hash := sha256.New()
	body := &counted{Reader: io.TeeReader(file, hash), size: info.Size(), tell: tell}
	address := fmt.Sprintf("%s%s/releases/%d/assets?name=%s", c.UploadURL, repoPath(repo), release, url.QueryEscape(name))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, io.NopCloser(body))
	if err != nil {
		return err
	}
	req.ContentLength = info.Size()
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/octet-stream")
	slow := &Client{HTTP: &http.Client{Transport: c.HTTP.Transport}} // big files take longer than other requests may
	var saved restFile
	if _, err := slow.send(req, &saved); err != nil {
		after, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		_ = c.makeRoom(after, repo, release, name) // GitHub keeps what it got
		return err
	}
	if want := "sha256:" + hex.EncodeToString(hash.Sum(nil)); saved.Size != info.Size() || saved.Digest != "" && saved.Digest != want {
		_ = c.DeleteReleaseFile(context.WithoutCancel(ctx), repo, saved.ID)
		return fmt.Errorf("%s was damaged on the way to GitHub, or changed while it was sent. Try again.", name)
	}
	return nil
}

// makeRoom removes what GitHub kept of an upload of this file that stopped halfway. It is
// an error if the release has the whole file already.
func (c *Client) makeRoom(ctx context.Context, repo git.Slug, release int64, name string) error {
	now, err := c.release(ctx, repo, release)
	if err != nil {
		return err
	}
	for _, f := range now.Assets {
		if !strings.EqualFold(f.Name, oddLetters.ReplaceAllString(name, ".")) {
			continue
		}
		if f.State == "uploaded" {
			return fmt.Errorf("There is already a file called %s. Remove it first.", f.Name)
		}
		return c.DeleteReleaseFile(ctx, repo, f.ID)
	}
	return nil
}
