package http

import (
	"net/http"
	"strings"

	"hamyon/internal/auth"

	"github.com/go-chi/chi/v5"
)

// Обсуждение операции. Главный спрашивает прямо в записи, автор операции
// отвечает там же, оба видят непрочитанное у себя в приложении.
const maxCommentLength = 2000

type addCommentRequest struct {
	Body string `json:"body"`
}

func (h *Handler) addComment(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())

	transactionPk, ok := safeTransactionPk(w, chi.URLParam(r, "transactionPk"))
	if !ok {
		return
	}

	var req addCommentRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	body := strings.TrimSpace(req.Body)
	switch {
	case body == "":
		writeError(w, http.StatusBadRequest, "comment is empty")
		return
	case len(body) > maxCommentLength:
		writeError(w, http.StatusBadRequest, "comment is too long")
		return
	}

	comment, err := h.repo.AddComment(r.Context(), identity.FamilyID,
		identity.UserID, transactionPk, body)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, comment)
}

func (h *Handler) comments(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())

	transactionPk, ok := safeTransactionPk(w, chi.URLParam(r, "transactionPk"))
	if !ok {
		return
	}

	comments, err := h.repo.Comments(r.Context(), identity.FamilyID,
		identity.UserID, transactionPk)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"comments": comments})
}

// markCommentsRead гасит значок непрочитанного, когда обсуждение открыли.
func (h *Handler) markCommentsRead(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())

	transactionPk, ok := safeTransactionPk(w, chi.URLParam(r, "transactionPk"))
	if !ok {
		return
	}

	if err := h.repo.MarkCommentsRead(r.Context(), identity.FamilyID,
		identity.UserID, transactionPk); err != nil {
		h.writeDomainError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// unreadComments — то, что написали другие и чего я ещё не видел.
func (h *Handler) unreadComments(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())

	comments, err := h.repo.UnreadComments(r.Context(), identity.FamilyID, identity.UserID)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"comments": comments,
		"count":    len(comments),
	})
}

// safeTransactionPk проверяет ключ операции: он приходит из адреса и уходит в
// запрос к базе как значение, но пустой или неправдоподобно длинный ключ
// означает, что запрос собран неправильно.
func safeTransactionPk(w http.ResponseWriter, raw string) (string, bool) {
	key := strings.TrimSpace(raw)
	if key == "" || len(key) > 200 {
		writeError(w, http.StatusBadRequest, "invalid transaction key")
		return "", false
	}
	return key, true
}

type editCommentRequest struct {
	Body string `json:"body"`
}

// editComment правит своё сообщение. Чужое править нельзя: иначе можно было бы
// переписать чужой ответ и предъявить его как сказанное.
func (h *Handler) editComment(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())

	var req editCommentRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	body := strings.TrimSpace(req.Body)
	switch {
	case body == "":
		writeError(w, http.StatusBadRequest, "comment is empty")
		return
	case len(body) > maxCommentLength:
		writeError(w, http.StatusBadRequest, "comment is too long")
		return
	}

	if err := h.repo.EditComment(r.Context(), identity.FamilyID, identity.UserID,
		chi.URLParam(r, "commentID"), body); err != nil {
		h.writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) deleteComment(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())

	if err := h.repo.DeleteComment(r.Context(), identity.FamilyID, identity.UserID,
		chi.URLParam(r, "commentID")); err != nil {
		h.writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
