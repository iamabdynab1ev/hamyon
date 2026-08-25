package http

import (
	"errors"
	"net/http"
	"path"
	"strings"

	"hamyon/internal/auth"
	"hamyon/internal/domain"

	"github.com/go-chi/chi/v5"
)

func (h *Handler) listSyncFiles(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())

	kind := r.URL.Query().Get("kind")
	if kind != "" && kind != "sync" && kind != "backup" {
		writeError(w, http.StatusBadRequest, "kind must be sync or backup")
		return
	}

	files, err := h.repo.SyncFiles(r.Context(), identity.FamilyID, kind)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}

func (h *Handler) uploadSyncFile(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())

	name, ok := safeFileName(w, chi.URLParam(r, "name"))
	if !ok {
		return
	}
	kind := "sync"
	if strings.HasPrefix(name, "backup") {
		kind = "backup"
	}

	// Право на запись проверяем до сохранения: содержимое ложится по ключу,
	// выведенному из имени, и отказ уже после записи означал бы затёртый чужой
	// файл.
	existing, _, err := h.repo.SyncFileByName(r.Context(), identity.FamilyID, name)
	switch {
	case err == nil && existing.OwnerID != identity.UserID && !identity.IsOwner():
		writeError(w, http.StatusForbidden, "this file belongs to another device")
		return
	case err != nil && !errors.Is(err, domain.ErrNotFound):
		h.writeDomainError(w, err)
		return
	}

	limit, ok := h.remainingQuota(w, r, identity.FamilyID, name)
	if !ok {
		return
	}

	storageKey := h.store.Key(identity.FamilyID, name)
	size, err := h.store.Save(storageKey, http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		h.writeUploadError(w, err)
		return
	}

	if err := h.repo.UpsertSyncFile(r.Context(), identity.FamilyID, identity.UserID,
		name, kind, storageKey, size, identity.IsOwner()); err != nil {
		h.writeDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"name": name, "sizeBytes": size})
}

func (h *Handler) downloadSyncFile(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())

	name, ok := safeFileName(w, chi.URLParam(r, "name"))
	if !ok {
		return
	}

	file, storageKey, err := h.repo.SyncFileByName(r.Context(), identity.FamilyID, name)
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

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	// Длину и Last-Modified ставит ServeContent, причём длину — по настоящему
	// файлу, а не по записи в базе: файл обмена читает другое устройство и
	// сливает к себе, и обрезанный на середине он испортил бы слияние.
	http.ServeContent(w, r, "", file.UpdatedAt, body)
}

func (h *Handler) deleteSyncFile(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFrom(r.Context())

	name, ok := safeFileName(w, chi.URLParam(r, "name"))
	if !ok {
		return
	}

	file, _, err := h.repo.SyncFileByName(r.Context(), identity.FamilyID, name)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}
	// Свой файл участник убирает сам, чужие трогает только владелец.
	if file.OwnerID != identity.UserID && !identity.IsOwner() {
		writeError(w, http.StatusForbidden, "only the owner can delete other devices' files")
		return
	}

	storageKey, err := h.repo.DeleteSyncFile(r.Context(), identity.FamilyID, name)
	if err != nil {
		h.writeDomainError(w, err)
		return
	}
	if err := h.store.Remove(storageKey); err != nil {
		h.log.Error("remove sync file", "name", name, "error", err)
	}

	w.WriteHeader(http.StatusNoContent)
}

// safeFileName отсекает имена с путями: имя приходит из URL и попадает в базу,
// а хранилище берёт от него хеш, так что подниматься по каталогам нечем, но и
// хранить «../» как имя файла незачем.
func safeFileName(w http.ResponseWriter, raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	if name == "" || name != path.Base(name) || strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") {
		writeError(w, http.StatusBadRequest, "invalid file name")
		return "", false
	}
	if len(name) > 200 {
		writeError(w, http.StatusBadRequest, "file name is too long")
		return "", false
	}
	return name, true
}

// remainingQuota говорит, сколько байт семье ещё можно занять. Без потолка один
// участник забил бы диск и синхронизация встала бы у всех.
func (h *Handler) remainingQuota(w http.ResponseWriter, r *http.Request,
	familyID, replacingSyncName string) (int64, bool) {
	used, err := h.repo.FamilyStorageUsage(r.Context(), familyID, replacingSyncName)
	if err != nil {
		h.writeDomainError(w, err)
		return 0, false
	}

	remaining := h.cfg.MaxFamilyStorage - used
	if remaining <= 0 {
		writeError(w, http.StatusInsufficientStorage, "family storage limit reached")
		return 0, false
	}
	if remaining > h.cfg.MaxUploadSize {
		remaining = h.cfg.MaxUploadSize
	}
	return remaining, true
}

// writeUploadError отличает слишком большой файл от настоящей поломки: клиенту
// в первом случае нужен понятный отказ, а не «внутренняя ошибка».
func (h *Handler) writeUploadError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, "file is too large")
		return
	}
	h.writeDomainError(w, err)
}
