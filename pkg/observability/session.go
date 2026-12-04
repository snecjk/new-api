package observability

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
)

// Langfuse session headers, in priority order. The first non-empty value wins.
const (
	SessionHeader      = "langfuse-session-id"
	SessionHeaderAlias = "X-Session-Id"
)

// Automatic session strategies.
const (
	SessionStrategyAuto   = "auto"
	SessionStrategyIdle   = "idle"
	SessionStrategyHeader = "header"

	DefaultSessionStrategy = SessionStrategyAuto
)

const (
	// maxSessionIDLength matches Langfuse's server-side limit; longer values are
	// dropped there, so reject them here instead of exporting an unused attribute.
	maxSessionIDLength = 200

	fingerprintTextLimit  = 4096
	maxRequestUserBytes   = 256
	maxUserAgentBytes     = 200
	fingerprintVersionTag = "v1"
)

// SelectSessionHeader returns the first non-empty candidate header value.
// The result is untrusted and must pass normalizeSessionID before export.
func SelectSessionHeader(getHeader func(string) string) string {
	for _, name := range []string{SessionHeader, SessionHeaderAlias} {
		if value := strings.TrimSpace(getHeader(name)); value != "" {
			return value
		}
	}
	return ""
}

// normalizeSessionID applies the Langfuse session ID constraints: trimmed,
// non-empty, at most 200 characters, printable US-ASCII only. Invalid values
// are dropped whole; never truncate, because that could merge two sessions.
func normalizeSessionID(raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" || len(value) > maxSessionIDLength {
		return ""
	}
	for i := 0; i < len(value); i++ {
		if value[i] < 0x20 || value[i] > 0x7e {
			return ""
		}
	}
	return value
}

// AutoSessionID derives the session identifier for a request without an
// explicit header. It never returns an error and never mutates the request.
func AutoSessionID(cfg Config, request any, userID int) string {
	switch cfg.SessionStrategy {
	case SessionStrategyHeader:
		return ""
	case SessionStrategyIdle:
		return idleSessionID(userID, sessionIdleMinutes(cfg))
	case SessionStrategyAuto, "":
		if id := sessionFingerprint(request, userID, cfg.SecretKey); id != "" {
			return id
		}
		return idleSessionID(userID, sessionIdleMinutes(cfg))
	default:
		return ""
	}
}

func sessionIdleMinutes(cfg Config) int {
	if cfg.SessionIdleMinutes <= 0 {
		return DefaultSessionIdleMinutes
	}
	return cfg.SessionIdleMinutes
}

// sessionFingerprint hashes a stable conversation prefix. Only the digest is
// exported; the first user message never leaves the process.
func sessionFingerprint(request any, userID int, secret string) string {
	if userID <= 0 || secret == "" {
		return ""
	}
	text := firstUserText(request)
	if text == "" {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(fingerprintVersionTag))
	mac.Write([]byte{0})
	mac.Write([]byte(strconv.Itoa(userID)))
	mac.Write([]byte{0})
	mac.Write([]byte(requestUserToken(request)))
	mac.Write([]byte{0})
	mac.Write([]byte(truncateUTF8(text, fingerprintTextLimit)))
	sum := mac.Sum(nil)
	return "auto-" + hex.EncodeToString(sum[:16])
}

// firstUserText extracts the first user-role message text for the supported
// text protocols. Unsupported content kinds are ignored.
func firstUserText(request any) string {
	switch r := request.(type) {
	case *dto.GeneralOpenAIRequest:
		for _, message := range r.Messages {
			if message.Role != "user" {
				continue
			}
			capture := NewTextCapture(true, fingerprintTextLimit)
			appendText(capture, message.Content)
			return strings.TrimSpace(capture.Text())
		}
	case *dto.ClaudeRequest:
		for _, message := range r.Messages {
			if message.Role != "user" {
				continue
			}
			capture := NewTextCapture(true, fingerprintTextLimit)
			appendText(capture, message.Content)
			return strings.TrimSpace(capture.Text())
		}
	case *dto.GeminiChatRequest:
		for _, content := range r.Contents {
			if content.Role != "user" {
				continue
			}
			capture := NewTextCapture(true, fingerprintTextLimit)
			appendGeminiParts(capture, content.Parts, false, false)
			return strings.TrimSpace(capture.Text())
		}
	case *dto.OpenAIResponsesRequest:
		return responsesFirstUserText(r.Input)
	case *dto.OpenAIResponsesCompactionRequest:
		return responsesFirstUserText(r.Input)
	}
	return ""
}

// responsesFirstUserText scans the raw Responses input without unmarshalling
// the whole payload. Input may be a JSON string or an array of items.
func responsesFirstUserText(raw []byte) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	capture := NewTextCapture(true, fingerprintTextLimit)
	if trimmed[0] == '"' {
		capture.appendJSONText(trimmed)
		return strings.TrimSpace(capture.Text())
	}
	if trimmed[0] != '[' {
		return ""
	}
	for item := range rawValues(trimmed) {
		kind := rawField(item, "type")
		if bytes.Equal(kind, []byte(`"input_text"`)) {
			capture.appendJSONText(rawField(item, "text"))
			return strings.TrimSpace(capture.Text())
		}
		if !bytes.Equal(rawField(item, "role"), []byte(`"user"`)) {
			continue
		}
		content := rawField(item, "content")
		if len(content) == 0 {
			continue
		}
		if content[0] == '"' {
			capture.appendJSONText(content)
			return strings.TrimSpace(capture.Text())
		}
		if content[0] != '[' {
			continue
		}
		for block := range rawValues(content) {
			blockKind := rawField(block, "type")
			if bytes.Equal(blockKind, []byte(`"input_text"`)) || bytes.Equal(blockKind, []byte(`"text"`)) {
				capture.appendJSONText(rawField(block, "text"))
			}
		}
		return strings.TrimSpace(capture.Text())
	}
	return ""
}

// requestUserToken extracts the request-body user identifier when present.
func requestUserToken(request any) string {
	switch r := request.(type) {
	case *dto.GeneralOpenAIRequest:
		return rawUserToken(r.User)
	case *dto.OpenAIResponsesRequest:
		return rawUserToken(r.User)
	case *dto.ClaudeRequest:
		if len(r.Metadata) == 0 {
			return ""
		}
		var metadata struct {
			UserID string `json:"user_id"`
		}
		if err := common.Unmarshal(r.Metadata, &metadata); err != nil {
			return ""
		}
		return truncateUTF8(metadata.UserID, maxRequestUserBytes)
	}
	return ""
}

func rawUserToken(raw []byte) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	var value string
	if err := common.Unmarshal(trimmed, &value); err == nil {
		return truncateUTF8(value, maxRequestUserBytes)
	}
	return truncateUTF8(string(trimmed), maxRequestUserBytes)
}

// sanitizeUserAgent removes control characters and bounds the exported value.
func sanitizeUserAgent(raw string) string {
	var builder strings.Builder
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			continue
		}
		builder.WriteRune(r)
	}
	return truncateUTF8(strings.TrimSpace(builder.String()), maxUserAgentBytes)
}

// truncateUTF8 cuts a string to at most max bytes without splitting a rune.
func truncateUTF8(value string, max int) string {
	if max <= 0 {
		return ""
	}
	if len(value) <= max {
		return value
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut]
}
