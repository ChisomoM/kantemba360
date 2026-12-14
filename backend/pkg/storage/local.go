// Package storage keeps uploaded files, such as product photos.
package storage

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Local keeps files on the server's disk under Dir and serves them at
// BaseURL/files/<bucket>/<key>. It suits a single VPS; back the folder up.
type Local struct {
	Dir     string
	BaseURL string // the API's public address, without a trailing slash
}

// ErrBadKey is returned for bucket or object names that could escape Dir.
var ErrBadKey = errors.New("storage: bad bucket or object name")

// NewLocal makes the folder if it is missing.
func NewLocal(dir, baseURL string) (*Local, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("storage: create %s: %w", dir, err)
	}
	return &Local{Dir: dir, BaseURL: strings.TrimRight(baseURL, "/")}, nil
}

// Path is where an object lives on disk.
func (l *Local) Path(bucket, object string) (string, error) {
	if !clean(bucket) || !clean(object) {
		return "", ErrBadKey
	}
	return filepath.Join(l.Dir, bucket, filepath.FromSlash(object)), nil
}

// clean accepts only relative names made of safe parts.
func clean(name string) bool {
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") || path.Clean(name) != name {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." || strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}

// URL is the public link to an object.
func (l *Local) URL(bucket, object string) string {
	parts := strings.Split(object, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return l.BaseURL + "/files/" + url.PathEscape(bucket) + "/" + strings.Join(parts, "/")
}

// Upload writes the file and returns its public link.
func (l *Local) Upload(bucket, object string, data []byte) (string, error) {
	p, err := l.Path(bucket, object)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return "", err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o640); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return l.URL(bucket, object), nil
}

// Download reads a file back.
func (l *Local) Download(bucket, object string) ([]byte, error) {
	p, err := l.Path(bucket, object)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

// Delete removes a file. A missing file is not an error.
func (l *Local) Delete(bucket, object string) error {
	p, err := l.Path(bucket, object)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// GeneratePresignedURL returns the plain link: local files are public.
func (l *Local) GeneratePresignedURL(bucket, object string, _ int) (string, error) {
	if _, err := l.Path(bucket, object); err != nil {
		return "", err
	}
	return l.URL(bucket, object), nil
}
