package http

import (
	"errors"
	"net/http"
	"strings"

	"hamyon/internal/auth"
	"hamyon/internal/domain"
)

type googleSignInRequest struct {
	IDToken string `json:"idToken"`
	// JoinCode заполняется, когда человека позвал главный. Пустой код означает,
	// что человек заводит себя сам и становится главным у себя.
	JoinCode string `json:"joinCode"`
}

// googleSignIn — вход или регистрация через учётную запись Google.
//
// Один и тот же человек может входить и паролем, и через Google, попадая в ту
// же запись: сначала ищем по идентификатору Google, потом по подтверждённой
// почте, и только если никого нет — заводим нового.
func (h *Handler) googleSignIn(w http.ResponseWriter, r *http.Request) {
	if !h.google.Enabled() {
		writeError(w, http.StatusNotImplemented, "google sign-in is not configured on this server")
		return
	}

	var req googleSignInRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.IDToken) == "" {
		writeError(w, http.StatusBadRequest, "idToken is required")
		return
	}

	identity, err := h.google.Verify(r.Context(), strings.TrimSpace(req.IDToken))
	if err != nil {
		// Подробности наружу не отдаём: они помогли бы подбирать токен.
		h.log.Warn("google sign-in refused", "error", err)
		writeError(w, http.StatusUnauthorized, "google sign-in was refused")
		return
	}

	user, err := h.findOrCreateGoogleUser(r, identity, req.JoinCode)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	if user.Status == domain.StatusPending {
		writeJSON(w, http.StatusAccepted, map[string]any{
			"status": string(user.Status),
			"user":   user,
		})
		return
	}
	if !user.IsActive() {
		writeError(w, http.StatusForbidden, "account is disabled")
		return
	}

	joinCode := ""
	if user.Role == domain.RoleOwner {
		if family, err := h.repo.Family(r.Context(), user.FamilyID); err == nil {
			joinCode = family.JoinCode
		}
	}
	h.respondWithSession(w, r, user, joinCode)
}

func (h *Handler) findOrCreateGoogleUser(r *http.Request, identity auth.GoogleIdentity, rawJoinCode string) (domain.User, error) {
	ctx := r.Context()

	// Свой по идентификатору Google — обычный повторный вход.
	user, err := h.repo.UserByGoogleSub(ctx, identity.Subject)
	if err == nil {
		return user, nil
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, err
	}

	// Человек уже заведён с паролем на эту же почту. Google её подтвердил,
	// значит это он же — привязываем вход, а не заводим вторую запись.
	if identity.Email != "" {
		user, err = h.repo.UserByEmail(ctx, identity.Email)
		if err == nil {
			if err := h.repo.AttachGoogle(ctx, user.ID, identity.Subject, identity.Email); err != nil {
				return domain.User{}, err
			}
			return user, nil
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return domain.User{}, err
		}
	}

	return h.createGoogleUser(r, identity, rawJoinCode)
}

func (h *Handler) createGoogleUser(r *http.Request, identity auth.GoogleIdentity, rawJoinCode string) (domain.User, error) {
	ctx := r.Context()

	login := auth.NormalizeLogin(identity.Email)
	if login == "" {
		// Без почты логину взяться неоткуда, а он должен быть у каждого.
		login = "google-" + identity.Subject
	}
	name := strings.TrimSpace(identity.Name)
	if name == "" {
		name = login
	}
	if len(name) > maxNameLength {
		name = name[:maxNameLength]
	}

	// Разбираем код так же, как при входе по паролю: его диктуют вслух и
	// переписывают с чужого экрана, поэтому пробелы и дефисы внутри неизбежны.
	if joinCode := auth.NormalizeJoinCode(rawJoinCode); joinCode != "" {
		return h.repo.JoinFamilyWithGoogle(ctx, joinCode, login, name, identity.Subject, identity.Email)
	}

	code, err := auth.GenerateJoinCode()
	if err != nil {
		return domain.User{}, err
	}
	return h.repo.CreateFamilyWithGoogleOwner(ctx, name, code, login, name,
		identity.Subject, identity.Email)
}
