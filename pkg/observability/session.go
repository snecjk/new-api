package observability

import "strings"

// Langfuse session headers, in priority order. The first non-empty value wins.
const (
	SessionHeader      = "langfuse-session-id"
	SessionHeaderAlias = "X-Session-Id"
)

// maxSessionIDLength matches Langfuse's server-side limit; longer values are
// dropped there, so reject them here instead of exporting an unused attribute.
const maxSessionIDLength = 200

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
