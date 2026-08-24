package http

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// Курсы Национального банка Таджикистана. Приложение ходит за ними через свой
// сервер, а не напрямую: nbt.tj не отдаёт заголовок Access-Control-Allow-Origin,
// поэтому в браузере прямой запрос блокируется и веб-версия остаётся без
// официальных курсов.
//
// Заодно сервер ходит туда один раз на всех, а не с каждого устройства: курсы
// меняются раз в день.
const (
	nationalBankURL     = "https://nbt.tj/ru/kurs/export_xml.php?export=xmlout&date="
	nationalBankTTL     = 6 * time.Hour
	nationalBankTimeout = 20 * time.Second
	nationalBankMaxSize = 4 << 20
)

type ratesCache struct {
	mu        sync.Mutex
	body      []byte
	day       string
	fetchedAt time.Time
}

func (h *Handler) nationalBankRates(w http.ResponseWriter, r *http.Request) {
	body, err := h.rates.get(r.Context(), h.httpClient())
	if err != nil {
		h.log.Error("national bank rates", "error", err)
		writeError(w, http.StatusBadGateway, "exchange rates are unavailable")
		return
	}

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	if _, err := w.Write(body); err != nil {
		h.log.Error("send national bank rates", "error", err)
	}
}

// get отдаёт сохранённый ответ, пока он не устарел. Курс публикуется на дату,
// поэтому кэш сбрасывается и при смене суток.
func (c *ratesCache) get(ctx context.Context, client *http.Client) ([]byte, error) {
	return c.getFrom(ctx, client, nationalBankURL)
}

// getFrom вынесен отдельно, чтобы проверки могли подставить свой адрес вместо
// сайта банка и не ходить наружу.
func (c *ratesCache) getFrom(ctx context.Context, client *http.Client, baseURL string) ([]byte, error) {
	day := time.Now().Format("2006-01-02")

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.body != nil && c.day == day && time.Since(c.fetchedAt) < nationalBankTTL {
		return c.body, nil
	}

	body, err := fetchNationalBank(ctx, client, baseURL, day)
	if err != nil {
		// Вчерашние курсы лучше, чем никаких: банк мог не ответить, а без
		// курсов суммы в чужой валюте посчитаются неверно.
		if c.body != nil {
			return c.body, nil
		}
		return nil, err
	}

	c.body = body
	c.day = day
	c.fetchedAt = time.Now()
	return body, nil
}

func fetchNationalBank(ctx context.Context, client *http.Client, baseURL, day string) ([]byte, error) {
	// Адрес задан в коде целиком, из запроса сюда ничего не попадает.
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+day, nil)
	if err != nil {
		return nil, fmt.Errorf("rates build request: %w", err)
	}

	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("rates request: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("rates: national bank answered %d", response.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, nationalBankMaxSize))
	if err != nil {
		return nil, fmt.Errorf("rates read: %w", err)
	}
	if len(body) == 0 {
		return nil, fmt.Errorf("rates: national bank returned an empty answer")
	}
	return body, nil
}

func (h *Handler) httpClient() *http.Client {
	return &http.Client{Timeout: nationalBankTimeout}
}
