package http

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"hamyon/internal/auth"
)

func TestLimiterStopsAtTheBurst(t *testing.T) {
	limit := newLimiter(3, time.Minute)

	for attempt := 1; attempt <= 3; attempt++ {
		if !limit.allow("papa") {
			t.Fatalf("attempt %d was refused while still inside the limit", attempt)
		}
	}
	if limit.allow("papa") {
		t.Fatal("the fourth attempt passed, so the limit does nothing")
	}
}

func TestLimiterKeepsKeysApart(t *testing.T) {
	limit := newLimiter(1, time.Minute)

	if !limit.allow("papa") {
		t.Fatal("first key was refused")
	}
	if limit.allow("papa") {
		t.Fatal("first key passed twice")
	}
	// Перебор с одного адреса не должен закрывать вход остальным.
	if !limit.allow("mama") {
		t.Fatal("a different key was refused because of someone else")
	}
}

func TestLimiterRefillsOverTime(t *testing.T) {
	// Окно в 100 мс: за него ведро на 2 попытки опустошается целиком.
	limit := newLimiter(2, 100*time.Millisecond)

	if !limit.allow("papa") || !limit.allow("papa") {
		t.Fatal("attempts inside the limit were refused")
	}
	if limit.allow("papa") {
		t.Fatal("the limit was not reached")
	}

	time.Sleep(120 * time.Millisecond)

	if !limit.allow("papa") {
		t.Fatal("the bucket did not drain after the window passed")
	}
}

func TestLimiterForgetsIdleKeys(t *testing.T) {
	limit := newLimiter(1, 10*time.Millisecond)
	limit.allow("papa")

	// Уборка идёт не чаще раза в минуту, поэтому сдвигаем её время назад:
	// иначе карта росла бы с каждым новым адресом до перезапуска.
	limit.swept = time.Now().Add(-2 * time.Minute)
	time.Sleep(20 * time.Millisecond)
	limit.allow("mama")

	limit.mu.Lock()
	_, stillThere := limit.buckets["papa"]
	limit.mu.Unlock()

	if stillThere {
		t.Fatal("an idle key was kept in memory")
	}
}

func TestLimitByIPAnswersWithRetryAfter(t *testing.T) {
	handler := newTestHandler(t)
	handler.signInLimiter = newLimiter(1, time.Minute)

	protected := handler.limitByIP(handler.signInLimiter)(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))

	call := func() *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
		request.RemoteAddr = "203.0.113.7:5555"
		recorder := httptest.NewRecorder()
		protected.ServeHTTP(recorder, request)
		return recorder
	}

	if got := call().Code; got != http.StatusOK {
		t.Fatalf("first call returned %d, want 200", got)
	}

	second := call()
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("second call returned %d, want 429", second.Code)
	}
	if second.Header().Get("Retry-After") == "" {
		t.Fatal("the refusal does not say when to try again")
	}
}

func TestClientIPIgnoresHeadersWithoutAProxy(t *testing.T) {
	handler := newTestHandler(t)

	request := httptest.NewRequest(http.MethodGet, "/health", nil)
	request.RemoteAddr = "203.0.113.7:5555"
	request.Header.Set("X-Forwarded-For", "198.51.100.1")
	request.Header.Set("X-Real-IP", "198.51.100.2")

	// Без прокси заголовок ставит сам клиент: поверив ему, мы дали бы менять
	// адрес на каждой попытке и обходить ограничение.
	if got := handler.clientIP(request); got != "203.0.113.7" {
		t.Fatalf("clientIP = %q, want the real connection address", got)
	}
}

func TestClientIPUsesHeadersBehindAProxy(t *testing.T) {
	handler := newTestHandler(t)
	handler.cfg.TrustProxyHeaders = true

	cases := map[string]struct {
		forwarded string
		realIP    string
		want      string
	}{
		"single address": {"198.51.100.1", "", "198.51.100.1"},
		"chain":          {"198.51.100.1, 70.41.3.18", "", "198.51.100.1"},
		"spaces":         {"  198.51.100.1  ", "", "198.51.100.1"},
		"real ip only":   {"", "198.51.100.2", "198.51.100.2"},
		"empty headers":  {"", "", "203.0.113.7"},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/health", nil)
			request.RemoteAddr = "203.0.113.7:5555"
			if test.forwarded != "" {
				request.Header.Set("X-Forwarded-For", test.forwarded)
			}
			if test.realIP != "" {
				request.Header.Set("X-Real-IP", test.realIP)
			}
			if got := handler.clientIP(request); got != test.want {
				t.Fatalf("clientIP = %q, want %q", got, test.want)
			}
		})
	}
}

func TestLimitByUserCountsPerPerson(t *testing.T) {
	handler := newTestHandler(t)
	limit := newLimiter(2, time.Minute)

	protected := handler.limitByUser(limit)(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))

	call := func(userID string) int {
		request := httptest.NewRequest(http.MethodGet, "/api/v1/sync/files", nil)
		request.RemoteAddr = "203.0.113.7:5555"
		request = request.WithContext(
			auth.WithIdentity(request.Context(), auth.Identity{UserID: userID}))
		recorder := httptest.NewRecorder()
		protected.ServeHTTP(recorder, request)
		return recorder.Code
	}

	if call("papa") != http.StatusOK || call("papa") != http.StatusOK {
		t.Fatal("requests inside the limit were refused")
	}
	if code := call("papa"); code != http.StatusTooManyRequests {
		t.Fatalf("the third request returned %d, want 429", code)
	}

	// Считаем по человеку: один исчерпал свой потолок, другой работает дальше,
	// даже если сидит за тем же адресом.
	if code := call("mama"); code != http.StatusOK {
		t.Fatalf("another person was refused because of someone else: %d", code)
	}
}

func TestLimitByUserPassesWhenIdentityIsMissing(t *testing.T) {
	handler := newTestHandler(t)
	limit := newLimiter(1, time.Minute)

	reached := false
	protected := handler.limitByUser(limit)(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reached = true
		}))

	// Без личности считать не по чему. Молча отклонять такие запросы нельзя:
	// это означало бы, что обработчик поставили не туда, и искать причину
	// пришлось бы долго.
	request := httptest.NewRequest(http.MethodGet, "/health", nil)
	protected.ServeHTTP(httptest.NewRecorder(), request)
	if !reached {
		t.Fatal("a request without an identity was dropped")
	}
}

// У входа по паролю считаются только промахи, а удачный вход обнуляет счёт.
// Иначе семья, где на одном логине несколько устройств, исчерпала бы лимит
// собственными нормальными входами и закрыла бы себе доступ.
func TestOnlyFailedAttemptsCount(t *testing.T) {
	limit := newLimiter(3, time.Minute)

	// Сколько угодно проверок без записи промаха ничего не расходуют.
	for i := 0; i < 10; i++ {
		if limit.exceeded("mama") {
			t.Fatalf("проверка %d исчерпала лимит, хотя промахов не было", i+1)
		}
	}

	// Три промаха подряд — потолок.
	limit.record("mama")
	limit.record("mama")
	if limit.exceeded("mama") {
		t.Fatal("лимит исчерпан после двух промахов из трёх")
	}
	limit.record("mama")
	if !limit.exceeded("mama") {
		t.Fatal("три промаха не исчерпали лимит из трёх")
	}

	// Счёт у каждого входа свой: перебор к одному не должен закрывать другой.
	if limit.exceeded("papa") {
		t.Fatal("промахи по чужому логину закрыли вход этому")
	}

	// Подошедший пароль снимает накопленное: промахи были не его.
	limit.forget("mama")
	if limit.exceeded("mama") {
		t.Fatal("удачный вход не обнулил счёт промахов")
	}
}
