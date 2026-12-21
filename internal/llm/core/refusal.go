package core

import "fmt"

// RefusalError reports a request the provider's safety system declined. The
// same request would be declined again, so it is never retried.
type RefusalError struct {
	Provider    string
	Category    string // provider's policy category, when given
	Explanation string // provider's human-readable reason, when given
}

func (e *RefusalError) Error() string {
	msg := e.Provider + " refused this request"
	if e.Category != "" {
		msg += fmt.Sprintf(" (%s)", e.Category)
	}
	if e.Explanation != "" {
		return msg + ": " + e.Explanation
	}
	return msg + ": the provider gave no further reason"
}
