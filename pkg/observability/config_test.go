package observability

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadFromEnvDefaults(t *testing.T) {
	for _, name := range []string{"LANGFUSE_ENABLED", "LANGFUSE_PUBLIC_KEY", "LANGFUSE_SECRET_KEY", "LANGFUSE_BASE_URL", "LANGFUSE_ENVIRONMENT", "LANGFUSE_SAMPLE_RATE", "LANGFUSE_CAPTURE_CONTENT", "LANGFUSE_CAPTURE_TOOL_CALLS", "LANGFUSE_CAPTURE_REASONING", "LANGFUSE_MAX_CONTENT_BYTES", "LANGFUSE_GZIP", "LANGFUSE_EXPORT_BATCH_SIZE", "LANGFUSE_EXPORT_TIMEOUT_SECONDS", "LANGFUSE_FLUSH_TIMEOUT_SECONDS"} {
		t.Setenv(name, "")
	}

	cfg := LoadFromEnv()
	assert.False(t, cfg.Enabled)
	assert.Equal(t, DefaultBaseURL, cfg.BaseURL)
	assert.Equal(t, DefaultEnvironment, cfg.Environment)
	assert.Equal(t, DefaultSampleRate, cfg.SampleRate)
	assert.False(t, cfg.CaptureContent)
	assert.False(t, cfg.CaptureToolCalls)
	assert.False(t, cfg.CaptureReasoning)
	assert.Equal(t, DefaultMaxContentBytes, cfg.MaxContentBytes)
	assert.Equal(t, DefaultGzip, cfg.Gzip)
	assert.Equal(t, DefaultExportBatchSize, cfg.ExportBatchSize)
	assert.Equal(t, DefaultExportTimeoutSec, cfg.ExportTimeoutSec)
	assert.Equal(t, DefaultFlushTimeoutSec, cfg.FlushTimeoutSec)
	assert.Empty(t, cfg.PublicKey)
	assert.Empty(t, cfg.SecretKey)
}

func TestConfigValidateDisabled(t *testing.T) {
	cfg := Config{Enabled: false}
	require.NoError(t, cfg.Validate())
}

func TestConfigValidateMissingKeys(t *testing.T) {
	cfg := Config{Enabled: true, BaseURL: DefaultBaseURL}
	err := cfg.Validate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "missing")
}

func TestConfigValidateMaskedKeys(t *testing.T) {
	cfg := Config{
		Enabled:    true,
		PublicKey:  "pk-lf-••••••••",
		SecretKey:  "sk-lf-******",
		BaseURL:    DefaultBaseURL,
		SampleRate: 1.0,
	}
	err := cfg.Validate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "masked")
}

func TestConfigValidateInvalidURLs(t *testing.T) {
	base := Config{
		Enabled:   true,
		PublicKey: "pk-lf-valid",
		SecretKey: "sk-lf-valid",
	}

	cases := []struct {
		name string
		url  string
		cont string
	}{
		{"http scheme", "http://us.cloud.langfuse.com", "scheme must be https"},
		{"empty host", "https://", "missing host"},
		{"path present", "https://us.cloud.langfuse.com/x", "must be an origin only"},
		{"query present", "https://us.cloud.langfuse.com?a=1", "must not contain query string"},
		{"fragment present", "https://us.cloud.langfuse.com#x", "must not contain fragment"},
		{"userinfo", "https://user:pass@us.cloud.langfuse.com", "must not contain userinfo"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := base
			cfg.BaseURL = c.url
			err := cfg.Validate()
			require.Error(t, err)
			assert.Contains(t, err.Error(), c.cont)
		})
	}
}

func validConfig() Config {
	return Config{
		Enabled:            true,
		PublicKey:          "pk-lf-valid",
		SecretKey:          "sk-lf-valid",
		BaseURL:            DefaultBaseURL,
		SampleRate:         1.0,
		MaxContentBytes:    DefaultMaxContentBytes,
		Gzip:               DefaultGzip,
		ExportBatchSize:    DefaultExportBatchSize,
		ExportTimeoutSec:   DefaultExportTimeoutSec,
		FlushTimeoutSec:    DefaultFlushTimeoutSec,
		SessionStrategy:    DefaultSessionStrategy,
		SessionIdleMinutes: DefaultSessionIdleMinutes,
	}
}

func TestConfigValidateValidURLs(t *testing.T) {
	for _, u := range []string{
		DefaultBaseURL,
		"https://us.cloud.langfuse.com/",
	} {
		cfg := validConfig()
		cfg.BaseURL = u
		require.NoError(t, cfg.Validate(), u)
	}
}

func TestConfigValidateSampleRate(t *testing.T) {
	for _, sr := range []float64{0, 0.5, 1} {
		cfg := validConfig()
		cfg.SampleRate = sr
		require.NoError(t, cfg.Validate(), "sample rate %g", sr)
	}

	for _, sr := range []float64{-0.1, 1.1} {
		cfg := validConfig()
		cfg.SampleRate = sr
		err := cfg.Validate()
		require.Error(t, err, "sample rate %g", sr)
	}
}

func TestConfigValidateContentBytes(t *testing.T) {
	base := validConfig()
	for _, b := range []int{MinContentBytes, 65536, 1048576, 33554432} {
		cfg := base
		cfg.MaxContentBytes = b
		require.NoError(t, cfg.Validate(), "bytes %d", b)
	}
	for _, b := range []int{MinContentBytes - 1, 33554433} {
		cfg := base
		cfg.MaxContentBytes = b
		err := cfg.Validate()
		require.Error(t, err, "bytes %d", b)
	}
}

func TestLoadGzipAndBatchFromEnv(t *testing.T) {
	t.Setenv("LANGFUSE_GZIP", "false")
	t.Setenv("LANGFUSE_EXPORT_BATCH_SIZE", "64")
	cfg := LoadFromEnv()
	assert.False(t, cfg.Gzip)
	assert.Equal(t, 64, cfg.ExportBatchSize)
}

func TestConfigValidateExportBatchSize(t *testing.T) {
	base := validConfig()
	for _, batch := range []int{MinExportBatchSize, 16, DefaultExportBatchSize, MaxExportBatchSize} {
		cfg := base
		cfg.ExportBatchSize = batch
		require.NoError(t, cfg.Validate(), "batch %d", batch)
	}
	for _, batch := range []int{MinExportBatchSize - 1, MaxExportBatchSize + 1} {
		cfg := base
		cfg.ExportBatchSize = batch
		require.Error(t, cfg.Validate(), "batch %d", batch)
	}
}

func TestLoadLongContextContentLimit(t *testing.T) {
	t.Setenv("LANGFUSE_MAX_CONTENT_BYTES", "33554432")
	assert.Equal(t, 32<<20, LoadFromEnv().MaxContentBytes)
}

func TestConfigValidateTimeouts(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(*Config)
	}{
		{"export 1", func(c *Config) { c.ExportTimeoutSec = 1 }},
		{"export 30", func(c *Config) { c.ExportTimeoutSec = 30 }},
		{"export 0", func(c *Config) { c.ExportTimeoutSec = 0 }},
		{"export 31", func(c *Config) { c.ExportTimeoutSec = 31 }},
		{"flush 1", func(c *Config) { c.FlushTimeoutSec = 1 }},
		{"flush 30", func(c *Config) { c.FlushTimeoutSec = 30 }},
		{"flush 0", func(c *Config) { c.FlushTimeoutSec = 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := validConfig()
			tc.set(&cfg)
			err := cfg.Validate()
			switch tc.name {
			case "export 1", "export 30", "flush 1", "flush 30":
				require.NoError(t, err)
			default:
				require.Error(t, err)
			}
		})
	}
}

func TestIngestionURL(t *testing.T) {
	cfg := Config{BaseURL: DefaultBaseURL}
	u, err := cfg.IngestionURL()
	require.NoError(t, err)
	assert.Equal(t, "https://us.cloud.langfuse.com"+IngestionPath, u)
}

func TestBasicAuth(t *testing.T) {
	cfg := Config{PublicKey: "pk", SecretKey: "sk"}
	auth := cfg.BasicAuth()
	assert.NotEmpty(t, auth)
}

func TestInvalidEnvironmentNumbersDisableExport(t *testing.T) {
	for _, value := range []string{"not-a-number", "NaN", "Inf", "-1", "1.01"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("LANGFUSE_ENABLED", "true")
			t.Setenv("LANGFUSE_PUBLIC_KEY", "pk-lf-fixture")
			t.Setenv("LANGFUSE_SECRET_KEY", "sk-lf-fixture")
			t.Setenv("LANGFUSE_SAMPLE_RATE", value)
			exp, err := New(LoadFromEnv())
			require.Error(t, err)
			assert.False(t, exp.IsEnabled())
		})
	}
}

func TestConfigurationErrorsDoNotExposeURLSecrets(t *testing.T) {
	for _, url := range []string{"https://host/SECRET_CANARY", "https://host/%SECRET_CANARY", "SECRET_CANARY://host", "https://user:SECRET_CANARY@host"} {
		cfg := validConfig()
		cfg.BaseURL = url
		err := cfg.Validate()
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "SECRET_CANARY")
	}
	for _, key := range []string{"bad-prefix", "pk-lf-", "pk-lf-abc:SECRET_CANARY"} {
		cfg := validConfig()
		cfg.PublicKey = key
		_, err := New(cfg)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "SECRET_CANARY")
	}
}

func TestLoadCaptureFlagsFromEnv(t *testing.T) {
	t.Setenv("LANGFUSE_CAPTURE_TOOL_CALLS", "true")
	t.Setenv("LANGFUSE_CAPTURE_REASONING", "true")
	cfg := LoadFromEnv()
	assert.True(t, cfg.CaptureToolCalls)
	assert.True(t, cfg.CaptureReasoning)
}

func TestConfigValidateSessionSettings(t *testing.T) {
	for _, tc := range []struct {
		name    string
		set     func(*Config)
		wantErr bool
	}{
		{"auto strategy", func(c *Config) { c.SessionStrategy = SessionStrategyAuto }, false},
		{"idle strategy", func(c *Config) { c.SessionStrategy = SessionStrategyIdle }, false},
		{"header strategy", func(c *Config) { c.SessionStrategy = SessionStrategyHeader }, false},
		{"unknown strategy", func(c *Config) { c.SessionStrategy = "unknown" }, true},
		{"zero idle minutes", func(c *Config) { c.SessionIdleMinutes = 0 }, true},
		{"negative idle minutes", func(c *Config) { c.SessionIdleMinutes = -1 }, true},
		{"max idle minutes", func(c *Config) { c.SessionIdleMinutes = MaxSessionIdleMinutes }, false},
		{"too many idle minutes", func(c *Config) { c.SessionIdleMinutes = MaxSessionIdleMinutes + 1 }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := validConfig()
			cfg.SessionIdleMinutes = DefaultSessionIdleMinutes
			tc.set(&cfg)
			err := cfg.Validate()
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestLoadFromEnvSessionDefaults(t *testing.T) {
	t.Setenv("LANGFUSE_SESSION_STRATEGY", "")
	t.Setenv("LANGFUSE_SESSION_IDLE_MINUTES", "")
	cfg := LoadFromEnv()
	assert.Equal(t, DefaultSessionStrategy, cfg.SessionStrategy)
	assert.Equal(t, DefaultSessionIdleMinutes, cfg.SessionIdleMinutes)

	t.Setenv("LANGFUSE_SESSION_STRATEGY", SessionStrategyIdle)
	t.Setenv("LANGFUSE_SESSION_IDLE_MINUTES", "5")
	cfg = LoadFromEnv()
	assert.Equal(t, SessionStrategyIdle, cfg.SessionStrategy)
	assert.Equal(t, 5, cfg.SessionIdleMinutes)
}

func TestConfigValidateModelNameSource(t *testing.T) {
	for _, tc := range []struct {
		name    string
		source  string
		wantErr bool
	}{
		{"origin", ModelNameSourceOrigin, false},
		{"upstream", ModelNameSourceUpstream, false},
		{"empty defaults upstream", "", false},
		{"unknown", "vendor", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := validConfig()
			cfg.ModelNameSource = tc.source
			err := cfg.Validate()
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestLoadFromEnvModelNameSource(t *testing.T) {
	t.Setenv("LANGFUSE_MODEL_NAME_SOURCE", "")
	cfg := LoadFromEnv()
	assert.Equal(t, DefaultModelNameSource, cfg.ModelNameSource)
	assert.Equal(t, ModelNameSourceOrigin, DefaultModelNameSource)

	t.Setenv("LANGFUSE_MODEL_NAME_SOURCE", ModelNameSourceUpstream)
	cfg = LoadFromEnv()
	assert.Equal(t, ModelNameSourceUpstream, cfg.ModelNameSource)
}
