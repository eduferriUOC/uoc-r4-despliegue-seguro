package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"html"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"sync/atomic"
	"time"
)

//go:embed static/*
var staticFiles embed.FS

var (
	reqTotal  atomic.Int64
	errTotal  atomic.Int64
	startTime = time.Now()
	appEnv    = getEnv("APP_ENV", "development")
)

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func loggingMiddleware(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

		// Cabeceras básicas de seguridad HTTP
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self'; style-src 'unsafe-inline'")

		next.ServeHTTP(rec, r)

		reqTotal.Add(1)
		durationMs := time.Since(start).Milliseconds()

		if rec.status >= 500 {
			errTotal.Add(1)
			logger.Error("http_request_error",
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"duration_ms", durationMs,
				"remote_addr", r.RemoteAddr,
				"env", appEnv,
			)
			return
		}

		logger.Info("http_request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", durationMs,
			"remote_addr", r.RemoteAddr,
			"env", appEnv,
		)
	})
}

func buildRouter(logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()

	subFS, err := fs.Sub(staticFiles, "static")
	if err != nil {
		logger.Error("failed_to_load_static_fs", "error", err)
		os.Exit(1)
	}
	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.FS(subFS))))

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		safeEnv := html.EscapeString(appEnv)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		page := fmt.Sprintf(`<!DOCTYPE html>
<html lang="es">
<head><meta charset="UTF-8"><title>UOC A4 - Despliegue Seguro (%s)</title></head>
<body style="font-family:sans-serif;text-align:center;margin-top:50px;">
  <h1>Despliegue Seguro DevSecOps - Entorno: %s</h1>
  <img src="/static/logo.jpeg" alt="Logo del proyecto" style="max-width:400px;" />
</body>
</html>`, safeEnv, safeEnv)
		if _, err := w.Write([]byte(page)); err != nil {
			logger.Error("write_response_failed", "error", err)
		}
	})

	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		resp := map[string]any{
			"status":         "ok",
			"env":            appEnv,
			"uptime_seconds": int64(time.Since(startTime).Seconds()),
		}
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			logger.Error("health_encode_failed", "error", err)
		}
	})

	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		_, err := fmt.Fprintf(w,
			"# HELP app_http_requests_total Total de peticiones HTTP procesadas\n"+
				"# TYPE app_http_requests_total counter\n"+
				"app_http_requests_total %d\n"+
				"# HELP app_http_errors_total Total de errores HTTP 5xx\n"+
				"# TYPE app_http_errors_total counter\n"+
				"app_http_errors_total %d\n"+
				"# HELP app_uptime_seconds Segundos activa desde el arranque\n"+
				"# TYPE app_uptime_seconds gauge\n"+
				"app_uptime_seconds %d\n",
			reqTotal.Load(),
			errTotal.Load(),
			int64(time.Since(startTime).Seconds()),
		)
		if err != nil {
			logger.Error("metrics_write_failed", "error", err)
		}
	})

	return loggingMiddleware(logger, mux)
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	port := getEnv("PORT", "8080")

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           buildRouter(logger),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	logger.Info("server_starting", "port", port, "env", appEnv)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Error("server_crashed", "error", err)
		os.Exit(1)
	}
}