package repository

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"hamyon/internal/bootstrap"
	"hamyon/internal/domain"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Эти проверки идут к настоящему Postgres: тут проверяется сам SQL — уникальные
// ключи, каскады и условия в ON CONFLICT, — а подделка базы проверяла бы только
// саму подделку. Без TEST_DATABASE_URL они пропускаются.
//
//	docker run -d --name hamyon-test-db -e POSTGRES_PASSWORD=test \
//	  -e POSTGRES_DB=hamyon_test -p 55432:5432 postgres:16-alpine
//	TEST_DATABASE_URL='postgres://postgres:test@127.0.0.1:55432/hamyon_test?sslmode=disable' go test ./...
func newTestRepo(t *testing.T) *Repository {
	t.Helper()

	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set, skipping the database tests")
	}

	// Проверки очищают таблицы целиком, поэтому в имени базы обязано быть
	// "test". Без этого достаточно один раз оставить в переменной рабочий адрес,
	// чтобы стереть настоящие данные семьи.
	if !strings.Contains(url, "test") {
		t.Fatalf("TEST_DATABASE_URL must point at a database with \"test\" in its name, got %q", url)
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	if err := bootstrap.NewMigrator(pool).Up(ctx, "../../migrations"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// Каждая проверка начинает с чистого листа, иначе уникальный логин из
	// прошлой уронил бы следующую.
	if _, err := pool.Exec(ctx, `TRUNCATE families CASCADE`); err != nil {
		t.Fatalf("clean: %v", err)
	}

	return New(pool)
}

func makeFamily(t *testing.T, repo *Repository, suffix string) domain.User {
	t.Helper()
	owner, err := repo.CreateFamilyWithOwner(context.Background(),
		"Семья "+suffix, "CODE"+suffix, "papa"+suffix, "Папа", "hash")
	if err != nil {
		t.Fatalf("create family: %v", err)
	}
	return owner
}

// makeWorker заводит работника так, как это происходит на самом деле:
// руководитель открывает дело и называет человека, тот входит по коду. Другого
// пути в семью больше нет — ни регистрации по коду, ни согласия.
func makeWorker(t *testing.T, repo *Repository, owner domain.User, suffix, name string) domain.User {
	t.Helper()
	ctx := context.Background()
	code := "WORKCODE" + suffix
	if _, err := repo.CreateAccount(ctx, owner.FamilyID, "wallet"+suffix,
		"Дело "+suffix, name, code); err != nil {
		t.Fatalf("create account: %v", err)
	}
	worker, err := repo.EnterByAccountCode(ctx, code, "device"+suffix, "hash")
	if err != nil {
		t.Fatalf("enter by code: %v", err)
	}
	return worker
}

func TestCreateFamilyWithOwner(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	owner := makeFamily(t, repo, "1")
	if owner.Role != domain.RoleOwner {
		t.Fatalf("the first member got role %q, want owner", owner.Role)
	}
	if !owner.IsActive() {
		t.Fatal("the owner was created switched off")
	}

	family, err := repo.Family(ctx, owner.FamilyID)
	if err != nil {
		t.Fatalf("family: %v", err)
	}
	if family.JoinCode != "CODE1" {
		t.Fatalf("join code = %q", family.JoinCode)
	}
}

func TestLoginIsTakenOnlyOnce(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	makeFamily(t, repo, "1")

	_, err := repo.CreateFamilyWithOwner(ctx, "Другая", "CODE2", "papa1", "Папа", "hash")
	if !errors.Is(err, domain.ErrLoginTaken) {
		t.Fatalf("a taken login gave %v, want ErrLoginTaken", err)
	}

	// Семья, заведённая вместе с отклонённым владельцем, не должна остаться
	// висеть без него: обе записи создаются одной транзакцией.
	var families int
	if err := repo.pool.QueryRow(ctx, `SELECT count(*) FROM families`).Scan(&families); err != nil {
		t.Fatalf("count families: %v", err)
	}
	if families != 1 {
		t.Fatalf("there are %d families, so a family without an owner was left behind", families)
	}
}

// Работник попадает в семью только одним путём: руководитель открыл дело,
// назвал человека, тот вошёл по коду. Регистрации по коду и согласия больше
// нет — код работает без регистрации и один раз.
func TestWorkerEntersTheFamily(t *testing.T) {
	repo := newTestRepo(t)

	owner := makeFamily(t, repo, "1")
	member := makeWorker(t, repo, owner, "1", "Мама")

	if member.Role != domain.RoleMember {
		t.Fatalf("the joining person got role %q, want member", member.Role)
	}
	// Согласия ждать не надо: его завёл сам руководитель.
	if member.Status != domain.StatusActive {
		t.Fatalf("status = %q, want active", member.Status)
	}
	if member.FamilyID != owner.FamilyID {
		t.Fatal("the joining person landed in a different family")
	}
}

func TestSetMemberActiveCannotTouchTheOwner(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	owner := makeFamily(t, repo, "1")
	member := makeWorker(t, repo, owner, "1", "Мама")

	if err := repo.SetMemberActive(ctx, owner.FamilyID, member.ID, false); err != nil {
		t.Fatalf("switch off a member: %v", err)
	}
	switched, err := repo.UserByID(ctx, member.ID)
	if err != nil {
		t.Fatalf("user by id: %v", err)
	}
	if switched.IsActive() {
		t.Fatal("the member stayed active")
	}

	// Выключив владельца, семью было бы некому вести: доступ к управлению
	// пропал бы навсегда.
	if err := repo.SetMemberActive(ctx, owner.FamilyID, owner.ID, false); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("switching off the owner gave %v, want a refusal", err)
	}

	// Чужую семью тронуть тоже нельзя.
	other := makeFamily(t, repo, "2")
	if err := repo.SetMemberActive(ctx, other.FamilyID, member.ID, false); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("another family's owner reached this member: %v", err)
	}
}

func TestUpsertSyncFileProtectsOtherDevices(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	owner := makeFamily(t, repo, "1")
	member := makeWorker(t, repo, owner, "1", "Мама")

	const name = "sync-mama-device.sqlite"
	if err := repo.UpsertSyncFile(ctx, owner.FamilyID, member.ID, name, "sync", "key-1", 100, false); err != nil {
		t.Fatalf("member uploads its own file: %v", err)
	}

	// Своё устройство перезаписывает свой же файл сколько угодно.
	if err := repo.UpsertSyncFile(ctx, owner.FamilyID, member.ID, name, "sync", "key-1", 200, false); err != nil {
		t.Fatalf("member overwrites its own file: %v", err)
	}

	// А чужой — нет: иначе один участник стёр бы несинхронизированные
	// изменения другого.
	third := makeWorker(t, repo, owner, "3", "Сын")
	if err := repo.UpsertSyncFile(ctx, owner.FamilyID, third.ID, name, "sync", "key-2", 300, false); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("another member overwrote someone else's file: %v", err)
	}

	file, storageKey, err := repo.SyncFileByName(ctx, owner.FamilyID, name)
	if err != nil {
		t.Fatalf("sync file by name: %v", err)
	}
	if file.OwnerID != member.ID || storageKey != "key-1" || file.SizeBytes != 200 {
		t.Fatalf("the file changed after a refused upload: %+v key=%q", file, storageKey)
	}

	// Владельцу семьи можно — ему разбирать чужие остатки.
	if err := repo.UpsertSyncFile(ctx, owner.FamilyID, owner.ID, name, "sync", "key-3", 400, true); err != nil {
		t.Fatalf("the family owner could not overwrite: %v", err)
	}
}

func TestSyncFilesStayInsideTheFamily(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	first := makeFamily(t, repo, "1")
	second := makeFamily(t, repo, "2")

	const name = "sync-device.sqlite"
	if err := repo.UpsertSyncFile(ctx, first.FamilyID, first.ID, name, "sync", "key-1", 100, true); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	// Одно и то же имя в разных семьях — это разные файлы.
	if err := repo.UpsertSyncFile(ctx, second.FamilyID, second.ID, name, "sync", "key-2", 200, true); err != nil {
		t.Fatalf("the same name in another family was refused: %v", err)
	}

	files, err := repo.SyncFiles(ctx, first.FamilyID, "")
	if err != nil {
		t.Fatalf("sync files: %v", err)
	}
	if len(files) != 1 || files[0].SizeBytes != 100 {
		t.Fatalf("a family sees %d files: %+v", len(files), files)
	}
	if files[0].OwnerName != "Папа" {
		t.Fatalf("owner name = %q, want the person who uploaded", files[0].OwnerName)
	}

	if _, _, err := repo.SyncFileByName(ctx, first.FamilyID, "sync-nothing.sqlite"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a missing file gave %v", err)
	}
	if _, err := repo.DeleteSyncFile(ctx, second.FamilyID, "sync-nothing.sqlite"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("deleting a missing file gave %v", err)
	}
}

func TestSyncFilesFilterByKind(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	owner := makeFamily(t, repo, "1")
	if err := repo.UpsertSyncFile(ctx, owner.FamilyID, owner.ID, "sync-a.sqlite", "sync", "key-1", 100, true); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if err := repo.UpsertSyncFile(ctx, owner.FamilyID, owner.ID, "backup-a.sqlite", "backup", "key-2", 200, true); err != nil {
		t.Fatalf("upsert: %v", err)
	}

	for kind, want := range map[string]int{"": 2, "sync": 1, "backup": 1} {
		files, err := repo.SyncFiles(ctx, owner.FamilyID, kind)
		if err != nil {
			t.Fatalf("sync files %q: %v", kind, err)
		}
		if len(files) != want {
			t.Fatalf("kind %q gave %d files, want %d", kind, len(files), want)
		}
	}
}

func TestFamilyStorageUsage(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	owner := makeFamily(t, repo, "1")
	other := makeFamily(t, repo, "2")

	if err := repo.UpsertSyncFile(ctx, owner.FamilyID, owner.ID, "sync-a.sqlite", "sync", "key-1", 100, true); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if err := repo.UpsertSyncFile(ctx, owner.FamilyID, owner.ID, "sync-b.sqlite", "sync", "key-2", 200, true); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if _, err := repo.CreateAttachment(ctx, owner.FamilyID, owner.ID, "public-1", "photo.jpg", "image/jpeg", "key-3", 50); err != nil {
		t.Fatalf("create attachment: %v", err)
	}
	// Чужая семья не должна попадать в счёт.
	if err := repo.UpsertSyncFile(ctx, other.FamilyID, other.ID, "sync-c.sqlite", "sync", "key-4", 900, true); err != nil {
		t.Fatalf("upsert: %v", err)
	}

	used, err := repo.FamilyStorageUsage(ctx, owner.FamilyID, "")
	if err != nil {
		t.Fatalf("family storage usage: %v", err)
	}
	if used != 350 {
		t.Fatalf("usage = %d, want 350", used)
	}

	// При перезаписи файла его прежний размер освобождается, иначе семья
	// упёрлась бы в потолок, ничего не добавляя.
	used, err = repo.FamilyStorageUsage(ctx, owner.FamilyID, "sync-b.sqlite")
	if err != nil {
		t.Fatalf("family storage usage: %v", err)
	}
	if used != 150 {
		t.Fatalf("usage without the replaced file = %d, want 150", used)
	}
}

func TestFamilyStorageUsageOfAnEmptyFamily(t *testing.T) {
	repo := newTestRepo(t)

	owner := makeFamily(t, repo, "1")
	used, err := repo.FamilyStorageUsage(context.Background(), owner.FamilyID, "")
	if err != nil {
		t.Fatalf("family storage usage: %v", err)
	}
	if used != 0 {
		t.Fatalf("an empty family uses %d bytes", used)
	}
}

func TestAttachmentByPublicKey(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	owner := makeFamily(t, repo, "1")
	created, err := repo.CreateAttachment(ctx, owner.FamilyID, owner.ID,
		"public-1", "чек.jpg", "image/jpeg", "key-1", 42)
	if err != nil {
		t.Fatalf("create attachment: %v", err)
	}

	found, storageKey, err := repo.AttachmentByPublicKey(ctx, "public-1")
	if err != nil {
		t.Fatalf("attachment by public key: %v", err)
	}
	if found.ID != created.ID || found.Name != "чек.jpg" || storageKey != "key-1" {
		t.Fatalf("found a different attachment: %+v", found)
	}

	if _, _, err := repo.AttachmentByPublicKey(ctx, "guessed-key"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a made up key gave %v, want ErrNotFound", err)
	}
}

func TestDeletingAFamilyTakesEverythingWithIt(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	owner := makeFamily(t, repo, "1")
	if err := repo.UpsertSyncFile(ctx, owner.FamilyID, owner.ID, "sync-a.sqlite", "sync", "key-1", 100, true); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if _, err := repo.CreateAttachment(ctx, owner.FamilyID, owner.ID, "public-1", "photo.jpg", "image/jpeg", "key-2", 50); err != nil {
		t.Fatalf("create attachment: %v", err)
	}

	if _, err := repo.pool.Exec(ctx, `DELETE FROM families WHERE id = $1`, owner.FamilyID); err != nil {
		t.Fatalf("delete family: %v", err)
	}

	for _, table := range []string{"users", "sync_files", "attachments"} {
		var left int
		query := fmt.Sprintf(`SELECT count(*) FROM %s`, table)
		if err := repo.pool.QueryRow(ctx, query).Scan(&left); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if left != 0 {
			t.Fatalf("%d rows were left in %s after the family was deleted", left, table)
		}
	}
}

func TestUserByLoginReturnsTheHashSeparately(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	makeFamily(t, repo, "1")

	user, passwordHash, err := repo.UserByLogin(ctx, "papa1")
	if err != nil {
		t.Fatalf("user by login: %v", err)
	}
	if passwordHash != "hash" {
		t.Fatalf("password hash = %q", passwordHash)
	}
	// Хеш пароля не должен уехать наружу вместе с пользователем: он попадает в
	// ответы API, и лишнее поле там означало бы утечку.
	if user.Login != "papa1" {
		t.Fatalf("user = %+v", user)
	}

	if _, _, err := repo.UserByLogin(ctx, "nobody"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("an unknown login gave %v", err)
	}
}
