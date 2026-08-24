package repository

import (
	"context"
	"errors"
	"testing"

	"hamyon/internal/domain"
)

func TestSetPassword(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	owner := makeFamily(t, repo, "1")

	if err := repo.SetPassword(ctx, owner.ID, "new-hash"); err != nil {
		t.Fatalf("set password: %v", err)
	}
	_, hash, err := repo.UserByLogin(ctx, "papa1")
	if err != nil {
		t.Fatalf("by login: %v", err)
	}
	if hash != "new-hash" {
		t.Fatalf("hash = %q", hash)
	}
}

func TestOwnerResetsClientPassword(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")
	client, err := repo.JoinFamily(ctx, "CODE1", "client", "Далер", "old-hash")
	if err != nil {
		t.Fatalf("join: %v", err)
	}

	if err := repo.SetMemberPassword(ctx, boss.FamilyID, client.ID, "reset-hash"); err != nil {
		t.Fatalf("reset: %v", err)
	}
	_, hash, err := repo.UserByLogin(ctx, "client")
	if err != nil {
		t.Fatalf("by login: %v", err)
	}
	if hash != "reset-hash" {
		t.Fatalf("hash = %q", hash)
	}

	// Себе главный так пароль не поменяет — для этого есть смена со старым
	// паролем, иначе открытое чужое приложение отдало бы учётную запись.
	if err := repo.SetMemberPassword(ctx, boss.FamilyID, boss.ID, "x"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("the owner reset their own password through the client path: %v", err)
	}

	// И чужому клиенту тоже нет.
	stranger := makeFamily(t, repo, "2")
	if err := repo.SetMemberPassword(ctx, stranger.FamilyID, client.ID, "x"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a stranger reset someone else's password: %v", err)
	}
}

func TestAttachmentsAreListedAndDeleted(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	owner := makeFamily(t, repo, "1")
	stranger := makeFamily(t, repo, "2")

	if _, err := repo.CreateAttachment(ctx, owner.FamilyID, owner.ID,
		"key-public", "чек.jpg", "image/jpeg", "storage-1", 120); err != nil {
		t.Fatalf("create: %v", err)
	}

	list, err := repo.Attachments(ctx, owner.FamilyID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 || list[0].Name != "чек.jpg" {
		t.Fatalf("list = %+v", list)
	}
	if empty, _ := repo.Attachments(ctx, stranger.FamilyID); len(empty) != 0 {
		t.Fatal("a stranger sees someone else's attachments")
	}

	// Чужое вложение удалить нельзя.
	if _, err := repo.DeleteAttachment(ctx, stranger.FamilyID, "key-public"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a stranger deleted someone else's attachment: %v", err)
	}

	storageKey, err := repo.DeleteAttachment(ctx, owner.FamilyID, "key-public")
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	// Ключ нужен, чтобы убрать и сам файл: без него место копилось бы вечно.
	if storageKey != "storage-1" {
		t.Fatalf("storage key = %q", storageKey)
	}
	if _, _, err := repo.AttachmentByPublicKey(ctx, "key-public"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("the attachment is still there: %v", err)
	}
}
