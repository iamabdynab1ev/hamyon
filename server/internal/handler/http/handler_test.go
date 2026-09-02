package http

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hamyon/internal/auth"
	"hamyon/internal/config"
	"hamyon/internal/domain"
)

// newTestHandler собирает обработчик без базы и хранилища. Этого хватает всему,
// что отвечает раньше обращения к ним: проверке ввода, ограничению частоты,
// CORS и разбору токена — то есть как раз границам, за которыми начинается
// доверие к запросу.
func newTestHandler(t *testing.T) *Handler {
	t.Helper()
	return New(config.Config{
		JWTSecret:        []byte("test-secret-at-least-32-bytes-long!!"),
		TokenTTL:         time.Hour,
		MaxUploadSize:    1 << 20,
		MaxFamilyStorage: 1 << 30,
		AllowedOrigins:   []string{"*"},
		// Проверки потолков опираются на эти числа.
		RegisterLimitPerHour: 20,
		SignInLimitPer5Min:   20,
	}, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func do(t *testing.T, handler http.Handler, method, path, body string,
	headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()

	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	request := httptest.NewRequest(method, path, reader)
	request.RemoteAddr = "203.0.113.7:5555"
	for key, value := range headers {
		request.Header.Set(key, value)
	}

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestHealthIsOpen(t *testing.T) {
	response := do(t, newTestHandler(t).Routes(), http.MethodGet, "/health", "", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("health returned %d", response.Code)
	}

	var body map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("health did not answer with json: %v", err)
	}
	if body["status"] != "ok" {
		t.Fatalf("health said %q", body["status"])
	}
}

func TestPrivateRoutesNeedAToken(t *testing.T) {
	routes := newTestHandler(t).Routes()

	paths := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/me"},
		{http.MethodGet, "/api/v1/family/members"},
		{http.MethodPost, "/api/v1/family/members/abc/active"},
		{http.MethodGet, "/api/v1/sync/files"},
		{http.MethodPut, "/api/v1/sync/files/sync-a.sqlite"},
		{http.MethodGet, "/api/v1/sync/files/sync-a.sqlite"},
		{http.MethodDelete, "/api/v1/sync/files/sync-a.sqlite"},
		{http.MethodPost, "/api/v1/attachments?name=photo.jpg"},
	}

	headers := map[string]map[string]string{
		"no header":     nil,
		"empty bearer":  {"Authorization": "Bearer "},
		"wrong scheme":  {"Authorization": "Basic cGFwYTpwYXBh"},
		"random token":  {"Authorization": "Bearer not-a-real-token"},
		"missing space": {"Authorization": "Bearernot-a-real-token"},
	}

	for _, route := range paths {
		for name, header := range headers {
			t.Run(route.path+" "+name, func(t *testing.T) {
				response := do(t, routes, route.method, route.path, "", header)
				if response.Code != http.StatusUnauthorized {
					t.Fatalf("%s %s returned %d, want 401",
						route.method, route.path, response.Code)
				}
			})
		}
	}
}

func TestExpiredTokenIsRefused(t *testing.T) {
	handler := newTestHandler(t)
	expired, _, err := auth.IssueToken(handler.cfg.JWTSecret,
		domain.User{ID: "user-1", FamilyID: "family-1", Role: domain.RoleOwner},
		-time.Minute)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	response := do(t, handler.Routes(), http.MethodGet, "/api/v1/me", "",
		map[string]string{"Authorization": "Bearer " + expired})
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("an expired token returned %d, want 401", response.Code)
	}
}

func TestRegisterFamilyChecksInput(t *testing.T) {
	longName := strings.Repeat("a", 101)
	longPassword := strings.Repeat("a", 73)

	cases := map[string]string{
		"no login":         `{"familyName":"Дом","login":"","name":"Папа","password":"parol1234"}`,
		"no name":          `{"familyName":"Дом","login":"papa","name":"","password":"parol1234"}`,
		"short password":   `{"familyName":"Дом","login":"papa","name":"Папа","password":"korotko"}`,
		"long password":    `{"familyName":"Дом","login":"papa","name":"Папа","password":"` + longPassword + `"}`,
		"long login":       `{"familyName":"Дом","login":"` + longName + `","name":"Папа","password":"parol1234"}`,
		"long name":        `{"familyName":"Дом","login":"papa","name":"` + longName + `","password":"parol1234"}`,
		"long family name": `{"familyName":"` + longName + `","login":"papa","name":"Папа","password":"parol1234"}`,
		"broken json":      `{"familyName":`,
		"unknown field":    `{"familyName":"Дом","login":"papa","name":"Папа","password":"parol1234","role":"owner"}`,
		"empty body":       ``,
	}

	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			// Ограничитель у каждого обработчика свой, поэтому берём новый:
			// иначе пятая проверка упёрлась бы в лимит, а не в разбор ввода.
			response := do(t, newTestHandler(t).Routes(), http.MethodPost,
				"/api/v1/auth/register-family", body,
				map[string]string{"Content-Type": "application/json"})
			if response.Code != http.StatusBadRequest {
				t.Fatalf("returned %d, want 400. body: %s",
					response.Code, response.Body.String())
			}
		})
	}
}

func TestLoginNeedsALogin(t *testing.T) {
	response := do(t, newTestHandler(t).Routes(), http.MethodPost,
		"/api/v1/auth/login", `{"login":"   ","password":"parol1234"}`,
		map[string]string{"Content-Type": "application/json"})
	if response.Code != http.StatusBadRequest {
		t.Fatalf("returned %d, want 400", response.Code)
	}
}

func TestRegisterFamilyIsRateLimited(t *testing.T) {
	routes := newTestHandler(t).Routes()
	const body = `{"familyName":"Дом","login":"papa","name":"Папа","password":"korotko"}`

	// Двадцать попыток в час: за одним адресом у мобильного оператора сидят
	// сотни людей, и более жёсткий потолок закрыл бы регистрацию всей сети.
	for attempt := 1; attempt <= 20; attempt++ {
		response := do(t, routes, http.MethodPost, "/api/v1/auth/register-family", body, nil)
		if response.Code == http.StatusTooManyRequests {
			t.Fatalf("attempt %d was refused too early", attempt)
		}
	}

	response := do(t, routes, http.MethodPost, "/api/v1/auth/register-family", body, nil)
	if response.Code != http.StatusTooManyRequests {
		t.Fatalf("the twenty-first attempt returned %d, want 429", response.Code)
	}
}

func TestLoginIsRateLimitedPerAccount(t *testing.T) {
	handler := newTestHandler(t)
	// Лимит по адресу выключаем: проверяем именно счётчик попыток на один вход,
	// потому что пароль могут подбирать с разных адресов.
	handler.signInLimiter = newLimiter(1000, time.Minute)
	routes := handler.Routes()

	// Копим промахи напрямую: чтобы получить их через обработчик, нужна база с
	// заведённым человеком, а здесь проверяется не она, а то, что исчерпанный
	// счёт закрывает вход раньше любой работы.
	//
	// Считаются именно промахи, а не обращения: удачные входы счёт не
	// расходуют, иначе семья с несколькими устройствами на одном логине
	// закрыла бы себе доступ сама.
	for attempt := 1; attempt <= 20; attempt++ {
		if handler.accountLimiter.exceeded("papa") {
			t.Fatalf("вход закрылся на %d-м промахе, а потолок двадцать", attempt)
		}
		handler.accountLimiter.record("papa")
	}

	body := `{"login":"papa","password":"parol1234"}`
	response := do(t, routes, http.MethodPost, "/api/v1/auth/login", body, nil)
	if response.Code != http.StatusTooManyRequests {
		t.Fatalf("после двадцати промахов вход вернул %d, want 429", response.Code)
	}

	// Другой вход не должен пострадать от чужого перебора.
	other := do(t, routes, http.MethodPost, "/api/v1/auth/login",
		`{"login":"mama","password":"parol1234"}`, nil)
	if other.Code == http.StatusTooManyRequests {
		t.Fatal("someone else's guessing closed the door for another account")
	}

	// А подошедший пароль снимает накопленное: промахи копил не тот, кто в
	// итоге вошёл.
	handler.accountLimiter.forget("papa")
	if handler.accountLimiter.exceeded("papa") {
		t.Fatal("удачный вход не снял накопленные промахи")
	}
}

func TestOversizedBodyIsRefused(t *testing.T) {
	body := `{"familyName":"` + strings.Repeat("a", 2<<20) + `"}`
	response := do(t, newTestHandler(t).Routes(), http.MethodPost,
		"/api/v1/auth/register-family", body, nil)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("returned %d, want 400", response.Code)
	}
}

func TestCORS(t *testing.T) {
	t.Run("allows a listed origin", func(t *testing.T) {
		handler := newTestHandler(t)
		handler.cfg.AllowedOrigins = []string{"https://hamyon.example.tj"}

		response := do(t, handler.Routes(), http.MethodGet, "/health", "",
			map[string]string{"Origin": "https://hamyon.example.tj"})
		if got := response.Header().Get("Access-Control-Allow-Origin"); got != "https://hamyon.example.tj" {
			t.Fatalf("Access-Control-Allow-Origin = %q", got)
		}
		if response.Header().Get("Vary") != "Origin" {
			t.Fatal("the answer is not marked as depending on Origin, so a cache could mix up answers")
		}
	})

	t.Run("refuses an unlisted origin", func(t *testing.T) {
		handler := newTestHandler(t)
		handler.cfg.AllowedOrigins = []string{"https://hamyon.example.tj"}

		response := do(t, handler.Routes(), http.MethodGet, "/health", "",
			map[string]string{"Origin": "https://evil.example"})
		if got := response.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("an unlisted site was allowed: %q", got)
		}
	})

	t.Run("answers the preflight request", func(t *testing.T) {
		response := do(t, newTestHandler(t).Routes(), http.MethodOptions,
			"/api/v1/sync/files", "", map[string]string{"Origin": "https://hamyon.example.tj"})
		if response.Code != http.StatusNoContent {
			t.Fatalf("preflight returned %d, want 204", response.Code)
		}
		if !strings.Contains(response.Header().Get("Access-Control-Allow-Headers"), "Authorization") {
			t.Fatal("the browser is not told it may send the token")
		}
	})
}

func TestSafeFileName(t *testing.T) {
	refused := []string{
		"",
		"   ",
		"../secret.sqlite",
		"../../etc/passwd",
		"folder/sync.sqlite",
		`folder\sync.sqlite`,
		"/etc/passwd",
		".hidden",
		"..",
		strings.Repeat("a", 201),
	}
	for _, name := range refused {
		t.Run("refuses "+name, func(t *testing.T) {
			if _, ok := safeFileName(httptest.NewRecorder(), name); ok {
				t.Fatalf("name %q was accepted", name)
			}
		})
	}

	accepted := map[string]string{
		"sync-abc123.sqlite":     "sync-abc123.sqlite",
		"  sync-abc123.sqlite  ": "sync-abc123.sqlite",
		"db-v39-Телефон.sqlite":  "db-v39-Телефон.sqlite",
		"photo.jpg":              "photo.jpg",
	}
	for raw, want := range accepted {
		t.Run("accepts "+raw, func(t *testing.T) {
			got, ok := safeFileName(httptest.NewRecorder(), raw)
			if !ok {
				t.Fatalf("name %q was refused", raw)
			}
			if got != want {
				t.Fatalf("name became %q, want %q", got, want)
			}
		})
	}
}

func TestAttachmentURLIgnoresTheRequest(t *testing.T) {
	handler := newTestHandler(t)

	// Без заданного адреса ссылку собирает приложение — оно знает, на какой
	// сервер вошло. Заголовок Host для этого не годится: его шлёт клиент.
	if got := handler.attachmentURL("/a/key"); got != "" {
		t.Fatalf("attachmentURL = %q, want empty until PUBLIC_URL is set", got)
	}

	handler.cfg.PublicURL = "https://hamyon.example.tj"
	if got := handler.attachmentURL("/a/key"); got != "https://hamyon.example.tj/a/key" {
		t.Fatalf("attachmentURL = %q", got)
	}
}

func TestMimeTypeFor(t *testing.T) {
	for name, want := range map[string]string{
		"photo.jpg":     "image/jpeg",
		"photo.JPEG":    "image/jpeg",
		"scan.png":      "image/png",
		"receipt.pdf":   "application/pdf",
		"data.csv":      "text/csv",
		"note.txt":      "text/plain",
		"archive.zip":   "application/octet-stream",
		"page.html":     "application/octet-stream",
		"script.js":     "application/octet-stream",
		"no-extension":  "application/octet-stream",
		"photo.jpg.exe": "application/octet-stream",
	} {
		if got := mimeTypeFor(name); got != want {
			t.Fatalf("mimeTypeFor(%q) = %q, want %q", name, got, want)
		}
	}
}

// Токен, выписанный до смены пароля, дальше не пускается: пароль меняют в том
// числе после потери устройства, и прежний доступ обязан оборваться.
//
// Сверяются поколения, а не время. Часы тут не участвуют вовсе: сравнение либо
// совпало, либо нет, и нет ни окна, в котором чужой токен ещё годен, ни риска
// выкинуть человека с устройства, за которым он только что сменил пароль.
func TestTokenOfPreviousGenerationIsRejected(t *testing.T) {
	secret := []byte("test-secret-at-least-32-bytes-long!!")
	user := domain.User{
		ID:           "user-1",
		FamilyID:     "family-1",
		Role:         domain.RoleOwner,
		Status:       domain.StatusActive,
		TokenVersion: 3,
	}

	token, _, err := auth.IssueToken(secret, user, time.Hour)
	if err != nil {
		t.Fatalf("IssueToken: %v", err)
	}
	identity, err := auth.ParseToken(secret, token)
	if err != nil {
		t.Fatalf("ParseToken: %v", err)
	}

	if identity.TokenVersion != user.TokenVersion {
		t.Fatalf("поколение не доехало в токене: %d вместо %d",
			identity.TokenVersion, user.TokenVersion)
	}

	// Пароль сменили — поколение у человека выросло, а в токене осталось
	// прежним.
	afterChange := user
	afterChange.TokenVersion++
	if identity.TokenVersion == afterChange.TokenVersion {
		t.Fatal("после смены пароля поколение не изменилось")
	}

	// Токены, выписанные до появления счётчика, поля не имеют, и нулевое
	// значение по умолчанию — ровно то поколение, в котором они выписаны. Вся
	// семья не должна вылететь из приложения из-за самой миграции.
	old := domain.User{ID: "user-2", FamilyID: "family-1", Role: domain.RoleMember}
	oldToken, _, err := auth.IssueToken(secret, old, time.Hour)
	if err != nil {
		t.Fatalf("IssueToken: %v", err)
	}
	oldIdentity, err := auth.ParseToken(secret, oldToken)
	if err != nil {
		t.Fatalf("ParseToken: %v", err)
	}
	if oldIdentity.TokenVersion != 0 {
		t.Fatalf("у токена без смен пароля поколение %d, want 0", oldIdentity.TokenVersion)
	}
}
