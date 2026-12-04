package observability

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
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

func TestFirstUserText(t *testing.T) {
	claudeText := "claude hello"
	for _, tc := range []struct {
		name    string
		request any
		want    string
	}{
		{
			"openai string content",
			&dto.GeneralOpenAIRequest{Messages: []dto.Message{
				{Role: "system", Content: "sys"},
				{Role: "user", Content: "hello"},
				{Role: "user", Content: "second"},
			}},
			"hello",
		},
		{
			"openai text blocks skip media",
			&dto.GeneralOpenAIRequest{Messages: []dto.Message{
				{Role: "user", Content: []any{
					map[string]any{"type": "text", "text": "hello"},
					map[string]any{"type": "image_url", "image_url": map[string]any{"url": "x"}},
				}},
			}},
			"hello",
		},
		{
			"openai no user role",
			&dto.GeneralOpenAIRequest{Messages: []dto.Message{{Role: "system", Content: "sys"}}},
			"",
		},
		{
			"claude string content",
			&dto.ClaudeRequest{Messages: []dto.ClaudeMessage{
				{Role: "user", Content: "claude hello"},
				{Role: "user", Content: "second"},
			}},
			"claude hello",
		},
		{
			"claude text block",
			&dto.ClaudeRequest{Messages: []dto.ClaudeMessage{
				{Role: "user", Content: []dto.ClaudeMediaMessage{{Type: "text", Text: &claudeText}}},
			}},
			"claude hello",
		},
		{
			"gemini user role",
			&dto.GeminiChatRequest{Contents: []dto.GeminiChatContent{
				{Role: "model", Parts: []dto.GeminiPart{{Text: "assistant"}}},
				{Role: "user", Parts: []dto.GeminiPart{{Text: "gemini hello"}}},
			}},
			"gemini hello",
		},
		{
			"responses string input",
			&dto.OpenAIResponsesRequest{Input: []byte(`"response hello"`)},
			"response hello",
		},
		{
			"responses array input",
			&dto.OpenAIResponsesRequest{Input: []byte(`[{"type":"message","role":"assistant","content":[{"type":"input_text","text":"no"}]},{"type":"message","role":"user","content":[{"type":"input_text","text":"response hello"}]}]`)},
			"response hello",
		},
		{
			"responses image only",
			&dto.OpenAIResponsesRequest{Input: []byte(`[{"type":"message","role":"user","content":[{"type":"input_image","image_url":"x"}]}]`)},
			"",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, firstUserText(tc.request))
		})
	}
}

func TestSessionFingerprint(t *testing.T) {
	const secret = "sk-lf-test"
	base := &dto.GeneralOpenAIRequest{Messages: []dto.Message{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "opening"},
	}}
	extended := &dto.GeneralOpenAIRequest{Messages: []dto.Message{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "opening"},
		{Role: "assistant", Content: "reply"},
		{Role: "user", Content: "next"},
	}}

	first := sessionFingerprint(base, 42, secret)
	require.NotEmpty(t, first)
	assert.True(t, strings.HasPrefix(first, "auto-"))
	assert.LessOrEqual(t, len(first), maxSessionIDLength)
	assert.Equal(t, first, sessionFingerprint(extended, 42, secret), "appended turns must keep the same opening")
	assert.NotEqual(t, first, sessionFingerprint(base, 43, secret), "users must be isolated")
	assert.NotEqual(t, first, sessionFingerprint(&dto.GeneralOpenAIRequest{Messages: []dto.Message{{Role: "user", Content: "other"}}}, 42, secret))
	assert.NotEqual(t, first, sessionFingerprint(&dto.GeneralOpenAIRequest{Messages: base.Messages, User: []byte(`"end-user"`)}, 42, secret))
	assert.Empty(t, sessionFingerprint(base, 42, ""))
	assert.Empty(t, sessionFingerprint(&dto.GeneralOpenAIRequest{Messages: []dto.Message{{Role: "system", Content: "sys"}}}, 42, secret))
}

func TestSessionFingerprintTruncatesLongOpening(t *testing.T) {
	long := strings.Repeat("a", fingerprintTextLimit+512)
	base := &dto.GeneralOpenAIRequest{Messages: []dto.Message{{Role: "user", Content: long}}}
	grown := &dto.GeneralOpenAIRequest{Messages: []dto.Message{{Role: "user", Content: long + "tail"}}}
	assert.Equal(t, sessionFingerprint(base, 7, "secret"), sessionFingerprint(grown, 7, "secret"))
}

func TestAutoSessionIDStrategy(t *testing.T) {
	cfg := Config{SessionStrategy: SessionStrategyHeader, SessionIdleMinutes: 30, SecretKey: "secret"}
	request := &dto.GeneralOpenAIRequest{Messages: []dto.Message{{Role: "user", Content: "opening"}}}
	assert.Empty(t, AutoSessionID(cfg, request, 1))

	cfg.SessionStrategy = SessionStrategyAuto
	assert.True(t, strings.HasPrefix(AutoSessionID(cfg, request, 1), "auto-"))
	assert.Empty(t, AutoSessionID(cfg, request, 0), "unauthenticated users get no session")
}

func TestSanitizeUserAgent(t *testing.T) {
	assert.Equal(t, "agent/1.0", sanitizeUserAgent("  agent/1.0\x01\r\n "))
	assert.Equal(t, "", sanitizeUserAgent(" \x01\x02 "))
	long := strings.Repeat("u", maxUserAgentBytes+50)
	assert.LessOrEqual(t, len(sanitizeUserAgent(long)), maxUserAgentBytes)
	multibyte := strings.Repeat("界", maxUserAgentBytes)
	assert.LessOrEqual(t, len(sanitizeUserAgent(multibyte)), maxUserAgentBytes)
	assert.True(t, utf8.ValidString(sanitizeUserAgent(multibyte)))
}

func TestIdleSessionStoreMemory(t *testing.T) {
	clock := time.Unix(1700000000, 0)
	store := newIdleSessionStore(func() idleSessionBackend { return nil }, func() time.Time { return clock }, 3)

	first := store.resolve(1, 30)
	require.NotEmpty(t, first)
	assert.LessOrEqual(t, len(first), maxSessionIDLength)
	assert.Equal(t, first, store.resolve(1, 30), "within the window the session is reused")
	assert.NotEqual(t, first, store.resolve(2, 30), "users do not share sessions")

	clock = clock.Add(31 * time.Minute)
	assert.NotEqual(t, first, store.resolve(1, 30), "idle expiry starts a new session")

	for user := 10; user < 30; user++ {
		store.resolve(user, 30)
	}
	store.mu.Lock()
	size := len(store.entries)
	store.mu.Unlock()
	assert.LessOrEqual(t, size, 3, "in-memory state stays bounded")
}

func TestIdleSessionStoreRedis(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	now := time.Unix(1700000000, 0)
	store := newIdleSessionStore(func() idleSessionBackend {
		return redisIdleBackend{client: client}
	}, func() time.Time { return now }, 16)

	first := store.resolve(1, 30)
	require.NotEmpty(t, first)
	assert.Equal(t, first, store.resolve(1, 30))

	results := make([]string, 2)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			results[index] = store.resolve(2, 30)
		}(i)
	}
	wg.Wait()
	assert.Equal(t, results[0], results[1], "concurrent first requests converge on one session")

	server.FastForward(31 * time.Minute)
	assert.NotEqual(t, first, store.resolve(1, 30), "expired Redis key starts a new session")
}

func TestRootSpanSessionUserAndUserAgent(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	t.Cleanup(func() { require.NoError(t, provider.Shutdown(context.Background())) })

	ctx, root := StartRootSpan(provider.Tracer("test"), context.Background(), RootSpanStart{
		RequestID:   "attrs",
		Environment: "test",
		SessionID:   "conv-1",
		UserAgent:   "Agent/1.0\x01",
	})
	require.NotNil(t, root)
	root.SetUser(42)
	root.SetSessionID("should-not-override")
	_, generation := StartGeneration(provider.Tracer("test"), ctx, GenSpanStart{})
	require.NotNil(t, generation)
	generation.End(OutcomeOk, nil)
	root.End(OutcomeOk, nil)

	spans := recorder.Ended()
	require.Len(t, spans, 2)
	for _, span := range spans {
		attrs := attribute.NewSet(span.Attributes()...)
		sessionID, ok := attrs.Value(attribute.Key(AttrSessionID))
		require.True(t, ok)
		assert.Equal(t, "conv-1", sessionID.AsString())
		userID, ok := attrs.Value(attribute.Key(AttrUserID))
		require.True(t, ok)
		assert.EqualValues(t, 42, userID.AsInt64())
		userAgent, ok := attrs.Value(attribute.Key(AttrUserAgent))
		require.True(t, ok)
		assert.Equal(t, "Agent/1.0", userAgent.AsString())
	}

	recorder2 := tracetest.NewSpanRecorder()
	provider2 := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder2))
	t.Cleanup(func() { require.NoError(t, provider2.Shutdown(context.Background())) })
	_, locked := StartRootSpan(provider2.Tracer("test"), context.Background(), RootSpanStart{
		RequestID: "locked",
		SessionID: strings.Repeat("x", maxSessionIDLength+1),
	})
	require.NotNil(t, locked)
	assert.True(t, locked.SessionLocked())
	locked.SetSessionID("auto-fingerprint")
	locked.End(OutcomeOk, nil)
	attrs := attribute.NewSet(recorder2.Ended()[0].Attributes()...)
	_, ok := attrs.Value(attribute.Key(AttrSessionID))
	assert.False(t, ok, "invalid explicit header must suppress automatic sessions")
}

func TestDisplayModelName(t *testing.T) {
	assert.Equal(t, "client-model", displayModelName(ModelNameSourceOrigin, "client-model", "upstream-model"))
	assert.Equal(t, "upstream-model", displayModelName(ModelNameSourceUpstream, "client-model", "upstream-model"))
	assert.Equal(t, "upstream-model", displayModelName("", "client-model", "upstream-model"))
	assert.Equal(t, "upstream-model", displayModelName(ModelNameSourceOrigin, "", "upstream-model"))
}

func TestModelNameSourceOnSpans(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source string
		want   string
	}{
		{"origin", ModelNameSourceOrigin, "client-model"},
		{"upstream", ModelNameSourceUpstream, "upstream-model"},
		{"empty source defaults upstream", "", "upstream-model"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sink := tracetest.NewInMemoryExporter()
			exp := NewTestExporter(Config{Enabled: true, SampleRate: 1, ModelNameSource: tc.source, Environment: "test"}, sink)
			SetGlobalExporter(exp)
			t.Cleanup(func() {
				SetGlobalExporter(nil)
				require.NoError(t, exp.Shutdown(context.Background()))
			})

			ctx, root := StartRootSpan(exp.Tracer("test"), context.Background(), RootSpanStart{RequestID: "model-source"})
			require.NotNil(t, root)
			root.SetRequestMetadata("client-model", false)
			_, generation := StartGeneration(exp.Tracer("test"), ctx, GenSpanStart{UpstreamModel: "upstream-model"})
			require.NotNil(t, generation)
			generation.End(OutcomeOk, nil)
			root.SetModel("upstream-model")
			root.End(OutcomeOk, nil)

			spans := sink.GetSpans()
			require.Len(t, spans, 2)
			for _, span := range spans {
				attrs := attribute.NewSet(span.Attributes...)
				model, ok := attrs.Value(attribute.Key(AttrModel))
				require.True(t, ok)
				assert.Equal(t, tc.want, model.AsString(), "span %s", span.Name)
				upstream, ok := attrs.Value(attribute.Key(AttrMetadata + "." + MetaUpstreamModel))
				if span.Name == OpGeneration {
					require.True(t, ok)
					assert.Equal(t, "upstream-model", upstream.AsString())
				}
			}
		})
	}
}
