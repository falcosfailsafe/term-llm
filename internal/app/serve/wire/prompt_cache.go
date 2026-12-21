package wire

import (
	"errors"
	"net/http"

	"github.com/term-llm/term-llm/internal/config"
	"github.com/term-llm/term-llm/internal/promptcache"
	"github.com/term-llm/term-llm/internal/session"
)

// PromptCache reads (GET) or changes (POST) a chat's prompt cache lifetime.
// command runs /cache for the session's current model.
func PromptCache(w http.ResponseWriter, r *http.Request, store session.Store, sessionID string, command func(value string, contextTokens int) (promptcache.Status, error)) {
	var body struct {
		Mode string `json:"mode"`
	}
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		if err := RequireJSONContentType(r); err != nil {
			WriteOpenAIError(w, http.StatusUnsupportedMediaType, "invalid_request_error", err.Error())
			return
		}
		err := DecodeJSONBody(r, &body)
		if err == nil {
			body.Mode, err = config.ParsePromptCache(body.Mode)
		}
		if err != nil {
			WriteOpenAIError(w, http.StatusBadRequest, "invalid_request_error", err.Error())
			return
		}
	default:
		w.Header().Set("Allow", "GET, POST")
		WriteOpenAIError(w, http.StatusMethodNotAllowed, "invalid_request_error", "method not allowed")
		return
	}
	if session.PromptCache(store) == nil {
		WriteOpenAIError(w, http.StatusConflict, "conflict_error", "session storage is unavailable")
		return
	}
	sess, err := store.Get(r.Context(), sessionID)
	switch {
	case err != nil:
		WriteOpenAIError(w, http.StatusInternalServerError, "server_error", "failed to load session")
		return
	case sess == nil:
		WriteOpenAIError(w, http.StatusNotFound, "not_found_error", "session not found")
		return
	case sess.ParentID != "":
		WriteOpenAIError(w, http.StatusConflict, "conflict_error", "subagent conversations always use a 5-minute cache")
		return
	}
	status, err := command(body.Mode, sess.LastTotalTokens)
	if errors.Is(err, promptcache.ErrUnsupported) {
		WriteOpenAIError(w, http.StatusConflict, "conflict_error", err.Error())
		return
	}
	if err != nil {
		WriteOpenAIError(w, http.StatusInternalServerError, "server_error", "the cache lifetime is unavailable")
		return
	}
	WriteJSON(w, http.StatusOK, status)
}
