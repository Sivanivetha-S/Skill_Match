package config

import (
	"os"
	"path/filepath"
	"testing"
)

// clearEnv makes sure key is unset now and restored to its old value after the test.
func clearEnv(t *testing.T, keys ...string) {
	t.Helper()
	for _, k := range keys {
		t.Setenv(k, "x") // registers the restore-on-cleanup
		os.Unsetenv(k)
	}
}

func writeEnvFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadDotEnvParsesFile(t *testing.T) {
	clearEnv(t, "T_PLAIN", "T_QUOTED", "T_SINGLE", "T_EXPORT", "T_SPACES", "T_EQUALS")
	path := writeEnvFile(t, `# a comment

T_PLAIN=hello
T_QUOTED="with spaces"
T_SINGLE='single'
export T_EXPORT=exported
  T_SPACES  =  padded
T_EQUALS=a=b=c
not a valid line
=novalue
`)
	if err := LoadDotEnv(path); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"T_PLAIN": "hello", "T_QUOTED": "with spaces", "T_SINGLE": "single",
		"T_EXPORT": "exported", "T_SPACES": "padded", "T_EQUALS": "a=b=c",
	}
	for k, v := range want {
		if got := os.Getenv(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
}

func TestLoadDotEnvDoesNotOverrideRealEnvironment(t *testing.T) {
	t.Setenv("T_KEEP", "from-environment")
	clearEnv(t, "T_EMPTY")
	os.Setenv("T_EMPTY", "") // set but empty counts as unset
	path := writeEnvFile(t, "T_KEEP=from-file\nT_EMPTY=from-file\n")

	if err := LoadDotEnv(path); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("T_KEEP"); got != "from-environment" {
		t.Errorf("T_KEEP = %q; the real environment must win", got)
	}
	if got := os.Getenv("T_EMPTY"); got != "from-file" {
		t.Errorf("T_EMPTY = %q; an empty variable should be filled from the file", got)
	}
}

func TestLoadDotEnvMissingFileIsNotAnError(t *testing.T) {
	if err := LoadDotEnv(filepath.Join(t.TempDir(), "does-not-exist")); err != nil {
		t.Errorf("missing file returned error: %v", err)
	}
}

func TestLoadReadsJWTSecretWithoutDefault(t *testing.T) {
	clearEnv(t, "JWT_SECRET")
	if got := Load().JWTSecret; got != "" {
		t.Errorf("JWTSecret = %q with nothing set; there must be no default secret", got)
	}
	t.Setenv("JWT_SECRET", "my-secret-value")
	if got := Load().JWTSecret; got != "my-secret-value" {
		t.Errorf("JWTSecret = %q", got)
	}
}
