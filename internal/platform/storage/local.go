package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"os"
	"path"
	"path/filepath"
)

// Local stores files in a folder shared by the api and worker processes
// (a Docker volume mounted into both). It is the driver while the app runs on one server.
type Local struct {
	root *os.Root
}

var _ Storage = (*Local)(nil)

// NewLocal opens (and creates if needed) the root folder.
func NewLocal(dir string) (*Local, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create storage dir: %w", err)
	}
	// os.Root confines every operation to dir: even a key that slipped past
	// ValidateKey cannot reach a file outside it (no "..", no symlink escape).
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open storage dir: %w", err)
	}
	return &Local{root: root}, nil
}

// Close releases the root folder handle.
func (l *Local) Close() error { return l.root.Close() }

// Put writes to a temporary file next to the target and renames it into place,
// so readers never see a half-written file.
func (l *Local) Put(ctx context.Context, key string, r io.Reader, maxBytes int64, contentType string) (Info, error) {
	if err := ValidateKey(key); err != nil {
		return Info{}, err
	}
	name := filepath.FromSlash(key)
	if dir := filepath.Dir(name); dir != "." {
		if err := l.root.MkdirAll(dir, 0o750); err != nil {
			return Info{}, fmt.Errorf("storage: create folder: %w", err)
		}
	}

	tmp := name + ".tmp-" + randomSuffix()
	f, err := l.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return Info{}, fmt.Errorf("storage: create temp file: %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
			_ = l.root.Remove(tmp)
		}
	}()

	// Read one byte past the limit to tell "exactly maxBytes" from "too large".
	n, err := io.Copy(f, io.LimitReader(ctxReader{ctx, r}, maxBytes+1))
	if err != nil {
		return Info{}, fmt.Errorf("storage: write %s: %w", key, err)
	}
	if n > maxBytes {
		return Info{}, ErrTooLarge
	}
	if err := f.Sync(); err != nil {
		return Info{}, fmt.Errorf("storage: sync %s: %w", key, err)
	}
	if err := f.Close(); err != nil {
		return Info{}, fmt.Errorf("storage: close %s: %w", key, err)
	}
	if err := l.root.Rename(tmp, name); err != nil {
		return Info{}, fmt.Errorf("storage: rename %s: %w", key, err)
	}
	ok = true
	return l.Stat(ctx, key)
}

// Open returns the file for reading.
func (l *Local) Open(_ context.Context, key string) (io.ReadCloser, Info, error) {
	if err := ValidateKey(key); err != nil {
		return nil, Info{}, err
	}
	f, err := l.root.Open(filepath.FromSlash(key))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, Info{}, ErrNotFound
	}
	if err != nil {
		return nil, Info{}, fmt.Errorf("storage: open %s: %w", key, err)
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, Info{}, fmt.Errorf("storage: stat %s: %w", key, err)
	}
	return f, infoOf(key, st), nil
}

// Stat returns the file's metadata.
func (l *Local) Stat(_ context.Context, key string) (Info, error) {
	if err := ValidateKey(key); err != nil {
		return Info{}, err
	}
	st, err := l.root.Stat(filepath.FromSlash(key))
	if errors.Is(err, fs.ErrNotExist) {
		return Info{}, ErrNotFound
	}
	if err != nil {
		return Info{}, fmt.Errorf("storage: stat %s: %w", key, err)
	}
	return infoOf(key, st), nil
}

// Delete removes the file; a missing file is fine.
func (l *Local) Delete(_ context.Context, key string) error {
	if err := ValidateKey(key); err != nil {
		return err
	}
	err := l.root.Remove(filepath.FromSlash(key))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("storage: delete %s: %w", key, err)
	}
	return nil
}

// infoOf builds Info. The local driver keeps no metadata, so the content type comes
// from the extension; the DB row of the file is the reference for its real type.
func infoOf(key string, st fs.FileInfo) Info {
	ct := mime.TypeByExtension(path.Ext(key))
	if ct == "" {
		ct = "application/octet-stream"
	}
	return Info{Key: key, Size: st.Size(), ContentType: ct, ModTime: st.ModTime()}
}

// ctxReader stops a long copy as soon as the request or job is cancelled.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
