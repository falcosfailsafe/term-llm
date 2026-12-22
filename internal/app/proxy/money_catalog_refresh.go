package proxy

import (
	"net/http"

	"github.com/term-llm/term-llm/internal/app/proxy/pricing"
)

// pricingAPI is called only after existing administrator session/Origin/CSRF
// checks. Refreshing affects future requests; finished ones are not repriced.
func (s *Service) pricingAPI(w http.ResponseWriter, r *http.Request, path string) bool {
	if path != "pricing/refresh" {
		return false
	}
	if r.Method != http.MethodPost {
		fail(w, 405, "Method not allowed")
	} else if status, message := pricing.RefreshNow(r.Context(), s.pricing); status != http.StatusOK {
		fail(w, status, message)
	} else {
		jsonReply(w, 200, map[string]string{"fetched_at": pricing.FetchedAt(s.pricing)})
	}
	return true
}
