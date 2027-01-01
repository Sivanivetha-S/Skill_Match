package validation

import (
	"strings"
	"testing"
)

func TestEmail(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"asha@example.com", true},
		{"  asha@example.com  ", true}, // surrounding spaces are trimmed
		{"first.last+tag@sub.example.co.in", true},
		{"", false},
		{"   ", false},
		{"plainaddress", false},
		{"a@b", false},                     // no dot in the domain
		{"@example.com", false},            // no local part
		{"Asha <asha@example.com>", false}, // display names not allowed
		{"asha@example.com, bob@example.com", false},
		{strings.Repeat("a", 250) + "@x.com", false}, // over 254 characters
	}
	for _, tc := range tests {
		v := New()
		v.Email("email", tc.in)
		if v.Valid() != tc.want {
			t.Errorf("Email(%q) valid = %v, want %v", tc.in, v.Valid(), tc.want)
		}
	}
}

func TestPassword(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want bool
	}{
		{"empty", "", false},
		{"too short", "abc1234", false},
		{"minimum", "abcd1234", true},
		{"maximum 72 bytes", strings.Repeat("a", 72), true},
		{"73 bytes", strings.Repeat("a", 73), false},
		{"multibyte over 72 bytes", strings.Repeat("é", 40), false}, // 80 bytes
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := New()
			v.Password("password", tc.in)
			if v.Valid() != tc.want {
				t.Errorf("valid = %v, want %v (errors: %v)", v.Valid(), tc.want, v.Errors())
			}
		})
	}
}

func TestLengthCountsCharactersNotBytes(t *testing.T) {
	v := New()
	v.Length("name", "நிவேதா", 1, 10) // Tamil text: few characters, many bytes
	if !v.Valid() {
		t.Errorf("unexpected errors: %v", v.Errors())
	}

	v = New()
	v.Length("name", "   ", 1, 10)
	if v.Errors()["name"] != "is required" {
		t.Errorf("blank value: got %v, want 'is required'", v.Errors())
	}

	v = New()
	v.Length("name", strings.Repeat("a", 11), 1, 10)
	if v.Valid() {
		t.Error("11 characters accepted for max 10")
	}
}

func TestRequired(t *testing.T) {
	for in, want := range map[string]bool{"x": true, " x ": true, "": false, " \t\n": false} {
		v := New()
		v.Required("f", in)
		if v.Valid() != want {
			t.Errorf("Required(%q) valid = %v, want %v", in, v.Valid(), want)
		}
	}
}

func TestOneOf(t *testing.T) {
	v := New()
	v.OneOf("importance", "required", "required", "preferred")
	if !v.Valid() {
		t.Errorf("valid value rejected: %v", v.Errors())
	}

	v = New()
	v.OneOf("importance", "optional", "required", "preferred")
	if v.Valid() || !strings.Contains(v.Errors()["importance"], "required, preferred") {
		t.Errorf("errors = %v", v.Errors())
	}
}

func TestCheckAndFirstMessageWins(t *testing.T) {
	v := New()
	v.Check(true, "a", "never shown")
	v.Check(false, "b", "first")
	v.Add("b", "second")

	if len(v.Errors()) != 1 || v.Errors()["b"] != "first" {
		t.Errorf("errors = %v, want only b=first", v.Errors())
	}
	if v.Valid() {
		t.Error("Valid() = true with errors present")
	}
}

func TestMultipleFieldsCollected(t *testing.T) {
	v := New()
	v.Email("email", "bad")
	v.Password("password", "short")
	v.Length("full_name", "", 1, 100)

	if len(v.Errors()) != 3 {
		t.Errorf("errors = %v, want 3 fields", v.Errors())
	}
}
