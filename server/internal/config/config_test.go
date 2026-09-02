package config

import (
	"testing"
	"time"
)

const goodSecret = "secret-that-is-at-least-32-bytes-long"

// configEnv — все переменные, которые читает Load. Держим списком, потому что
// проверка обязана начинать с чистого окружения: у того, кто перед запуском
// подгрузил себе рабочий .env, часть значений иначе просочилась бы в тест, и
// он падал бы на ровном месте — на машине разработчика падал, в CI проходил.
var configEnv = []string{
	"HTTP_ADDR",
	"DATABASE_URL",
	"MIGRATIONS_DIR",
	"STORAGE_DIR",
	"JWT_SECRET",
	"CORS_ORIGINS",
	"PUBLIC_URL",
	"TRUST_PROXY_HEADERS",
	"GOOGLE_CLIENT_IDS",
	"MAX_FAMILY_STORAGE_MB",
	"TOKEN_TTL_HOURS",
	"REGISTER_LIMIT_PER_HOUR",
	"SIGN_IN_LIMIT_PER_5MIN",
}

func setEnv(t *testing.T, values map[string]string) {
	t.Helper()
	// t.Setenv сам вернёт прежние значения после проверки, поэтому чистим через
	// него же, а не через os.Unsetenv.
	for _, key := range configEnv {
		t.Setenv(key, "")
	}
	for key, value := range values {
		t.Setenv(key, value)
	}
}

func TestLoadDefaults(t *testing.T) {
	setEnv(t, map[string]string{
		"DATABASE_URL": "postgres://localhost/hamyon",
		"JWT_SECRET":   goodSecret,
	})

	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Fatalf("HTTPAddr = %q, want :8080", cfg.HTTPAddr)
	}
	if cfg.TokenTTL != 30*24*time.Hour {
		t.Fatalf("TokenTTL = %v, want 30 days", cfg.TokenTTL)
	}
	if cfg.MaxFamilyStorage != 2<<30 {
		t.Fatalf("MaxFamilyStorage = %d, want 2 GiB", cfg.MaxFamilyStorage)
	}
	// Заголовкам с адресом клиента по умолчанию верить нельзя: без прокси их
	// подделает кто угодно.
	if cfg.TrustProxyHeaders {
		t.Fatal("proxy headers are trusted by default")
	}
	if cfg.PublicURL != "" {
		t.Fatalf("PublicURL = %q, want empty by default", cfg.PublicURL)
	}
}

func TestLoadRejectsBadValues(t *testing.T) {
	cases := map[string]map[string]string{
		"no database url":      {"JWT_SECRET": goodSecret},
		"blank database":       {"DATABASE_URL": "   ", "JWT_SECRET": goodSecret},
		"no secret":            {"DATABASE_URL": "postgres://localhost/hamyon"},
		"short secret":         {"DATABASE_URL": "postgres://localhost/hamyon", "JWT_SECRET": "too-short"},
		"bad ttl":              {"DATABASE_URL": "postgres://localhost/hamyon", "JWT_SECRET": goodSecret, "TOKEN_TTL_HOURS": "soon"},
		"zero ttl":             {"DATABASE_URL": "postgres://localhost/hamyon", "JWT_SECRET": goodSecret, "TOKEN_TTL_HOURS": "0"},
		"bad storage":          {"DATABASE_URL": "postgres://localhost/hamyon", "JWT_SECRET": goodSecret, "MAX_FAMILY_STORAGE_MB": "lots"},
		"zero storage":         {"DATABASE_URL": "postgres://localhost/hamyon", "JWT_SECRET": goodSecret, "MAX_FAMILY_STORAGE_MB": "0"},
		"public url no scheme": {"DATABASE_URL": "postgres://localhost/hamyon", "JWT_SECRET": goodSecret, "PUBLIC_URL": "hamyon.example.tj"},
	}

	for name, env := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("DATABASE_URL", "")
			t.Setenv("JWT_SECRET", "")
			t.Setenv("TOKEN_TTL_HOURS", "")
			t.Setenv("MAX_FAMILY_STORAGE_MB", "")
			t.Setenv("PUBLIC_URL", "")
			setEnv(t, env)

			if _, err := Load(); err == nil {
				t.Fatal("bad configuration was accepted")
			}
		})
	}
}

func TestLoadReadsOverrides(t *testing.T) {
	setEnv(t, map[string]string{
		"DATABASE_URL":          "postgres://localhost/hamyon",
		"JWT_SECRET":            goodSecret,
		"HTTP_ADDR":             ":9000",
		"TOKEN_TTL_HOURS":       "24",
		"MAX_FAMILY_STORAGE_MB": "512",
		"TRUST_PROXY_HEADERS":   "true",
		"PUBLIC_URL":            "https://hamyon.example.tj/",
		"CORS_ORIGINS":          "https://a.tj,https://b.tj",
	})

	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.HTTPAddr != ":9000" {
		t.Fatalf("HTTPAddr = %q", cfg.HTTPAddr)
	}
	if cfg.TokenTTL != 24*time.Hour {
		t.Fatalf("TokenTTL = %v", cfg.TokenTTL)
	}
	if cfg.MaxFamilyStorage != 512<<20 {
		t.Fatalf("MaxFamilyStorage = %d", cfg.MaxFamilyStorage)
	}
	if !cfg.TrustProxyHeaders {
		t.Fatal("TRUST_PROXY_HEADERS=true was ignored")
	}
	// Хвостовой слэш убираем, иначе ссылка на вложение получит двойной.
	if cfg.PublicURL != "https://hamyon.example.tj" {
		t.Fatalf("PublicURL = %q", cfg.PublicURL)
	}
	if len(cfg.AllowedOrigins) != 2 {
		t.Fatalf("AllowedOrigins = %v", cfg.AllowedOrigins)
	}
}
