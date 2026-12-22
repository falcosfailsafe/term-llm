package compactions

import (
	"net/http"
	"strconv"

	"github.com/term-llm/term-llm/internal/app/serve/wire"
	"github.com/term-llm/term-llm/internal/session"
)

// HandleDetails serves GET /v1/sessions/{id}/compactions/{sequence}. sequence
// is the summary row's own sequence or that of the boundary before it.
func HandleDetails(w http.ResponseWriter, r *http.Request, store session.Store, sessionID, sequence string) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		wire.WriteOpenAIError(w, http.StatusMethodNotAllowed, "invalid_request_error", "method not allowed")
		return
	}
	from, err := strconv.Atoi(sequence)
	if err != nil || from < 0 {
		wire.WriteOpenAIError(w, http.StatusBadRequest, "invalid_request_error", "invalid compaction sequence")
		return
	}
	if store == nil {
		wire.WriteOpenAIError(w, http.StatusNotFound, "not_found_error", "session history is unavailable")
		return
	}
	rows, err := store.GetMessages(r.Context(), sessionID, 0, 0)
	if err != nil {
		wire.WriteOpenAIError(w, http.StatusInternalServerError, "server_error", "failed to read the conversation")
		return
	}
	details, ok := Describe(rows, from)
	if !ok {
		wire.WriteOpenAIError(w, http.StatusNotFound, "not_found_error", "compaction not found")
		return
	}
	wire.WriteJSONGzip(w, r, http.StatusOK, details)
}
