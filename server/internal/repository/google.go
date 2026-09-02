package repository

import (
	"context"
	"errors"
	"fmt"

	"hamyon/internal/domain"

	"github.com/jackc/pgx/v5"
)

// UserByGoogleSub ищет по постоянному идентификатору человека у Google. Почту
// человек может сменить, этот идентификатор — нет, поэтому узнаём своего по нему.
func (r *Repository) UserByGoogleSub(ctx context.Context, googleSub string) (domain.User, error) {
	return r.scanUser(ctx,
		`SELECT id, family_id, login, name, role, status, created_at
		   FROM users WHERE google_sub = $1`, googleSub)
}

// UserByEmail ищет того, кто уже заведён с этой почтой — как значением почты
// или как логином. По ней прежняя запись с паролем связывается со входом через
// Google, чтобы у человека не появилось двух разных учётных записей.
func (r *Repository) UserByEmail(ctx context.Context, email string) (domain.User, error) {
	return r.scanUser(ctx,
		`SELECT id, family_id, login, name, role, status, created_at
		   FROM users WHERE lower(email) = lower($1) OR login = lower($1)`, email)
}

func (r *Repository) scanUser(ctx context.Context, query string, arg string) (domain.User, error) {
	var user domain.User
	err := r.pool.QueryRow(ctx, query, arg).Scan(&user.ID, &user.FamilyID, &user.Login,
		&user.Name, &user.Role, &user.Status, &user.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("repository find user: %w", err)
	}
	return user, nil
}

// AttachGoogle привязывает вход через Google к уже существующей записи. Пароль
// при этом остаётся: человек заходит как ему удобнее и попадает туда же.
func (r *Repository) AttachGoogle(ctx context.Context, userID, googleSub, email string) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE users SET google_sub = $2, email = COALESCE(email, $3) WHERE id = $1`,
		userID, googleSub, nullIfEmpty(email),
	)
	if err != nil {
		return fmt.Errorf("repository attach google: %w", err)
	}
	return nil
}

// CreateFamilyWithGoogleOwner заводит того, кто пришёл через Google и никакого
// кода не вводил: он сам себе главный, как и при обычной регистрации.
func (r *Repository) CreateFamilyWithGoogleOwner(ctx context.Context, familyName, joinCode, login, name, googleSub, email string) (domain.User, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.User{}, fmt.Errorf("repository create google family begin: %w", err)
	}
	defer tx.Rollback(ctx)

	var familyID string
	if err := tx.QueryRow(ctx,
		`INSERT INTO families (name, join_code) VALUES ($1, $2) RETURNING id`,
		familyName, joinCode,
	).Scan(&familyID); err != nil {
		return domain.User{}, fmt.Errorf("repository create google family: %w", err)
	}

	user, err := insertGoogleUser(ctx, tx, familyID, login, name, googleSub, email,
		domain.RoleOwner, domain.StatusActive)
	if err != nil {
		return domain.User{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.User{}, fmt.Errorf("repository create google family commit: %w", err)
	}
	return user, nil
}

// JoinFamilyWithGoogle заводит пришедшего по коду. Работать он сможет, только
// когда главный подтвердит — как и при регистрации с паролем.
// JoinFamilyWithGoogle пускает по коду того, кто входит через Google. Код может
// быть двух видов, и человек не обязан знать, какой ему дали: код счёта
// закрепляет за одним делом, общий код семьи пускает ко всему. Ищем сначала
// среди счетов — так же, как при входе по паролю.
//
// Раньше здесь искали только среди семей, и работник, которому дали код дела,
// получал «семья не найдена» при верном коде.
func (r *Repository) JoinFamilyWithGoogle(ctx context.Context, joinCode, login, name, googleSub, email string) (domain.User, error) {
	// Только общий код семьи. Код дела сюда не подходит: по нему входят без
	// регистрации и ровно один раз — иначе через Google можно было бы войти по
	// уже погашенному коду, минуя счётчик, ради которого его и гасят.
	var familyID string
	err := r.pool.QueryRow(ctx,
		`SELECT id FROM families WHERE join_code = $1`, joinCode,
	).Scan(&familyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("repository google join lookup: %w", err)
	}

	return insertGoogleUser(ctx, r.pool, familyID, login, name, googleSub, email,
		domain.RoleMember, domain.StatusPending)
}

func insertGoogleUser(ctx context.Context, q querier, familyID, login, name, googleSub, email string, role domain.Role, status domain.Status) (domain.User, error) {
	return insertGoogleUserInAccount(ctx, q, familyID, login, name, googleSub, email, role, status, "")
}

func insertGoogleUserInAccount(ctx context.Context, q querier, familyID, login, name, googleSub, email string, role domain.Role, status domain.Status, accountID string) (domain.User, error) {
	user := domain.User{FamilyID: familyID, Login: login, Name: name, Role: role, AccountID: accountID}
	err := q.QueryRow(ctx,
		`INSERT INTO users (family_id, login, name, role, status, google_sub, email,
		                    account_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		 RETURNING id, status, created_at`,
		familyID, login, name, role, status, googleSub, nullIfEmpty(email),
		nullIfEmpty(accountID),
	).Scan(&user.ID, &user.Status, &user.CreatedAt)

	if isUniqueViolation(err) {
		return domain.User{}, domain.ErrLoginTaken
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("repository insert google user: %w", err)
	}
	return user, nil
}

func nullIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}
