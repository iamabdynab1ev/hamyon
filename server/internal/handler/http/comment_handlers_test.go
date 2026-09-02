package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCommentRoutesNeedAToken(t *testing.T) {
	routes := newTestHandler(t).Routes()

	for _, route := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/comments/unread"},
		{http.MethodGet, "/api/v1/transactions/tx-1/comments"},
		{http.MethodPost, "/api/v1/transactions/tx-1/comments"},
		{http.MethodPost, "/api/v1/transactions/tx-1/comments/read"},
	} {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			response := do(t, routes, route.method, route.path, "", nil)
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("returned %d, want 401", response.Code)
			}
		})
	}
}

func TestSafeTransactionPk(t *testing.T) {
	for _, bad := range []string{"", "   ", strings.Repeat("a", 201)} {
		if _, ok := safeTransactionPk(httptest.NewRecorder(), bad); ok {
			t.Fatalf("key %q was accepted", bad)
		}
	}

	got, ok := safeTransactionPk(httptest.NewRecorder(), "  tx-1  ")
	if !ok || got != "tx-1" {
		t.Fatalf("key became %q, ok=%v", got, ok)
	}
}

// Регистрация теперь открыта всем, и название семьи спрашивать незачем: человек
// заводит себя, а семья создаётся из него одного.
func TestRegisterWithoutAFamilyName(t *testing.T) {
	handler := newTestHandler(t)

	response := do(t, handler.Routes(), http.MethodPost, "/api/v1/auth/register-family",
		`{"login":"501234567","name":"Папа","password":"parol1234"}`, nil)

	// Без базы дальше проверки ввода запрос не пройдёт, но 400 означал бы, что
	// имя семьи всё ещё требуется.
	if response.Code == http.StatusBadRequest {
		t.Fatalf("a family name is still required: %s", response.Body.String())
	}
}

func TestRegisterStillChecksTheRest(t *testing.T) {
	cases := map[string]string{
		"no login":       `{"name":"Папа","password":"parol1234"}`,
		"no name":        `{"login":"501234567","password":"parol1234"}`,
		"short password": `{"login":"501234567","name":"Папа","password":"korotko"}`,
		"long family":    `{"familyName":"` + strings.Repeat("a", 101) + `","login":"501234567","name":"Папа","password":"parol1234"}`,
		// Регистрация с паролем идёт только по номеру: у кого есть почта, тот
		// входит через Google, и вторая запись с паролем ему не нужна.
		"email instead of a phone": `{"login":"papa@example.com","name":"Папа","password":"parol1234"}`,
		"too few digits":           `{"login":"50123456","name":"Папа","password":"parol1234"}`,
		"someone else's country":   `{"login":"79261234567","name":"Папа","password":"parol1234"}`,
	}

	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			response := do(t, newTestHandler(t).Routes(), http.MethodPost,
				"/api/v1/auth/register-family", body, nil)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("returned %d, want 400", response.Code)
			}
		})
	}
}
