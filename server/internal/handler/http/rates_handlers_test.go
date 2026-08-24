package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRatesEndpointNeedsAToken(t *testing.T) {
	response := do(t, newTestHandler(t).Routes(), http.MethodGet,
		"/api/v1/exchange-rates/national-bank", "", nil)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("returned %d, want 401", response.Code)
	}
}

func TestRatesCacheAsksOncePerDay(t *testing.T) {
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Write([]byte("<ValCurs><CharCode>USD</CharCode></ValCurs>"))
	}))
	defer upstream.Close()

	cache := &ratesCache{}
	client := upstream.Client()

	// Первый запрос идёт к банку, второй должен взять сохранённый ответ:
	// курс меняется раз в день, а устройств в семье несколько.
	first, err := cache.getFrom(context.Background(), client, upstream.URL+"?date=")
	if err != nil {
		t.Fatalf("first call: %v", err)
	}
	second, err := cache.getFrom(context.Background(), client, upstream.URL+"?date=")
	if err != nil {
		t.Fatalf("second call: %v", err)
	}

	if string(first) != string(second) {
		t.Fatal("the cached answer differs from the first one")
	}
	if calls != 1 {
		t.Fatalf("the national bank was asked %d times, want 1", calls)
	}
}

func TestRatesCacheKeepsYesterdayWhenTheBankIsDown(t *testing.T) {
	working := true
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !working {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Write([]byte("<ValCurs><CharCode>USD</CharCode></ValCurs>"))
	}))
	defer upstream.Close()

	cache := &ratesCache{}
	if _, err := cache.getFrom(context.Background(), upstream.Client(), upstream.URL+"?date="); err != nil {
		t.Fatalf("first call: %v", err)
	}

	// Банк перестал отвечать, а кэш просрочен. Без курсов суммы в чужой валюте
	// посчитались бы неверно, поэтому старый ответ лучше пустого.
	working = false
	cache.fetchedAt = time.Now().Add(-2 * nationalBankTTL)

	body, err := cache.getFrom(context.Background(), upstream.Client(), upstream.URL+"?date=")
	if err != nil {
		t.Fatalf("a stale answer was not reused: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("an empty answer was returned")
	}
}

func TestRatesCacheFailsWhenItNeverSucceeded(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer upstream.Close()

	cache := &ratesCache{}
	if _, err := cache.getFrom(context.Background(), upstream.Client(), upstream.URL+"?date="); err == nil {
		t.Fatal("a failure was reported as success")
	}
}

func TestRatesCacheRefusesAnEmptyAnswer(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer upstream.Close()

	cache := &ratesCache{}
	// Пустой ответ разобрать нечем, и сохранять его в кэше на день нельзя.
	if _, err := cache.getFrom(context.Background(), upstream.Client(), upstream.URL+"?date="); err == nil {
		t.Fatal("an empty answer was accepted")
	}
}
