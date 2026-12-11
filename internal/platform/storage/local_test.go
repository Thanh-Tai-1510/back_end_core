package storage

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateKey(t *testing.T) {
	good := []string{"a", "documents/0193b7c2.pdf", "a/b/c/d/e/f/g/h", "x_1-2.tar.gz"}
	bad := []string{"", "/abs", "../x", "a/../b", "a//b", "A.pdf", `a\b`, "a/", ".hidden", "a b", "a/b/c/d/e/f/g/h/i", "a..b"}
	for _, k := range good {
		if err := ValidateKey(k); err != nil {
			t.Errorf("ValidateKey(%q) = %v, want nil", k, err)
		}
	}
	for _, k := range bad {
		if ValidateKey(k) == nil {
			t.Errorf("ValidateKey(%q) accepted a bad key", k)
		}
	}
}

func FuzzValidateKey(f *testing.F) {
	for _, s := range []string{"a/b.pdf", "../etc/passwd", "a/./b", "a\x00b"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, key string) {
		if ValidateKey(key) != nil {
			return
		}
		// Any accepted key must stay inside the root once joined.
		p := filepath.Join("root", filepath.FromSlash(key))
		if !strings.HasPrefix(p, "root"+string(filepath.Separator)) {
			t.Fatalf("key %q escapes the root: %s", key, p)
		}
	})
}

func newLocal(t *testing.T) *Local {
	t.Helper()
	l, err := NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

func TestLocalRoundTrip(t *testing.T) {
	ctx := context.Background()
	l := newLocal(t)

	info, err := l.Put(ctx, "docs/a.pdf", strings.NewReader("hello"), 5, "application/pdf")
	if err != nil {
		t.Fatal(err)
	}
	if info.Size != 5 || info.ContentType != "application/pdf" {
		t.Errorf("info = %+v", info)
	}

	rc, _, err := l.Open(ctx, "docs/a.pdf")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(b) != "hello" {
		t.Errorf("content = %q", b)
	}

	if err := l.Delete(ctx, "docs/a.pdf"); err != nil {
		t.Fatal(err)
	}
	if err := l.Delete(ctx, "docs/a.pdf"); err != nil {
		t.Errorf("deleting a missing key: %v", err)
	}
	if _, err := l.Stat(ctx, "docs/a.pdf"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Stat after delete = %v, want ErrNotFound", err)
	}
}

func TestLocalTooLargeLeavesNothing(t *testing.T) {
	ctx := context.Background()
	l := newLocal(t)

	if _, err := l.Put(ctx, "big.bin", strings.NewReader("123456"), 5, ""); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
	entries, _ := os.ReadDir(l.root.Name())
	if len(entries) != 0 {
		t.Errorf("left files behind: %v", entries)
	}
}

func TestLocalReplaceIsAtomic(t *testing.T) {
	ctx := context.Background()
	l := newLocal(t)
	if _, err := l.Put(ctx, "f.txt", strings.NewReader("old"), 10, ""); err != nil {
		t.Fatal(err)
	}
	// A failed replace keeps the old content.
	if _, err := l.Put(ctx, "f.txt", strings.NewReader("much too long"), 10, ""); err == nil {
		t.Fatal("expected ErrTooLarge")
	}
	b, _ := l.root.ReadFile("f.txt")
	if string(b) != "old" {
		t.Errorf("content = %q, want old", b)
	}
}

func TestLocalCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := newLocal(t).Put(ctx, "f.txt", strings.NewReader("x"), 10, ""); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}
