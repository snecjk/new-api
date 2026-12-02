package observability

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestSelectSessionHeader(t *testing.T) {
	for _, tc := range []struct {
		name    string
		headers map[string]string
		want    string
	}{
		{"primary wins", map[string]string{SessionHeader: "conv-123", SessionHeaderAlias: "other-456"}, "conv-123"},
		{"alias fallback", map[string]string{SessionHeaderAlias: "conv-789"}, "conv-789"},
		{"blank primary uses alias", map[string]string{SessionHeader: "   ", SessionHeaderAlias: "conv-789"}, "conv-789"},
		{"both blank", map[string]string{SessionHeader: "  ", SessionHeaderAlias: "\t"}, ""},
		{"absent", map[string]string{}, ""},
		{"mixed case header name", map[string]string{"LANGFUSE-SESSION-ID": "conv-case"}, "conv-case"},
		{"value trimmed", map[string]string{SessionHeader: "  conv-trim  "}, "conv-trim"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			header := http.Header{}
			for name, value := range tc.headers {
				header.Set(name, value)
			}
			assert.Equal(t, tc.want, SelectSessionHeader(header.Get))
		})
	}
}

func TestNormalizeSessionID(t *testing.T) {
	valid200 := strings.Repeat("a", 200)
	for _, tc := range []struct {
		name string
		raw  string
		want string
	}{
		{"valid", "conv-123", "conv-123"},
		{"trimmed", "  conv-123 \t", "conv-123"},
		{"empty", "", ""},
		{"whitespace", " \t ", ""},
		{"200 chars", valid200, valid200},
		{"201 chars", valid200 + "a", ""},
		{"control char", "conv\x01id", ""},
		{"newline", "conv\nid", ""},
		{"non ascii", "会话", ""},
		{"printable boundary", "abc~def", "abc~def"},
		{"delete char", "abc\x7f", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, normalizeSessionID(tc.raw))
		})
	}
}

func TestSessionAttributeOnRootAndGenerations(t *testing.T) {
	for _, tc := range []struct {
		name    string
		session string
		want    string
	}{
		{"valid", "conv-123", "conv-123"},
		{"absent", "", ""},
		{"invalid", "bad\nid", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := tracetest.NewSpanRecorder()
			provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
			t.Cleanup(func() { require.NoError(t, provider.Shutdown(context.Background())) })
			ctx, root := StartRootSpan(provider.Tracer("test"), context.Background(), RootSpanStart{
				RequestID:   "req-1",
				Environment: "test",
				SessionID:   tc.session,
			})
			require.NotNil(t, root)
			_, first := StartGeneration(provider.Tracer("test"), ctx, GenSpanStart{RetryIndex: 0})
			require.NotNil(t, first)
			_, second := StartGeneration(provider.Tracer("test"), ctx, GenSpanStart{RetryIndex: 1})
			require.NotNil(t, second)
			first.End(OutcomeError, nil)
			second.End(OutcomeOk, nil)
			root.End(OutcomeOk, nil)

			spans := recorder.Ended()
			require.Len(t, spans, 3)
			for _, span := range spans {
				attrs := attribute.NewSet(span.Attributes()...)
				value, ok := attrs.Value(attribute.Key(AttrSessionID))
				if tc.want == "" {
					assert.False(t, ok, "span %s must not carry an empty session attribute", span.Name())
					continue
				}
				require.True(t, ok, "span %s is missing the session attribute", span.Name())
				assert.Equal(t, tc.want, value.AsString())
			}

			rootAttrs := attribute.NewSet(spans[2].Attributes()...)
			requestID, ok := rootAttrs.Value(attribute.Key(AttrMetadata + "." + MetaRequestID))
			require.True(t, ok)
			assert.Equal(t, "req-1", requestID.AsString())
			environment, ok := rootAttrs.Value(attribute.Key(AttrEnvironment))
			require.True(t, ok)
			assert.Equal(t, "test", environment.AsString())
		})
	}
}
