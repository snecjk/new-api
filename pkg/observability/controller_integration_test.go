package observability_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/pkg/observability"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

type panicReader struct{}

func (panicReader) Read([]byte) (int, error) { panic("fixture panic") }
func (panicReader) Close() error             { return nil }

func TestControllerValidationFailureAndPanicEndRoot(t *testing.T) {
	for _, panics := range []bool{false, true} {
		baselineStatus := 0
		baselineBody := ""
		for _, enabled := range []bool{false, true} {
			sink := tracetest.NewInMemoryExporter()
			exp := observability.NewTestExporter(observability.Config{Enabled: enabled, SampleRate: 1, Environment: "test"}, sink)
			observability.SetGlobalExporter(exp)
			writer := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(writer)
			c.Request = httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader("invalid-json"))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Set(common.RequestIdKey, "validation-fixture")
			if panics {
				c.Request.Body = panicReader{}
				require.Panics(t, func() { controller.Relay(c, types.RelayFormatOpenAI) })
			} else {
				controller.Relay(c, types.RelayFormatOpenAI)
			}
			if !enabled {
				baselineStatus = writer.Code
				baselineBody = writer.Body.String()
			} else {
				assert.Equal(t, baselineStatus, writer.Code)
				assert.Equal(t, baselineBody, writer.Body.String())
				spans := sink.GetSpans()
				require.Len(t, spans, 1, "validation/panic must not invent an upstream call")
				assert.Equal(t, observability.OpRoot, spans[0].Name)
				assert.Equal(t, codes.Error, spans[0].Status.Code)
			}
			require.NoError(t, exp.Shutdown(context.Background()))
			observability.SetGlobalExporter(nil)
		}
	}
}

func TestControllerSessionHeaderSelection(t *testing.T) {
	oversized := strings.Repeat("x", 201)
	for _, tc := range []struct {
		name    string
		headers map[string]string
		want    string
	}{
		{"primary wins", map[string]string{observability.SessionHeader: "conv-123", observability.SessionHeaderAlias: "other-456"}, "conv-123"},
		{"alias fallback", map[string]string{observability.SessionHeaderAlias: "conv-789"}, "conv-789"},
		{"blank primary uses alias", map[string]string{observability.SessionHeader: "   ", observability.SessionHeaderAlias: "conv-789"}, "conv-789"},
		{"invalid primary does not fall back", map[string]string{observability.SessionHeader: oversized, observability.SessionHeaderAlias: "conv-789"}, ""},
		{"absent", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sink := tracetest.NewInMemoryExporter()
			exp := observability.NewTestExporter(observability.Config{Enabled: true, SampleRate: 1, Environment: "test"}, sink)
			observability.SetGlobalExporter(exp)
			t.Cleanup(func() {
				observability.SetGlobalExporter(nil)
				require.NoError(t, exp.Shutdown(context.Background()))
			})
			writer := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(writer)
			c.Request = httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader("invalid-json"))
			c.Request.Header.Set("Content-Type", "application/json")
			for name, value := range tc.headers {
				c.Request.Header.Set(name, value)
			}
			c.Set(common.RequestIdKey, "session-fixture")
			controller.Relay(c, types.RelayFormatOpenAI)

			spans := sink.GetSpans()
			require.Len(t, spans, 1, "validation failure must not invent an upstream call")
			attrs := attribute.NewSet(spans[0].Attributes...)
			value, ok := attrs.Value(attribute.Key(observability.AttrSessionID))
			if tc.want == "" {
				assert.False(t, ok, "no valid session header must produce no attribute")
				return
			}
			require.True(t, ok)
			assert.Equal(t, tc.want, value.AsString())
		})
	}
}

func TestControllerAutoSessionWiring(t *testing.T) {
	observability.UseMemoryIdleSessionsForTest()
	t.Cleanup(observability.ResetIdleSessionsForTest)
	oldRatios := ratio_setting.ModelRatio2JSONString()
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"fixture-model":0}`))
	oldFreePreConsume := operation_setting.GetQuotaSetting().EnableFreeModelPreConsume
	operation_setting.GetQuotaSetting().EnableFreeModelPreConsume = false
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(oldRatios))
		operation_setting.GetQuotaSetting().EnableFreeModelPreConsume = oldFreePreConsume
	})

	const chatBody = `{"model":"fixture-model","messages":[{"role":"user","content":"opening-a"}]}`
	const systemOnlyBody = `{"model":"fixture-model","messages":[{"role":"system","content":"sys"}]}`
	for _, tc := range []struct {
		name     string
		strategy string
		headers  map[string]string
		body     string
		want     string
	}{
		{"auto fingerprint", observability.SessionStrategyAuto, nil, chatBody, "auto-"},
		{"auto falls back to idle", observability.SessionStrategyAuto, nil, systemOnlyBody, "auto-idle-"},
		{"header strategy", observability.SessionStrategyHeader, nil, chatBody, ""},
		{"explicit header", observability.SessionStrategyAuto, map[string]string{observability.SessionHeader: "conv-explicit"}, chatBody, "conv-explicit"},
		{"invalid explicit header", observability.SessionStrategyAuto, map[string]string{observability.SessionHeader: strings.Repeat("x", 201)}, chatBody, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			observability.UseMemoryIdleSessionsForTest()
			sink := tracetest.NewInMemoryExporter()
			exp := observability.NewTestExporter(observability.Config{
				Enabled:            true,
				SampleRate:         1,
				Environment:        "test",
				SecretKey:          "sk-lf-test",
				SessionStrategy:    tc.strategy,
				SessionIdleMinutes: 30,
			}, sink)
			observability.SetGlobalExporter(exp)
			t.Cleanup(func() {
				observability.SetGlobalExporter(nil)
				require.NoError(t, exp.Shutdown(context.Background()))
			})

			writer := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(writer)
			c.Request = httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(tc.body))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Request.Header.Set("User-Agent", "fixture-agent/1.0")
			for name, value := range tc.headers {
				c.Request.Header.Set(name, value)
			}
			c.Set(common.RequestIdKey, "auto-session-fixture")
			common.SetContextKey(c, constant.ContextKeyUserId, 42)
			common.SetContextKey(c, constant.ContextKeyOriginalModel, "fixture-model")
			common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
			common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
			common.SetContextKey(c, constant.ContextKeyTokenGroup, "default")
			controller.Relay(c, types.RelayFormatOpenAI)

			root := findSpan(t, sink.GetSpans(), observability.OpRoot)
			attrs := attribute.NewSet(root.Attributes...)
			session, ok := attrs.Value(attribute.Key(observability.AttrSessionID))
			if tc.want == "" {
				assert.False(t, ok, "no session attribute expected")
			} else {
				require.True(t, ok)
				assert.True(t, strings.HasPrefix(session.AsString(), tc.want), "got %q", session.AsString())
			}
			userID, ok := attrs.Value(attribute.Key(observability.AttrUserID))
			require.True(t, ok)
			assert.EqualValues(t, 42, userID.AsInt64())
			userAgent, ok := attrs.Value(attribute.Key(observability.AttrUserAgent))
			require.True(t, ok)
			assert.Equal(t, "fixture-agent/1.0", userAgent.AsString())
		})
	}
}

func TestControllerIdleStrategyIgnoresContent(t *testing.T) {
	observability.UseMemoryIdleSessionsForTest()
	t.Cleanup(observability.ResetIdleSessionsForTest)
	observability.UseMemoryIdleSessionsForTest()
	oldRatios := ratio_setting.ModelRatio2JSONString()
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"fixture-model":0}`))
	oldFreePreConsume := operation_setting.GetQuotaSetting().EnableFreeModelPreConsume
	operation_setting.GetQuotaSetting().EnableFreeModelPreConsume = false
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(oldRatios))
		operation_setting.GetQuotaSetting().EnableFreeModelPreConsume = oldFreePreConsume
	})

	sink := tracetest.NewInMemoryExporter()
	exp := observability.NewTestExporter(observability.Config{
		Enabled:            true,
		SampleRate:         1,
		Environment:        "test",
		SecretKey:          "sk-lf-test",
		SessionStrategy:    observability.SessionStrategyIdle,
		SessionIdleMinutes: 30,
	}, sink)
	observability.SetGlobalExporter(exp)
	t.Cleanup(func() {
		observability.SetGlobalExporter(nil)
		require.NoError(t, exp.Shutdown(context.Background()))
	})

	sessions := make([]string, 2)
	for index, opening := range []string{"first opening", "second opening"} {
		writer := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(writer)
		c.Request = httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"fixture-model","messages":[{"role":"user","content":"`+opening+`"}]}`))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set(common.RequestIdKey, "idle-fixture")
		common.SetContextKey(c, constant.ContextKeyUserId, 42)
		common.SetContextKey(c, constant.ContextKeyOriginalModel, "fixture-model")
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
		common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
		common.SetContextKey(c, constant.ContextKeyTokenGroup, "default")
		controller.Relay(c, types.RelayFormatOpenAI)
		root := findSpan(t, sink.GetSpans()[index:], observability.OpRoot)
		attrs := attribute.NewSet(root.Attributes...)
		value, ok := attrs.Value(attribute.Key(observability.AttrSessionID))
		require.True(t, ok)
		sessions[index] = value.AsString()
	}
	assert.Equal(t, sessions[0], sessions[1], "idle strategy must ignore request content")
}

func findSpan(t *testing.T, spans tracetest.SpanStubs, name string) tracetest.SpanStub {
	t.Helper()
	for _, span := range spans {
		if span.Name == name {
			return span
		}
	}
	t.Fatalf("span %q not found", name)
	return tracetest.SpanStub{}
}
