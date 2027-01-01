package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) errorDetail {
	t.Helper()
	var body errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not valid JSON: %v (%q)", err, rec.Body.String())
	}
	return body.Error
}

func TestWriteJSON(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteJSON(rec, http.StatusCreated, map[string]int{"n": 1})

	if rec.Code != http.StatusCreated {
		t.Errorf("status = %d, want 201", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q", ct)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("missing nosniff header")
	}
	if strings.TrimSpace(rec.Body.String()) != `{"n":1}` {
		t.Errorf("body = %q", rec.Body.String())
	}
}

func TestWriteJSONNoContent(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteJSON(rec, http.StatusNoContent, nil)
	if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Errorf("got status %d with body %q, want 204 and empty body", rec.Code, rec.Body.String())
	}
}

func TestWriteJSONEncodingFailureBecomes500(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteJSON(rec, http.StatusOK, map[string]any{"bad": make(chan int)}) // channels cannot be encoded
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
	if got := decodeError(t, rec); got.Code != CodeInternal {
		t.Errorf("code = %q, want %q", got.Code, CodeInternal)
	}
}

func TestWriteError(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, http.StatusNotFound, CodeNotFound, "nothing here")

	got := decodeError(t, rec)
	if rec.Code != 404 || got.Code != CodeNotFound || got.Message != "nothing here" {
		t.Errorf("status=%d body=%+v", rec.Code, got)
	}
}

func TestWriteValidationError(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteValidationError(rec, map[string]string{"email": "is required"})

	got := decodeError(t, rec)
	if rec.Code != 400 || got.Code != CodeValidation {
		t.Errorf("status=%d code=%q", rec.Code, got.Code)
	}
	if got.Details["email"] != "is required" {
		t.Errorf("details = %v", got.Details)
	}
}

func TestWriteInternalErrorHidesDetails(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	WriteInternalError(rec, req, errors.New("secret SQL failure at table users"))

	if strings.Contains(rec.Body.String(), "secret") {
		t.Errorf("internal error leaked to client: %s", rec.Body.String())
	}
	if rec.Code != 500 || decodeError(t, rec).Code != CodeInternal {
		t.Errorf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

type sample struct {
	Name string `json:"name"`
	Age  int    `json:"age"`
}

func TestDecodeJSON(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		body        string
		wantOK      bool
		wantStatus  int
		wantCode    string
	}{
		{"valid", "application/json", `{"name":"Asha","age":21}`, true, 200, ""},
		{"valid with charset", "application/json; charset=utf-8", `{"name":"A"}`, true, 200, ""},
		{"wrong content type", "text/plain", `{"name":"A"}`, false, 415, CodeUnsupportedMedia},
		{"missing content type", "", `{"name":"A"}`, false, 415, CodeUnsupportedMedia},
		{"empty body", "application/json", ``, false, 400, CodeBadRequest},
		{"malformed", "application/json", `{"name":`, false, 400, CodeBadRequest},
		{"unknown field", "application/json", `{"name":"A","admin":true}`, false, 400, CodeBadRequest},
		{"wrong type", "application/json", `{"name":"A","age":"old"}`, false, 400, CodeBadRequest},
		{"trailing data", "application/json", `{"name":"A"}{"name":"B"}`, false, 400, CodeBadRequest},
		{"too large", "application/json", `{"name":"` + strings.Repeat("a", MaxJSONBodyBytes) + `"}`, false, 413, CodePayloadTooLarge},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(tc.body))
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}
			rec := httptest.NewRecorder()

			var dst sample
			ok := DecodeJSON(rec, req, &dst)

			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v (body %s)", ok, tc.wantOK, rec.Body.String())
			}
			if tc.wantOK {
				return
			}
			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if got := decodeError(t, rec); got.Code != tc.wantCode {
				t.Errorf("code = %q, want %q", got.Code, tc.wantCode)
			}
		})
	}
}

func TestDecodeJSONFillsStruct(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"name":"Asha","age":21}`))
	req.Header.Set("Content-Type", "application/json")

	var dst sample
	if !DecodeJSON(httptest.NewRecorder(), req, &dst) {
		t.Fatal("DecodeJSON failed")
	}
	if dst.Name != "Asha" || dst.Age != 21 {
		t.Errorf("dst = %+v", dst)
	}
}
