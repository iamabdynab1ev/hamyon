package repository

import (
	"context"
	"errors"
	"testing"

	"hamyon/internal/domain"
)

func TestJoiningWaitsForApproval(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")

	// Человек регистрируется по коду главного и сразу работать не может:
	// деньги даёт главный, и кого пускать к себе в отчёт, решает он.
	client, err := repo.JoinFamily(ctx, "CODE1", "client", "Далер Раҳимов", "hash")
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	if client.Status != domain.StatusPending {
		t.Fatalf("status = %q, want pending", client.Status)
	}
	if client.IsActive() {
		t.Fatal("a person who was not approved yet can already work")
	}

	// Главный видит запрос у себя.
	requests, err := repo.PendingMembers(ctx, boss.FamilyID)
	if err != nil {
		t.Fatalf("pending: %v", err)
	}
	if len(requests) != 1 || requests[0].Name != "Далер Раҳимов" {
		t.Fatalf("requests = %+v", requests)
	}

	// Пока не подтвердили, в списке работающих его нет.
	members, err := repo.Members(ctx, boss.FamilyID)
	if err != nil {
		t.Fatalf("members: %v", err)
	}
	for _, m := range members {
		if m.ID == client.ID && m.IsActive() {
			t.Fatal("an unapproved person is listed as working")
		}
	}
}

func TestApproveOpensAccess(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")
	client, err := repo.JoinFamily(ctx, "CODE1", "client", "Далер", "hash")
	if err != nil {
		t.Fatalf("join: %v", err)
	}

	approved, err := repo.ApproveMember(ctx, boss.FamilyID, client.ID)
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if !approved.IsActive() {
		t.Fatalf("status after approval = %q", approved.Status)
	}

	// Запрос из списка ожидающих исчез.
	requests, err := repo.PendingMembers(ctx, boss.FamilyID)
	if err != nil {
		t.Fatalf("pending: %v", err)
	}
	if len(requests) != 0 {
		t.Fatalf("%d requests left after approval", len(requests))
	}

	// Второй раз подтверждать нечего.
	if _, err := repo.ApproveMember(ctx, boss.FamilyID, client.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("approving twice gave %v", err)
	}
}

func TestRejectRemovesTheRequest(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")
	client, err := repo.JoinFamily(ctx, "CODE1", "client", "Далер", "hash")
	if err != nil {
		t.Fatalf("join: %v", err)
	}

	if err := repo.RejectMember(ctx, boss.FamilyID, client.ID); err != nil {
		t.Fatalf("reject: %v", err)
	}

	if _, err := repo.UserByID(ctx, client.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("the person is still there: %v", err)
	}
	// Логин освободился — человек может попробовать снова.
	if _, err := repo.JoinFamily(ctx, "CODE1", "client", "Далер", "hash"); err != nil {
		t.Fatalf("could not register again after a refusal: %v", err)
	}
}

func TestApprovalStaysInsideTheFamily(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	makeFamily(t, repo, "1")
	stranger := makeFamily(t, repo, "2")

	client, err := repo.JoinFamily(ctx, "CODE1", "client", "Далер", "hash")
	if err != nil {
		t.Fatalf("join: %v", err)
	}

	// Чужой главный не должен ни подтвердить, ни отклонить чужой запрос.
	if _, err := repo.ApproveMember(ctx, stranger.FamilyID, client.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a stranger approved someone else's request: %v", err)
	}
	if err := repo.RejectMember(ctx, stranger.FamilyID, client.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a stranger refused someone else's request: %v", err)
	}

	// И в своём списке запросов его не видит.
	requests, err := repo.PendingMembers(ctx, stranger.FamilyID)
	if err != nil {
		t.Fatalf("pending: %v", err)
	}
	if len(requests) != 0 {
		t.Fatalf("a stranger sees %d requests", len(requests))
	}
}

func TestApprovedPersonCannotBeRejected(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")
	client, err := repo.JoinFamily(ctx, "CODE1", "client", "Далер", "hash")
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	if _, err := repo.ApproveMember(ctx, boss.FamilyID, client.ID); err != nil {
		t.Fatalf("approve: %v", err)
	}

	// Отказ удаляет запись. Работающего человека так убирать нельзя — у него уже
	// есть операции, и для этого есть отключение доступа.
	if err := repo.RejectMember(ctx, boss.FamilyID, client.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("an approved person was deleted by a refusal: %v", err)
	}
	if _, err := repo.UserByID(ctx, client.ID); err != nil {
		t.Fatalf("the approved person disappeared: %v", err)
	}
}

func TestRemoveMemberTakesEverythingWithThem(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")
	client, err := repo.JoinFamily(ctx, "CODE1", "client", "Далер", "hash")
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	if _, err := repo.ApproveMember(ctx, boss.FamilyID, client.ID); err != nil {
		t.Fatalf("approve: %v", err)
	}

	if err := repo.UpsertSyncFile(ctx, boss.FamilyID, client.ID,
		"sync-client.sqlite", "sync", "key-1", 100, false); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if _, err := repo.CreateAttachment(ctx, boss.FamilyID, client.ID,
		"public-1", "чек.jpg", "image/jpeg", "key-2", 200); err != nil {
		t.Fatalf("attachment: %v", err)
	}
	if _, err := repo.AddComment(ctx, boss.FamilyID, client.ID, "tx-1", "мой ответ"); err != nil {
		t.Fatalf("comment: %v", err)
	}

	storageKeys, err := repo.RemoveMember(ctx, boss.FamilyID, client.ID)
	if err != nil {
		t.Fatalf("remove: %v", err)
	}

	// Ключи содержимого обязаны вернуться наверх: строки из базы уносит каскад,
	// а файлы на диске удалить больше некому — записей о них уже нет.
	if len(storageKeys) != 2 {
		t.Fatalf("вернулось %d ключей файлов, ждали 2: %v", len(storageKeys), storageKeys)
	}
	returned := map[string]bool{}
	for _, key := range storageKeys {
		returned[key] = true
	}
	if !returned["key-1"] || !returned["key-2"] {
		t.Fatalf("вернулись не те ключи: %v", storageKeys)
	}

	// Человек исчез вместе со своими файлами и сообщениями.
	if _, err := repo.UserByID(ctx, client.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("the person is still there: %v", err)
	}
	files, err := repo.SyncFiles(ctx, boss.FamilyID, "")
	if err != nil {
		t.Fatalf("sync files: %v", err)
	}
	if len(files) != 0 {
		t.Fatalf("%d files left behind", len(files))
	}
	comments, err := repo.Comments(ctx, boss.FamilyID, boss.ID, "tx-1")
	if err != nil {
		t.Fatalf("comments: %v", err)
	}
	if len(comments) != 0 {
		t.Fatalf("%d comments left behind", len(comments))
	}

	// Главного удалить нельзя: семья осталась бы без того, кто ею управляет.
	if _, err := repo.RemoveMember(ctx, boss.FamilyID, boss.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("the owner was removed: %v", err)
	}

	// И чужого клиента тоже.
	stranger := makeFamily(t, repo, "2")
	other, err := repo.JoinFamily(ctx, "CODE2", "other", "Чужой", "hash")
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	if _, err := repo.RemoveMember(ctx, boss.FamilyID, other.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("someone else's client was removed: %v", err)
	}
	_ = stranger
}
