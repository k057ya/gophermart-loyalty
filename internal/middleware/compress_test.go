package middleware

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.uber.org/zap"
)

func TestCompress(t *testing.T) {
	const payload = `{"message":"hello"}`
	tests := []struct {
		name         string
		contentType  string
		gzipRequest  bool
		acceptGzip   bool
		wantEncoding string
	}{
		{name: "plain request and response", contentType: "application/json"},
		{name: "decompress request", contentType: "application/json", gzipRequest: true},
		{name: "compress response", contentType: "application/json", acceptGzip: true, wantEncoding: "gzip"},
		{name: "gzip request and response", contentType: "application/json", gzipRequest: true, acceptGzip: true, wantEncoding: "gzip"},
		{name: "plain text bypasses compression", contentType: "text/plain", acceptGzip: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body io.Reader = strings.NewReader(payload)
			if tt.gzipRequest {
				var compressed bytes.Buffer
				writer := gzip.NewWriter(&compressed)
				if _, err := io.WriteString(writer, payload); err != nil {
					t.Fatal(err)
				}
				if err := writer.Close(); err != nil {
					t.Fatal(err)
				}
				body = &compressed
			}
			req := httptest.NewRequest(http.MethodPost, "/", body)
			req.Header.Set("Content-Type", tt.contentType)
			if tt.gzipRequest {
				req.Header.Set("Content-Encoding", "gzip")
			}
			if tt.acceptGzip {
				req.Header.Set("Accept-Encoding", "gzip")
			}
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got, err := io.ReadAll(r.Body)
				if err != nil || string(got) != payload {
					t.Fatalf("request body = %q, %v, want %q", got, err, payload)
				}
				w.Header().Set("Content-Type", tt.contentType)
				w.WriteHeader(http.StatusCreated)
				if _, err := w.Write(got); err != nil {
					t.Fatal(err)
				}
			})

			resp := httptest.NewRecorder()
			Compress(zap.NewNop().Sugar())(next).ServeHTTP(resp, req)
			if resp.Code != http.StatusCreated {
				t.Errorf("status = %d, want %d", resp.Code, http.StatusCreated)
			}
			if got := resp.Header().Get("Content-Encoding"); got != tt.wantEncoding {
				t.Fatalf("Content-Encoding = %q, want %q", got, tt.wantEncoding)
			}
			var responseBody io.Reader = resp.Body
			if tt.wantEncoding == "gzip" {
				reader, err := gzip.NewReader(responseBody)
				if err != nil {
					t.Fatal(err)
				}
				defer reader.Close()
				responseBody = reader
			}
			got, err := io.ReadAll(responseBody)
			if err != nil || string(got) != payload {
				t.Errorf("response body = %q, %v, want %q", got, err, payload)
			}
		})
	}
}

func TestCompressRejectsInvalidGzip(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("not compressed"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "gzip")
	resp := httptest.NewRecorder()
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("called the next handler with invalid gzip")
	})
	Compress(zap.NewNop().Sugar())(next).ServeHTTP(resp, req)
	if resp.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", resp.Code, http.StatusBadRequest)
	}
}
