package dbconfig

import (
	"bufio"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
)

var ErrEmptyOrWhitespacePassword = errors.New("POSTGRES_PASSWORD is required and must not be empty or whitespace-only")

type Options struct {
	FlagDSN     string
	AllowDotEnv bool
	DotEnvPaths []string
}

// ResolveDSN resolves the PostgreSQL connection string with precedence:
// 1. FlagDSN (if non-blank)
// 2. DATABASE_URL env var (if non-blank)
// 3. POSTGRES_* env vars (with optional .env fallback when AllowDotEnv is true).
// Password bytes (including leading/trailing spaces and special characters) are
// preserved verbatim, while empty or whitespace-only passwords are rejected.
func ResolveDSN(opts Options) (string, error) {
	if strings.TrimSpace(opts.FlagDSN) != "" {
		return opts.FlagDSN, nil
	}
	if envDSN, ok := os.LookupEnv("DATABASE_URL"); ok && strings.TrimSpace(envDSN) != "" {
		return envDSN, nil
	}

	var envMap map[string]string
	if opts.AllowDotEnv {
		paths := opts.DotEnvPaths
		if len(paths) == 0 {
			paths = []string{".env", "../.env"}
		}
		envMap = loadDotEnv(paths...)
	}

	getTrimmed := func(key, fallback string) string {
		if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		if envMap != nil {
			if v, ok := envMap[key]; ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
		return fallback
	}

	getRaw := func(key string) (string, bool) {
		if v, ok := os.LookupEnv(key); ok {
			return v, true
		}
		if envMap != nil {
			if v, ok := envMap[key]; ok {
				return v, true
			}
		}
		return "", false
	}

	pass, hasPass := getRaw("POSTGRES_PASSWORD")
	if !hasPass || pass == "" || strings.TrimSpace(pass) == "" {
		return "", ErrEmptyOrWhitespacePassword
	}

	user := getTrimmed("POSTGRES_USER", "nutricount")
	db := getTrimmed("POSTGRES_DB", "nutricount")
	host := getTrimmed("POSTGRES_HOST", "127.0.0.1")
	port := getTrimmed("POSTGRES_PORT", "5432")

	u := &url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, pass),
		Host:     fmt.Sprintf("%s:%s", host, port),
		Path:     "/" + db,
		RawQuery: "sslmode=disable",
	}
	return u.String(), nil
}

func loadDotEnv(paths ...string) map[string]string {
	out := map[string]string{}
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			rawLine := sc.Text()
			trimmed := strings.TrimSpace(rawLine)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			k, rawVal, ok := strings.Cut(rawLine, "=")
			if !ok {
				continue
			}
			k = strings.TrimSpace(k)
			v := parseDotEnvValue(rawVal)
			if _, exists := out[k]; !exists {
				out[k] = v
			}
		}
		_ = f.Close()
		break
	}
	return out
}

func parseDotEnvValue(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) >= 2 {
		if (trimmed[0] == '"' && trimmed[len(trimmed)-1] == '"') ||
			(trimmed[0] == '\'' && trimmed[len(trimmed)-1] == '\'') {
			return trimmed[1 : len(trimmed)-1]
		}
	}
	return trimmed
}
