package http

import (
	"net/http"

	"hamyon/internal/auth"

	"github.com/go-chi/chi/v5"
)

type changePasswordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

type setMemberPasswordRequest struct {
	NewPassword string `json:"newPassword"`
}

// changePassword — человек меняет свой пароль. Старый спрашиваем обязательно:
// иначе тот, кто дорвался до чужого открытого приложения, сменил бы пароль и
// забрал учётную запись себе.
//
// В ответ выдаём новую сессию. Смена пароля обрывает все выписанные до неё
// токены — в этом её смысл, — и без свежего токена человек вылетел бы с того
// самого устройства, за которым только что сменил пароль. Остальные устройства
// при этом переспросят пароль, как и задумано.
func (h *Handler) changePassword(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())

	var req changePasswordRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if !validPassword(w, req.NewPassword) {
		return
	}

	user, err := h.repo.UserByID(r.Context(), identity.UserID)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	_, currentHash, err := h.repo.UserByLogin(r.Context(), user.Login)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}
	// У пришедшего через Google пароля может не быть вовсе — тогда он его
	// задаёт, и подтверждать нечего.
	if currentHash != "" && !auth.CheckPassword(currentHash, req.CurrentPassword) {
		writeError(w, http.StatusForbidden, "current password is wrong")
		return
	}

	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}
	if err := h.repo.SetPassword(r.Context(), identity.UserID, hash); err != nil {
		h.writeDomainError(w, err)
		return
	}

	// Перечитываем: отметку времени смены пароля проставила база, и в токен
	// должно попасть состояние, которое там теперь и лежит.
	updated, err := h.repo.UserByID(r.Context(), identity.UserID)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}
	h.respondWithSession(w, r, updated, "")
}

// setMemberPassword — главный задаёт клиенту новый пароль. Забытый пароль
// восстановить иначе некому: почты у клиента может и не быть.
func (h *Handler) setMemberPassword(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())
	if !identity.IsOwner() {
		writeError(w, http.StatusForbidden, "only the owner can reset passwords")
		return
	}

	var req setMemberPasswordRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if !validPassword(w, req.NewPassword) {
		return
	}

	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}
	if err := h.repo.SetMemberPassword(r.Context(), identity.FamilyID,
		chi.URLParam(r, "userID"), hash); err != nil {
		h.writeDomainError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func validPassword(w http.ResponseWriter, password string) bool {
	switch {
	case len(password) < minPassword:
		writeError(w, http.StatusBadRequest, "password must be at least 8 characters")
	case len(password) > maxPassword:
		writeError(w, http.StatusBadRequest, "password must be at most 72 bytes")
	default:
		return true
	}
	return false
}

// deleteAttachment убирает вложение вместе с файлом: иначе место на сервере
// копилось бы вечно, даже когда операцию давно удалили.
func (h *Handler) deleteAttachment(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())

	storageKey, err := h.repo.DeleteAttachment(r.Context(), identity.FamilyID,
		chi.URLParam(r, "key"))
	if err != nil {
		h.writeDomainError(w, err)
		return
	}
	if err := h.store.Remove(storageKey); err != nil {
		h.log.Error("remove attachment file", "error", err)
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) attachments(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())

	list, err := h.repo.Attachments(r.Context(), identity.FamilyID)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	var used int64
	for _, attachment := range list {
		used += attachment.SizeBytes
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"attachments": list,
		"usedBytes":   used,
	})
}
