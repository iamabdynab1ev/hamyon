package repository

import (
	"context"
	"errors"
	"testing"

	"hamyon/internal/domain"
)

func TestRemoveMemberTakesEverythingWithThem(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")
	client := makeWorker(t, repo, boss, "1", "Далер")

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
	other := makeWorker(t, repo, stranger, "2", "Чужой")
	if _, err := repo.RemoveMember(ctx, boss.FamilyID, other.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("someone else's client was removed: %v", err)
	}
	_ = stranger
}
