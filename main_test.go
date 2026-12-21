package main

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newTestLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

func TestHomeRouteServesImageTag(t *testing.T) {
	handler := buildRouter(newTestLogger())
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("esperado 200, obtenido %d", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), `/static/logo.jpeg`) {
		t.Errorf("el HTML no contiene la referencia a /static/logo.jpeg")
	}
	if rr.Header().Get("X-Frame-Options") != "DENY" {
		t.Errorf("falta la cabecera de seguridad X-Frame-Options")
	}
}

func TestStaticLogoExists(t *testing.T) {
	handler := buildRouter(newTestLogger())
	req := httptest.NewRequest(http.MethodGet, "/static/logo.jpeg", nil)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("esperado 200 al pedir /static/logo.jpeg, obtenido %d", rr.Code)
	}
}

func TestHealthAndMetricsEndpoints(t *testing.T) {
	handler := buildRouter(newTestLogger())

	for _, tc := range []struct {
		path     string
		expected string
	}{
		{"/health", `"status":"ok"`},
		{"/metrics", "app_http_requests_total"},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("ruta %s devolvió %d", tc.path, rr.Code)
		}
		if !strings.Contains(rr.Body.String(), tc.expected) {
			t.Errorf("ruta %s no contiene %q", tc.path, tc.expected)
		}
	}
}