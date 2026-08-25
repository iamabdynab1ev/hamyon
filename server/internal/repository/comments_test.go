package repository

import (
	"context"
	"errors"
	"testing"

	"hamyon/internal/domain"
)

func TestCommentsAreADiscussion(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	owner := makeFamily(t, repo, "1")
	member, err := repo.JoinFamily(ctx, "CODE1", "mama", "Мама", "hash")
	if err != nil {
		t.Fatalf("join family: %v", err)
	}

	// Главный спрашивает прямо в операции, автор операции отвечает там же.
	question, err := repo.AddComment(ctx, owner.FamilyID, owner.ID, "tx-1", "Что это за расход?")
	if err != nil {
		t.Fatalf("add comment: %v", err)
	}
	if question.AuthorName != "Папа" {
		t.Fatalf("author name = %q", question.AuthorName)
	}
	if _, err := repo.AddComment(ctx, owner.FamilyID, member.ID, "tx-1", "Лекарства"); err != nil {
		t.Fatalf("add reply: %v", err)
	}

	comments, err := repo.Comments(ctx, owner.FamilyID, owner.ID, "tx-1")
	if err != nil {
		t.Fatalf("comments: %v", err)
	}
	if len(comments) != 2 {
		t.Fatalf("got %d comments, want 2", len(comments))
	}
	// Порядок по времени: иначе ответ оказался бы выше вопроса.
	if comments[0].Body != "Что это за расход?" || comments[1].Body != "Лекарства" {
		t.Fatalf("wrong order: %q then %q", comments[0].Body, comments[1].Body)
	}
}

func TestCommentsStayInsideTheFamily(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	first := makeFamily(t, repo, "1")
	second := makeFamily(t, repo, "2")

	if _, err := repo.AddComment(ctx, first.FamilyID, first.ID, "tx-1", "наш разговор"); err != nil {
		t.Fatalf("add comment: %v", err)
	}

	// Ключ операции у разных семей может совпасть — он выдаётся на устройстве.
	// Чужое обсуждение по такому ключу открываться не должно.
	comments, err := repo.Comments(ctx, second.FamilyID, second.ID, "tx-1")
	if err != nil {
		t.Fatalf("comments: %v", err)
	}
	if len(comments) != 0 {
		t.Fatalf("another family sees %d comments: %+v", len(comments), comments)
	}

	unread, err := repo.UnreadComments(ctx, second.FamilyID, second.ID)
	if err != nil {
		t.Fatalf("unread: %v", err)
	}
	if len(unread) != 0 {
		t.Fatalf("another family has %d unread", len(unread))
	}
}

func TestUnreadCountsOnlyOtherPeople(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	owner := makeFamily(t, repo, "1")
	member, err := repo.JoinFamily(ctx, "CODE1", "mama", "Мама", "hash")
	if err != nil {
		t.Fatalf("join family: %v", err)
	}

	if _, err := repo.AddComment(ctx, owner.FamilyID, owner.ID, "tx-1", "вопрос"); err != nil {
		t.Fatalf("add comment: %v", err)
	}

	// Своё сообщение непрочитанным быть не может.
	ownerUnread, err := repo.UnreadComments(ctx, owner.FamilyID, owner.ID)
	if err != nil {
		t.Fatalf("unread: %v", err)
	}
	if len(ownerUnread) != 0 {
		t.Fatalf("the author has %d unread of their own", len(ownerUnread))
	}

	// А у второго — должно.
	memberUnread, err := repo.UnreadComments(ctx, owner.FamilyID, member.ID)
	if err != nil {
		t.Fatalf("unread: %v", err)
	}
	if len(memberUnread) != 1 || memberUnread[0].Body != "вопрос" {
		t.Fatalf("member unread = %+v", memberUnread)
	}

	// Ответ должен вернуться непрочитанным уже главному.
	if _, err := repo.AddComment(ctx, owner.FamilyID, member.ID, "tx-1", "ответ"); err != nil {
		t.Fatalf("add reply: %v", err)
	}
	ownerUnread, err = repo.UnreadComments(ctx, owner.FamilyID, owner.ID)
	if err != nil {
		t.Fatalf("unread: %v", err)
	}
	if len(ownerUnread) != 1 || ownerUnread[0].Body != "ответ" {
		t.Fatalf("owner unread = %+v", ownerUnread)
	}
}

func TestMarkCommentsRead(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	owner := makeFamily(t, repo, "1")
	member, err := repo.JoinFamily(ctx, "CODE1", "mama", "Мама", "hash")
	if err != nil {
		t.Fatalf("join family: %v", err)
	}

	for _, body := range []string{"первый", "второй"} {
		if _, err := repo.AddComment(ctx, owner.FamilyID, owner.ID, "tx-1", body); err != nil {
			t.Fatalf("add comment: %v", err)
		}
	}
	if _, err := repo.AddComment(ctx, owner.FamilyID, owner.ID, "tx-2", "другая операция"); err != nil {
		t.Fatalf("add comment: %v", err)
	}

	if err := repo.MarkCommentsRead(ctx, owner.FamilyID, member.ID, "tx-1"); err != nil {
		t.Fatalf("mark read: %v", err)
	}

	unread, err := repo.UnreadComments(ctx, owner.FamilyID, member.ID)
	if err != nil {
		t.Fatalf("unread: %v", err)
	}
	// Открыли одно обсуждение — гаснет только оно.
	if len(unread) != 1 || unread[0].TransactionPk != "tx-2" {
		t.Fatalf("unread after reading tx-1 = %+v", unread)
	}

	// Повторное открытие не должно ломаться на уже отмеченных сообщениях.
	if err := repo.MarkCommentsRead(ctx, owner.FamilyID, member.ID, "tx-1"); err != nil {
		t.Fatalf("mark read twice: %v", err)
	}
}

func TestCommentsGoAwayWithTheFamily(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	owner := makeFamily(t, repo, "1")
	if _, err := repo.AddComment(ctx, owner.FamilyID, owner.ID, "tx-1", "текст"); err != nil {
		t.Fatalf("add comment: %v", err)
	}

	if _, err := repo.pool.Exec(ctx, `DELETE FROM families WHERE id = $1`, owner.FamilyID); err != nil {
		t.Fatalf("delete family: %v", err)
	}

	for _, table := range []string{"transaction_comments", "comment_reads"} {
		var left int
		if err := repo.pool.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&left); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if left != 0 {
			t.Fatalf("%d rows left in %s", left, table)
		}
	}
}

func TestLinkToFamily(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	// Каждый регистрируется сам и становится главным у себя.
	boss := makeFamily(t, repo, "1")
	joiner := makeFamily(t, repo, "2")
	oldFamilyID := joiner.FamilyID

	linked, err := repo.LinkToFamily(ctx, joiner.ID, "CODE1")
	if err != nil {
		t.Fatalf("link: %v", err)
	}
	// Кто дал код, тот и главный: вошедший становится участником.
	if linked.FamilyID != boss.FamilyID {
		t.Fatalf("landed in family %q, want %q", linked.FamilyID, boss.FamilyID)
	}
	if linked.Role != domain.RoleMember {
		t.Fatalf("role = %q, want member", linked.Role)
	}

	// Прежняя семья опустела и должна исчезнуть вместе со своими файлами.
	var left int
	if err := repo.pool.QueryRow(ctx,
		`SELECT count(*) FROM families WHERE id = $1`, oldFamilyID).Scan(&left); err != nil {
		t.Fatalf("count: %v", err)
	}
	if left != 0 {
		t.Fatal("the empty family was left behind")
	}
}

func TestLinkToFamilyRefusals(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")
	joiner := makeFamily(t, repo, "2")

	if _, err := repo.LinkToFamily(ctx, joiner.ID, "NOSUCHCODE"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown code gave %v", err)
	}
	// Свой собственный код — человек уже в этой семье.
	if _, err := repo.LinkToFamily(ctx, joiner.ID, "CODE2"); !errors.Is(err, domain.ErrAlreadyInFamily) {
		t.Fatalf("own code gave %v", err)
	}

	// К нему самому уже кто-то присоединился: уйдя, он оставил бы этих людей
	// без главного.
	if _, err := repo.JoinFamily(ctx, "CODE2", "syn", "Сын", "hash"); err != nil {
		t.Fatalf("join: %v", err)
	}
	if _, err := repo.LinkToFamily(ctx, joiner.ID, "CODE1"); !errors.Is(err, domain.ErrHasOwnMembers) {
		t.Fatalf("leaving with followers gave %v", err)
	}

	// А тот, кто к нему присоединился, никого за собой не тянет — ему можно.
	follower, _, err := repo.UserByLogin(ctx, "syn")
	if err != nil {
		t.Fatalf("user by login: %v", err)
	}
	if _, err := repo.LinkToFamily(ctx, follower.ID, "CODE1"); err != nil {
		t.Fatalf("a follower could not move: %v", err)
	}
	_ = boss
}

// Уходя, участник забирает только себя. Прежде здесь была ошибка: прежняя семья
// удалялась всегда, и уход одного человека сносил семью главного вместе с
// файлами синхронизации и вложениями всех остальных.
func TestLeavingDoesNotDestroyTheFamily(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")
	other := makeFamily(t, repo, "2")

	member, err := repo.JoinFamily(ctx, "CODE1", "mama", "Мама", "hash")
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	if err := repo.UpsertSyncFile(ctx, boss.FamilyID, boss.ID,
		"sync-boss.sqlite", "sync", "key-1", 100, true); err != nil {
		t.Fatalf("upsert: %v", err)
	}

	if _, err := repo.LinkToFamily(ctx, member.ID, "CODE2"); err != nil {
		t.Fatalf("member could not leave: %v", err)
	}

	// Семья главного на месте вместе со своими файлами.
	if _, err := repo.Family(ctx, boss.FamilyID); err != nil {
		t.Fatalf("the family of the owner is gone: %v", err)
	}
	files, err := repo.SyncFiles(ctx, boss.FamilyID, "")
	if err != nil {
		t.Fatalf("sync files: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("the owner has %d files left, want 1", len(files))
	}

	members, err := repo.Members(ctx, boss.FamilyID)
	if err != nil {
		t.Fatalf("members: %v", err)
	}
	if len(members) != 1 || members[0].ID != boss.ID {
		t.Fatalf("members left: %+v", members)
	}
	_ = other
}

func TestEditAndDeleteOwnCommentOnly(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")
	client, err := repo.JoinFamily(ctx, "CODE1", "client", "Далер", "hash")
	if err != nil {
		t.Fatalf("join: %v", err)
	}

	mine, err := repo.AddComment(ctx, boss.FamilyID, boss.ID, "tx-1", "было")
	if err != nil {
		t.Fatalf("add: %v", err)
	}

	if err := repo.EditComment(ctx, boss.FamilyID, boss.ID, mine.ID, "стало"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	thread, err := repo.Comments(ctx, boss.FamilyID, boss.ID, "tx-1")
	if err != nil {
		t.Fatalf("comments: %v", err)
	}
	if thread[0].Body != "стало" {
		t.Fatalf("body = %q", thread[0].Body)
	}

	// Чужое править нельзя: иначе можно было бы переписать чужой ответ и
	// предъявить его как сказанное.
	if err := repo.EditComment(ctx, boss.FamilyID, client.ID, mine.ID, "подмена"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("someone else's comment was edited: %v", err)
	}
	if err := repo.DeleteComment(ctx, boss.FamilyID, client.ID, mine.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("someone else's comment was deleted: %v", err)
	}

	if err := repo.DeleteComment(ctx, boss.FamilyID, boss.ID, mine.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	left, err := repo.Comments(ctx, boss.FamilyID, boss.ID, "tx-1")
	if err != nil {
		t.Fatalf("comments: %v", err)
	}
	if len(left) != 0 {
		t.Fatalf("%d comments left", len(left))
	}
}
