package forwardhttp

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"
)

// maxModelOverrideBody bounds the request bodies buffered to set a model.
const maxModelOverrideBody = 16 << 20

// OverrideModel makes the request's JSON body name model, whether the client
// chose another one or omitted it. It fails closed: a body it cannot edit is
// refused, never sent with the client's model. A nonzero status is the refusal.
func OverrideModel(w http.ResponseWriter, r *http.Request, model string, maxBody int64, deadline time.Time) (int, string) {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	encoding := strings.TrimSpace(strings.Join(r.Header.Values("Content-Encoding"), ","))
	if err != nil || media != "application/json" || encoding != "" && !strings.EqualFold(encoding, "identity") {
		return http.StatusUnsupportedMediaType, "this route sets the model and requires an uncompressed application/json body"
	}
	// The body is read before dispatch, so bound a stalled upload here.
	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(deadline)
	defer controller.SetReadDeadline(time.Time{})
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, min(maxBody, maxModelOverrideBody)))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return http.StatusRequestEntityTooLarge, "request body too large"
		}
		return http.StatusBadRequest, "request body could not be read"
	}
	if body, err = SetJSONModel(body, model); err != nil {
		return http.StatusBadRequest, "this route sets the model and requires a valid JSON object body"
	}
	r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	return 0, ""
}

// SetJSONModel returns body with its top-level "model" set to model, adding the
// member when the caller omitted it. Every other byte is preserved. Invalid
// JSON, including duplicate member names, is an error rather than a guess about
// which model the upstream would read.
func SetJSONModel(body []byte, model string) ([]byte, error) {
	quoted, err := jsontext.AppendQuote(nil, model)
	if err != nil {
		return nil, err
	}
	dec := jsontext.NewDecoder(bytes.NewReader(body))
	if dec.PeekKind() != '{' {
		return nil, errors.New("request body is not a JSON object")
	}
	if _, err := dec.ReadToken(); err != nil {
		return nil, err
	}
	open, members := dec.InputOffset(), 0
	start, end := int64(-1), int64(-1)
	for dec.PeekKind() != '}' {
		name, err := dec.ReadToken()
		if err != nil {
			return nil, err
		}
		isModel := name.String() == "model"
		value, err := dec.ReadValue()
		if err != nil {
			return nil, err
		}
		if isModel {
			end = dec.InputOffset()
			start = end - int64(len(value))
		}
		members++
	}
	if _, err := dec.ReadToken(); err != nil {
		return nil, err
	}
	if _, err := dec.ReadToken(); err != io.EOF {
		return nil, errors.New("request body has data after its JSON object")
	}
	if start >= 0 {
		return slices.Concat(body[:start], quoted, body[end:]), nil
	}
	added := slices.Concat([]byte(`"model":`), quoted)
	if members > 0 {
		added = append(added, ',')
	}
	return slices.Concat(body[:open], added, body[open:]), nil
}
