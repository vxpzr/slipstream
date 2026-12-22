package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Where updates come from. These are only changed when building a copy for a test.
var (
	updateFeed  = "https://api.github.com/repos/vxpzr/slipstream/releases/latest"
	updateFiles = "https://github.com/vxpzr/slipstream/releases/download/"
	updateNotes = "https://raw.githubusercontent.com/vxpzr/slipstream/v%s/CHANGELOG.md"
	testVersion = ""
)

const maxUpdateSize = 300 << 20

// release is a published version. The digest is the fingerprint GitHub took of the
// download for this system when it was uploaded.
type release struct {
	version, url, digest string
	size                 int64
}

// newerThan compares versions such as 0.10.2 number by number.
func newerThan(a, b string) bool {
	x, okA := versionParts(a)
	y, okB := versionParts(b)
	if !okA || !okB {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}

func versionParts(v string) (parts [3]int, ok bool) {
	fields := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(fields) != 3 {
		return parts, false
	}
	for i, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil || n < 0 {
			return parts, false
		}
		parts[i] = n
	}
	return parts, true
}

func updateClient() *http.Client {
	return &http.Client{CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if len(via) > 5 {
			return errors.New("too many redirects")
		}
		if via[0].URL.Scheme == "https" && next.URL.Scheme != "https" {
			return errors.New("refusing to leave https")
		}
		return nil
	}}
}

func fetch(ctx context.Context, url string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "Slipstream")
	return updateClient().Do(request)
}

// latestRelease asks GitHub for the newest published version. It is nil if there is none.
func latestRelease(ctx context.Context) (*release, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	response, err := fetch(ctx, updateFeed)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub answered %s", response.Status)
	}
	var found struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
			Size   int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&found); err != nil {
		return nil, err
	}
	r := &release{version: strings.TrimPrefix(found.Tag, "v")}
	for _, a := range found.Assets {
		if a.Name == updateFile() {
			r.url, r.digest, r.size = a.URL, a.Digest, a.Size
		}
	}
	return r, nil
}

// download saves the file in dir, and only accepts it if it is exactly the file
// that was published.
func (r *release) download(ctx context.Context, dir string, progress func(percent int)) (string, error) {
	want, ok := strings.CutPrefix(r.digest, "sha256:")
	if !ok || len(want) != sha256.Size*2 {
		return "", errors.New("the release has no fingerprint to check against")
	}
	if !strings.HasPrefix(r.url, updateFiles) || r.size <= 0 || r.size > maxUpdateSize {
		return "", errors.New("the release is not where it should be")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	response, err := fetch(ctx, r.url)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the download answered %s", response.Status)
	}
	path := filepath.Join(dir, updateFile())
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	var done int64
	body := io.LimitReader(response.Body, r.size+1)
	buffer := make([]byte, 128<<10)
	for {
		n, err := body.Read(buffer)
		if n > 0 {
			if _, err := file.Write(buffer[:n]); err != nil {
				return "", err
			}
			hash.Write(buffer[:n])
			done += int64(n)
			progress(int(min(done*100/r.size, 100)))
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	if done != r.size || !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), want) {
		return "", errors.New("the download does not match its fingerprint")
	}
	return path, file.Close()
}
