package repository

import (
	"context"
	"errors"
	"fmt"

	"hamyon/internal/domain"

	"github.com/jackc/pgx/v5"
)

// CreateAccount заводит счёт бизнеса. Идентификатор приходит из приложения —
// это walletPk счёта в его базе: свой сервер не выдумывает, иначе стороны
// говорили бы об одном счёте разными именами.
func (r *Repository) CreateAccount(ctx context.Context, familyID, id, name, memberName, joinCode string) (domain.Account, error) {
	account := domain.Account{ID: id, Name: name, MemberName: memberName, JoinCode: joinCode}
	err := r.pool.QueryRow(ctx,
		`INSERT INTO accounts (family_id, id, name, member_name, join_code)
		 VALUES ($1, $2, $3, $4, $5)
		 RETURNING created_at`,
		familyID, id, name, memberName, joinCode,
	).Scan(&account.CreatedAt)

	// Приложение повторяет запрос, когда связь оборвалась на полпути, и
	// повтором заводить второй счёт с тем же именем нельзя. Отличаем это от
	// настоящей ошибки: счёт уже есть, и вызывающий отдаст existing.
	if isUniqueViolation(err) {
		return domain.Account{}, domain.ErrAccountExists
	}
	if err != nil {
		return domain.Account{}, fmt.Errorf("repository create account: %w", err)
	}
	return account, nil
}

func (r *Repository) Accounts(ctx context.Context, familyID string) ([]domain.Account, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, name, member_name, join_code, created_at, code_used_at
		     FROM accounts
		    WHERE family_id = $1 ORDER BY created_at`,
		familyID)
	if err != nil {
		return nil, fmt.Errorf("repository accounts: %w", err)
	}
	accounts, err := pgx.CollectRows(rows, pgx.RowToStructByPos[domain.Account])
	if err != nil {
		return nil, fmt.Errorf("repository accounts: %w", err)
	}
	return accounts, nil
}

func (r *Repository) Account(ctx context.Context, familyID, id string) (domain.Account, error) {
	var account domain.Account
	err := r.pool.QueryRow(ctx,
		`SELECT id, name, member_name, join_code, created_at, code_used_at
		   FROM accounts
		  WHERE family_id = $1 AND id = $2`,
		familyID, id,
	).Scan(&account.ID, &account.Name, &account.MemberName, &account.JoinCode,
		&account.CreatedAt, &account.CodeUsedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Account{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Account{}, fmt.Errorf("repository account: %w", err)
	}
	return account, nil
}

// RenameAccount держит название счёта на сервере в согласии с приложением:
// работник видит имя своего дела ещё до того, как к нему приедут файлы.
func (r *Repository) RenameAccount(ctx context.Context, familyID, id, name string) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE accounts SET name = $3 WHERE family_id = $1 AND id = $2`,
		familyID, id, name)
	if err != nil {
		return fmt.Errorf("repository rename account: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// ReplaceAccountCode выдаёт счёту новый код приглашения. Нужен, когда прежний
// разошёлся дальше, чем следовало, и когда прежним уже воспользовались: код
// одноразовый, и работнику, сменившему телефон, нужен свежий.
//
// Уже работающих замена не трогает — у них своя пара для входа, а код им больше
// не нужен. Прийти по старому нельзя.
func (r *Repository) ReplaceAccountCode(ctx context.Context, familyID, id, joinCode string) (domain.Account, error) {
	var account domain.Account
	err := r.pool.QueryRow(ctx,
		`UPDATE accounts SET join_code = $3, code_used_at = NULL
		  WHERE family_id = $1 AND id = $2
		 RETURNING id, name, member_name, join_code, created_at, code_used_at`,
		familyID, id, joinCode,
	).Scan(&account.ID, &account.Name, &account.MemberName, &account.JoinCode,
		&account.CreatedAt, &account.CodeUsedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Account{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Account{}, fmt.Errorf("repository replace account code: %w", err)
	}
	return account, nil
}

// DeleteAccount закрывает дело. Работникам этого дела закрывается и доступ.
//
// Выгонять человека из семьи из-за закрытого бизнеса нельзя — руководитель
// может дать ему другое дело, и запись со всей её историей должна сохраниться.
// Но и оставлять его работать нельзя: внешний ключ снимает привязку к счёту, а
// без привязки человек считается тем, кого позвали общим кодом семьи, — то есть
// видящим и правящим все дела разом. Закрытие одного бизнеса тихо давало бы
// доступ ко всем остальным.
//
// Поэтому доступ закрываем явно. Руководитель откроет его обратно, когда решит,
// за какое дело человек возьмётся дальше.
func (r *Repository) DeleteAccount(ctx context.Context, familyID, id string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("repository delete account: %w", err)
	}
	defer tx.Rollback(ctx)

	// Сначала люди, потом сам счёт: после удаления счёта привязка уже снята
	// внешним ключом, и найти этих людей было бы не по чему.
	if _, err := tx.Exec(ctx,
		`UPDATE users SET status = 'disabled'
		  WHERE family_id = $1 AND account_id = $2 AND role <> 'owner'`,
		familyID, id); err != nil {
		return fmt.Errorf("repository close account access: %w", err)
	}

	tag, err := tx.Exec(ctx,
		`DELETE FROM accounts WHERE family_id = $1 AND id = $2`, familyID, id)
	if err != nil {
		return fmt.Errorf("repository delete account: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("repository delete account commit: %w", err)
	}
	return nil
}

// EnterByAccountCode впускает работника по коду дела — без регистрации.
//
// Раньше пришедший по коду заводил себе логин, пароль и вписывал имя, а потом
// ждал согласия руководителя. Всё это лишнее: руководитель, открывая дело, уже
// написал, кто в нём работает, и второй раз подтверждать нечего. Человеку
// остаётся ввести код.
//
// Ни логина, ни пароля он не придумывает — их заводит сервер и отдаёт
// приложению, чтобы то молча перевошло, когда истечёт срок токена. Человек этой
// пары не видит: для него вход был один раз.
//
// Код гасится тем же запросом, которым ищется. Разнеси мы это на «проверить» и
// «пометить», двое, набравшие код одновременно, оба прошли бы проверку и оба
// оказались бы в одном кабинете под разными записями.
func (r *Repository) EnterByAccountCode(ctx context.Context, joinCode, login, passwordHash string) (domain.User, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.User{}, fmt.Errorf("repository enter by code: %w", err)
	}
	defer tx.Rollback(ctx)

	var familyID, accountID, memberName string
	err = tx.QueryRow(ctx,
		`UPDATE accounts SET code_used_at = now()
		  WHERE join_code = $1 AND code_used_at IS NULL
		 RETURNING family_id, id, member_name`,
		joinCode,
	).Scan(&familyID, &accountID, &memberName)
	if errors.Is(err, pgx.ErrNoRows) {
		// Кода нет или им уже вошли — снаружи это одно и то же: код не работает.
		// Разделять ответы нельзя, иначе по ним можно перебирать чужие коды.
		return domain.User{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("repository enter by code lookup: %w", err)
	}

	// Счёт проставляется той же вставкой, что заводит человека: отдельным
	// обновлением он при сбое остался бы в семье без счёта — то есть видел бы
	// всё, хотя звали его в одно дело.
	user, err := insertUserWithRecovery(ctx, tx, familyID, login, memberName,
		passwordHash, domain.RoleMember, domain.StatusActive, "", accountID)
	if err != nil {
		return domain.User{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.User{}, fmt.Errorf("repository enter by code commit: %w", err)
	}
	return user, nil
}

// SetMemberAccount переводит работника на другое дело.
//
// Привязка ставилась только при регистрации, и поменять её было нечем: дал не
// тот код, закрыл бизнес, решил поменять людей местами — и упёрся. Живой
// человек меняет дела чаще, чем заводит новую учётную запись.
//
// Пустой accountID снимает привязку: тогда человек видит все дела, как
// позванный общим кодом семьи. Это осознанное действие руководителя, а не
// побочный след — потому и отдельный вызов.
//
// Прежние записи работника остаются в старом деле, и трогать их он больше не
// сможет. Так и надо: он этим делом больше не занимается, а история дела
// принадлежит делу, а не человеку.
func (r *Repository) SetMemberAccount(ctx context.Context, familyID, userID, accountID string) error {
	// Руководителя за дело не закрепляем: он ведёт все.
	tag, err := r.pool.Exec(ctx,
		`UPDATE users SET account_id = $3
		  WHERE id = $1 AND family_id = $2 AND role <> 'owner'`,
		userID, familyID, nullIfEmpty(accountID))
	if err != nil {
		// Счёта нет в этой семье — внешний ключ не даст записать. Для
		// вызывающего это «не найдено», а не поломка.
		if isForeignKeyViolation(err) {
			return domain.ErrNotFound
		}
		return fmt.Errorf("repository set member account: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
