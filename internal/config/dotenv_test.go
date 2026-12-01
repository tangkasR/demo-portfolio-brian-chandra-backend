package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"portfolio-brian-backend/internal/config"
)

func unsetForTest(t *testing.T, key string) {
	t.Helper()
	t.Setenv(key, "")
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("Unsetenv(%q) unexpected error: %v", key, err)
	}
}

func TestLoadDotEnvMissingFileIsIgnored(t *testing.T) {
	missing := filepath.Join(t.TempDir(), ".env.missing")
	if err := config.LoadDotEnv(missing); err != nil {
		t.Fatalf("LoadDotEnv(%q) unexpected error: %v", missing, err)
	}
}

func TestLoadDotEnvParsesAndRespectsPrecedence(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, ".env")

	content := "\uFEFF" + strings.Join([]string{
		"# comment line",
		"",
		"TEST_PLAIN=hello\r",
		"export TEST_EXPORTED=from_dotenv\r",
		"TEST_DB_URL=postgres://user:pass@ep-demo.neon.tech/neondb?sslmode=require",
		`TEST_DOUBLE_QUOTED="line1\nline2\"quoted\""`,
		`TEST_SINGLE_QUOTED='literal\nvalue#notcomment'`,
		"TEST_INLINE_COMMENT=value_part # trailing comment",
		"TEST_HASH_NO_SPACE=abc#123",
		"TEST_EXISTING=from_file",
	}, "\n")

	if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile unexpected error: %v", err)
	}

	for _, key := range []string{
		"TEST_PLAIN",
		"TEST_EXPORTED",
		"TEST_DB_URL",
		"TEST_DOUBLE_QUOTED",
		"TEST_SINGLE_QUOTED",
		"TEST_INLINE_COMMENT",
		"TEST_HASH_NO_SPACE",
	} {
		unsetForTest(t, key)
	}
	t.Setenv("TEST_EXISTING", "from_os")

	if err := config.LoadDotEnv(envPath); err != nil {
		t.Fatalf("LoadDotEnv() unexpected error: %v", err)
	}

	checks := map[string]string{
		"TEST_PLAIN":          "hello",
		"TEST_EXPORTED":       "from_dotenv",
		"TEST_DB_URL":         "postgres://user:pass@ep-demo.neon.tech/neondb?sslmode=require",
		"TEST_DOUBLE_QUOTED":  "line1\nline2\"quoted\"",
		"TEST_SINGLE_QUOTED":  `literal\nvalue#notcomment`,
		"TEST_INLINE_COMMENT": "value_part",
		"TEST_HASH_NO_SPACE":  "abc#123",
		"TEST_EXISTING":       "from_os",
	}

	for key, want := range checks {
		if got := os.Getenv(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestLoadDotEnvMalformedLineDoesNotLeakContent(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, ".env")

	secretLine := "SUPER_SECRET_LINE_WITHOUT_EQUALS"
	if err := os.WriteFile(envPath, []byte("VALID_KEY=ok\n"+secretLine+"\n"), 0o600); err != nil {
		t.Fatalf("WriteFile unexpected error: %v", err)
	}
	unsetForTest(t, "VALID_KEY")

	err := config.LoadDotEnv(envPath)
	if err == nil {
		t.Fatal("LoadDotEnv() expected error for malformed line, got nil")
	}
	if strings.Contains(err.Error(), secretLine) {
		t.Fatalf("LoadDotEnv() error leaked raw line content: %v", err)
	}
	if !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("LoadDotEnv() error missing line number: %v", err)
	}
}
