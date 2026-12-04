package main

import (
	"regexp"
	"strings"
	"sync"
)

type redactRule struct {
	re   *regexp.Regexp
	repl func(string, []string) string
}

// Redactor removes known secrets and common credential-shaped values from text
// before it is written to logs or reports.
type Redactor struct {
	mu      sync.RWMutex
	secrets []string
	rules   []redactRule
}

func NewRedactor() *Redactor {
	return &Redactor{rules: defaultRedactRules()}
}

func defaultRedactRules() []redactRule {
	return []redactRule{
		{
			re: regexp.MustCompile(`(?i)(password|passwd|pwd|secret|token|api[_-]?key|authorization|x-auth-token)(\s*[:=]\s*)([^\s"',;&]+)`),
			repl: func(_ string, sub []string) string {
				return sub[1] + sub[2] + "REDACTED"
			},
		},
		{
			re: regexp.MustCompile(`(?i)(edgeHostToken|edge_host_token|pairingCode|pairing_code)(\s*[:=]\s*)([^\s"',;&]+)`),
			repl: func(_ string, sub []string) string {
				return sub[1] + sub[2] + "REDACTED"
			},
		},
		{
			re: regexp.MustCompile(`://[^/@\s]+@`),
			repl: func(_ string, _ []string) string {
				return "://REDACTED@"
			},
		},
		{
			re: regexp.MustCompile(`(?i)([?&](?:token|signature|sig|credential|password|key)=)[^&\s]+`),
			repl: func(_ string, sub []string) string {
				return sub[1] + "REDACTED"
			},
		},
	}
}

// Add registers a literal secret value. Empty values are ignored.
func (r *Redactor) Add(secret string) {
	if secret == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.secrets {
		if s == secret {
			return
		}
	}
	r.secrets = append(r.secrets, secret)
}

func (r *Redactor) Redact(s string) string {
	if s == "" {
		return s
	}
	r.mu.RLock()
	secrets := append([]string(nil), r.secrets...)
	rules := r.rules
	r.mu.RUnlock()

	for _, secret := range secrets {
		if secret != "" {
			s = strings.ReplaceAll(s, secret, "REDACTED")
		}
	}
	for _, rule := range rules {
		s = rule.re.ReplaceAllStringFunc(s, func(m string) string {
			return rule.repl(m, rule.re.FindStringSubmatch(m))
		})
	}
	return s
}
