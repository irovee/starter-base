package httpx

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// Logging emits a basic request log with request id, method, and duration.
func Logging() Middleware {
	return LoggingWithObservability(nil, nil)
}

// LoggingWithLogger emits request logs through logger.
func LoggingWithLogger(logger Logger) Middleware {
	return LoggingWithObservability(logger, nil)
}

// LoggingWithObservability emits request logs and metrics.
func LoggingWithObservability(logger Logger, metrics Metrics) Middleware {
	logger = normalizeLogger(logger)
	metrics = normalizeMetrics(metrics)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

			next.ServeHTTP(recorder, r)

			duration := time.Since(start)
			fields := map[string]any{
				"rid":      GetRequestID(r.Context()),
				"method":   r.Method,
				"path":     r.URL.Path,
				"status":   recorder.status,
				"bytes":    recorder.bytes,
				"duration": duration,
			}
			logger.Info(r.Context(), "http request", fields)
			metrics.Count(r.Context(), "http_requests_total", 1, fields)
			metrics.ObserveDuration(r.Context(), "http_request_duration", duration, fields)
		})
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
	wrote  bool
}

func (r *statusRecorder) WriteHeader(status int) {
	if r.wrote {
		return
	}
	r.wrote = true
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(body []byte) (int, error) {
	if !r.wrote {
		r.WriteHeader(r.status)
	}
	n, err := r.ResponseWriter.Write(body)
	r.bytes += n
	return n, err
}

func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

// LoggingGin emits Gin request logs through logger.
func LoggingGin(logger Logger) gin.HandlerFunc {
	return LoggingGinWithObservability(logger, nil)
}

// LoggingGinWithObservability emits Gin request logs and metrics.
func LoggingGinWithObservability(logger Logger, metrics Metrics) gin.HandlerFunc {
	logger = normalizeLogger(logger)
	metrics = normalizeMetrics(metrics)
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		duration := time.Since(start)
		fields := map[string]any{
			"rid":      GetRequestID(c.Request.Context()),
			"method":   c.Request.Method,
			"path":     c.Request.URL.Path,
			"status":   c.Writer.Status(),
			"bytes":    c.Writer.Size(),
			"duration": duration,
		}
		logger.Info(c.Request.Context(), "http request", fields)
		metrics.Count(c.Request.Context(), "http_requests_total", 1, fields)
		metrics.ObserveDuration(c.Request.Context(), "http_request_duration", duration, fields)
	}
}
