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

type enterByCodeRequest struct {
	JoinCode string `json:"joinCode"`
}

type sessionResponse struct {
	Token     string      `json:"token"`
	ExpiresAt string      `json:"expiresAt"`
	User      domain.User `json:"user"`
	JoinCode  string      `json:"joinCode,omitempty"`
	// RecoveryCode отдаётся один раз — при регистрации и после восстановления.
	// Больше его узнать неоткуда: в базе лежит только хеш.
	RecoveryCode string `json:"recoveryCode,omitempty"`

	// DeviceLogin и DevicePassword — пара, которой устройство работника входит
	// заново, когда истёк токен. Отдаётся один раз, при входе по коду: человек
	// её не видит и не вводит, хранит приложение.
	DeviceLogin    string `json:"deviceLogin,omitempty"`
	DevicePassword string `json:"devicePassword,omitempty"`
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

	// Только общий код семьи. Код дела сюда больше не подходит: по нему входят
	// без регистрации, через enterByCode, и он работает один раз. Оставь мы его
	// и здесь — этой дверью можно было бы войти по уже погашенному коду, минуя
	// счётчик, ради которого его и гасят.
	login := auth.NormalizeLogin(req.Login)
	trimmedName := strings.TrimSpace(req.Name)

	user, err := h.repo.JoinFamily(r.Context(), joinCode, login, trimmedName, passwordHash)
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

// enterByCode впускает работника по коду дела. Регистрации нет: кто он, решил
// руководитель, когда открывал дело.
//
// Взамен придуманных человеком логина и пароля сервер заводит ему случайную
// пару и отдаёт её приложению. Она нужна не человеку, а устройству: токен живёт
// месяц, а работать дольше, и без пары работник на тридцать первый день оказался
// бы заперт, не зная от себя никакого пароля.
func (h *Handler) enterByCode(w http.ResponseWriter, r *http.Request) {
	var req enterByCodeRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	joinCode := auth.NormalizeJoinCode(req.JoinCode)
	if joinCode == "" {
		writeError(w, http.StatusBadRequest, "joinCode is required")
		return
	}

	rawLogin, err := auth.GenerateDeviceSecret()
	if err != nil {
		h.writeDomainError(w, err)
		return
	}
	// Через ту же воронку, что и введённый человеком: вход приводит логин к
	// строчным, и запиши мы его как есть — заглавными, — работник перестал бы
	// входить ровно тогда, когда истёк первый токен. То есть через месяц, у
	// человека, который никакого пароля не знает.
	login := auth.NormalizeLogin(rawLogin)
	password, err := auth.GenerateDeviceSecret()
	if err != nil {
		h.writeDomainError(w, err)
		return
	}
	passwordHash, err := auth.HashPassword(password)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	user, err := h.repo.EnterByAccountCode(r.Context(), joinCode, login, passwordHash)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	// Согласия руководителя не ждём: он сам завёл этого человека. Значит и
	// токен выдаём сразу — человек вошёл и может работать.
	h.respondWithDeviceSession(w, r, user, login, password)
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

// respondWithDeviceSession отвечает работнику, вошедшему по коду: токен и пара
// для повторного входа. Код приглашения ему не отдаём — раздавать доступ решает
// не он, а кода восстановления у него нет: забыть ему нечего.
func (h *Handler) respondWithDeviceSession(w http.ResponseWriter, r *http.Request,
	user domain.User, deviceLogin, devicePassword string) {
	token, expiresAt, err := auth.IssueToken(h.cfg.JWTSecret, user, h.cfg.TokenTTL)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sessionResponse{
		Token:          token,
		ExpiresAt:      expiresAt.UTC().Format("2006-01-02T15:04:05Z"),
		User:           user,
		DeviceLogin:    deviceLogin,
		DevicePassword: devicePassword,
	})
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
