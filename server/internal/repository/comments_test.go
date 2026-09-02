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
	member := makeWorker(t, repo, owner, "1", "Мама")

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
	member := makeWorker(t, repo, owner, "1", "Мама")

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
	member := makeWorker(t, repo, owner, "1", "Мама")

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

func TestEditAndDeleteOwnCommentOnly(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")
	client := makeWorker(t, repo, boss, "1", "Далер")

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
