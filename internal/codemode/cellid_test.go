package codemode

import (
	"regexp"
	"testing"

	"github.com/term-llm/term-llm/internal/session/agentrundb"
)

func TestCellIDFormat(t *testing.T) {
	if cellIDAlphabet != agentrundb.HandleAlphabet {
		t.Fatalf("cell alphabet %q differs from agent handles %q", cellIDAlphabet, agentrundb.HandleAlphabet)
	}
	pattern := regexp.MustCompile(`^s[0-9a-hjkmnp-tv-z]{4}$`)
	for range 64 {
		id, err := NewCellID()
		if err != nil || !pattern.MatchString(id) {
			t.Fatalf("bad generated ID %q: %v", id, err)
		}
	}
	for _, id := range []string{"", "s123", "s12345", "a1234", "S3k9x", "siiii", "s123u", "cm_call_LEGACY"} {
		if pattern.MatchString(id) {
			t.Errorf("accepted invalid candidate %q", id)
		}
	}
}
