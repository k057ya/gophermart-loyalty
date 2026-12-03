package middleware

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestLogPreservesRequestBodyAndRecordsResponse(t *testing.T) {
	const body = `{"login":"test-user","password":"test-password"}`
	core, logs := observer.New(zap.InfoLevel)
	req := httptest.NewRequest(http.MethodPost, "/test?limit=10", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-token")
	originalBody := req.Body
	resp := httptest.NewRecorder()
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != originalBody {
			t.Fatal("middleware replaced the request body")
		}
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
	if len(entries) != 1 || entries[0].Message != "REQUEST" {
		t.Fatalf("expected one request log entry, got %d", len(entries))
	}
	fields := entries[0].ContextMap()
	if len(fields) != 4 || fields["uri"] != "/test" || fields["method"] != http.MethodPost || fields["status"] != int64(http.StatusOK) {
		t.Error("expected only the method, path, status, and duration in the request log")
	}
	duration, _ := fields["time"].(string)
	if _, err := time.ParseDuration(duration); err != nil {
		t.Error("request log should contain a valid duration")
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
	entries := logs.FilterMessage("REQUEST").All()
	if len(entries) != 1 {
		t.Fatalf("request log entries = %d, want 1", len(entries))
	}
	fields := entries[0].ContextMap()
	if fields["status"] != int64(http.StatusNoContent) {
		t.Errorf("logged status = %v, want 204", fields["status"])
	}
}

func TestLogDoesNotReadRequestBody(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)
	req := httptest.NewRequest(http.MethodPost, "/", iotest.ErrReader(errors.New("reader failed")))
	resp := httptest.NewRecorder()
	called := false
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		called = true
	})
	Log(zap.New(core).Sugar())(next).ServeHTTP(resp, req)
	if !called || resp.Result().StatusCode != http.StatusOK {
		t.Fatal("expected the handler to run and return the default status")
	}
	entries := logs.FilterMessage("REQUEST").All()
	if len(entries) != 1 || entries[0].ContextMap()["status"] != int64(http.StatusOK) {
		t.Error("expected the default status 200 in the request log")
	}
}
