package http

import (
	"errors"
	"net/http"
	"strings"

	"hamyon/internal/auth"
	"hamyon/internal/domain"

	"github.com/go-chi/chi/v5"
)

type createAccountRequest struct {
	// ID — walletPk счёта в базе приложения. Приходит оттуда, а не выдумывается
	// здесь: иначе стороны говорили бы об одном счёте разными именами.
	ID   string `json:"id"`
	Name string `json:"name"`

	// MemberName — имя и фамилия работника. Руководитель пишет их, открывая
	// дело: человек по коду о себе ничего не сообщает, он только входит.
	MemberName string `json:"memberName"`
}

type renameAccountRequest struct {
	Name string `json:"name"`
}

type setMemberAccountRequest struct {
	// AccountID пустой снимает привязку: тогда человек видит все дела, как
	// позванный общим кодом семьи.
	AccountID string `json:"accountId"`
}

// createAccount заводит счёт бизнеса и выдаёт ему код приглашения. Открывает
// счета только руководитель: код от счёта — это доступ к делу, и раздаёт его он.
func (h *Handler) createAccount(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())
	if !identity.IsOwner() {
		writeError(w, http.StatusForbidden, "only the owner can open accounts")
		return
	}

	var req createAccountRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	id, ok := validAccountID(w, req.ID)
	if !ok {
		return
	}
	name, ok := validAccountName(w, req.Name)
	if !ok {
		return
	}
	memberName, ok := validMemberName(w, req.MemberName)
	if !ok {
		return
	}

	joinCode, err := auth.GenerateJoinCode()
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	account, err := h.repo.CreateAccount(r.Context(), identity.FamilyID, id, name,
		memberName, joinCode)
	// Приложение повторяет запрос, когда связь оборвалась на полпути. Счёт уже
	// заведён — отдаём его как есть вместе с прежним кодом: выдать второй код
	// на то же дело значило бы, что часть работников придёт по коду, который
	// руководитель уже никому не показывает.
	if errors.Is(err, domain.ErrAccountExists) {
		existing, lookupErr := h.repo.Account(r.Context(), identity.FamilyID, id)
		if lookupErr != nil {
			h.writeDomainError(w, lookupErr)
			return
		}
		writeJSON(w, http.StatusOK, existing)
		return
	}
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, account)
}

// accounts отдаёт счета. Руководителю все, работнику — только его: чужие дела
// ему не нужны, а код от них тем более.
func (h *Handler) accounts(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())

	if !identity.IsOwner() {
		user, err := h.repo.UserByID(r.Context(), identity.UserID)
		if err != nil {
			h.writeDomainError(w, err)
			return
		}
		if user.AccountID == "" {
			writeJSON(w, http.StatusOK, map[string]any{"accounts": []domain.Account{}})
			return
		}
		account, err := h.repo.Account(r.Context(), identity.FamilyID, user.AccountID)
		if err != nil {
			h.writeDomainError(w, err)
			return
		}
		// Код приглашения работнику не показываем: звать в чужое дело не ему.
		account.JoinCode = ""
		writeJSON(w, http.StatusOK, map[string]any{"accounts": []domain.Account{account}})
		return
	}

	list, err := h.repo.Accounts(r.Context(), identity.FamilyID)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"accounts": list})
}

func (h *Handler) renameAccount(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())
	if !identity.IsOwner() {
		writeError(w, http.StatusForbidden, "only the owner can rename accounts")
		return
	}

	var req renameAccountRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	name, ok := validAccountName(w, req.Name)
	if !ok {
		return
	}

	if err := h.repo.RenameAccount(r.Context(), identity.FamilyID,
		chi.URLParam(r, "accountID"), name); err != nil {
		h.writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// replaceAccountCode выдаёт счёту новый код. Нужен, когда прежний разошёлся
// дальше, чем следовало: уже работающих он не трогает, но прийти по старому
// больше нельзя.
func (h *Handler) replaceAccountCode(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())
	if !identity.IsOwner() {
		writeError(w, http.StatusForbidden, "only the owner can change account codes")
		return
	}

	joinCode, err := auth.GenerateJoinCode()
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	account, err := h.repo.ReplaceAccountCode(r.Context(), identity.FamilyID,
		chi.URLParam(r, "accountID"), joinCode)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, account)
}

// deleteAccount закрывает дело. Работники остаются в семье, но без счёта:
// выгонять человека из-за закрытого дела нельзя, руководитель может дать ему
// другое.
func (h *Handler) deleteAccount(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())
	if !identity.IsOwner() {
		writeError(w, http.StatusForbidden, "only the owner can close accounts")
		return
	}

	if err := h.repo.DeleteAccount(r.Context(), identity.FamilyID,
		chi.URLParam(r, "accountID")); err != nil {
		h.writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

const maxAccountIDLength = 100

func validAccountID(w http.ResponseWriter, raw string) (string, bool) {
	id := strings.TrimSpace(raw)
	switch {
	case id == "":
		writeError(w, http.StatusBadRequest, "id is required")
	case len(id) > maxAccountIDLength:
		writeError(w, http.StatusBadRequest, "id is too long")
	default:
		return id, true
	}
	return "", false
}

func validAccountName(w http.ResponseWriter, raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	switch {
	case name == "":
		writeError(w, http.StatusBadRequest, "name is required")
	case len(name) > maxNameLength:
		writeError(w, http.StatusBadRequest, "name is too long")
	default:
		return name, true
	}
	return "", false
}

// validMemberName проверяет имя работника. Пустым его оставлять нельзя: под
// этим именем человек появится у руководителя в списке и подпишет свои записи,
// а сам он вписать его уже не сможет — он только вводит код.
func validMemberName(w http.ResponseWriter, raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	switch {
	case name == "":
		writeError(w, http.StatusBadRequest, "memberName is required")
	case len(name) > maxNameLength:
		writeError(w, http.StatusBadRequest, "memberName is too long")
	default:
		return name, true
	}
	return "", false
}

// setMemberAccount переводит работника на другое дело. Привязка ставилась только
// при регистрации, и поменять её было нечем: дал не тот код, закрыл бизнес,
// решил поменять людей местами — и упёрся.
func (h *Handler) setMemberAccount(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())
	if !identity.IsOwner() {
		writeError(w, http.StatusForbidden, "only the owner can move people between accounts")
		return
	}

	var req setMemberAccountRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	accountID := strings.TrimSpace(req.AccountID)
	if len(accountID) > maxAccountIDLength {
		writeError(w, http.StatusBadRequest, "id is too long")
		return
	}

	if err := h.repo.SetMemberAccount(r.Context(), identity.FamilyID,
		chi.URLParam(r, "userID"), accountID); err != nil {
		h.writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
