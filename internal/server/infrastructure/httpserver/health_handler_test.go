package httpserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthHandlerReturnOK(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()

	handler := NewHandler()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}

	expectedContentType := "application/json; charset=utf-8"

	if got := rec.Header().Get("Content-Type"); got != expectedContentType {
		t.Fatalf("expected content type %q, got %q", expectedContentType, got)
	}

	var response healthResponse

	if err := json.NewDecoder(rec.Body).Decode(&response); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if response.Status != "OK" {
		t.Errorf("expected status %q, got %q", "ok", response.Status)
	}

	if response.Service != "@Linkptt/server" {
		t.Errorf("expected service %q, got %q", "linkptt-server", response.Service)
	}
}

func TestHealthHandlerRejectsUnsupportedMethod(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/health", nil)
	rec := httptest.NewRecorder()

	handler := NewHandler()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf(
			"expected status %d, got %d",
			http.StatusMethodNotAllowed,
			rec.Code,
		)
	}

	expectedAllow := "GET, HEAD"

	if got := rec.Header().Get("Allow"); got != expectedAllow {
		t.Errorf(
			"expected Allow header %q, got %q",
			expectedAllow,
			got,
		)
	}
}

func TestHandlerReturnsNotFoundForUnknownRoute(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/unknown", nil)
	rec := httptest.NewRecorder()

	handler := NewHandler()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf(
			"expected status %d, got %d",
			http.StatusNotFound,
			rec.Code,
		)
	}
}
