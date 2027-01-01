// Package handlers contains the HTTP layer: routes' handlers and response helpers.
package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"strings"
)

// Error codes sent to the frontend. The frontend can rely on these strings,
// so do not rename them casually.
const (
	CodeBadRequest       = "BAD_REQUEST"
	CodeValidation       = "VALIDATION_ERROR"
	CodeUnauthorized     = "UNAUTHORIZED"
	CodeForbidden        = "FORBIDDEN"
	CodeNotFound         = "NOT_FOUND"
	CodePayloadTooLarge  = "PAYLOAD_TOO_LARGE"
	CodeUnsupportedMedia = "UNSUPPORTED_MEDIA_TYPE"
	CodeInternal         = "INTERNAL_ERROR"

	// Added in Phase B (authentication).
	CodeEmailTaken         = "EMAIL_TAKEN"
	CodeInvalidCredentials = "INVALID_CREDENTIALS"
	CodeRateLimited        = "RATE_LIMITED"
)

// MaxJSONBodyBytes limits ordinary JSON request bodies (PDF uploads use their own limit).
const MaxJSONBodyBytes = 1 << 20 // 1 MB

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Details map[string]string `json:"details,omitempty"`
}

// WriteJSON sends v as JSON with the given status code.
// It encodes first, so an encoding failure becomes a clean 500 instead of a half-written body.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")

	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}

	data, err := json.Marshal(v)
	if err != nil {
		log.Printf("encode JSON response: %v", err)
		status = http.StatusInternalServerError
		data, _ = json.Marshal(errorBody{errorDetail{Code: CodeInternal, Message: "Something went wrong on our side."}})
	}
	h.Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	w.Write(data)
}

// WriteError sends the standard error body: {"error": {"code", "message"}}.
func WriteError(w http.ResponseWriter, status int, code, message string) {
	WriteJSON(w, status, errorBody{errorDetail{Code: code, Message: message}})
}

// WriteValidationError sends a 400 with one message per invalid field.
func WriteValidationError(w http.ResponseWriter, details map[string]string) {
	WriteJSON(w, http.StatusBadRequest, errorBody{errorDetail{
		Code:    CodeValidation,
		Message: "Some fields are invalid.",
		Details: details,
	}})
}

// WriteInternalError logs the real error on the server and tells the client
// only a generic message, so internal details are never leaked.
func WriteInternalError(w http.ResponseWriter, r *http.Request, err error) {
	log.Printf("internal error on %s %s: %v", r.Method, r.URL.Path, err)
	WriteError(w, http.StatusInternalServerError, CodeInternal, "Something went wrong on our side.")
}

// DecodeJSON reads the request body into dst. It returns true on success.
// On failure it has already written the error response, so the caller just returns.
//
// It rejects: wrong Content-Type, bodies over MaxJSONBodyBytes, malformed JSON,
// unknown fields, wrongly typed fields, and extra data after the JSON object.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		WriteError(w, http.StatusUnsupportedMediaType, CodeUnsupportedMedia,
			"Content-Type must be application/json.")
		return false
	}

	r.Body = http.MaxBytesReader(w, r.Body, MaxJSONBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		writeDecodeError(w, err)
		return false
	}
	// A second Decode must hit the end of the body; anything else is extra data.
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		WriteError(w, http.StatusBadRequest, CodeBadRequest,
			"Request body must contain a single JSON object.")
		return false
	}
	return true
}

func writeDecodeError(w http.ResponseWriter, err error) {
	var (
		syntaxErr *json.SyntaxError
		typeErr   *json.UnmarshalTypeError
		tooBig    *http.MaxBytesError
	)
	switch {
	case errors.As(err, &tooBig):
		WriteError(w, http.StatusRequestEntityTooLarge, CodePayloadTooLarge,
			fmt.Sprintf("Request body must be smaller than %d bytes.", tooBig.Limit))
	case errors.Is(err, io.EOF):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "Request body is empty.")
	case errors.As(err, &syntaxErr), errors.Is(err, io.ErrUnexpectedEOF):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "Request body contains malformed JSON.")
	case errors.As(err, &typeErr):
		WriteError(w, http.StatusBadRequest, CodeBadRequest,
			fmt.Sprintf("Field %q has the wrong type.", typeErr.Field))
	case strings.HasPrefix(err.Error(), "json: unknown field"):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "Request body has "+strings.TrimPrefix(err.Error(), "json: "))
	default:
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "Request body is invalid.")
	}
}
