package middleware

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestLogPreservesRequestBodyAndRecordsResponse(t *testing.T) {
	const body = "request payload"
	core, logs := observer.New(zap.InfoLevel)
	req := httptest.NewRequest(http.MethodPost, "/test?limit=10", strings.NewReader(body))
	resp := httptest.NewRecorder()
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, err := io.ReadAll(r.Body)
		if err != nil || string(got) != body {
			t.Fatalf("request body = %q, %v, want %q", got, err, body)
		}
		for _, part := range []string{"hello", " world"} {
			if _, err := io.WriteString(w, part); err != nil {
				t.Fatal(err)
			}
		}
	})
	Log(zap.New(core).Sugar())(next).ServeHTTP(resp, req)
	if resp.Code != http.StatusOK || resp.Body.String() != "hello world" {
		t.Fatalf("response = %d %q, want 200 and hello world", resp.Code, resp.Body)
	}

	entries := logs.All()
	if len(entries) != 2 || entries[0].Message != "REQUEST" || entries[1].Message != "RESPONSE" {
		t.Fatalf("expected request and response log entries, got %+v", entries)
	}
	request := entries[0].ContextMap()
	if request["uri"] != "/test" || request["method"] != http.MethodPost || request["body"] != body {
		t.Errorf("request log context = %v", request)
	}
	response := entries[1].ContextMap()
	if response["status"] != int64(http.StatusOK) || response["size"] != int64(resp.Body.Len()) {
		t.Errorf("response log context = %v, want status 200 and size %d", response, resp.Body.Len())
	}
}

func TestLogRecordsExplicitStatusWithoutBody(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)
	resp := httptest.NewRecorder()
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	Log(zap.New(core).Sugar())(next).ServeHTTP(resp, req)
	if resp.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", resp.Code, http.StatusNoContent)
	}
	entries := logs.FilterMessage("RESPONSE").All()
	if len(entries) != 1 {
		t.Fatalf("response entries = %d, want 1", len(entries))
	}
	fields := entries[0].ContextMap()
	if fields["status"] != int64(http.StatusNoContent) || fields["size"] != int64(0) {
		t.Errorf("response log context = %v, want status 204 and size 0", fields)
	}
}

func TestLogRejectsUnreadableBody(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", iotest.ErrReader(errors.New("reader failed")))
	resp := httptest.NewRecorder()
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("called the next handler with unreadable body")
	})
	Log(zap.NewNop().Sugar())(next).ServeHTTP(resp, req)
	if resp.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", resp.Code, http.StatusBadRequest)
	}
}
