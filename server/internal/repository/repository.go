package repository

import (
	"context"
	"errors"
	"fmt"

	"hamyon/internal/domain"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	uniqueViolation     = "23505"
	foreignKeyViolation = "23503"
)

type Repository struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

// CreateFamilyWithOwner заводит семью и её владельца одной транзакцией: семья без
// владельца никому не нужна, а владелец без семьи не смог бы войти.
func (r *Repository) CreateFamilyWithOwner(ctx context.Context, familyName, joinCode, login, name, passwordHash string) (domain.User, error) {
	return r.CreateFamilyWithOwnerAndRecovery(ctx, familyName, joinCode, login, name, passwordHash, "")
}

// CreateFamilyWithOwnerAndRecovery заводит главного вместе с кодом
// восстановления: помочь ему забыть пароль больше некому.
func (r *Repository) CreateFamilyWithOwnerAndRecovery(ctx context.Context, familyName, joinCode, login, name, passwordHash, recoveryHash string) (domain.User, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.User{}, fmt.Errorf("repository create family begin: %w", err)
	}
	defer tx.Rollback(ctx)

	var familyID string
	err = tx.QueryRow(ctx,
		`INSERT INTO families (name, join_code) VALUES ($1, $2) RETURNING id`,
		familyName, joinCode,
	).Scan(&familyID)
	if err != nil {
		return domain.User{}, fmt.Errorf("repository create family: %w", err)
	}

	user, err := insertUserWithRecovery(ctx, tx, familyID, login, name, passwordHash,
		domain.RoleOwner, domain.StatusActive, recoveryHash, "")
	if err != nil {
		return domain.User{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.User{}, fmt.Errorf("repository create family commit: %w", err)
	}
	return user, nil
}

// LinkToFamily переводит уже зарегистрированного человека в семью того, чей код
// он ввёл. Тот, кто дал код, остаётся главным — новичок входит участником.
//
// Перейти можно, только пока человек один в своей семье: если он успел позвать
// к себе других, уход оставил бы их без главного.
func (r *Repository) LinkToFamily(ctx context.Context, userID, joinCode string) (domain.User, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.User{}, fmt.Errorf("repository link begin: %w", err)
	}
	defer tx.Rollback(ctx)

	var currentFamilyID string
	var currentRole domain.Role
	if err := tx.QueryRow(ctx,
		`SELECT family_id, role FROM users WHERE id = $1`, userID,
	).Scan(&currentFamilyID, &currentRole); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrNotFound
		}
		return domain.User{}, fmt.Errorf("repository link current family: %w", err)
	}

	// Код может быть двух видов, и человек не обязан знать, какой ему дали.
	// Код счёта закрепляет за одним делом, общий код семьи пускает ко всему.
	// Ищем сначала среди счетов: это самый частый случай.
	var targetFamilyID, targetAccountID string
	err = tx.QueryRow(ctx,
		`SELECT family_id, id FROM accounts WHERE join_code = $1`, joinCode,
	).Scan(&targetFamilyID, &targetAccountID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx,
			`SELECT id, '' FROM families WHERE join_code = $1`, joinCode,
		).Scan(&targetFamilyID, &targetAccountID)
	}
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrNotFound
		}
		return domain.User{}, fmt.Errorf("repository link target: %w", err)
	}

	if targetFamilyID == currentFamilyID {
		return domain.User{}, domain.ErrAlreadyInFamily
	}

	var others int
	if err := tx.QueryRow(ctx,
		`SELECT count(*) FROM users WHERE family_id = $1 AND id <> $2`,
		currentFamilyID, userID,
	).Scan(&others); err != nil {
		return domain.User{}, fmt.Errorf("repository link count others: %w", err)
	}
	// Уйти не может только главный, за которым идут люди: они остались бы без
	// того, кто ими управляет. Участник уходит свободно.
	if currentRole == domain.RoleOwner && others > 0 {
		return domain.User{}, domain.ErrHasOwnMembers
	}

	var user domain.User
	if err := tx.QueryRow(ctx,
		`UPDATE users SET family_id = $1, role = 'member', status = 'pending',
		        account_id = $3
		  WHERE id = $2
		 RETURNING id, family_id, login, name, role, status, created_at,
		           coalesce(account_id, '')`,
		targetFamilyID, userID, nullIfEmpty(targetAccountID),
	).Scan(&user.ID, &user.FamilyID, &user.Login, &user.Name,
		&user.Role, &user.Status, &user.CreatedAt, &user.AccountID); err != nil {
		return domain.User{}, fmt.Errorf("repository link move user: %w", err)
	}

	// Удаляем прежнюю семью, только если в ней никого не осталось: вместе с ней
	// уходят её файлы синхронизации и вложения. Когда уходит участник, семья
	// продолжает жить, и удалить её означало бы стереть данные всех остальных.
	if others == 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM families WHERE id = $1`, currentFamilyID); err != nil {
			return domain.User{}, fmt.Errorf("repository link drop old family: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.User{}, fmt.Errorf("repository link commit: %w", err)
	}
	return user, nil
}

func (r *Repository) JoinFamily(ctx context.Context, joinCode, login, name, passwordHash string) (domain.User, error) {
	var familyID string
	err := r.pool.QueryRow(ctx, `SELECT id FROM families WHERE join_code = $1`, joinCode).Scan(&familyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("repository join family lookup: %w", err)
	}
	return insertUser(ctx, r.pool, familyID, login, name, passwordHash, domain.RoleMember, domain.StatusPending)
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func insertUser(ctx context.Context, q querier, familyID, login, name, passwordHash string, role domain.Role, status domain.Status) (domain.User, error) {
	return insertUserWithRecovery(ctx, q, familyID, login, name, passwordHash, role, status, "", "")
}

func insertUserWithRecovery(ctx context.Context, q querier, familyID, login, name, passwordHash string, role domain.Role, status domain.Status, recoveryHash, accountID string) (domain.User, error) {
	user := domain.User{FamilyID: familyID, Login: login, Name: name, Role: role, AccountID: accountID}
	err := q.QueryRow(ctx,
		`INSERT INTO users (family_id, login, name, password_hash, role, status,
		                    recovery_code_hash, account_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		 RETURNING id, status, created_at`,
		familyID, login, name, passwordHash, role, status,
		nullIfEmpty(recoveryHash), nullIfEmpty(accountID),
	).Scan(&user.ID, &user.Status, &user.CreatedAt)

	if isUniqueViolation(err) {
		return domain.User{}, domain.ErrLoginTaken
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("repository insert user: %w", err)
	}
	return user, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == uniqueViolation
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == foreignKeyViolation
}

func (r *Repository) UserByLogin(ctx context.Context, login string) (domain.User, string, error) {
	var user domain.User
	var passwordHash string
	err := r.pool.QueryRow(ctx,
		`SELECT id, family_id, login, name, password_hash, role, status, created_at,
		        token_version, coalesce(account_id, '')
		   FROM users WHERE login = $1`,
		login,
	).Scan(&user.ID, &user.FamilyID, &user.Login, &user.Name, &passwordHash,
		&user.Role, &user.Status, &user.CreatedAt, &user.TokenVersion, &user.AccountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, "", domain.ErrNotFound
	}
	if err != nil {
		return domain.User{}, "", fmt.Errorf("repository user by login: %w", err)
	}
	return user, passwordHash, nil
}

func (r *Repository) UserByID(ctx context.Context, id string) (domain.User, error) {
	var user domain.User
	err := r.pool.QueryRow(ctx,
		`SELECT id, family_id, login, name, role, status, created_at, token_version,
		        coalesce(account_id, '')
		   FROM users WHERE id = $1`,
		id,
	).Scan(&user.ID, &user.FamilyID, &user.Login, &user.Name, &user.Role, &user.Status,
		&user.CreatedAt, &user.TokenVersion, &user.AccountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("repository user by id: %w", err)
	}
	return user, nil
}

func (r *Repository) Family(ctx context.Context, id string) (domain.Family, error) {
	var family domain.Family
	err := r.pool.QueryRow(ctx,
		`SELECT id, name, join_code, created_at FROM families WHERE id = $1`, id,
	).Scan(&family.ID, &family.Name, &family.JoinCode, &family.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Family{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Family{}, fmt.Errorf("repository family: %w", err)
	}
	return family, nil
}

func (r *Repository) Members(ctx context.Context, familyID string) ([]domain.User, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, family_id, login, name, role, status, created_at,
		        coalesce(account_id, '')
		   FROM users WHERE family_id = $1 ORDER BY role, created_at`,
		familyID,
	)
	if err != nil {
		return nil, fmt.Errorf("repository members: %w", err)
	}
	defer rows.Close()

	members := make([]domain.User, 0, 8)
	for rows.Next() {
		var user domain.User
		if err := rows.Scan(&user.ID, &user.FamilyID, &user.Login, &user.Name,
			&user.Role, &user.Status, &user.CreatedAt, &user.AccountID); err != nil {
			return nil, fmt.Errorf("repository members scan: %w", err)
		}
		members = append(members, user)
	}
	return members, rows.Err()
}

func (r *Repository) SetMemberActive(ctx context.Context, familyID, userID string, active bool) error {
	status := domain.StatusDisabled
	if active {
		status = domain.StatusActive
	}
	tag, err := r.pool.Exec(ctx,
		`UPDATE users SET status = $1 WHERE id = $2 AND family_id = $3 AND role <> 'owner'`,
		status, userID, familyID,
	)
	if err != nil {
		return fmt.Errorf("repository set member active: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// UpsertSyncFile записывает метаданные выложенного файла. Перезаписать чужой
// файл участник не может: каждое устройство выкладывает только своё, а чужое
// имя означало бы попытку затереть чужие изменения. Владельцу семьи можно.
func (r *Repository) UpsertSyncFile(ctx context.Context, familyID, userID, name, kind, storageKey string, size int64, isOwner bool) error {
	var id string
	err := r.pool.QueryRow(ctx,
		`INSERT INTO sync_files (family_id, user_id, name, kind, size_bytes, storage_key)
		 VALUES ($1, $2, $3, $4, $5, $6)
		 ON CONFLICT (family_id, name) DO UPDATE
		 SET user_id = EXCLUDED.user_id,
		     kind = EXCLUDED.kind,
		     size_bytes = EXCLUDED.size_bytes,
		     storage_key = EXCLUDED.storage_key,
		     updated_at = now()
		 WHERE sync_files.user_id = EXCLUDED.user_id OR $7
		 RETURNING id`,
		familyID, userID, name, kind, size, storageKey, isOwner,
	).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrForbidden
	}
	if err != nil {
		return fmt.Errorf("repository upsert sync file: %w", err)
	}
	return nil
}

// FamilyStorageUsage считает, сколько места занимают файлы семьи. Имя из
// excludeSyncName не учитывается: при перезаписи старый файл освобождает место.
func (r *Repository) FamilyStorageUsage(ctx context.Context, familyID, excludeSyncName string) (int64, error) {
	var used int64
	err := r.pool.QueryRow(ctx,
		`SELECT COALESCE((SELECT SUM(size_bytes) FROM sync_files
		                   WHERE family_id = $1 AND name <> $2), 0)
		      + COALESCE((SELECT SUM(size_bytes) FROM attachments
		                   WHERE family_id = $1), 0)`,
		familyID, excludeSyncName,
	).Scan(&used)
	if err != nil {
		return 0, fmt.Errorf("repository family storage usage: %w", err)
	}
	return used, nil
}

// SyncFiles возвращает файлы семьи вместе с именем владельца устройства, чтобы
// приложение могло показать, чьи именно изменения оно подтягивает.
func (r *Repository) SyncFiles(ctx context.Context, familyID, kind string) ([]domain.SyncFile, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT f.id, f.name, f.kind, f.size_bytes, f.user_id, u.name, f.updated_at
		   FROM sync_files f
		   JOIN users u ON u.id = f.user_id
		  WHERE f.family_id = $1 AND ($2 = '' OR f.kind = $2)
		  ORDER BY f.updated_at DESC`,
		familyID, kind,
	)
	if err != nil {
		return nil, fmt.Errorf("repository sync files: %w", err)
	}
	defer rows.Close()

	files := make([]domain.SyncFile, 0, 8)
	for rows.Next() {
		var file domain.SyncFile
		if err := rows.Scan(&file.ID, &file.Name, &file.Kind, &file.SizeBytes,
			&file.OwnerID, &file.OwnerName, &file.UpdatedAt); err != nil {
			return nil, fmt.Errorf("repository sync files scan: %w", err)
		}
		files = append(files, file)
	}
	return files, rows.Err()
}

func (r *Repository) SyncFileByName(ctx context.Context, familyID, name string) (domain.SyncFile, string, error) {
	var file domain.SyncFile
	var storageKey string
	err := r.pool.QueryRow(ctx,
		`SELECT f.id, f.name, f.kind, f.size_bytes, f.user_id, u.name, f.updated_at, f.storage_key
		   FROM sync_files f
		   JOIN users u ON u.id = f.user_id
		  WHERE f.family_id = $1 AND f.name = $2`,
		familyID, name,
	).Scan(&file.ID, &file.Name, &file.Kind, &file.SizeBytes, &file.OwnerID,
		&file.OwnerName, &file.UpdatedAt, &storageKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.SyncFile{}, "", domain.ErrNotFound
	}
	if err != nil {
		return domain.SyncFile{}, "", fmt.Errorf("repository sync file by name: %w", err)
	}
	return file, storageKey, nil
}

func (r *Repository) DeleteSyncFile(ctx context.Context, familyID, name string) (string, error) {
	var storageKey string
	err := r.pool.QueryRow(ctx,
		`DELETE FROM sync_files WHERE family_id = $1 AND name = $2 RETURNING storage_key`,
		familyID, name,
	).Scan(&storageKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", domain.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("repository delete sync file: %w", err)
	}
	return storageKey, nil
}

func (r *Repository) CreateAttachment(ctx context.Context, familyID, userID, publicKey, name, mimeType, storageKey string, size int64) (domain.Attachment, error) {
	attachment := domain.Attachment{
		PublicKey: publicKey,
		Name:      name,
		MimeType:  mimeType,
		SizeBytes: size,
	}
	err := r.pool.QueryRow(ctx,
		`INSERT INTO attachments (family_id, user_id, public_key, name, mime_type, size_bytes, storage_key)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)
		 RETURNING id, created_at`,
		familyID, userID, publicKey, name, mimeType, size, storageKey,
	).Scan(&attachment.ID, &attachment.CreatedAt)
	if err != nil {
		return domain.Attachment{}, fmt.Errorf("repository create attachment: %w", err)
	}
	return attachment, nil
}

// AttachmentByPublicKey ищет вложение только по ключу из ссылки: у открывающего
// её нет ни токена, ни принадлежности к семье, поэтому ключ и есть пропуск.
func (r *Repository) AttachmentByPublicKey(ctx context.Context, publicKey string) (domain.Attachment, string, error) {
	var attachment domain.Attachment
	var storageKey string
	err := r.pool.QueryRow(ctx,
		`SELECT id, public_key, name, mime_type, size_bytes, created_at, storage_key
		   FROM attachments WHERE public_key = $1`,
		publicKey,
	).Scan(&attachment.ID, &attachment.PublicKey, &attachment.Name,
		&attachment.MimeType, &attachment.SizeBytes, &attachment.CreatedAt, &storageKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Attachment{}, "", domain.ErrNotFound
	}
	if err != nil {
		return domain.Attachment{}, "", fmt.Errorf("repository attachment by key: %w", err)
	}
	return attachment, storageKey, nil
}

// PendingMembers — те, кто зарегистрировался по коду главного и ждёт согласия.
func (r *Repository) PendingMembers(ctx context.Context, familyID string) ([]domain.User, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, family_id, login, name, role, status, created_at
		   FROM users
		  WHERE family_id = $1 AND status = 'pending'
		  ORDER BY created_at`,
		familyID,
	)
	if err != nil {
		return nil, fmt.Errorf("repository pending members: %w", err)
	}
	defer rows.Close()

	return scanUsers(rows)
}

// ApproveMember открывает доступ тому, кто ждал согласия.
func (r *Repository) ApproveMember(ctx context.Context, familyID, userID string) (domain.User, error) {
	var user domain.User
	err := r.pool.QueryRow(ctx,
		`UPDATE users SET status = 'active'
		  WHERE id = $1 AND family_id = $2 AND status = 'pending'
		 RETURNING id, family_id, login, name, role, status, created_at`,
		userID, familyID,
	).Scan(&user.ID, &user.FamilyID, &user.Login, &user.Name,
		&user.Role, &user.Status, &user.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("repository approve member: %w", err)
	}
	return user, nil
}

// RejectMember отказывает в доступе и удаляет запись: человек не успел ничего
// завести, а логин освободится, если он захочет попробовать снова.
func (r *Repository) RejectMember(ctx context.Context, familyID, userID string) error {
	tag, err := r.pool.Exec(ctx,
		`DELETE FROM users WHERE id = $1 AND family_id = $2 AND status = 'pending'`,
		userID, familyID,
	)
	if err != nil {
		return fmt.Errorf("repository reject member: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

type userRows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
}

func scanUsers(rows userRows) ([]domain.User, error) {
	users := make([]domain.User, 0, 8)
	for rows.Next() {
		var user domain.User
		if err := rows.Scan(&user.ID, &user.FamilyID, &user.Login, &user.Name,
			&user.Role, &user.Status, &user.CreatedAt); err != nil {
			return nil, fmt.Errorf("repository scan user: %w", err)
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

// SetPassword меняет пароль. Прежний хеш при этом теряется, поэтому вызывать
// стоит только после проверки, что человек знает старый пароль или что меняет
// его главный.
func (r *Repository) SetPassword(ctx context.Context, userID, passwordHash string) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE users SET password_hash = $2, token_version = token_version + 1
		  WHERE id = $1`,
		userID, passwordHash)
	if err != nil {
		return fmt.Errorf("repository set password: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// SetMemberPassword — главный задаёт новый пароль своему клиенту. Восстановить
// забытый пароль иначе некому: почты у клиента может и не быть.
func (r *Repository) SetMemberPassword(ctx context.Context, familyID, userID, passwordHash string) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE users SET password_hash = $3, token_version = token_version + 1
		  WHERE id = $1 AND family_id = $2 AND role <> 'owner'`,
		userID, familyID, passwordHash)
	if err != nil {
		return fmt.Errorf("repository set member password: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// DeleteAttachment убирает вложение семьи и возвращает ключ, по которому лежит
// содержимое: без этого файлы копились бы на диске вечно.
func (r *Repository) DeleteAttachment(ctx context.Context, familyID, publicKey string) (string, error) {
	var storageKey string
	err := r.pool.QueryRow(ctx,
		`DELETE FROM attachments WHERE family_id = $1 AND public_key = $2
		 RETURNING storage_key`,
		familyID, publicKey,
	).Scan(&storageKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", domain.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("repository delete attachment: %w", err)
	}
	return storageKey, nil
}

// Attachments перечисляет вложения семьи, чтобы их было видно и можно было
// убрать ненужные.
func (r *Repository) Attachments(ctx context.Context, familyID string) ([]domain.Attachment, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, public_key, name, mime_type, size_bytes, created_at
		   FROM attachments WHERE family_id = $1 ORDER BY created_at DESC`,
		familyID,
	)
	if err != nil {
		return nil, fmt.Errorf("repository attachments: %w", err)
	}
	defer rows.Close()

	list := make([]domain.Attachment, 0, 16)
	for rows.Next() {
		var attachment domain.Attachment
		if err := rows.Scan(&attachment.ID, &attachment.PublicKey, &attachment.Name,
			&attachment.MimeType, &attachment.SizeBytes, &attachment.CreatedAt); err != nil {
			return nil, fmt.Errorf("repository scan attachment: %w", err)
		}
		list = append(list, attachment)
	}
	return list, rows.Err()
}

// RemoveMember убирает клиента насовсем: вместе с ним уходят его файлы
// синхронизации, вложения и сообщения. Отключение доступа только закрывает
// вход, а здесь человек исчезает из семьи целиком.
//
// Главного удалить нельзя: семья осталась бы без того, кто ею управляет.
// RemoveMember убирает участника и возвращает ключи всех файлов, которые за ним
// числились. Строки из sync_files и attachments уносит каскад по внешнему ключу,
// но содержимое лежит на диске, и о нём база не знает: не удали его вызывающий —
// место останется занятым навсегда, причём невидимо, потому что считается оно по
// базе, где записей уже нет.
//
// Ключи собираются в той же транзакции, что и удаление: возьми мы их раньше,
// между выборкой и удалением участник успел бы выложить ещё один файл, и тот
// остался бы на диске сиротой.
func (r *Repository) RemoveMember(ctx context.Context, familyID, userID string) ([]string, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("repository remove member: %w", err)
	}
	defer tx.Rollback(ctx)

	rows, err := tx.Query(ctx,
		`SELECT storage_key FROM sync_files WHERE user_id = $1 AND family_id = $2
		 UNION ALL
		 SELECT storage_key FROM attachments WHERE user_id = $1 AND family_id = $2`,
		userID, familyID)
	if err != nil {
		return nil, fmt.Errorf("repository remove member files: %w", err)
	}
	storageKeys, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("repository remove member files: %w", err)
	}

	tag, err := tx.Exec(ctx,
		`DELETE FROM users WHERE id = $1 AND family_id = $2 AND role <> 'owner'`,
		userID, familyID)
	if err != nil {
		return nil, fmt.Errorf("repository remove member: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, domain.ErrNotFound
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("repository remove member commit: %w", err)
	}
	return storageKeys, nil
}

// RecoveryHashFor отдаёт хеш кода восстановления. Пустая строка означает, что
// код человеку не выдавался.
func (r *Repository) RecoveryHashFor(ctx context.Context, login string) (string, string, error) {
	var userID string
	var hash *string
	err := r.pool.QueryRow(ctx,
		`SELECT id, recovery_code_hash FROM users WHERE login = $1`, login,
	).Scan(&userID, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", domain.ErrNotFound
	}
	if err != nil {
		return "", "", fmt.Errorf("repository recovery hash: %w", err)
	}
	if hash == nil {
		return userID, "", nil
	}
	return userID, *hash, nil
}

// ReplaceRecoveryCode ставит новый пароль и новый код восстановления одной
// транзакцией: прежний код одноразовый, иначе он оставался бы вечным ключом.
func (r *Repository) ReplaceRecoveryCode(ctx context.Context, userID, passwordHash, recoveryHash string) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE users SET password_hash = $2, recovery_code_hash = $3,
		        token_version = token_version + 1
		  WHERE id = $1`,
		userID, passwordHash, nullIfEmpty(recoveryHash))
	if err != nil {
		return fmt.Errorf("repository replace recovery code: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
