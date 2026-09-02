package repository

import (
	"context"
	"errors"
	"testing"

	"hamyon/internal/domain"
)

// Работника заводит руководитель, а не работник себя сам.
//
// Открывая дело, руководитель пишет, кто в нём работает, и получает код.
// Человеку остаётся ввести код — ни логина, ни пароля, ни имени он не
// придумывает, и согласия ждать не надо: его уже позвали поимённо.
func TestEnterByAccountCodeBindsPersonToBusiness(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")

	shop, err := repo.CreateAccount(ctx, boss.FamilyID, "wallet-shop", "Магазин",
		"Далер Рахимов", "SHOPCODE")
	if err != nil {
		t.Fatalf("создать счёт: %v", err)
	}
	cafe, err := repo.CreateAccount(ctx, boss.FamilyID, "wallet-cafe", "Кафе",
		"Азиз Каримов", "CAFECODE")
	if err != nil {
		t.Fatalf("создать счёт: %v", err)
	}

	seller, err := repo.EnterByAccountCode(ctx, "SHOPCODE", "device-1", "hash")
	if err != nil {
		t.Fatalf("войти по коду счёта: %v", err)
	}
	if seller.AccountID != shop.ID {
		t.Fatalf("работник закреплён за %q, ждали %q", seller.AccountID, shop.ID)
	}
	if seller.FamilyID != boss.FamilyID {
		t.Fatal("работник попал не в ту семью")
	}
	// Имя пришло из дела, а не от вошедшего: он его не вводил.
	if seller.Name != "Далер Рахимов" {
		t.Fatalf("работника зовут %q, ждали имя из дела", seller.Name)
	}
	// Согласия не ждём: руководитель сам его завёл, подтверждать нечего.
	if seller.Status != domain.StatusActive {
		t.Fatalf("работник получил статус %q, ждали готовность работать", seller.Status)
	}

	// Счёт доезжает и до чтения человека, иначе приложение не узнает, в каком
	// деле работать.
	stored, err := repo.UserByID(ctx, seller.ID)
	if err != nil {
		t.Fatalf("прочитать работника: %v", err)
	}
	if stored.AccountID != shop.ID {
		t.Fatalf("прочитанный работник закреплён за %q, ждали %q", stored.AccountID, shop.ID)
	}

	// Второй код ведёт в другое дело — коды не перепутаны.
	cook, err := repo.EnterByAccountCode(ctx, "CAFECODE", "device-2", "hash")
	if err != nil {
		t.Fatalf("войти по коду второго счёта: %v", err)
	}
	if cook.AccountID != cafe.ID {
		t.Fatalf("второй работник закреплён за %q, ждали %q", cook.AccountID, cafe.ID)
	}
	if cook.Name != "Азиз Каримов" {
		t.Fatalf("второго работника зовут %q", cook.Name)
	}

	// У руководителя счёта нет: он видит все дела, а не одно.
	storedBoss, err := repo.UserByID(ctx, boss.ID)
	if err != nil {
		t.Fatalf("прочитать руководителя: %v", err)
	}
	if storedBoss.AccountID != "" {
		t.Fatalf("руководитель оказался закреплён за счётом %q", storedBoss.AccountID)
	}

	// Несуществующий код не пускает никуда.
	if _, err := repo.EnterByAccountCode(ctx, "NETAKOGO", "device-3", "hash"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("по выдуманному коду пустили: %v", err)
	}
}

// Код работает один раз. Его диктуют, пересылают, фотографируют — вечный код
// был бы вечным паролем от кабинета, и подсмотревший вошёл бы вместе с хозяином.
func TestAccountCodeWorksOnce(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")
	if _, err := repo.CreateAccount(ctx, boss.FamilyID, "wallet-shop", "Магазин",
		"Далер", "SHOPCODE"); err != nil {
		t.Fatalf("создать счёт: %v", err)
	}

	if _, err := repo.EnterByAccountCode(ctx, "SHOPCODE", "device-1", "hash"); err != nil {
		t.Fatalf("первый вход: %v", err)
	}
	if _, err := repo.EnterByAccountCode(ctx, "SHOPCODE", "device-2", "hash"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("по погашенному коду вошли второй раз: %v", err)
	}

	// Руководитель видит, что кодом воспользовались, — иначе он показывал бы
	// работнику код, которым уже нельзя войти.
	account, err := repo.Account(ctx, boss.FamilyID, "wallet-shop")
	if err != nil {
		t.Fatalf("прочитать счёт: %v", err)
	}
	if !account.CodeIsSpent() {
		t.Fatal("код показан как действующий после входа по нему")
	}

	// Сменил работник телефон — руководитель выдаёт новый код, и тот работает.
	if _, err := repo.ReplaceAccountCode(ctx, boss.FamilyID, "wallet-shop", "NEWCODE1"); err != nil {
		t.Fatalf("выдать новый код: %v", err)
	}
	refreshed, err := repo.Account(ctx, boss.FamilyID, "wallet-shop")
	if err != nil {
		t.Fatalf("прочитать счёт: %v", err)
	}
	if refreshed.CodeIsSpent() {
		t.Fatal("новый код сразу считается погашенным")
	}
	if _, err := repo.EnterByAccountCode(ctx, "NEWCODE1", "device-3", "hash"); err != nil {
		t.Fatalf("по новому коду не пускают: %v", err)
	}
}

// Одинаковый walletPk у счёта по умолчанию есть в каждой установке приложения,
// поэтому счета разных семей обязаны уживаться под одним идентификатором.
func TestSameAccountIdInDifferentFamilies(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	first := makeFamily(t, repo, "1")
	second := makeFamily(t, repo, "2")

	if _, err := repo.CreateAccount(ctx, first.FamilyID, "0", "Дело первого", "Далер", "CODEONE"); err != nil {
		t.Fatalf("счёт первой семьи: %v", err)
	}
	if _, err := repo.CreateAccount(ctx, second.FamilyID, "0", "Дело второго", "Азиз", "CODETWO"); err != nil {
		t.Fatalf("счёт второй семьи с тем же id: %v", err)
	}

	// А внутри одной семьи тот же счёт повторно не заводится: приложение
	// повторяет запрос при оборванной связи, и второе дело от этого возникнуть
	// не должно.
	_, err := repo.CreateAccount(ctx, first.FamilyID, "0", "Оно же снова", "Далер", "CODETHREE")
	if !errors.Is(err, domain.ErrAccountExists) {
		t.Fatalf("повтор завёл второй счёт: %v", err)
	}
}

// Закрытие дела не выгоняет человека из семьи — руководитель может дать ему
// другое, — но и работать ему больше не даёт.
//
// Без этого выходило наоборот: привязка снималась внешним ключом, человек без
// привязки считался позванным общим кодом семьи, и закрытие одного бизнеса
// тихо открывало ему все остальные.
func TestClosingAccountKeepsThePerson(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")
	if _, err := repo.CreateAccount(ctx, boss.FamilyID, "wallet-shop", "Магазин",
		"Далер", "SHOPCODE"); err != nil {
		t.Fatalf("создать счёт: %v", err)
	}
	seller, err := repo.EnterByAccountCode(ctx, "SHOPCODE", "device-1", "hash")
	if err != nil {
		t.Fatalf("войти по коду: %v", err)
	}

	if err := repo.DeleteAccount(ctx, boss.FamilyID, "wallet-shop"); err != nil {
		t.Fatalf("закрыть счёт: %v", err)
	}

	stored, err := repo.UserByID(ctx, seller.ID)
	if err != nil {
		t.Fatalf("работник исчез вместе с делом: %v", err)
	}
	if stored.AccountID != "" {
		t.Fatalf("у работника остался закрытый счёт %q", stored.AccountID)
	}
	// И главное: доступ закрыт. Иначе он оказался бы наравне с позванным общим
	// кодом семьи — видящим и правящим все дела.
	if stored.IsActive() {
		t.Fatal("закрытие дела оставило работнику доступ ко всем остальным")
	}

	// Руководителя это не задевает: у него счёта нет и не было.
	boss2, err := repo.UserByID(ctx, boss.ID)
	if err != nil {
		t.Fatalf("прочитать руководителя: %v", err)
	}
	if !boss2.IsActive() {
		t.Fatal("закрытие дела закрыло доступ руководителю")
	}
}

// Утёкший код меняется, и прежний перестаёт работать, а уже вошедшие остаются.
func TestReplacedAccountCodeStopsTheOldOne(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")
	if _, err := repo.CreateAccount(ctx, boss.FamilyID, "wallet-shop", "Магазин",
		"Далер", "SHOPCODE"); err != nil {
		t.Fatalf("создать счёт: %v", err)
	}
	early, err := repo.EnterByAccountCode(ctx, "SHOPCODE", "device-early", "hash")
	if err != nil {
		t.Fatalf("войти по коду: %v", err)
	}

	fresh, err := repo.ReplaceAccountCode(ctx, boss.FamilyID, "wallet-shop", "NEWCODE1")
	if err != nil {
		t.Fatalf("сменить код: %v", err)
	}
	if fresh.JoinCode != "NEWCODE1" {
		t.Fatalf("код не сменился: %q", fresh.JoinCode)
	}
	// Имя работника при смене кода не теряется: человек тот же.
	if fresh.MemberName != "Далер" {
		t.Fatalf("после смены кода работника зовут %q", fresh.MemberName)
	}

	if _, err := repo.EnterByAccountCode(ctx, "SHOPCODE", "device-late", "hash"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("по прежнему коду всё ещё пускают: %v", err)
	}
	if _, err := repo.EnterByAccountCode(ctx, "NEWCODE1", "device-late", "hash"); err != nil {
		t.Fatalf("по новому коду не пускают: %v", err)
	}

	// Вошедший раньше остался при своём деле.
	stored, err := repo.UserByID(ctx, early.ID)
	if err != nil {
		t.Fatalf("прочитать работника: %v", err)
	}
	if stored.AccountID != "wallet-shop" {
		t.Fatal("смена кода оторвала работника от его дела")
	}
}

// Через Google по коду дела больше не входят: этот код одноразовый, а вход
// через Google — это регистрация, которая счётчик не трогает. Оставь мы её,
// погашенный код продолжал бы работать через соседнюю дверь.
func TestGoogleCannotComeByAccountCode(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")
	if _, err := repo.CreateAccount(ctx, boss.FamilyID, "wallet-shop", "Магазин",
		"Далер", "SHOPCODE"); err != nil {
		t.Fatalf("создать счёт: %v", err)
	}

	_, err := repo.JoinFamilyWithGoogle(ctx, "SHOPCODE", "seller@example.com",
		"Далер", "google-sub-1", "seller@example.com")
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("через Google вошли по коду дела: %v", err)
	}

	// Общий код семьи через Google по-прежнему пускает ко всему.
	helper, err := repo.JoinFamilyWithGoogle(ctx, "CODE1", "helper@example.com",
		"Помощник", "google-sub-2", "helper@example.com")
	if err != nil {
		t.Fatalf("прийти по общему коду через Google: %v", err)
	}
	if helper.AccountID != "" {
		t.Fatalf("позванный общим кодом оказался закреплён за %q", helper.AccountID)
	}
}

// Работника переводят с дела на дело. Привязка ставилась только при входе, и
// поменять её было нечем: дал не тот код, закрыл бизнес, решил поменять людей
// местами — и упёрся.
func TestMovingPersonBetweenBusinesses(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")
	if _, err := repo.CreateAccount(ctx, boss.FamilyID, "shop", "Магазин", "Далер", "SHOPCODE"); err != nil {
		t.Fatalf("создать счёт: %v", err)
	}
	if _, err := repo.CreateAccount(ctx, boss.FamilyID, "cafe", "Кафе", "Азиз", "CAFECODE"); err != nil {
		t.Fatalf("создать счёт: %v", err)
	}

	seller, err := repo.EnterByAccountCode(ctx, "SHOPCODE", "device-1", "hash")
	if err != nil {
		t.Fatalf("войти по коду: %v", err)
	}

	if err := repo.SetMemberAccount(ctx, boss.FamilyID, seller.ID, "cafe"); err != nil {
		t.Fatalf("перевести на другое дело: %v", err)
	}
	moved, err := repo.UserByID(ctx, seller.ID)
	if err != nil {
		t.Fatalf("прочитать работника: %v", err)
	}
	if moved.AccountID != "cafe" {
		t.Fatalf("работник остался на %q, ждали cafe", moved.AccountID)
	}

	// Пустая привязка снимается: человек видит все дела, как позванный общим
	// кодом семьи. Это осознанное действие руководителя.
	if err := repo.SetMemberAccount(ctx, boss.FamilyID, seller.ID, ""); err != nil {
		t.Fatalf("снять привязку: %v", err)
	}
	unbound, err := repo.UserByID(ctx, seller.ID)
	if err != nil {
		t.Fatalf("прочитать работника: %v", err)
	}
	if unbound.AccountID != "" {
		t.Fatalf("привязка осталась: %q", unbound.AccountID)
	}

	// Счёт чужой семьи подсунуть нельзя.
	stranger := makeFamily(t, repo, "2")
	if _, err := repo.CreateAccount(ctx, stranger.FamilyID, "chuzhoe", "Чужое", "Кто-то", "OTHERCODE"); err != nil {
		t.Fatalf("создать чужой счёт: %v", err)
	}
	if err := repo.SetMemberAccount(ctx, boss.FamilyID, seller.ID, "chuzhoe"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("работника привязали к делу чужой семьи: %v", err)
	}

	// Руководителя за дело не закрепляют: он ведёт все.
	if err := repo.SetMemberAccount(ctx, boss.FamilyID, boss.ID, "shop"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("руководителя закрепили за одним делом: %v", err)
	}
}

// Руководитель должен видеть в списке, кто за каким делом: с тремя бизнесами
// список имён без этого бесполезен.
func TestMembersCarryTheirBusiness(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")
	if _, err := repo.CreateAccount(ctx, boss.FamilyID, "shop", "Магазин", "Далер", "SHOPCODE"); err != nil {
		t.Fatalf("создать счёт: %v", err)
	}
	seller, err := repo.EnterByAccountCode(ctx, "SHOPCODE", "device-1", "hash")
	if err != nil {
		t.Fatalf("войти по коду: %v", err)
	}

	members, err := repo.Members(ctx, boss.FamilyID)
	if err != nil {
		t.Fatalf("список участников: %v", err)
	}

	var found bool
	for _, member := range members {
		if member.ID == seller.ID {
			found = true
			if member.AccountID != "shop" {
				t.Fatalf("в списке работник без дела: %q", member.AccountID)
			}
			if member.Name != "Далер" {
				t.Fatalf("в списке работник под именем %q", member.Name)
			}
		}
		if member.Login == boss.Login && member.AccountID != "" {
			t.Fatalf("руководитель оказался закреплён за %q", member.AccountID)
		}
	}
	if !found {
		t.Fatal("работника нет в списке участников")
	}
}
