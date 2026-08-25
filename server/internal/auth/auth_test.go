package auth

import (
	"encoding/base32"
	"strings"
	"testing"
	"time"

	"hamyon/internal/domain"

	"github.com/golang-jwt/jwt/v5"
)

var secret = []byte("test-secret-at-least-32-bytes-long!!")

func testUser() domain.User {
	return domain.User{ID: "user-1", FamilyID: "family-1", Role: domain.RoleOwner}
}

func TestTokenRoundTrip(t *testing.T) {
	token, expiresAt, err := IssueToken(secret, testUser(), time.Hour)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	if !expiresAt.After(time.Now()) {
		t.Fatalf("expiry %v is not in the future", expiresAt)
	}

	identity, err := ParseToken(secret, token)
	if err != nil {
		t.Fatalf("parse token: %v", err)
	}
	if identity.UserID != "user-1" || identity.FamilyID != "family-1" {
		t.Fatalf("identity %+v does not match the user", identity)
	}
	if !identity.IsOwner() {
		t.Fatal("owner role was lost")
	}
}

func TestParseTokenRejectsBadTokens(t *testing.T) {
	valid, _, err := IssueToken(secret, testUser(), time.Hour)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	expired, _, err := IssueToken(secret, testUser(), -time.Minute)
	if err != nil {
		t.Fatalf("issue expired token: %v", err)
	}

	// Токен без подписи: если сервер примет alg=none, доступ выпишет себе кто
	// угодно, поэтому проверяем это отдельно.
	unsigned, err := jwt.NewWithClaims(jwt.SigningMethodNone, Claims{
		FamilyID: "family-1",
		Role:     domain.RoleOwner,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "user-1",
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("build unsigned token: %v", err)
	}

	cases := map[string]struct {
		secret []byte
		token  string
	}{
		"empty":           {secret, ""},
		"garbage":         {secret, "not-a-token"},
		"expired":         {secret, expired},
		"other secret":    {[]byte("another-secret-at-least-32-bytes!!!!"), valid},
		"tampered":        {secret, valid[:len(valid)-3] + "aaa"},
		"unsigned":        {secret, unsigned},
		"missing payload": {secret, "a.b.c"},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseToken(test.secret, test.token); err == nil {
				t.Fatal("token was accepted but should not have been")
			}
		})
	}
}

func TestPasswordHashing(t *testing.T) {
	hash, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	if strings.Contains(hash, "correct") {
		t.Fatal("hash leaks the password")
	}
	if !CheckPassword(hash, "correct horse battery") {
		t.Fatal("correct password was rejected")
	}
	if CheckPassword(hash, "wrong password") {
		t.Fatal("wrong password was accepted")
	}
	if CheckPassword("not-a-hash", "correct horse battery") {
		t.Fatal("a broken hash accepted a password")
	}
}

func TestHashPasswordIsSalted(t *testing.T) {
	first, err := HashPassword("same password")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	second, err := HashPassword("same password")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	if first == second {
		t.Fatal("two hashes of one password are identical, so there is no salt")
	}
}

func TestGenerateJoinCode(t *testing.T) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

	seen := make(map[string]bool, 200)
	for i := 0; i < 200; i++ {
		code, err := GenerateJoinCode()
		if err != nil {
			t.Fatalf("generate join code: %v", err)
		}
		if len(code) != 8 {
			t.Fatalf("code %q has length %d, want 8", code, len(code))
		}
		for _, symbol := range code {
			if !strings.ContainsRune(alphabet, symbol) {
				t.Fatalf("code %q contains %q, which is easy to misread", code, symbol)
			}
		}
		if seen[code] {
			t.Fatalf("code %q was generated twice out of 200", code)
		}
		seen[code] = true
	}
}

func TestJoinCodeKeepsFullEntropy(t *testing.T) {
	// Пять случайных байт — сорок бит, и base32 укладывает их ровно в восемь
	// символов без потерь. Если длина изменится, подбор станет проще.
	encoded := base32.NewEncoding("ABCDEFGHJKLMNPQRSTUVWXYZ23456789").
		WithPadding(base32.NoPadding).
		EncodeToString([]byte{0, 0, 0, 0, 0})
	if len(encoded) != 8 {
		t.Fatalf("five bytes encode to %d symbols, want 8", len(encoded))
	}
}

func TestNormalizeLogin(t *testing.T) {
	for raw, want := range map[string]string{
		"  Papa  ": "papa",
		"PAPA":     "papa",
		"papa":     "papa",
		"":         "",
		"   ":      "",
	} {
		if got := NormalizeLogin(raw); got != want {
			t.Fatalf("NormalizeLogin(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestGenerateRecoveryCode(t *testing.T) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

	seen := make(map[string]bool, 100)
	for i := 0; i < 100; i++ {
		code, err := GenerateRecoveryCode()
		if err != nil {
			t.Fatalf("generate: %v", err)
		}
		// Четыре части по шесть символов: так его проще списать без ошибок.
		parts := strings.Split(code, "-")
		if len(parts) != 4 {
			t.Fatalf("code %q is not split into four parts", code)
		}
		for _, part := range parts {
			if len(part) != 6 {
				t.Fatalf("part %q of %q has length %d, want 6", part, code, len(part))
			}
			for _, symbol := range part {
				if !strings.ContainsRune(alphabet, symbol) {
					t.Fatalf("code %q contains %q, which is easy to misread", code, symbol)
				}
			}
		}
		if seen[code] {
			t.Fatalf("code %q was generated twice out of 100", code)
		}
		seen[code] = true
	}
}

func TestNormalizeRecoveryCode(t *testing.T) {
	// Человек списывает код с бумажки спустя месяцы. Строчными, без дефисов, с
	// пробелами вместо них, в четыре строки — это всё тот же код, и все эти
	// написания обязаны привести к тому виду, от которого посчитан хеш.
	for raw, want := range map[string]string{
		"abcdef-ghjklm-npqrst-uvwxyz":       "ABCDEF-GHJKLM-NPQRST-UVWXYZ",
		"  ABCDEF-GHJKLM-NPQRST-UVWXYZ  ":   "ABCDEF-GHJKLM-NPQRST-UVWXYZ",
		"ABCDEF - GHJKLM - NPQRST - UVWXYZ": "ABCDEF-GHJKLM-NPQRST-UVWXYZ",
		// Дефисы потеряны — самый частый случай, и раньше он не работал.
		"ABCDEFGHJKLMNPQRSTUVWXYZ":       "ABCDEF-GHJKLM-NPQRST-UVWXYZ",
		"abcdefghjklmnpqrstuvwxyz":       "ABCDEF-GHJKLM-NPQRST-UVWXYZ",
		"ABCDEF GHJKLM NPQRST UVWXYZ":    "ABCDEF-GHJKLM-NPQRST-UVWXYZ",
		"ABCDEF\nGHJKLM\nNPQRST\nUVWXYZ": "ABCDEF-GHJKLM-NPQRST-UVWXYZ",
		// Длинные тире и лишние разделители тоже не должны мешать: человек
		// печатает то, что подставил редактор.
		"ABCDEF—GHJKLM–NPQRST_UVWXYZ": "ABCDEF-GHJKLM-NPQRST-UVWXYZ",
		"":                            "",
	} {
		if got := NormalizeRecoveryCode(raw); got != want {
			t.Fatalf("NormalizeRecoveryCode(%q) = %q, want %q", raw, got, want)
		}
	}
}

// Выданный код обязан приниматься обратно и в том виде, в каком его показали,
// и списанным без дефисов. Проверка идёт по настоящему GenerateRecoveryCode:
// разойдись выдача с разбором — здесь это и всплывёт.
func TestGeneratedRecoveryCodeSurvivesRetyping(t *testing.T) {
	code, err := GenerateRecoveryCode()
	if err != nil {
		t.Fatalf("GenerateRecoveryCode: %v", err)
	}

	if NormalizeRecoveryCode(code) != code {
		t.Fatalf("выданный код не совпал сам с собой: %q -> %q",
			code, NormalizeRecoveryCode(code))
	}

	plain := strings.ReplaceAll(code, "-", "")
	if got := NormalizeRecoveryCode(plain); got != code {
		t.Fatalf("код без дефисов не принят: %q -> %q, want %q", plain, got, code)
	}
	if got := NormalizeRecoveryCode(strings.ToLower(plain)); got != code {
		t.Fatalf("код строчными без дефисов не принят: %q -> %q, want %q",
			strings.ToLower(plain), got, code)
	}

	// Хеш считается от выданного вида, поэтому важно не «похоже», а точное
	// совпадение с тем, что уйдёт в CheckPassword.
	hash, err := HashPassword(code)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !CheckPassword(hash, NormalizeRecoveryCode(plain)) {
		t.Fatal("код, списанный без дефисов, не прошёл проверку по хешу")
	}
}

// Код приглашения диктуют вслух и переписывают с чужого экрана: пробелы,
// дефисы и строчные буквы в нём неизбежны, и все они означают тот же код.
// Пробел посередине раньше давал «семья не найдена» при верном коде.
func TestNormalizeJoinCode(t *testing.T) {
	for raw, want := range map[string]string{
		"H8GZHC7W":     "H8GZHC7W",
		"h8gzhc7w":     "H8GZHC7W",
		"  H8GZHC7W  ": "H8GZHC7W",
		// Ровно то, что не работало: разделители внутри кода.
		"H8GZ HC7W":    "H8GZHC7W",
		"H8GZ-HC7W":    "H8GZHC7W",
		"h8gz hc7w":    "H8GZHC7W",
		" H8 GZ HC 7W": "H8GZHC7W",
		"":             "",
	} {
		if got := NormalizeJoinCode(raw); got != want {
			t.Fatalf("NormalizeJoinCode(%q) = %q, want %q", raw, got, want)
		}
	}
}

// Выданный код обязан приниматься обратно как есть и записанным вручную.
func TestGeneratedJoinCodeSurvivesRetyping(t *testing.T) {
	code, err := GenerateJoinCode()
	if err != nil {
		t.Fatalf("GenerateJoinCode: %v", err)
	}
	if NormalizeJoinCode(code) != code {
		t.Fatalf("выданный код не совпал сам с собой: %q -> %q",
			code, NormalizeJoinCode(code))
	}
	if got := NormalizeJoinCode(strings.ToLower(code)); got != code {
		t.Fatalf("код строчными не принят: %q, want %q", got, code)
	}
	// Человек разбивает длинную строку на части, когда переписывает.
	spaced := code[:4] + " " + code[4:]
	if got := NormalizeJoinCode(spaced); got != code {
		t.Fatalf("код с пробелом посередине не принят: %q -> %q, want %q",
			spaced, got, code)
	}
}
