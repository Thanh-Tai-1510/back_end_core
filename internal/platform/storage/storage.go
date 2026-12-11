// Package storage is the only way code reads or writes files (rule GO27).
//
// Files are addressed by key, never by path: the DB stores the key, and the driver
// decides where the bytes live. Moving from the local driver to an S3-compatible one
// (Cloudflare R2) is then a config change plus a copy of the files.
//
// Keys are slash-separated lowercase segments, e.g. "documents/0193b7c2-....pdf".
// Build them from IDs the server generated (UUIDv7), never from client file names.
package storage

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
)

// ErrNotFound is returned when a key has no file.
var ErrNotFound = errors.New("storage: file not found")

// ErrTooLarge is returned by Put when the content exceeds the limit given to it.
var ErrTooLarge = errors.New("storage: file too large")

// Info describes a stored file.
type Info struct {
	Key         string
	Size        int64
	ContentType string
	ModTime     time.Time
}

// Storage is implemented by every driver.
type Storage interface {
	// Put stores r under key, replacing any existing file, and reads at most maxBytes
	// (ErrTooLarge beyond that, and nothing is kept). A partial write is never visible.
	Put(ctx context.Context, key string, r io.Reader, maxBytes int64, contentType string) (Info, error)
	// Open returns the file's content; the caller must Close it.
	Open(ctx context.Context, key string) (io.ReadCloser, Info, error)
	// Stat returns the file's metadata without reading it.
	Stat(ctx context.Context, key string) (Info, error)
	// Delete removes the file. Deleting a missing key is not an error.
	Delete(ctx context.Context, key string) error
}

// keyRe: 1-8 segments of lowercase letters, digits, '.', '_' and '-', each starting with
// a letter or digit. No "..", no leading slash, no backslash: a key can never escape the root.
var keyRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}(/[a-z0-9][a-z0-9._-]{0,127}){0,7}$`)

// ValidateKey rejects keys that are not safe on every driver.
func ValidateKey(key string) error {
	if !keyRe.MatchString(key) || strings.Contains(key, "..") {
		return fmt.Errorf("storage: invalid key %q", key)
	}
	return nil
}

// randomSuffix names temporary files so two concurrent writes of one key never collide.
func randomSuffix() string {
	return strings.ToLower(rand.Text()[:10])
}
