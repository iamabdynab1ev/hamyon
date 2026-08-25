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

// Смена пароля обязана увеличивать поколение токенов: по нему обрываются
// токены, выписанные раньше. Без этого потерянный телефон продолжал бы работать
// до конца месячного срока жизни токена.
func TestPasswordChangeBumpsTokenVersion(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")
	before, err := repo.UserByID(ctx, boss.ID)
	if err != nil {
		t.Fatalf("user by id: %v", err)
	}
	// У новой записи поколение нулевое: токены, выписанные до появления
	// счётчика, тоже читаются как нулевые и продолжают работать.
	if before.TokenVersion != 0 {
		t.Fatalf("у новой записи поколение %d, want 0", before.TokenVersion)
	}

	if err := repo.SetPassword(ctx, boss.ID, "new-hash"); err != nil {
		t.Fatalf("set password: %v", err)
	}
	afterOwn, err := repo.UserByID(ctx, boss.ID)
	if err != nil {
		t.Fatalf("user by id: %v", err)
	}
	if afterOwn.TokenVersion != before.TokenVersion+1 {
		t.Fatalf("смена своего пароля дала поколение %d, want %d",
			afterOwn.TokenVersion, before.TokenVersion+1)
	}

	// То же самое, когда пароль задаёт главный клиенту: у клиента могли увести
	// устройство, и старый доступ обязан оборваться так же.
	client, err := repo.JoinFamily(ctx, "CODE1", "client", "Далер", "hash")
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	if _, err := repo.ApproveMember(ctx, boss.FamilyID, client.ID); err != nil {
		t.Fatalf("approve: %v", err)
	}
	clientBefore, err := repo.UserByID(ctx, client.ID)
	if err != nil {
		t.Fatalf("user by id: %v", err)
	}
	if err := repo.SetMemberPassword(ctx, boss.FamilyID, client.ID, "reset-hash"); err != nil {
		t.Fatalf("set member password: %v", err)
	}
	clientAfter, err := repo.UserByID(ctx, client.ID)
	if err != nil {
		t.Fatalf("user by id: %v", err)
	}
	if clientAfter.TokenVersion != clientBefore.TokenVersion+1 {
		t.Fatal("сброс пароля главным не оборвал прежние токены клиента")
	}

	// Смена пароля у клиента не должна задевать главного: иначе главный
	// вылетал бы из приложения каждый раз, когда сбрасывает кому-то пароль.
	bossUntouched, err := repo.UserByID(ctx, boss.ID)
	if err != nil {
		t.Fatalf("user by id: %v", err)
	}
	if bossUntouched.TokenVersion != afterOwn.TokenVersion {
		t.Fatal("смена пароля клиенту оборвала токены главного")
	}

	// И восстановление по коду: им пользуются как раз тогда, когда доступ уже
	// потерян, — тем более нельзя оставлять чужие токены годными.
	if err := repo.ReplaceRecoveryCode(ctx, boss.ID, "recovered-hash", "fresh-recovery"); err != nil {
		t.Fatalf("replace recovery code: %v", err)
	}
	afterRecovery, err := repo.UserByID(ctx, boss.ID)
	if err != nil {
		t.Fatalf("user by id: %v", err)
	}
	if afterRecovery.TokenVersion != afterOwn.TokenVersion+1 {
		t.Fatal("восстановление доступа не оборвало прежние токены")
	}
}
