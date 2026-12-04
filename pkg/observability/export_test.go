package observability

import (
	"net/http"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func NewTestHTTPExporter(client *http.Client) (*Exporter, error) {
	cfg := validConfig()
	cfg.ExportTimeoutSec = 1
	return newExporter(cfg, client)
}

// NewTestExporter exists only in the test binary for cross-package integration
// tests. Production has no injectable provider or insecure transport setting.
func NewTestExporter(cfg Config, sink sdktrace.SpanExporter) *Exporter {
	return &Exporter{config: cfg, enabled: cfg.Enabled, provider: sdktrace.NewTracerProvider(sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(cfg.SampleRate))), sdktrace.WithSyncer(sink))}
}

// ResetIdleSessionsForTest clears process-local idle session state between tests.
func ResetIdleSessionsForTest() {
	defaultIdleSessions = newIdleSessionStore(defaultIdleBackend, time.Now, maxMemoryIdleSessions)
}

// UseMemoryIdleSessionsForTest forces the in-process backend without touching
// shared Redis globals that background workers may read concurrently.
func UseMemoryIdleSessionsForTest() {
	defaultIdleSessions = newIdleSessionStore(func() idleSessionBackend { return nil }, time.Now, maxMemoryIdleSessions)
}
