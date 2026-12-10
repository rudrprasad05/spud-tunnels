// Package logx provides structured logging with secret redaction (SEC-004).
package logx

import (
	"io"
	"log/slog"
	"regexp"
)

const Mask = "[redacted]"

var patterns = []*regexp.Regexp{
	// PEM private keys.
	regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(-----END [A-Z ]*PRIVATE KEY-----|$)`),
	// Authorization / bearer tokens.
	regexp.MustCompile(`(?i)\b(authorization|proxy-authorization)\s*[:=]\s*[^\r\n]+`),
	regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]{8,}`),
	// key=value / key: value for sensitive names, quoted or not.
	regexp.MustCompile(`(?i)\b([A-Za-z0-9_.-]*(?:password|passwd|pwd|passphrase|secret|token|api[_-]?key|apikey|private[_-]?key|credential|session|cookie|totp|recovery[_-]?code)[A-Za-z0-9_.-]*)(["']?\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;&"']+)`),
	// CLI flags carrying secrets: --password foo, --token foo.
	regexp.MustCompile(`(?i)(--?(?:password|passwd|pass|token|secret|api[_-]?key|key)\s+)([^\s]+)`),
	// URL credentials.
	regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://)([^/\s:@]+):([^/\s@]+)@`),
	// Well known token shapes.
	regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{4,}\b`),
	regexp.MustCompile(`\b(?:sk|re|ghp|gho|ghu|ghs|github_pat|xox[abpr])[-_][A-Za-z0-9_-]{16,}\b`),
	regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
	regexp.MustCompile(`\bspud1\.[A-Za-z0-9_-]{20,}`),
}

// Redact removes secrets from a log line, command line or bundle text.
func Redact(s string) string {
	for i, re := range patterns {
		switch i {
		case 3:
			s = re.ReplaceAllString(s, "${1}${2}"+Mask)
		case 4:
			s = re.ReplaceAllString(s, "${1}"+Mask)
		case 5:
			s = re.ReplaceAllString(s, "${1}"+Mask+"@")
		case 1:
			s = re.ReplaceAllString(s, "$1: "+Mask)
		default:
			s = re.ReplaceAllString(s, Mask)
		}
	}
	return s
}

var sensitiveAttr = regexp.MustCompile(`(?i)password|secret|token|api[_-]?key|private|credential|cookie|session|totp|recovery`)

// New returns a slog logger that redacts sensitive attribute values and
// message text before writing to w.
func New(w io.Writer, level slog.Level) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if a.Key == slog.MessageKey {
				return slog.String(a.Key, Redact(a.Value.String()))
			}
			if sensitiveAttr.MatchString(a.Key) {
				return slog.String(a.Key, Mask)
			}
			if a.Value.Kind() == slog.KindString {
				return slog.String(a.Key, Redact(a.Value.String()))
			}
			if a.Value.Kind() == slog.KindAny {
				if err, ok := a.Value.Any().(error); ok {
					return slog.String(a.Key, Redact(err.Error()))
				}
			}
			return a
		},
	}))
}
