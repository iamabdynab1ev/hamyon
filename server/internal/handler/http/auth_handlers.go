package http

import (
	"errors"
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
	// RecoveryCode отдаётся один раз — при регистрации и после восстановления.
	// Больше его узнать неоткуда: в базе лежит только хеш.
	RecoveryCode string `json:"recoveryCode,omitempty"`
}

type recoverRequest struct {
	Login        string `json:"login"`
	RecoveryCode string `json:"recoveryCode"`
	NewPassword  string `json:"newPassword"`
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

	// Код восстановления выдаётся сразу: помочь главному забыть пароль больше
	// некому, и придумывать это в тот момент, когда он уже не может войти,
	// поздно.
	recoveryCode, err := auth.GenerateRecoveryCode()
	if err != nil {
		h.writeDomainError(w, err)
		return
	}
	recoveryHash, err := auth.HashPassword(recoveryCode)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	user, err := h.repo.CreateFamilyWithOwnerAndRecovery(r.Context(), familyName, joinCode,
		auth.NormalizeLogin(req.Login), strings.TrimSpace(req.Name), passwordHash, recoveryHash)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	h.respondWithSessionAndRecovery(w, r, user, joinCode, recoveryCode)
}

func (h *Handler) joinFamily(w http.ResponseWriter, r *http.Request) {
	var req joinFamilyRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if !validCredentials(w, req.Login, req.Password, req.Name) {
		return
	}

	joinCode := auth.NormalizeJoinCode(req.JoinCode)
	if joinCode == "" {
		writeError(w, http.StatusBadRequest, "joinCode is required")
		return
	}

	passwordHash, err := auth.HashPassword(req.Password)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	// Код может быть двух видов, и человек не обязан знать, какой ему дали.
	// Сначала ищем среди счетов: код счёта закрепляет работника за одним делом,
	// и это самый частый случай. Не нашли — пробуем общий код семьи, который
	// пускает ко всему.
	login := auth.NormalizeLogin(req.Login)
	trimmedName := strings.TrimSpace(req.Name)

	user, err := h.repo.JoinAccount(r.Context(), joinCode, login, trimmedName, passwordHash)
	if errors.Is(err, domain.ErrNotFound) {
		user, err = h.repo.JoinFamily(r.Context(), joinCode, login, trimmedName, passwordHash)
	}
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
	// адресов, поэтому у каждого входа есть свой счётчик попыток. Считаются
	// только промахи, а удачный вход счёт обнуляет: иначе семья, где на одном
	// логине несколько устройств, исчерпала бы лимит собственными нормальными
	// входами и закрыла бы себе доступ.
	if h.accountLimiter.exceeded(login) {
		h.tooManyRequests(w, h.accountLimiter)
		return
	}

	user, passwordHash, err := h.repo.UserByLogin(r.Context(), login)
	// Отвечаем одинаково на неизвестный логин и на неверный пароль, чтобы по
	// ответу нельзя было перебором узнать, какие логины существуют.
	if err != nil || !auth.CheckPassword(passwordHash, req.Password) {
		h.accountLimiter.record(login)
		writeError(w, http.StatusUnauthorized, "invalid login or password")
		return
	}
	h.accountLimiter.forget(login)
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

	h.respondWithSession(w, r, user, "")
}

func (h *Handler) respondWithSession(w http.ResponseWriter, r *http.Request,
	user domain.User, joinCode string) {
	h.respondWithSessionAndRecovery(w, r, user, joinCode, "")
}

// recoverAccess возвращает доступ по коду восстановления. Прежний код при этом
// перестаёт работать и выдаётся новый: одноразовость и делает его безопасным
// для долгого хранения.
func (h *Handler) recoverAccess(w http.ResponseWriter, r *http.Request) {
	var req recoverRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if !validPassword(w, req.NewPassword) {
		return
	}

	login := auth.NormalizeLogin(req.Login)
	code := auth.NormalizeRecoveryCode(req.RecoveryCode)
	if login == "" || code == "" {
		writeError(w, http.StatusBadRequest, "login and recoveryCode are required")
		return
	}
	// Подбор кода ограничиваем по тому же счёту, что и подбор пароля, и так же
	// считаем только промахи.
	if h.accountLimiter.exceeded(login) {
		h.tooManyRequests(w, h.accountLimiter)
		return
	}

	userID, storedHash, err := h.repo.RecoveryHashFor(r.Context(), login)
	// Отвечаем одинаково на неизвестный логин, отсутствующий код и неверный:
	// иначе по ответу можно было бы узнать, у кого код есть.
	if err != nil || storedHash == "" || !auth.CheckPassword(storedHash, code) {
		h.accountLimiter.record(login)
		writeError(w, http.StatusUnauthorized, "invalid login or recovery code")
		return
	}
	h.accountLimiter.forget(login)

	passwordHash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}
	freshCode, err := auth.GenerateRecoveryCode()
	if err != nil {
		h.writeDomainError(w, err)
		return
	}
	freshHash, err := auth.HashPassword(freshCode)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	if err := h.repo.ReplaceRecoveryCode(r.Context(), userID, passwordHash, freshHash); err != nil {
		h.writeDomainError(w, err)
		return
	}

	user, err := h.repo.UserByID(r.Context(), userID)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}
	h.respondWithSessionAndRecovery(w, r, user, "", freshCode)
}

func (h *Handler) respondWithSessionAndRecovery(w http.ResponseWriter, r *http.Request,
	user domain.User, joinCode, recoveryCode string) {
	// Главному код приглашения нужен всегда, а не только в час регистрации:
	// именно его он диктует родным. Приложение хранит то, что пришло в ответе,
	// поэтому не пришли мы код при входе — оно затёрло бы сохранённый пустой
	// строкой, и человек остался бы без кода навсегда, не имея способа его
	// узнать.
	//
	// Клиенту код не отдаём: он ему не нужен, а раздавать доступ в семью
	// решает не он.
	if joinCode == "" && user.Role == domain.RoleOwner {
		family, err := h.repo.Family(r.Context(), user.FamilyID)
		if err != nil {
			h.writeDomainError(w, err)
			return
		}
		joinCode = family.JoinCode
	}

	token, expiresAt, err := auth.IssueToken(h.cfg.JWTSecret, user, h.cfg.TokenTTL)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sessionResponse{
		Token:        token,
		ExpiresAt:    expiresAt.UTC().Format("2006-01-02T15:04:05Z"),
		User:         user,
		JoinCode:     joinCode,
		RecoveryCode: recoveryCode,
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

	joinCode := auth.NormalizeJoinCode(req.JoinCode)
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
	h.respondWithSession(w, r, user, "")
}
