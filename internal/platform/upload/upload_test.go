package upload_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/apperror"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/auth"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/httpx"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/server/servertest"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/storage"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/upload"
	"github.com/danielgtaylor/huma/v2"
)

const maxBytes = 3 << 20 // 3 MiB: above huma's 1 MiB default, the G1 criterion

type result struct {
	Title       string `json:"title"`
	FileName    string `json:"file_name"`
	Size        int64  `json:"size"`
	ContentType string `json:"content_type"`
}

type uploadModule struct{ store storage.Storage }

func (m uploadModule) RegisterRoutes(api huma.API) {
	upload.Register(api, huma.Operation{OperationID: "upload", Method: http.MethodPost, Path: "/files", Metadata: auth.Public()},
		upload.Spec{MaxBytes: maxBytes + 4096, Fields: map[string]*huma.Schema{"title": {Type: huma.TypeString}}},
		func(ctx context.Context, in *upload.Form) (*httpx.Response[result], error) {
			var res result
			for {
				part, err := in.Next()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					return nil, err
				}
				if part.FileName() == "" {
					if res.Title, err = part.Value(200); err != nil {
						return nil, err
					}
					continue
				}
				info, err := upload.Save(ctx, m.store, "files/test.pdf", part, maxBytes, "application/pdf")
				if err != nil {
					return nil, err
				}
				res.FileName, res.Size, res.ContentType = part.FileName(), info.Size, info.ContentType
			}
			if res.FileName == "" {
				return nil, apperror.BadRequest("file is required")
			}
			return httpx.OK(res), nil
		})
}

func pdf(size int) []byte {
	b := bytes.Repeat([]byte("0"), size)
	copy(b, "%PDF-1.7\n")
	return b
}

func form(t *testing.T, fileName string, content []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("title", "Báo cáo Q3")
	fw, err := mw.CreateFormFile("file", fileName)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(content)
	_ = mw.Close()
	return &buf, mw.FormDataContentType()
}

func send(t *testing.T, store storage.Storage, body io.Reader, contentType string, length int64) *httptest.ResponseRecorder {
	t.Helper()
	api := servertest.New(t, auth.Config{}, uploadModule{store: store})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/files", body)
	req.Header.Set("Content-Type", contentType)
	req.ContentLength = length
	w := httptest.NewRecorder()
	api.Server.Handler.ServeHTTP(w, req)
	return w
}

func newStore(t *testing.T) *storage.Local {
	s, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestUploadLargerThanDefaultLimit(t *testing.T) {
	store := newStore(t)
	body, ct := form(t, `C:\fakepath\..\bao-cao.pdf`, pdf(2<<20))
	w := send(t, store, body, ct, int64(body.Len()))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d %s", w.Code, w.Body.String())
	}
	for _, want := range []string{`"size":2097152`, `"content_type":"application/pdf"`, `"file_name":"bao-cao.pdf"`, `"title":"Báo cáo Q3"`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("body %s lacks %s", w.Body.String(), want)
		}
	}
	if info, err := store.Stat(context.Background(), "files/test.pdf"); err != nil || info.Size != 2<<20 {
		t.Errorf("stored file = %+v, %v", info, err)
	}
}

func TestUploadRejects(t *testing.T) {
	tooBig, ct := form(t, "a.pdf", pdf(maxBytes+10))
	exe, exeCT := form(t, "a.pdf", append([]byte("MZ\x90\x00"), make([]byte, 600)...))
	okBody, okCT := form(t, "a.pdf", pdf(100))

	tests := []struct {
		name   string
		body   io.Reader
		ct     string
		length int64
		status int
	}{
		{"declared length over limit", bytes.NewReader(tooBig.Bytes()), ct, int64(tooBig.Len()), 413},
		{"chunked body over limit", bytes.NewReader(tooBig.Bytes()), ct, -1, 413},
		{"real type is not PDF", exe, exeCT, int64(exe.Len()), 415},
		{"not multipart", strings.NewReader(`{"a":1}`), "application/json", 7, 415},
		{"truncated body", bytes.NewReader(okBody.Bytes()[:okBody.Len()-20]), okCT, int64(okBody.Len() - 20), 400},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newStore(t)
			w := send(t, store, tt.body, tt.ct, tt.length)
			if w.Code != tt.status {
				t.Errorf("status = %d %s, want %d", w.Code, w.Body.String(), tt.status)
			}
			if _, err := store.Stat(context.Background(), "files/test.pdf"); tt.status != 400 && !errors.Is(err, storage.ErrNotFound) {
				t.Errorf("a rejected upload left a file: %v", err)
			}
		})
	}
}

func TestOpenAPIDocumentsMultipart(t *testing.T) {
	api := servertest.New(t, auth.Config{}, uploadModule{}).Huma
	rb := api.OpenAPI().Paths["/files"].Post.RequestBody
	if rb == nil || rb.Content["multipart/form-data"] == nil {
		t.Fatal("multipart request body not documented")
	}
}

func TestSniff(t *testing.T) {
	if got := upload.Sniff([]byte("%PDF-1.4")); got != "application/pdf" {
		t.Errorf("Sniff(pdf) = %s", got)
	}
}
