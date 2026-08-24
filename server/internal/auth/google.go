package auth

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Проверка входа через Google.
//
// Приложение получает от Google подписанный токен и присылает его сюда. Верить
// содержимому токена можно только после того, как проверены три вещи:
//
//  1. подпись — ключом Google, а не чьим-то ещё;
//  2. aud — токен выписан именно нашему приложению. Без этой проверки подошёл
//     бы токен, выданный любому другому приложению, и войти можно было бы под
//     любым человеком;
//  3. iss — токен выдал Google.
//
// Только после этого sub считается тем, кто пришёл.
const (
	googleCertsURL = "https://www.googleapis.com/oauth2/v3/certs"
	googleCertsTTL = time.Hour
	googleTimeout  = 15 * time.Second
)

var googleIssuers = map[string]bool{
	"accounts.google.com":         true,
	"https://accounts.google.com": true,
}

// GoogleIdentity — то, что Google сообщает о человеке.
type GoogleIdentity struct {
	Subject string
	Email   string
	Name    string
}

type googleClaims struct {
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
	jwt.RegisteredClaims
}

// GoogleVerifier держит открытые ключи Google. Ключи меняются, поэтому они
// перечитываются по времени и сразу же, если встретился незнакомый ключ.
type GoogleVerifier struct {
	audiences []string
	client    *http.Client
	certsURL  string

	mu        sync.Mutex
	keys      map[string]*rsa.PublicKey
	fetchedAt time.Time
}

func NewGoogleVerifier(audiences []string) *GoogleVerifier {
	return &GoogleVerifier{
		audiences: audiences,
		client:    &http.Client{Timeout: googleTimeout},
		certsURL:  googleCertsURL,
		keys:      map[string]*rsa.PublicKey{},
	}
}

// Enabled говорит, настроен ли вход через Google. Без идентификатора нашего
// приложения проверить aud нечем, поэтому вход просто не работает.
func (v *GoogleVerifier) Enabled() bool { return len(v.audiences) > 0 }

func (v *GoogleVerifier) Verify(ctx context.Context, idToken string) (GoogleIdentity, error) {
	if !v.Enabled() {
		return GoogleIdentity{}, fmt.Errorf("auth google: sign-in is not configured")
	}

	claims := &googleClaims{}
	parsed, err := jwt.ParseWithClaims(idToken, claims, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		if kid == "" {
			return nil, fmt.Errorf("token has no key id")
		}
		return v.key(ctx, kid)
	},
		jwt.WithValidMethods([]string{jwt.SigningMethodRS256.Alg()}),
		jwt.WithExpirationRequired(),
	)
	if err != nil || !parsed.Valid {
		return GoogleIdentity{}, fmt.Errorf("auth google: token is not valid")
	}

	if !googleIssuers[claims.Issuer] {
		return GoogleIdentity{}, fmt.Errorf("auth google: unexpected issuer %q", claims.Issuer)
	}
	if !v.audienceAllowed(claims.Audience) {
		// Токен настоящий, но выписан не нам. Приняв его, мы пустили бы к себе
		// по токену от чужого приложения.
		return GoogleIdentity{}, fmt.Errorf("auth google: token was issued for another application")
	}
	if claims.Subject == "" {
		return GoogleIdentity{}, fmt.Errorf("auth google: token has no subject")
	}
	// По непроверенной почте нельзя связывать записи: иначе чужую учётную
	// запись можно было бы забрать, зарегистрировав такую же почту.
	if claims.Email != "" && !claims.EmailVerified {
		return GoogleIdentity{}, fmt.Errorf("auth google: email is not verified")
	}

	return GoogleIdentity{
		Subject: claims.Subject,
		Email:   claims.Email,
		Name:    claims.Name,
	}, nil
}

func (v *GoogleVerifier) audienceAllowed(audience jwt.ClaimStrings) bool {
	for _, got := range audience {
		for _, allowed := range v.audiences {
			if got == allowed {
				return true
			}
		}
	}
	return false
}

func (v *GoogleVerifier) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	v.mu.Lock()
	key, known := v.keys[kid]
	fresh := time.Since(v.fetchedAt) < googleCertsTTL
	v.mu.Unlock()

	if known && fresh {
		return key, nil
	}

	// Незнакомый ключ означает, что Google их сменил — перечитываем.
	if err := v.refresh(ctx); err != nil {
		if known {
			return key, nil
		}
		return nil, err
	}

	v.mu.Lock()
	defer v.mu.Unlock()
	if key, known := v.keys[kid]; known {
		return key, nil
	}
	return nil, fmt.Errorf("auth google: unknown key id %q", kid)
}

func (v *GoogleVerifier) refresh(ctx context.Context) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, v.certsURL, nil)
	if err != nil {
		return fmt.Errorf("auth google build certs request: %w", err)
	}

	response, err := v.client.Do(request)
	if err != nil {
		return fmt.Errorf("auth google certs request: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("auth google certs: google answered %d", response.StatusCode)
	}

	var document struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(response.Body).Decode(&document); err != nil {
		return fmt.Errorf("auth google certs decode: %w", err)
	}

	keys := make(map[string]*rsa.PublicKey, len(document.Keys))
	for _, entry := range document.Keys {
		if entry.Kty != "RSA" || entry.Kid == "" {
			continue
		}
		key, err := rsaKeyFromJWK(entry.N, entry.E)
		if err != nil {
			continue
		}
		keys[entry.Kid] = key
	}
	if len(keys) == 0 {
		return fmt.Errorf("auth google certs: no usable keys")
	}

	v.mu.Lock()
	v.keys = keys
	v.fetchedAt = time.Now()
	v.mu.Unlock()
	return nil
}

// rsaKeyFromJWK собирает открытый ключ из чисел, как их публикует Google:
// модуль и экспонента лежат числами в base64url без выравнивания.
func rsaKeyFromJWK(modulus, exponent string) (*rsa.PublicKey, error) {
	rawModulus, err := base64.RawURLEncoding.DecodeString(modulus)
	if err != nil {
		return nil, fmt.Errorf("auth google jwk modulus: %w", err)
	}
	rawExponent, err := base64.RawURLEncoding.DecodeString(exponent)
	if err != nil {
		return nil, fmt.Errorf("auth google jwk exponent: %w", err)
	}
	if len(rawModulus) == 0 || len(rawExponent) == 0 {
		return nil, fmt.Errorf("auth google jwk: empty key")
	}

	return &rsa.PublicKey{
		N: new(big.Int).SetBytes(rawModulus),
		E: int(new(big.Int).SetBytes(rawExponent).Int64()),
	}, nil
}
