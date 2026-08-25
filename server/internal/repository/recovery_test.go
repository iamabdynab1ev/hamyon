package repository

import (
	"context"
	"errors"
	"testing"

	"hamyon/internal/domain"
)

func TestRecoveryCodeIsStoredAndFound(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	owner, err := repo.CreateFamilyWithOwnerAndRecovery(ctx, "Дом", "CODE1",
		"boss", "Главный", "password-hash", "recovery-hash")
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	userID, hash, err := repo.RecoveryHashFor(ctx, "boss")
	if err != nil {
		t.Fatalf("recovery hash: %v", err)
	}
	if userID != owner.ID || hash != "recovery-hash" {
		t.Fatalf("id = %q hash = %q", userID, hash)
	}

	if _, _, err := repo.RecoveryHashFor(ctx, "nobody"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown login gave %v", err)
	}
}

// У пришедшего по коду клиента кода восстановления нет: ему пароль задаёт
// главный, и второй путь туда открывать незачем.
func TestClientHasNoRecoveryCode(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	makeFamily(t, repo, "1")
	if _, err := repo.JoinFamily(ctx, "CODE1", "client", "Клиент", "hash"); err != nil {
		t.Fatalf("join: %v", err)
	}

	userID, hash, err := repo.RecoveryHashFor(ctx, "client")
	if err != nil {
		t.Fatalf("recovery hash: %v", err)
	}
	if userID == "" {
		t.Fatal("the client was not found at all")
	}
	if hash != "" {
		t.Fatalf("the client has a recovery code: %q", hash)
	}
}

func TestRecoveryCodeIsSingleUse(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	owner, err := repo.CreateFamilyWithOwnerAndRecovery(ctx, "Дом", "CODE1",
		"boss", "Главный", "old-password", "old-recovery")
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	if err := repo.ReplaceRecoveryCode(ctx, owner.ID, "new-password", "new-recovery"); err != nil {
		t.Fatalf("replace: %v", err)
	}

	_, hash, err := repo.RecoveryHashFor(ctx, "boss")
	if err != nil {
		t.Fatalf("recovery hash: %v", err)
	}
	// Прежний код обязан перестать работать: иначе он остаётся вечным ключом
	// к учётной записи, даже если о нём кто-то узнал.
	if hash != "new-recovery" {
		t.Fatalf("hash = %q, so the old code still works", hash)
	}

	_, passwordHash, err := repo.UserByLogin(ctx, "boss")
	if err != nil {
		t.Fatalf("by login: %v", err)
	}
	if passwordHash != "new-password" {
		t.Fatalf("password hash = %q", passwordHash)
	}
}
