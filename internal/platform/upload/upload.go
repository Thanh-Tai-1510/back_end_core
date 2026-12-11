// Package upload is the only way an operation accepts files (rule GO8).
//
// It streams multipart/form-data straight into storage: nothing is buffered in memory
// or in a temp folder, so a 200 MB PDF costs a few KB of RAM. The file type is checked
// from the content's first bytes, never from the client's file name or header.
//
//	upload.Register(api, huma.Operation{...}, upload.Spec{MaxBytes: 50 << 20},
//		func(ctx context.Context, in *upload.Form) (*httpx.Response[out], error) {
//			for {
//				part, err := in.Next()
//				if errors.Is(err, io.EOF) { break }
//				if err != nil { return nil, err }
//				if part.FileName() == "" { continue } // a plain form field
//				info, err := upload.Save(ctx, store, key, part, 50<<20, "application/pdf")
//				...
//			}
//		})
package upload

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/apperror"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/storage"
	"github.com/danielgtaylor/huma/v2"
)

// Spec describes what an upload operation accepts.
type Spec struct {
	// MaxBytes caps the whole request body.
	MaxBytes int64
	// ReadTimeout is how long the client may take to send the body (default 10 minutes).
	ReadTimeout time.Duration
	// Fields documents extra text fields; "file" (binary) is always documented.
	Fields map[string]*huma.Schema
}

// Register adds an upload operation. The handler receives the streaming form.
func Register[O any](api huma.API, op huma.Operation, spec Spec, h func(ctx context.Context, in *Form) (*O, error)) {
	if spec.MaxBytes <= 0 {
		panic("upload: Spec.MaxBytes is required")
	}
	if spec.ReadTimeout <= 0 {
		spec.ReadTimeout = 10 * time.Minute
	}
	op.MaxBodyBytes = spec.MaxBytes
	op.BodyReadTimeout = spec.ReadTimeout
	if op.Errors == nil {
		op.Errors = []int{http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType}
	}

	huma.Register(api, op, func(ctx context.Context, in *Form) (*O, error) {
		return h(ctx, in)
	})
	document(api, op, spec)
}

// document adds the multipart request body to the OpenAPI entry. It must run after
// huma.Register: a request body schema present at registration makes huma read and
// parse the whole body itself, which is exactly what streaming avoids.
func document(api huma.API, op huma.Operation, spec Spec) {
	props := map[string]*huma.Schema{
		"file": {Type: huma.TypeString, Format: "binary", ContentEncoding: "binary"},
	}
	for name, s := range spec.Fields {
		props[name] = s
	}
	item := api.OpenAPI().Paths[op.Path]
	if item == nil {
		return
	}
	var registered *huma.Operation
	switch op.Method {
	case http.MethodPost:
		registered = item.Post
	case http.MethodPut:
		registered = item.Put
	case http.MethodPatch:
		registered = item.Patch
	}
	if registered == nil {
		panic("upload: operation " + op.OperationID + " must be POST, PUT or PATCH")
	}
	registered.RequestBody = &huma.RequestBody{
		Required: true,
		Content: map[string]*huma.MediaType{
			"multipart/form-data": {Schema: &huma.Schema{Type: huma.TypeObject, Properties: props, Required: []string{"file"}}},
		},
	}
}

// Form streams the parts of a multipart body. It is the input type of an upload
// operation: huma calls Resolve before the handler, which sets up the stream.
type Form struct {
	mr *multipart.Reader
}

// Resolve implements huma.Resolver.
func (f *Form) Resolve(ctx huma.Context) []error {
	mt, params, err := mime.ParseMediaType(ctx.Header("Content-Type"))
	if err != nil || mt != "multipart/form-data" || params["boundary"] == "" {
		return []error{apperror.UnsupportedMediaType("request body must be multipart/form-data")}
	}
	op := ctx.Operation()
	if cl := ctx.Header("Content-Length"); cl != "" {
		var n int64
		if _, err := fmt.Sscan(cl, &n); err == nil && n > op.MaxBodyBytes {
			return []error{tooLarge(op.MaxBodyBytes)}
		}
	}
	// huma only applies BodyReadTimeout when it reads the body itself; here we do.
	_ = ctx.SetReadDeadline(time.Now().Add(op.BodyReadTimeout))
	f.mr = multipart.NewReader(&limitReader{r: ctx.BodyReader(), left: op.MaxBodyBytes, limit: op.MaxBodyBytes}, params["boundary"])
	return nil
}

// Next returns the next part, or io.EOF after the last one.
func (f *Form) Next() (*Part, error) {
	p, err := f.mr.NextPart()
	if err != nil {
		return nil, mapErr(err)
	}
	return &Part{p: p}, nil
}

// Part is one form field or file.
type Part struct {
	p *multipart.Part
}

// Name is the form field name.
func (p *Part) Name() string { return p.p.FormName() }

// FileName is the client's file name reduced to a safe base name, for display only.
// It is empty for plain fields. Never build a storage key or path from it.
func (p *Part) FileName() string {
	name := filepath.Base(strings.ReplaceAll(p.p.FileName(), "\\", "/"))
	if name == "." || name == "/" {
		return ""
	}
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	if len(name) > 255 {
		name = name[:255]
	}
	return name
}

// Value reads a plain field, up to maxBytes.
func (p *Part) Value(maxBytes int64) (string, error) {
	b, err := io.ReadAll(io.LimitReader(p.p, maxBytes+1))
	if err != nil {
		return "", mapErr(err)
	}
	if int64(len(b)) > maxBytes {
		return "", apperror.PayloadTooLarge(fmt.Sprintf("field %s must not exceed %d bytes", p.Name(), maxBytes))
	}
	return string(b), nil
}

// Save checks the part's real content type against allowed (empty = any) and streams it
// into s under key, reading at most maxBytes. It returns the stored file's info with
// the sniffed content type.
func Save(ctx context.Context, s storage.Storage, key string, p *Part, maxBytes int64, allowed ...string) (storage.Info, error) {
	head := make([]byte, 512)
	n, err := io.ReadFull(p.p, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return storage.Info{}, mapErr(err)
	}
	head = head[:n]
	ct := Sniff(head)
	if len(allowed) > 0 && !slices.Contains(allowed, ct) {
		return storage.Info{}, apperror.UnsupportedMediaType("file type " + ct + " is not allowed")
	}

	info, err := s.Put(ctx, key, io.MultiReader(bytes.NewReader(head), p.p), maxBytes, ct)
	switch {
	case errors.Is(err, storage.ErrTooLarge):
		return storage.Info{}, apperror.PayloadTooLarge(fmt.Sprintf("file must not exceed %d bytes", maxBytes))
	case err != nil:
		return storage.Info{}, mapErr(err)
	}
	info.ContentType = ct
	return info, nil
}

// Sniff returns the media type of content from its first bytes (no parameters).
func Sniff(head []byte) string {
	ct, _, _ := mime.ParseMediaType(http.DetectContentType(head))
	switch {
	case ct == "application/zip" && bytes.Contains(head, []byte("word/")):
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ct == "application/zip" && bytes.Contains(head, []byte("xl/")):
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	}
	return ct
}

// limitReader stops at the operation's body limit with an *http.MaxBytesError.
type limitReader struct {
	r     io.Reader
	left  int64
	limit int64
}

func (l *limitReader) Read(p []byte) (int, error) {
	if l.left <= 0 {
		return 0, &http.MaxBytesError{Limit: l.limit}
	}
	if int64(len(p)) > l.left {
		p = p[:l.left]
	}
	n, err := l.r.Read(p)
	l.left -= int64(n)
	return n, err
}

func tooLarge(limit int64) error {
	return apperror.PayloadTooLarge(fmt.Sprintf("request body must not exceed %d bytes", limit))
}

// mapErr turns stream errors into client errors; anything else stays a 500.
func mapErr(err error) error {
	var mbe *http.MaxBytesError
	switch {
	case errors.Is(err, io.EOF):
		return io.EOF
	case errors.As(err, &mbe):
		return tooLarge(mbe.Limit)
	case errors.Is(err, multipart.ErrMessageTooLarge), errors.Is(err, io.ErrUnexpectedEOF):
		return apperror.BadRequest("malformed multipart body").WithCause(err)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded), isTimeout(err):
		return apperror.New(http.StatusRequestTimeout, "REQUEST_TIMEOUT", "upload took too long").WithCause(err)
	}
	return err
}

func isTimeout(err error) bool {
	var t interface{ Timeout() bool }
	return errors.As(err, &t) && t.Timeout()
}
