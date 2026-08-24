package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Поддельный Google: свой ключ, свой список ключей. Так проверяется вся
// дорога от подписи до aud, не выходя наружу.
type fakeGoogle struct {
	key    *rsa.PrivateKey
	kid    string
	server *httptest.Server
}

func newFakeGoogle(t *testing.T) *fakeGoogle {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	fake := &fakeGoogle{key: key, kid: "test-key-1"}

	fake.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]string{{
				"kid": fake.kid,
				"kty": "RSA",
				"n":   base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(exponentBytes(key.E)),
			}},
		})
	}))
	t.Cleanup(fake.server.Close)
	return fake
}

func exponentBytes(value int) []byte {
	out := []byte{}
	for value > 0 {
		out = append([]byte{byte(value & 0xff)}, out...)
		value >>= 8
	}
	return out
}

func (f *fakeGoogle) token(t *testing.T, claims googleClaims, kid string, method jwt.SigningMethod) string {
	t.Helper()

	token := jwt.NewWithClaims(method, claims)
	token.Header["kid"] = kid

	var signed string
	var err error
	if method == jwt.SigningMethodNone {
		signed, err = token.SignedString(jwt.UnsafeAllowNoneSignatureType)
	} else {
		signed, err = token.SignedString(f.key)
	}
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}

func goodClaims() googleClaims {
	return googleClaims{
		Email:         "daler@example.com",
		EmailVerified: true,
		Name:          "Далер Раҳимов",
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    "https://accounts.google.com",
			Subject:   "google-user-1",
			Audience:  jwt.ClaimStrings{"our-client-id"},
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}
}

func newVerifier(fake *fakeGoogle, audiences ...string) *GoogleVerifier {
	if len(audiences) == 0 {
		audiences = []string{"our-client-id"}
	}
	verifier := NewGoogleVerifier(audiences)
	verifier.certsURL = fake.server.URL
	return verifier
}

func TestGoogleVerifyAcceptsOurToken(t *testing.T) {
	fake := newFakeGoogle(t)
	verifier := newVerifier(fake)

	identity, err := verifier.Verify(context.Background(),
		fake.token(t, goodClaims(), fake.kid, jwt.SigningMethodRS256))
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if identity.Subject != "google-user-1" {
		t.Fatalf("subject = %q", identity.Subject)
	}
	if identity.Email != "daler@example.com" || identity.Name != "Далер Раҳимов" {
		t.Fatalf("identity = %+v", identity)
	}
}

func TestGoogleVerifyRefusesBadTokens(t *testing.T) {
	fake := newFakeGoogle(t)

	otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	foreign := &fakeGoogle{key: otherKey, kid: "test-key-1", server: fake.server}

	expired := goodClaims()
	expired.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Minute))

	noExpiry := goodClaims()
	noExpiry.ExpiresAt = nil

	wrongIssuer := goodClaims()
	wrongIssuer.Issuer = "https://evil.example"

	// Настоящий токен Google, но выписанный другому приложению. Приняв его,
	// сервер пустил бы к себе любого, у кого есть аккаунт в том приложении.
	wrongAudience := goodClaims()
	wrongAudience.Audience = jwt.ClaimStrings{"someone-elses-client-id"}

	noSubject := goodClaims()
	noSubject.Subject = ""

	// Почта, которую Google не подтвердил: по ней нельзя связывать записи,
	// иначе чужой аккаунт забирается регистрацией такой же почты.
	unverifiedEmail := goodClaims()
	unverifiedEmail.EmailVerified = false

	cases := map[string]string{
		"empty":             "",
		"garbage":           "not-a-token",
		"signed by someone": foreign.token(t, goodClaims(), fake.kid, jwt.SigningMethodRS256),
		"unknown key":       fake.token(t, goodClaims(), "no-such-kid", jwt.SigningMethodRS256),
		"no key id":         fake.token(t, goodClaims(), "", jwt.SigningMethodRS256),
		"unsigned":          fake.token(t, goodClaims(), fake.kid, jwt.SigningMethodNone),
		"expired":           fake.token(t, expired, fake.kid, jwt.SigningMethodRS256),
		"no expiry":         fake.token(t, noExpiry, fake.kid, jwt.SigningMethodRS256),
		"wrong issuer":      fake.token(t, wrongIssuer, fake.kid, jwt.SigningMethodRS256),
		"another app":       fake.token(t, wrongAudience, fake.kid, jwt.SigningMethodRS256),
		"no subject":        fake.token(t, noSubject, fake.kid, jwt.SigningMethodRS256),
		"unverified email":  fake.token(t, unverifiedEmail, fake.kid, jwt.SigningMethodRS256),
	}

	for name, token := range cases {
		t.Run(name, func(t *testing.T) {
			verifier := newVerifier(fake)
			if _, err := verifier.Verify(context.Background(), token); err == nil {
				t.Fatal("the token was accepted but should not have been")
			}
		})
	}
}

func TestGoogleVerifyIsOffWithoutAClientID(t *testing.T) {
	fake := newFakeGoogle(t)
	verifier := NewGoogleVerifier(nil)
	verifier.certsURL = fake.server.URL

	if verifier.Enabled() {
		t.Fatal("sign-in reports itself configured without a client id")
	}
	// Без идентификатора нашего приложения проверить aud нечем, поэтому даже
	// настоящий токен принимать нельзя.
	if _, err := verifier.Verify(context.Background(),
		fake.token(t, goodClaims(), fake.kid, jwt.SigningMethodRS256)); err == nil {
		t.Fatal("a token was accepted while sign-in is not configured")
	}
}

func TestGoogleVerifyAcceptsAnyOfOurClientIDs(t *testing.T) {
	fake := newFakeGoogle(t)
	// У приложения свой идентификатор на каждой платформе, и токен приходит с
	// тем, на котором человек вошёл.
	verifier := newVerifier(fake, "android-client-id", "our-client-id", "ios-client-id")

	if _, err := verifier.Verify(context.Background(),
		fake.token(t, goodClaims(), fake.kid, jwt.SigningMethodRS256)); err != nil {
		t.Fatalf("verify: %v", err)
	}
}

func TestGoogleVerifierRereadsKeys(t *testing.T) {
	fake := newFakeGoogle(t)
	verifier := newVerifier(fake)

	if _, err := verifier.Verify(context.Background(),
		fake.token(t, goodClaims(), fake.kid, jwt.SigningMethodRS256)); err != nil {
		t.Fatalf("first verify: %v", err)
	}

	// Google сменил ключ. Незнакомый kid должен заставить перечитать список,
	// иначе вход сломался бы до перезапуска сервера.
	fake.kid = "test-key-2"
	if _, err := verifier.Verify(context.Background(),
		fake.token(t, goodClaims(), fake.kid, jwt.SigningMethodRS256)); err != nil {
		t.Fatalf("verify after key rotation: %v", err)
	}
}
