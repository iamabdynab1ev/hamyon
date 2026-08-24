package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr       string
	DatabaseURL    string
	MigrationsDir  string
	StorageDir     string
	JWTSecret      []byte
	TokenTTL       time.Duration
	MaxUploadSize  int64
	AllowedOrigins []string

	// PublicURL — адрес, по которому сервер виден снаружи. Из него собираются
	// ссылки на вложения. Берётся из настройки, а не из заголовка запроса:
	// заголовок присылает клиент, и подставив чужой адрес он заставил бы всю
	// семью ходить за файлами не туда.
	PublicURL string

	// TrustProxyHeaders включается, когда перед сервером действительно стоит
	// обратный прокси. Без него заголовок с адресом клиента подделает кто
	// угодно и обойдёт ограничение частоты запросов.
	TrustProxyHeaders bool

	// MaxFamilyStorage ограничивает, сколько места занимают файлы одной семьи.
	MaxFamilyStorage int64

	// GoogleClientIDs — идентификаторы нашего приложения у Google, по одному на
	// платформу. Ими проверяется, что токен выписан именно нам. Пока список
	// пуст, вход через Google выключен, и приложение показывает только пароль.
	GoogleClientIDs []string
}

func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:      env("HTTP_ADDR", ":8080"),
		DatabaseURL:   os.Getenv("DATABASE_URL"),
		MigrationsDir: env("MIGRATIONS_DIR", "migrations"),
		StorageDir:    env("STORAGE_DIR", "data/files"),
		JWTSecret:     []byte(os.Getenv("JWT_SECRET")),
		TokenTTL:      30 * 24 * time.Hour,
		MaxUploadSize: 256 << 20,
		// Веб-версия приложения живёт на другом порту, поэтому без CORS браузер
		// не пустит её к API. По умолчанию разрешаем всё: запросы авторизуются
		// токеном в заголовке, а не cookie, так что подделать их с чужого сайта
		// нельзя. Для рабочего сервера список стоит сузить.
		AllowedOrigins: strings.Split(env("CORS_ORIGINS", "*"), ","),

		PublicURL:         strings.TrimRight(env("PUBLIC_URL", ""), "/"),
		TrustProxyHeaders: env("TRUST_PROXY_HEADERS", "") == "true",
		MaxFamilyStorage:  2 << 30,
		GoogleClientIDs:   splitAndTrim(env("GOOGLE_CLIENT_IDS", "")),
	}

	if strings.TrimSpace(cfg.DatabaseURL) == "" {
		return Config{}, fmt.Errorf("config: DATABASE_URL is required")
	}
	// Токены подписываются этим ключом, поэтому пустой или короткий секрет
	// означал бы, что кто угодно может выписать себе доступ к чужой семье.
	if len(cfg.JWTSecret) < 32 {
		return Config{}, fmt.Errorf("config: JWT_SECRET must be at least 32 bytes")
	}

	if cfg.PublicURL != "" &&
		!strings.HasPrefix(cfg.PublicURL, "http://") &&
		!strings.HasPrefix(cfg.PublicURL, "https://") {
		return Config{}, fmt.Errorf("config: PUBLIC_URL must start with http:// or https://")
	}

	if raw := os.Getenv("MAX_FAMILY_STORAGE_MB"); raw != "" {
		megabytes, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || megabytes <= 0 {
			return Config{}, fmt.Errorf("config: invalid MAX_FAMILY_STORAGE_MB %q", raw)
		}
		cfg.MaxFamilyStorage = megabytes << 20
	}

	if raw := os.Getenv("TOKEN_TTL_HOURS"); raw != "" {
		hours, err := strconv.Atoi(raw)
		if err != nil || hours <= 0 {
			return Config{}, fmt.Errorf("config: invalid TOKEN_TTL_HOURS %q", raw)
		}
		cfg.TokenTTL = time.Duration(hours) * time.Hour
	}

	return cfg, nil
}

func splitAndTrim(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
