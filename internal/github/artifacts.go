package github

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"

	"github.com/vxpzr/slipstream/internal/git"
)

// Artifact is a file, or a zip of some, that a build has kept.
type Artifact struct {
	ID      int64
	Name    string
	Size    int64 `json:"size_in_bytes"`
	Digest  string
	Expired bool
}

// BuildsOf lists what a workflow has built from exactly this commit, the newest first.
// Builds of pull requests are left out: they are of the commit merged with another.
func (c *Client) BuildsOf(ctx context.Context, repo git.Slug, workflow, commit string) ([]Build, error) {
	var reply struct {
		Runs []run `json:"workflow_runs"`
	}
	q := url.Values{"head_sha": {commit}, "per_page": {"40"}}
	if err := c.Get(ctx, fmt.Sprintf("%s/actions/workflows/%s/runs?%s", repoPath(repo), url.PathEscape(workflow), q.Encode()), &reply); err != nil {
		return nil, err
	}
	var out []Build
	for _, r := range reply.Runs {
		if r.HeadSHA == commit && (r.Event == "push" || r.Event == "workflow_dispatch") {
			out = append(out, r.build())
		}
	}
	return out, nil
}

// StartBuild has a workflow build a commit for one system. GitHub only builds what a
// branch ends with.
func (c *Client) StartBuild(ctx context.Context, repo git.Slug, workflow, commit, system string) error {
	var branches []struct{ Name string }
	if err := c.Get(ctx, fmt.Sprintf("%s/commits/%s/branches-where-head", repoPath(repo), url.PathEscape(commit)), &branches); err != nil {
		return err
	}
	if len(branches) == 0 {
		return errors.New("GitHub can only build the newest commit of a branch, and this draft is for an older one. Use the newest commit, or build it on your own computer.")
	}
	body, err := json.Marshal(map[string]any{"ref": branches[0].Name, "inputs": map[string]string{"system": system}})
	if err != nil {
		return err
	}
	return c.call(ctx, http.MethodPost, fmt.Sprintf("%s/actions/workflows/%s/dispatches", repoPath(repo), url.PathEscape(workflow)), body, nil)
}

// Artifacts lists what a build has kept.
func (c *Client) Artifacts(ctx context.Context, repo git.Slug, build int64) ([]Artifact, error) {
	var reply struct{ Artifacts []Artifact }
	err := c.Get(ctx, fmt.Sprintf("%s/actions/runs/%d/artifacts?per_page=100", repoPath(repo), build), &reply)
	return reply.Artifacts, err
}

// Download puts an artifact into a folder, as the file it is named after. GitHub may have
// that in a zip.
func (c *Client) Download(ctx context.Context, repo git.Slug, a Artifact, dir string, tell func(percent int)) (string, error) {
	if a.Name != filepath.Base(a.Name) || !filepath.IsLocal(a.Name) {
		return "", fmt.Errorf("%q can't be the name of a file.", a.Name)
	}
	if a.Size <= 0 || a.Size >= maxFile {
		return "", fmt.Errorf("%s is empty or too big.", a.Name)
	}
	token, err := c.token(ctx, "")
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s%s/actions/artifacts/%d/zip", c.APIURL, repoPath(repo), a.ID), nil)
	if err != nil {
		return "", err
	}
	// Go leaves this out when GitHub sends the request on to where it keeps its files.
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "Slipstream")
	res, err := (&http.Client{Transport: c.HTTP.Transport}).Do(req) // big files take longer than other requests may
	if err != nil {
		return "", errors.Join(ctx.Err(), errors.New("GitHub could not be reached. Check your internet connection."))
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GitHub refused to send %s (%d).", a.Name, res.StatusCode)
	}
	path := filepath.Join(dir, a.Name)
	part := path + ".part"
	defer os.Remove(part)
	file, err := os.Create(part)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(file, hash), &counted{Reader: io.LimitReader(res.Body, maxFile), size: a.Size, tell: tell})
	if err := errors.Join(err, file.Close()); err != nil {
		return "", fmt.Errorf("%s did not arrive: %w", a.Name, err)
	}
	if n != a.Size || a.Digest != "" && a.Digest != "sha256:"+hex.EncodeToString(hash.Sum(nil)) {
		return "", fmt.Errorf("%s was damaged on the way from GitHub. Try again.", a.Name)
	}
	if found, err := unwrap(part, path, a.Name); found || err != nil {
		return path, err
	}
	return path, os.Rename(part, path)
}

// unwrap takes a file out of a zip, if that is what this is. Nothing else in it matters.
func unwrap(from, to, name string) (bool, error) {
	z, err := zip.OpenReader(from)
	if err != nil {
		return false, nil // it is the file itself
	}
	defer z.Close()
	for _, f := range z.File {
		if f.Name != name || !f.Mode().IsRegular() {
			continue
		}
		in, err := f.Open()
		if err != nil {
			return true, err
		}
		defer in.Close()
		out, err := os.Create(to)
		if err != nil {
			return true, err
		}
		n, err := io.Copy(out, io.LimitReader(in, maxFile))
		if n == maxFile {
			err = fmt.Errorf("%s is too big.", name)
		}
		return true, errors.Join(err, out.Close())
	}
	return false, nil
}
