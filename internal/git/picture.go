package git

import (
	"context"
	"errors"
	"path"
	"strconv"
	"strings"
)

const maxPicture = 24 << 20

// Picture is one side of a changed image.
type Picture struct {
	Type string `json:"type"`
	Data []byte `json:"data"`
	Size int    `json:"size"`
}

var pictureTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".jfif": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".avif": "image/avif", ".bmp": "image/bmp", ".ico": "image/x-icon", ".svg": "image/svg+xml", ".apng": "image/apng",
}

// blobID leaves out the zeros that Git gives for a file that isn't there.
func blobID(id string) string {
	if !hashPattern.MatchString(id) || strings.Trim(id, "0") == "" {
		return ""
	}
	return id
}

// Picture reads an image as it was in a diff. Git only has the contents of files that
// were staged at some point, so for others it is the file on disk.
func (r *Repo) Picture(ctx context.Context, file, blob string) (*Picture, error) {
	kind := pictureTypes[strings.ToLower(path.Ext(file))]
	if kind == "" {
		return nil, errors.New("This kind of picture can't be shown.")
	}
	if err := checkHash(blob); err != nil {
		return nil, err
	}
	tooBig := errors.New("This picture is too big to show.")
	var data string
	if res, err := r.read(ctx, "cat-file", "-s", blob); err != nil {
		if data, err = r.readFile(file); err != nil {
			return nil, err
		}
	} else {
		if size, _ := strconv.Atoi(strings.TrimSpace(res.out)); size > maxPicture {
			return nil, tooBig
		}
		res, err := r.read(ctx, "cat-file", "blob", blob)
		if err != nil {
			return nil, err
		}
		data = res.out
		if strings.HasPrefix(data, "version https://git-lfs.github.com/") {
			// Only a note of where the picture is. Git LFS fetches it if it has to.
			res, err := run(ctx, r.Path, slowTimeout, "", "cat-file", "--filters", "--path="+file, blob)
			if err != nil || res.out == data {
				return nil, errors.New("This picture is kept in Git LFS, and it couldn't be fetched.")
			}
			data = res.out
		}
	}
	if len(data) > maxPicture {
		return nil, tooBig
	}
	return &Picture{Type: kind, Data: []byte(data), Size: len(data)}, nil
}
