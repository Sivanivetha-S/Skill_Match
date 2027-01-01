// Package validation collects input problems field by field.
//
// Typical use in a handler:
//
//	v := validation.New()
//	v.Email("email", req.Email)
//	v.Length("full_name", req.FullName, 1, 100)
//	if !v.Valid() {
//		handlers.WriteValidationError(w, v.Errors())
//		return
//	}
package validation

import (
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"unicode/utf8"
)

// Password limits. bcrypt silently ignores bytes after the 72nd, so we refuse longer passwords.
const (
	MinPasswordLength = 8
	MaxPasswordBytes  = 72
)

// Validator remembers the first problem found for each field.
type Validator struct {
	errs map[string]string
}

// New returns an empty Validator.
func New() *Validator {
	return &Validator{errs: map[string]string{}}
}

// Valid reports whether no problems were found.
func (v *Validator) Valid() bool { return len(v.errs) == 0 }

// Errors returns field name -> message. Send it with handlers.WriteValidationError.
func (v *Validator) Errors() map[string]string { return v.errs }

// Add records a problem. If the field already has one, the first message is kept.
func (v *Validator) Add(field, message string) {
	if _, exists := v.errs[field]; !exists {
		v.errs[field] = message
	}
}

// Check records message for field when ok is false. Use it for custom rules.
func (v *Validator) Check(ok bool, field, message string) {
	if !ok {
		v.Add(field, message)
	}
}

// Required fails for empty or whitespace-only values.
func (v *Validator) Required(field, value string) {
	v.Check(strings.TrimSpace(value) != "", field, "is required")
}

// Length checks the number of characters (not bytes) after trimming spaces.
func (v *Validator) Length(field, value string, min, max int) {
	n := utf8.RuneCountInString(strings.TrimSpace(value))
	if n == 0 && min > 0 {
		v.Add(field, "is required")
		return
	}
	v.Check(n >= min && n <= max, field, fmt.Sprintf("must be between %d and %d characters", min, max))
}

// Email checks for a plain address such as name@example.com (no display name).
func (v *Validator) Email(field, value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		v.Add(field, "is required")
		return
	}
	v.Check(isValidEmail(value), field, "must be a valid email address")
}

// Password checks length limits only. It does not force special characters.
func (v *Validator) Password(field, value string) {
	if value == "" {
		v.Add(field, "is required")
		return
	}
	v.Check(utf8.RuneCountInString(value) >= MinPasswordLength && len(value) <= MaxPasswordBytes,
		field, fmt.Sprintf("must be between %d and %d characters", MinPasswordLength, MaxPasswordBytes))
}

// OneOf checks that value is one of the allowed values.
func (v *Validator) OneOf(field, value string, allowed ...string) {
	v.Check(slices.Contains(allowed, value), field, "must be one of: "+strings.Join(allowed, ", "))
}

func isValidEmail(s string) bool {
	if len(s) < 5 || len(s) > 254 {
		return false
	}
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Address != s {
		return false // rejects "Name <a@b.com>" and similar
	}
	at := strings.LastIndex(s, "@")
	return strings.Contains(s[at+1:], ".") // "a@b" is not a usable address
}
