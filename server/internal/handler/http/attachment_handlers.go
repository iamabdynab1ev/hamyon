package http

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"

	"hamyon/internal/auth"
	"hamyon/internal/domain"

	"github.com/go-chi/chi/v5"
)

type uploadAttachmentResponse struct {
	domain.Attachment
	// Path — путь к файлу на этом же сервере. Приложение знает адрес сервера,
	// на который вошло, и собирает ссылку само.
	Path string `json:"path"`
	// URL заполняется, только когда внешний адрес сервера задан настройкой.
	URL string `json:"url,omitempty"`
}

func (h *Handler) uploadAttachment(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())

	name, ok := safeFileName(w, r.URL.Query().Get("name"))
	if !ok {
		return
	}

	publicKey, err := newPublicKey()
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	limit, ok := h.remainingQuota(w, r, identity.FamilyID, "")
	if !ok {
		return
	}

	storageKey := h.store.Key(identity.FamilyID, "attachment-"+publicKey)
	size, err := h.store.Save(storageKey, http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		h.writeUploadError(w, err)
		return
	}

	attachment, err := h.repo.CreateAttachment(r.Context(), identity.FamilyID,
		identity.UserID, publicKey, name, mimeTypeFor(name), storageKey, size)
	if err != nil {
		// Содержимое уже на диске, а записи о нём не будет: без неё файл никто
		// не откроет и не удалит, а место он занимать продолжит — причём
		// незаметно, потому что занятое считается по базе. Убираем сразу.
		if removeErr := h.store.Remove(storageKey); removeErr != nil {
			h.log.Error("remove orphaned attachment",
				"storageKey", storageKey, "error", removeErr)
		}
		h.writeDomainError(w, err)
		return
	}

	path := "/a/" + publicKey
	writeJSON(w, http.StatusOK, uploadAttachmentResponse{
		Attachment: attachment,
		Path:       path,
		URL:        h.attachmentURL(path),
	})
}

// downloadAttachment отдаёт файл без проверки токена: ссылка сохраняется в
// заметке операции и открывается обычным браузером. Защищает сам ключ — 32
// случайных байта, перебрать который нельзя.
func (h *Handler) downloadAttachment(w http.ResponseWriter, r *http.Request) {
	attachment, storageKey, err := h.repo.AttachmentByPublicKey(r.Context(), chi.URLParam(r, "key"))
	if err != nil {
		h.writeDomainError(w, err)
		return
	}

	body, _, err := h.store.Open(storageKey)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}
	defer body.Close()

	w.Header().Set("Content-Type", attachment.MimeType)
	// Имя приходит от загрузившего, поэтому кодируем его по RFC 5987, а не
	// вставляем в заголовок как есть.
	w.Header().Set("Content-Disposition",
		"inline; filename*=UTF-8''"+url.PathEscape(attachment.Name))
	// Без этого браузер может сам решить, что внутри файла, и показать
	// присланный чужим человеком файл как страницу.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, max-age=86400")

	// Длину ставит ServeContent по настоящему файлу, а не по записи в базе:
	// разойдись они, браузер ждал бы байты, которых нет. Заодно он отвечает на
	// докачку с середины — по этой ссылке открывают фотографии и PDF.
	// Имя передаём пустым, чтобы он не переопределил уже выставленный тип.
	http.ServeContent(w, r, "", attachment.CreatedAt, body)
}

// attachmentURL собирает ссылку из заданного настройкой адреса сервера.
// Из запроса адрес брать нельзя: заголовок Host присылает клиент, и подставив
// туда чужой домен он получил бы ссылку, которая сохранится в заметке операции
// и разойдётся по всем устройствам семьи.
func (h *Handler) attachmentURL(path string) string {
	if h.cfg.PublicURL == "" {
		return ""
	}
	return h.cfg.PublicURL + path
}

func newPublicKey() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("attachment public key: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func mimeTypeFor(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".heic":
		return "image/heic"
	case ".pdf":
		return "application/pdf"
	case ".csv":
		return "text/csv"
	case ".txt":
		return "text/plain"
	default:
		return "application/octet-stream"
	}
}
