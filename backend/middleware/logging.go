package middleware

import (
	"log"
	"net/http"
	"time"
)

// LoggingMiddleware creates a middleware that logs requests with proxy IP support.
func LoggingMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()

			// Wrap response writer to capture status code
			wrapped := &statusWriter{ResponseWriter: w, status: 200}

			next.ServeHTTP(wrapped, r)

			duration := time.Since(start)
			clientIP := ClientIP(r)

			log.Printf("[%s] %s %s %d %s %s",
				clientIP,
				r.Method,
				r.URL.Path,
				wrapped.status,
				duration.Round(time.Millisecond),
				r.UserAgent(),
			)
		})
	}
}

// statusWriter wraps http.ResponseWriter to capture the status code.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}
