package config

import (
	"strings"
	"testing"
)

// Настройки, безобидные у себя на компьютере и опасные на сервере с доменом,
// обычно переносят как есть — «работало же». Проверяем, что про них говорят
// вслух ровно там, где это опасно, и молчат там, где нет.
func TestWarningsOnlyWhenPublic(t *testing.T) {
	risky := Config{
		PublicURL:         "http://budget.example.com",
		AllowedOrigins:    []string{"*"},
		TrustProxyHeaders: false,
	}

	warnings := strings.Join(risky.Warnings(), " | ")
	for _, expected := range []string{"https", "CORS_ORIGINS", "TRUST_PROXY_HEADERS"} {
		if !strings.Contains(warnings, expected) {
			t.Fatalf("не предупредили про %s: %q", expected, warnings)
		}
	}

	// У себя на компьютере всё это нормально, и ругаться не на что: человек
	// перестанет читать предупреждения, если они появляются всегда.
	local := risky
	for _, address := range []string{
		"http://localhost:8090",
		"http://127.0.0.1:8090",
		"http://0.0.0.0:8090",
	} {
		local.PublicURL = address
		if got := local.Warnings(); len(got) != 0 {
			t.Fatalf("ругаемся на местный адрес %s: %v", address, got)
		}
	}

	// Адрес не задан — сервер ещё не выпускали, судить не о чем.
	local.PublicURL = ""
	if got := local.Warnings(); len(got) != 0 {
		t.Fatalf("ругаемся без заданного адреса: %v", got)
	}

	// Настроенный по-хорошему сервер молчит.
	good := Config{
		PublicURL:         "https://budget.example.com",
		AllowedOrigins:    []string{"https://budget.example.com"},
		TrustProxyHeaders: true,
	}
	if got := good.Warnings(); len(got) != 0 {
		t.Fatalf("ругаемся на правильные настройки: %v", got)
	}
}
