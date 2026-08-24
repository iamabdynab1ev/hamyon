package repository

import (
	"context"
	"errors"
	"testing"

	"hamyon/internal/domain"
)

func TestGoogleUserRegistersAsOwner(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	user, err := repo.CreateFamilyWithGoogleOwner(ctx, "Отабек", "GCODE1",
		"otabek@example.com", "Отабек", "google-sub-1", "otabek@example.com")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if user.Role != domain.RoleOwner || !user.IsActive() {
		t.Fatalf("user = %+v", user)
	}

	// Повторный вход находит того же человека, а не заводит второго.
	found, err := repo.UserByGoogleSub(ctx, "google-sub-1")
	if err != nil {
		t.Fatalf("by google sub: %v", err)
	}
	if found.ID != user.ID {
		t.Fatal("a second account was created for the same person")
	}
}

func TestGoogleUserByCodeWaitsForApproval(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	makeFamily(t, repo, "1")

	client, err := repo.JoinFamilyWithGoogle(ctx, "CODE1",
		"daler@example.com", "Далер", "google-sub-2", "daler@example.com")
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	// Через Google или паролем — правило одно: пускает главный.
	if client.Status != domain.StatusPending {
		t.Fatalf("status = %q, want pending", client.Status)
	}
	if client.Role != domain.RoleMember {
		t.Fatalf("role = %q, want member", client.Role)
	}

	if _, err := repo.JoinFamilyWithGoogle(ctx, "NOSUCH",
		"other@example.com", "Кто-то", "google-sub-3", "other@example.com"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown code gave %v", err)
	}
}

// Человек завёлся с паролем, потом нажал «Войти через Google» с той же почтой.
// Это он же — должна открыться его запись, а не появиться вторая.
func TestGoogleAttachesToAnExistingAccount(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	existing, err := repo.CreateFamilyWithOwner(ctx, "Отабек", "CODE9",
		"otabek@example.com", "Отабек", "hash")
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	found, err := repo.UserByEmail(ctx, "OTABEK@example.com")
	if err != nil {
		t.Fatalf("by email: %v", err)
	}
	if found.ID != existing.ID {
		t.Fatal("the existing account was not found by email")
	}

	if err := repo.AttachGoogle(ctx, existing.ID, "google-sub-9", "otabek@example.com"); err != nil {
		t.Fatalf("attach: %v", err)
	}

	byGoogle, err := repo.UserByGoogleSub(ctx, "google-sub-9")
	if err != nil {
		t.Fatalf("by google sub: %v", err)
	}
	if byGoogle.ID != existing.ID {
		t.Fatal("google sign-in landed in a different account")
	}

	// Пароль остался: человек заходит как ему удобнее.
	_, passwordHash, err := repo.UserByLogin(ctx, "otabek@example.com")
	if err != nil {
		t.Fatalf("by login: %v", err)
	}
	if passwordHash != "hash" {
		t.Fatalf("password hash = %q, so the password was lost", passwordHash)
	}
}

func TestGoogleSubIsTakenOnlyOnce(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	if _, err := repo.CreateFamilyWithGoogleOwner(ctx, "Первый", "GCODE1",
		"first@example.com", "Первый", "google-sub-1", "first@example.com"); err != nil {
		t.Fatalf("create: %v", err)
	}

	// Одна учётная запись Google — один человек у нас.
	_, err := repo.CreateFamilyWithGoogleOwner(ctx, "Второй", "GCODE2",
		"second@example.com", "Второй", "google-sub-1", "second@example.com")
	if err == nil {
		t.Fatal("the same google account was used twice")
	}

	var families int
	if err := repo.pool.QueryRow(ctx, `SELECT count(*) FROM families`).Scan(&families); err != nil {
		t.Fatalf("count: %v", err)
	}
	if families != 1 {
		t.Fatalf("%d families exist, so a family without an owner was left behind", families)
	}
}

func TestUserByEmailFindsNobody(t *testing.T) {
	repo := newTestRepo(t)

	if _, err := repo.UserByEmail(context.Background(), "nobody@example.com"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("gave %v, want ErrNotFound", err)
	}
	if _, err := repo.UserByGoogleSub(context.Background(), "no-such-sub"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("gave %v, want ErrNotFound", err)
	}
}
