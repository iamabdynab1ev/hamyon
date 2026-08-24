package http

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestGoogleSignInIsOffWithoutAClientID(t *testing.T) {
	handler := newTestHandler(t)

	// Пока идентификатор приложения не задан, проверить токен нечем, и вход
	// должен честно сказать «не настроено», а не пускать.
	response := do(t, handler.Routes(), http.MethodPost, "/api/v1/auth/google",
		`{"idToken":"anything"}`, nil)
	if response.Code != http.StatusNotImplemented {
		t.Fatalf("returned %d, want 501", response.Code)
	}
}

func TestCapabilitiesTellTheApp(t *testing.T) {
	handler := newTestHandler(t)

	response := do(t, handler.Routes(), http.MethodGet, "/api/v1/capabilities", "", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("returned %d", response.Code)
	}

	var body map[string]bool
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("not json: %v", err)
	}
	// Приложение по этому ответу решает, показывать ли кнопку Google.
	if body["googleSignIn"] {
		t.Fatal("the server claims google sign-in works without a client id")
	}

	handler.cfg.GoogleClientIDs = []string{"our-client-id"}
	configured := New(handler.cfg, nil, nil, handler.log)
	response = do(t, configured.Routes(), http.MethodGet, "/api/v1/capabilities", "", nil)
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("not json: %v", err)
	}
	if !body["googleSignIn"] {
		t.Fatal("the button stays hidden even with a client id set")
	}
}

func TestGoogleSignInChecksInput(t *testing.T) {
	handler := newTestHandler(t)
	handler.cfg.GoogleClientIDs = []string{"our-client-id"}
	routes := New(handler.cfg, nil, nil, handler.log).Routes()

	for name, body := range map[string]string{
		"no token":    `{}`,
		"empty token": `{"idToken":"   "}`,
	} {
		t.Run(name, func(t *testing.T) {
			response := do(t, routes, http.MethodPost, "/api/v1/auth/google", body, nil)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("returned %d, want 400", response.Code)
			}
		})
	}

	// Мусор вместо токена — отказ, и без подробностей: они помогали бы подбирать.
	response := do(t, routes, http.MethodPost, "/api/v1/auth/google",
		`{"idToken":"not-a-real-token"}`, nil)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("returned %d, want 401", response.Code)
	}
	if body := response.Body.String(); len(body) > 100 {
		t.Fatalf("the refusal says too much: %s", body)
	}
}
