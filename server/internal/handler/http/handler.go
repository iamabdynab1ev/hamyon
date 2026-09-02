package http

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"hamyon/internal/auth"
	"hamyon/internal/config"
	"hamyon/internal/domain"
	"hamyon/internal/repository"
	"hamyon/internal/storage"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type Handler struct {
	cfg   config.Config
	repo  *repository.Repository
	store *storage.Store
	log   *slog.Logger

	// Вход и присоединение к семье открыты всем, поэтому у них свой потолок
	// попыток. Заведение семьи ограничено жёстче: оно создаёт записи в базе и
	// считает пароль, а честному человеку хватает одной попытки.
	signInLimiter   *limiter
	accountLimiter  *limiter
	registerLimiter *limiter

	// Вошедшему тоже нужен потолок: токен есть, а значит доступны запросы,
	// которые пишут в базу и на диск. Считаем по человеку, а не по адресу —
	// с одного адреса могут работать несколько.
	userLimiter *limiter
	// Выкладка файлов дороже всего остального: каждая пишет на диск.
	uploadLimiter *limiter

	// Вложение по короткой ссылке отдаётся без токена — значит и лимит у него
	// по адресу. Потолок высокий: заметка с несколькими фотографиями открывает
	// их разом, и обычное чтение упираться в него не должно.
	downloadLimiter *limiter

	rates  *ratesCaches
	google *auth.GoogleVerifier
}

func New(cfg config.Config, repo *repository.Repository, store *storage.Store, log *slog.Logger) *Handler {
	return &Handler{
		cfg:            cfg,
		repo:           repo,
		store:          store,
		log:            log,
		signInLimiter:  newLimiter(20, 5*time.Minute),
		accountLimiter: newLimiter(20, 15*time.Minute),
		// Потолок берётся из настройки: на рабочем сервере он строгий, а у
		// разработчика поднимается — иначе набор проверок, заводящий по
		// нескольку семей за прогон, упирался бы в защиту после третьего
		// прогона подряд и падал бы не по делу.
		registerLimiter: newLimiter(cfg.RegisterLimitPerHour, time.Hour),
		// Обмен изменениями делает несколько запросов за раз и повторяется
		// часто, поэтому потолок высокий: он ловит поток, а не работу.
		userLimiter:     newLimiter(300, time.Minute),
		uploadLimiter:   newLimiter(60, time.Minute),
		downloadLimiter: newLimiter(240, time.Minute),
		rates:           &ratesCaches{},
		google:          auth.NewGoogleVerifier(cfg.GoogleClientIDs),
	}
}

func (h *Handler) Routes() http.Handler {
	router := chi.NewRouter()
	// RealIP намеренно не используем: он переписывает адрес клиента из
	// заголовка всегда, а доверять заголовку можно только за прокси. Разбором
	// занимается clientIP, который смотрит на настройку.
	router.Use(middleware.RequestID, middleware.Recoverer)
	router.Use(h.logRequests)
	router.Use(h.cors)

	router.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// Приложение спрашивает, что этот сервер умеет: показывать ли кнопку входа
	// через Google, зависит от того, настроен ли он здесь.
	router.Get("/api/v1/capabilities", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"googleSignIn": h.google.Enabled(),
		})
	})

	// Короткий путь: эта ссылка сохраняется в заметке операции и открывается
	// без авторизации, поэтому она живёт вне /api/v1. Раз токена здесь нет,
	// единственный, кого можно посчитать, — адрес: иначе по одной утёкшей
	// ссылке можно было бы бесконечно дёргать базу и диск.
	router.With(h.limitByIP(h.downloadLimiter)).Get("/a/{key}", h.downloadAttachment)

	router.Route("/api/v1", func(api chi.Router) {
		api.With(h.limitByIP(h.registerLimiter)).
			Post("/auth/register-family", h.registerFamily)
		api.With(h.limitByIP(h.signInLimiter)).
			Post("/auth/join-family", h.joinFamily)
		// Вход работника по коду дела: ни логина, ни пароля он не придумывает.
		// Считаем его как вход, а не как регистрацию: кода дела не существует,
		// пока руководитель не открыл дело, и перебирать по этой двери можно
		// только чужие коды — от этого и защищает счётчик попыток.
		api.With(h.limitByIP(h.signInLimiter)).
			Post("/auth/enter-by-code", h.enterByCode)
		api.With(h.limitByIP(h.signInLimiter)).
			Post("/auth/login", h.login)
		api.With(h.limitByIP(h.signInLimiter)).
			Post("/auth/google", h.googleSignIn)
		api.With(h.limitByIP(h.signInLimiter)).
			Post("/auth/recover", h.recoverAccess)

		api.Group(func(private chi.Router) {
			private.Use(h.authenticate)
			private.Use(h.limitByUser(h.userLimiter))

			private.Get("/me", h.me)
			private.Get("/family/members", h.members)
			private.Post("/family/link", h.linkFamily)
			private.Get("/family/requests", h.pendingMembers)
			private.Post("/family/requests/{userID}/approve", h.approveMember)
			private.Post("/family/requests/{userID}/reject", h.rejectMember)
			private.Post("/family/members/{userID}/active", h.setMemberActive)
			private.Delete("/family/members/{userID}", h.removeMember)
			// Перевод работника на другое дело: живой человек меняет дела чаще,
			// чем заводит новую учётную запись.
			private.Post("/family/members/{userID}/account", h.setMemberAccount)

			private.With(h.limitByUser(h.uploadLimiter)).
				Post("/attachments", h.uploadAttachment)
			private.Get("/attachments", h.attachments)
			private.Delete("/attachments/{key}", h.deleteAttachment)

			// Счета бизнесов. У каждого свой код приглашения: работник вводит
			// его при регистрации и оказывается закреплён за этим делом.
			private.Get("/accounts", h.accounts)
			private.Post("/accounts", h.createAccount)
			private.Post("/accounts/{accountID}/name", h.renameAccount)
			private.Post("/accounts/{accountID}/code", h.replaceAccountCode)
			private.Delete("/accounts/{accountID}", h.deleteAccount)

			private.Post("/me/password", h.changePassword)
			private.Post("/family/members/{userID}/password", h.setMemberPassword)

			private.Get("/exchange-rates/national-bank", h.nationalBankRates)
			private.Get("/exchange-rates/world", h.worldRates)

			private.Get("/comments/unread", h.unreadComments)
			private.Put("/comments/{commentID}", h.editComment)
			private.Delete("/comments/{commentID}", h.deleteComment)
			private.Get("/transactions/{transactionPk}/comments", h.comments)
			private.Post("/transactions/{transactionPk}/comments", h.addComment)
			private.Post("/transactions/{transactionPk}/comments/read", h.markCommentsRead)

			private.Get("/sync/files", h.listSyncFiles)
			private.With(h.limitByUser(h.uploadLimiter)).
				Put("/sync/files/{name}", h.uploadSyncFile)
			private.Get("/sync/files/{name}", h.downloadSyncFile)
			private.Delete("/sync/files/{name}", h.deleteSyncFile)
		})
	})

	return router
}

func (h *Handler) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if allowed := h.allowedOrigin(origin); allowed != "" {
			w.Header().Set("Access-Control-Allow-Origin", allowed)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Max-Age", "86400")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) allowedOrigin(origin string) string {
	if origin == "" {
		return ""
	}
	for _, allowed := range h.cfg.AllowedOrigins {
		allowed = strings.TrimSpace(allowed)
		if allowed == "*" {
			return origin
		}
		if allowed == origin {
			return origin
		}
	}
	return ""
}

// authenticate проверяет токен и кладёт в контекст, кто именно пришёл. Всё, что
// ниже, работает только внутри семьи из токена, поэтому идентификатор семьи
// никогда не берётся из тела запроса.
func (h *Handler) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		token, found := strings.CutPrefix(header, "Bearer ")
		if !found || strings.TrimSpace(token) == "" {
			writeError(w, http.StatusUnauthorized, "missing bearer token")
			return
		}

		identity, err := auth.ParseToken(h.cfg.JWTSecret, strings.TrimSpace(token))
		if err != nil {
			writeError(w, http.StatusUnauthorized, "invalid or expired token")
			return
		}

		user, err := h.repo.UserByID(r.Context(), identity.UserID)
		if err != nil || !user.IsActive() {
			writeError(w, http.StatusUnauthorized, "account is not active")
			return
		}

		// Токен живёт месяц, а пароль меняют в том числе потому, что до
		// устройства кто-то добрался. Всё, что выписано раньше последней смены
		// пароля, дальше не пускаем: иначе вошедший до этого продолжал бы
		// работать ещё несколько недель.
		//
		// Смена пароля увеличивает поколение токенов, поэтому несовпадение
		// значит одно: пароль с тех пор меняли, а этот токен выписан раньше.
		// Пароль меняют в том числе потому, что до устройства кто-то добрался,
		// и такой доступ обязан оборваться сразу, а не через месяц.
		if identity.TokenVersion != user.TokenVersion {
			writeError(w, http.StatusUnauthorized, "password changed, sign in again")
			return
		}

		// Роль и семью берём из базы, а не из токена: токен живёт месяц, и за
		// это время участника могли перевести или исключить. Токен отвечает
		// только за то, кто пришёл.
		identity.FamilyID = user.FamilyID
		identity.Role = user.Role

		next.ServeHTTP(w, r.WithContext(auth.WithIdentity(r.Context(), identity)))
	})
}

// logRequests пишет по строке на запрос: метод, путь, код и сколько заняло.
// Тела и заголовки не трогаем — в них пароли и токены.
func (h *Handler) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		wrapped := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

		next.ServeHTTP(wrapped, r)

		h.log.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", wrapped.Status(),
			"bytes", wrapped.BytesWritten(),
			"ms", time.Since(started).Milliseconds(),
			"ip", h.clientIP(r),
			"requestId", middleware.GetReqID(r.Context()),
		)
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if payload != nil {
		_ = json.NewEncoder(w).Encode(payload)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func (h *Handler) writeDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, domain.ErrLoginTaken):
		writeError(w, http.StatusConflict, "login already taken")
	case errors.Is(err, domain.ErrBadCredentials):
		writeError(w, http.StatusUnauthorized, "invalid login or password")
	case errors.Is(err, domain.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden")
	case errors.Is(err, domain.ErrAlreadyInFamily):
		writeError(w, http.StatusConflict, "you are already in this family")
	case errors.Is(err, domain.ErrHasOwnMembers):
		writeError(w, http.StatusConflict,
			"other people have joined you, so you cannot join someone else")
	default:
		h.log.Error("unhandled error", "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, "malformed request body")
		return false
	}
	return true
}
