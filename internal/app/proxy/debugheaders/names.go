package debugheaders

import (
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
)

const (
	maxNamePatterns      = 64
	maxNamePatternLength = 256
)

// Names that commonly carry credentials or sessions. Plural "tokens" stays
// visible so usage and rate-limit counters are readable.
var defaultNamePatterns = []string{
	"auth", "cookie", "credential", "csrf", "xsrf", "jwt", "oidc", "key", "otp$",
	"pass(word|wd|phrase)", "secret", "session", "signature", "token([^s]|$)",
}

// DefaultNamePatterns returns the header-name patterns used until edited.
func DefaultNamePatterns() []string { return slices.Clone(defaultNamePatterns) }

// NameFilter selects header names whose values are hidden. A nil filter hides
// every value, so a missing filter cannot expose anything.
type NameFilter struct {
	patterns []string
	compiled []*regexp.Regexp
}

// CompileNames compiles case-insensitive, unanchored patterns, ignoring blank
// entries. An empty list hides no names.
func CompileNames(patterns []string) (*NameFilter, error) {
	f := &NameFilter{patterns: []string{}}
	for i, pattern := range patterns {
		pattern = strings.TrimSpace(pattern)
		if pattern == "" {
			continue
		}
		if len(pattern) > maxNamePatternLength || strings.ContainsAny(pattern, "\r\n") {
			return nil, fmt.Errorf("pattern %d: use one line of at most %d bytes", i+1, maxNamePatternLength)
		}
		// Compile alone first so errors quote what was typed.
		if _, err := regexp.Compile(pattern); err != nil {
			if bad := (*syntax.Error)(nil); errors.As(err, &bad) {
				return nil, fmt.Errorf("pattern %d: %s: %q", i+1, bad.Code, pattern)
			}
			return nil, fmt.Errorf("pattern %d: %w", i+1, err)
		}
		re, err := regexp.Compile("(?i)" + pattern)
		if err != nil {
			return nil, fmt.Errorf("pattern %d: %w", i+1, err)
		}
		f.patterns, f.compiled = append(f.patterns, pattern), append(f.compiled, re)
	}
	if len(f.patterns) > maxNamePatterns {
		return nil, fmt.Errorf("use at most %d patterns", maxNamePatterns)
	}
	return f, nil
}

// Patterns returns the non-blank patterns in order.
func (f *NameFilter) Patterns() []string { return slices.Clone(f.patterns) }

// Hides reports whether a header's value must be replaced.
func (f *NameFilter) Hides(name string) bool {
	return f == nil || slices.ContainsFunc(f.compiled, func(re *regexp.Regexp) bool { return re.MatchString(name) })
}
