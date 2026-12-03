package dbconfig

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestResolveDSN_PreservesPasswordBytesAndSpecialChars(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("POSTGRES_USER", "nutricount")
	t.Setenv("POSTGRES_DB", "nutricount")
	t.Setenv("POSTGRES_HOST", "postgres")
	t.Setenv("POSTGRES_PORT", "5432")

	wantPass := "  p@ss:w/rd?#%&+=  "
	t.Setenv("POSTGRES_PASSWORD", wantPass)

	dsn, err := ResolveDSN(Options{AllowDotEnv: false})
	if err != nil {
		t.Fatalf("ResolveDSN failed: %v", err)
	}
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("url.Parse failed: %v", err)
	}
	gotPass, ok := parsed.User.Password()
	if !ok {
		t.Fatalf("expected password in DSN")
	}
	if gotPass != wantPass {
		t.Fatalf("password mismatch: got %q, want %q", gotPass, wantPass)
	}
}

func TestResolveDSN_RejectsEmptyAndWhitespaceOnlyPassword(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	for _, bad := range []string{"", " ", "   \t  "} {
		t.Setenv("POSTGRES_PASSWORD", bad)
		_, err := ResolveDSN(Options{AllowDotEnv: false})
		if !errors.Is(err, ErrEmptyOrWhitespacePassword) {
			t.Fatalf("for password %q: want ErrEmptyOrWhitespacePassword, got %v", bad, err)
		}
	}
}

func TestResolveDSN_PreservesDatabaseURLPriority(t *testing.T) {
	want := "postgres://u:p%20s@db.internal:5432/custom?sslmode=disable"
	t.Setenv("DATABASE_URL", want)
	t.Setenv("POSTGRES_PASSWORD", "   ")

	dsn, err := ResolveDSN(Options{AllowDotEnv: false})
	if err != nil {
		t.Fatalf("expected DATABASE_URL to win, got err: %v", err)
	}
	if dsn != want {
		t.Fatalf("got %q, want %q", dsn, want)
	}
}

func TestResolveDSN_FlagDSNHasHighestPriority(t *testing.T) {
	want := "postgres://flaguser:flagpass@127.0.0.1:5432/flagdb?sslmode=disable"
	t.Setenv("DATABASE_URL", "postgres://envuser:envpass@127.0.0.1:5432/envdb?sslmode=disable")
	dsn, err := ResolveDSN(Options{FlagDSN: want, AllowDotEnv: false})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if dsn != want {
		t.Fatalf("got %q, want %q", dsn, want)
	}
}

func TestResolveDSN_LocalFileParser_UnquotedTrimmedAndQuotedPreserved(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	os.Unsetenv("POSTGRES_PASSWORD")
	t.Cleanup(func() { _ = os.Unsetenv("POSTGRES_PASSWORD") })

	dir := t.TempDir()

	// 1. Unquoted value with outer whitespace is trimmed (matching Compose & prior Go parser)
	unquotedFile := filepath.Join(dir, "synth-unquoted.cfg")
	if err := os.WriteFile(unquotedFile, []byte("POSTGRES_USER =  myuser  \nPOSTGRES_PASSWORD =  secret123  \n"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	dsn, err := ResolveDSN(Options{AllowDotEnv: true, DotEnvPaths: []string{unquotedFile}})
	if err != nil {
		t.Fatalf("unquoted fixture failed: %v", err)
	}
	parsed, _ := url.Parse(dsn)
	gotPass, _ := parsed.User.Password()
	if gotPass != "secret123" || parsed.User.Username() != "myuser" {
		t.Fatalf("unquoted mismatch: user=%q pass=%q", parsed.User.Username(), gotPass)
	}

	// 2. Quoted value preserves inner leading/trailing spaces and special characters
	quotedFile := filepath.Join(dir, "synth-quoted.cfg")
	if err := os.WriteFile(quotedFile, []byte("POSTGRES_PASSWORD = \"  p@ss:1/2?  \" \n"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	dsn, err = ResolveDSN(Options{AllowDotEnv: true, DotEnvPaths: []string{quotedFile}})
	if err != nil {
		t.Fatalf("quoted fixture failed: %v", err)
	}
	parsed, _ = url.Parse(dsn)
	gotPass, _ = parsed.User.Password()
	if gotPass != "  p@ss:1/2?  " {
		t.Fatalf("quoted password mismatch: got %q, want %q", gotPass, "  p@ss:1/2?  ")
	}

	// 3. Process env overrides file and preserves exact leading/trailing spaces
	t.Setenv("POSTGRES_PASSWORD", "  env-wins  ")
	dsn, err = ResolveDSN(Options{AllowDotEnv: true, DotEnvPaths: []string{unquotedFile}})
	if err != nil {
		t.Fatalf("process env override failed: %v", err)
	}
	parsed, _ = url.Parse(dsn)
	gotPass, _ = parsed.User.Password()
	if gotPass != "  env-wins  " {
		t.Fatalf("process env mismatch: got %q, want %q", gotPass, "  env-wins  ")
	}
}
