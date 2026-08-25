package http

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"hamyon/internal/auth"
)

// limiter считает попытки по ключу «протекающим ведром»: попытка добавляет
// каплю, ведро равномерно опустошается за window. Пока ведро не переполнено,
// запросы проходят без задержки, а перебор упирается в потолок.
//
// Состояние живёт в памяти: сервер один, и переживать перезапуск такой защите
// не нужно — после рестарта перебор всё равно начинается заново.
type limiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	burst   float64
	window  time.Duration
	swept   time.Time
}

type bucket struct {
	level float64
	seen  time.Time
}

func newLimiter(burst int, window time.Duration) *limiter {
	return &limiter{
		buckets: make(map[string]*bucket),
		burst:   float64(burst),
		window:  window,
		swept:   time.Now(),
	}
}

// allow отмечает попытку и говорит, укладывается ли она в лимит.
func (l *limiter) allow(key string) bool {
	now := time.Now()

	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweepLocked(now)

	current, known := l.buckets[key]
	if !known {
		current = &bucket{seen: now}
		l.buckets[key] = current
	}

	drained := now.Sub(current.seen).Seconds() * l.burst / l.window.Seconds()
	current.level -= drained
	if current.level < 0 {
		current.level = 0
	}
	current.seen = now

	if current.level+1 > l.burst {
		return false
	}
	current.level++
	return true
}

// sweepLocked выбрасывает вёдра, которые давно опустели: иначе карта росла бы с
// каждым новым адресом и держала бы память до перезапуска.
func (l *limiter) sweepLocked(now time.Time) {
	const interval = time.Minute
	if now.Sub(l.swept) < interval {
		return
	}
	l.swept = now
	for key, current := range l.buckets {
		if now.Sub(current.seen) > l.window {
			delete(l.buckets, key)
		}
	}
}

func (l *limiter) retryAfter() string {
	return strconv.Itoa(int(l.window.Seconds()))
}

// limitByIP пропускает запрос, если с этого адреса ещё не исчерпан лимит.
func (h *Handler) limitByIP(l *limiter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !l.allow(h.clientIP(r)) {
				h.tooManyRequests(w, l)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (h *Handler) tooManyRequests(w http.ResponseWriter, l *limiter) {
	w.Header().Set("Retry-After", l.retryAfter())
	writeError(w, http.StatusTooManyRequests, "too many attempts, try again later")
}

// clientIP определяет, кому засчитать попытку. За обратным прокси настоящий
// адрес приходит заголовком, но верить заголовку можно только когда прокси
// действительно стоит впереди: иначе любой подставит чужой адрес и обойдёт
// ограничение, а заодно испортит чужой лимит.
func (h *Handler) clientIP(r *http.Request) string {
	if h.cfg.TrustProxyHeaders {
		if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
			first, _, _ := strings.Cut(forwarded, ",")
			if first = strings.TrimSpace(first); first != "" {
				return first
			}
		}
		if real := strings.TrimSpace(r.Header.Get("X-Real-IP")); real != "" {
			return real
		}
	}

	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// limitByUser считает попытки по человеку, а не по адресу: с одного адреса
// работают несколько, а один человек ходит с нескольких устройств. Ставится
// после проверки токена, поэтому личность здесь уже известна.
func (h *Handler) limitByUser(l *limiter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			identity, ok := auth.IdentityFrom(r.Context())
			if !ok {
				// Без личности считать не по чему — значит этот обработчик
				// поставили не туда.
				next.ServeHTTP(w, r)
				return
			}
			if !l.allow(identity.UserID) {
				h.tooManyRequests(w, l)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
