package http

import (
	"net/http"
	"strings"

	"hamyon/internal/auth"
	"hamyon/internal/domain"
)

type registerFamilyRequest struct {
	// FamilyName необязательно: если не прислали, берём имя человека. Тот, кто
	// просто заводит себе учётную запись, о названии семьи не думает.
	FamilyName string `json:"familyName"`
	Login      string `json:"login"`
	Name       string `json:"name"`
	Password   string `json:"password"`
}

type linkFamilyRequest struct {
	JoinCode string `json:"joinCode"`
}

type joinFamilyRequest struct {
	JoinCode string `json:"joinCode"`
	Login    string `json:"login"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

type loginRequest struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

type sessionResponse struct {
	Token     string      `json:"token"`
	ExpiresAt string      `json:"expiresAt"`
	User      domain.User `json:"user"`
	JoinCode  string      `json:"joinCode,omitempty"`
}

func (h *Handler) registerFamily(w http.ResponseWriter, r *http.Request) {
	var req registerFamilyRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if !validCredentials(w, req.Login, req.Password, req.Name) {
		return
	}
	familyName := strings.TrimSpace(req.FamilyName)
	if familyName == "" {
		familyName = strings.TrimSpace(req.Name)
	}
	if len(familyName) > maxNameLength {
		writeError(w, http.StatusBadRequest, "familyName is too long")
		return
	}

	joinCode, err := auth.GenerateJoinCode()
	if err != nil {
		h.writeDomainError(w, err)
		return
	}
	passwordHash, err := auth.HashPassword(req.Password)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	user, err := h.repo.CreateFamilyWithOwner(r.Context(), familyName, joinCode,
		auth.NormalizeLogin(req.Login), strings.TrimSpace(req.Name), passwordHash)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	h.respondWithSession(w, user, joinCode)
}

func (h *Handler) joinFamily(w http.ResponseWriter, r *http.Request) {
	var req joinFamilyRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if !validCredentials(w, req.Login, req.Password, req.Name) {
		return
	}

	joinCode := strings.ToUpper(strings.TrimSpace(req.JoinCode))
	if joinCode == "" {
		writeError(w, http.StatusBadRequest, "joinCode is required")
		return
	}

	passwordHash, err := auth.HashPassword(req.Password)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	user, err := h.repo.JoinFamily(r.Context(), joinCode,
		auth.NormalizeLogin(req.Login), strings.TrimSpace(req.Name), passwordHash)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	// Токен не выдаём: пока главный не подтвердил, работать нечем. Приложение
	// показывает экран ожидания и само входит, как только доступ откроют.
	writeJSON(w, http.StatusAccepted, map[string]any{
		"status": string(user.Status),
		"user":   user,
	})
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	login := auth.NormalizeLogin(req.Login)
	if login == "" {
		writeError(w, http.StatusBadRequest, "login is required")
		return
	}
	// Лимит по адресу не спасёт, если пароль к одному входу подбирают с разных
	// адресов, поэтому у каждого входа есть свой счётчик попыток.
	if !h.accountLimiter.allow(login) {
		h.tooManyRequests(w, h.accountLimiter)
		return
	}

	user, passwordHash, err := h.repo.UserByLogin(r.Context(), login)
	// Отвечаем одинаково на неизвестный логин и на неверный пароль, чтобы по
	// ответу нельзя было перебором узнать, какие логины существуют.
	if err != nil || !auth.CheckPassword(passwordHash, req.Password) {
		writeError(w, http.StatusUnauthorized, "invalid login or password")
		return
	}
	// Пришедший по коду ещё ждёт согласия главного — это не отказ, а «пока
	// рано», и приложение показывает экран ожидания вместо ошибки.
	if user.Status == domain.StatusPending {
		writeError(w, http.StatusForbidden, "waiting for approval")
		return
	}
	if !user.IsActive() {
		writeError(w, http.StatusForbidden, "account is disabled")
		return
	}

	h.respondWithSession(w, user, "")
}

func (h *Handler) respondWithSession(w http.ResponseWriter, user domain.User, joinCode string) {
	token, expiresAt, err := auth.IssueToken(h.cfg.JWTSecret, user, h.cfg.TokenTTL)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sessionResponse{
		Token:     token,
		ExpiresAt: expiresAt.UTC().Format("2006-01-02T15:04:05Z"),
		User:      user,
		JoinCode:  joinCode,
	})
}

const (
	maxLoginLength = 100
	maxNameLength  = 100
	minPassword    = 8
	// bcrypt считает только первые 72 байта и на длинном пароле возвращает
	// ошибку, поэтому отсекаем такие пароли сами, понятным ответом.
	maxPassword = 72
)

func validCredentials(w http.ResponseWriter, login, password, name string) bool {
	switch {
	case strings.TrimSpace(login) == "":
		writeError(w, http.StatusBadRequest, "login is required")
	case len(login) > maxLoginLength:
		writeError(w, http.StatusBadRequest, "login is too long")
	case strings.TrimSpace(name) == "":
		writeError(w, http.StatusBadRequest, "name is required")
	case len(name) > maxNameLength:
		writeError(w, http.StatusBadRequest, "name is too long")
	case len(password) < minPassword:
		writeError(w, http.StatusBadRequest, "password must be at least 8 characters")
	case len(password) > maxPassword:
		writeError(w, http.StatusBadRequest, "password must be at most 72 bytes")
	default:
		return true
	}
	return false
}

// linkFamily привязывает уже вошедшего человека к семье того, чей код он ввёл.
// Код — это приглашение: кто его дал, тот и главный.
func (h *Handler) linkFamily(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())

	var req linkFamilyRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	joinCode := strings.ToUpper(strings.TrimSpace(req.JoinCode))
	if joinCode == "" {
		writeError(w, http.StatusBadRequest, "joinCode is required")
		return
	}

	user, err := h.repo.LinkToFamily(r.Context(), identity.UserID, joinCode)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	// Семья сменилась, а в токене записана прежняя — выдаём новый, иначе
	// следующий запрос ушёл бы не в ту семью.
	h.respondWithSession(w, user, "")
}
