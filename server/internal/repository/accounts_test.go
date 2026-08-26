package repository

import (
	"context"
	"errors"
	"testing"

	"hamyon/internal/domain"
)

// Счёт бизнеса выдаёт свой код приглашения, и работник, пришедший по нему,
// оказывается закреплён за этим делом сразу — а не за семьёй вообще.
func TestJoinByAccountCodeBindsPersonToBusiness(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")

	shop, err := repo.CreateAccount(ctx, boss.FamilyID, "wallet-shop", "Магазин", "SHOPCODE")
	if err != nil {
		t.Fatalf("создать счёт: %v", err)
	}
	cafe, err := repo.CreateAccount(ctx, boss.FamilyID, "wallet-cafe", "Кафе", "CAFECODE")
	if err != nil {
		t.Fatalf("создать счёт: %v", err)
	}

	seller, err := repo.JoinAccount(ctx, "SHOPCODE", "seller", "Далер", "hash")
	if err != nil {
		t.Fatalf("прийти по коду счёта: %v", err)
	}
	if seller.AccountID != shop.ID {
		t.Fatalf("работник закреплён за %q, ждали %q", seller.AccountID, shop.ID)
	}
	if seller.FamilyID != boss.FamilyID {
		t.Fatal("работник попал не в ту семью")
	}
	// Подтверждение руководителя остаётся: код даёт дело, а доступ открывает он.
	if seller.Status != domain.StatusPending {
		t.Fatalf("работник получил статус %q, ждали ожидание подтверждения", seller.Status)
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
	cook, err := repo.JoinAccount(ctx, "CAFECODE", "cook", "Азиз", "hash")
	if err != nil {
		t.Fatalf("прийти по коду второго счёта: %v", err)
	}
	if cook.AccountID != cafe.ID {
		t.Fatalf("второй работник закреплён за %q, ждали %q", cook.AccountID, cafe.ID)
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
	if _, err := repo.JoinAccount(ctx, "NETAKOGO", "nobody", "Никто", "hash"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("по выдуманному коду пустили: %v", err)
	}
}

// Одинаковый walletPk у счёта по умолчанию есть в каждой установке приложения,
// поэтому счета разных семей обязаны уживаться под одним идентификатором.
func TestSameAccountIdInDifferentFamilies(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	first := makeFamily(t, repo, "1")
	second := makeFamily(t, repo, "2")

	if _, err := repo.CreateAccount(ctx, first.FamilyID, "0", "Дело первого", "CODEONE"); err != nil {
		t.Fatalf("счёт первой семьи: %v", err)
	}
	if _, err := repo.CreateAccount(ctx, second.FamilyID, "0", "Дело второго", "CODETWO"); err != nil {
		t.Fatalf("счёт второй семьи с тем же id: %v", err)
	}

	// А внутри одной семьи тот же счёт повторно не заводится: приложение
	// повторяет запрос при оборванной связи, и второе дело от этого возникнуть
	// не должно.
	_, err := repo.CreateAccount(ctx, first.FamilyID, "0", "Оно же снова", "CODETHREE")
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
	if _, err := repo.CreateAccount(ctx, boss.FamilyID, "wallet-shop", "Магазин", "SHOPCODE"); err != nil {
		t.Fatalf("создать счёт: %v", err)
	}
	seller, err := repo.JoinAccount(ctx, "SHOPCODE", "seller", "Далер", "hash")
	if err != nil {
		t.Fatalf("прийти по коду: %v", err)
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

// Утёкший код меняется, и прежний перестаёт работать, а уже пришедшие остаются.
func TestReplacedAccountCodeStopsTheOldOne(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")
	if _, err := repo.CreateAccount(ctx, boss.FamilyID, "wallet-shop", "Магазин", "SHOPCODE"); err != nil {
		t.Fatalf("создать счёт: %v", err)
	}
	early, err := repo.JoinAccount(ctx, "SHOPCODE", "early", "Далер", "hash")
	if err != nil {
		t.Fatalf("прийти по коду: %v", err)
	}

	fresh, err := repo.ReplaceAccountCode(ctx, boss.FamilyID, "wallet-shop", "NEWCODE1")
	if err != nil {
		t.Fatalf("сменить код: %v", err)
	}
	if fresh.JoinCode != "NEWCODE1" {
		t.Fatalf("код не сменился: %q", fresh.JoinCode)
	}

	if _, err := repo.JoinAccount(ctx, "SHOPCODE", "late", "Опоздавший", "hash"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("по прежнему коду всё ещё пускают: %v", err)
	}
	if _, err := repo.JoinAccount(ctx, "NEWCODE1", "late", "Опоздавший", "hash"); err != nil {
		t.Fatalf("по новому коду не пускают: %v", err)
	}

	// Пришедший раньше остался при своём деле.
	stored, err := repo.UserByID(ctx, early.ID)
	if err != nil {
		t.Fatalf("прочитать работника: %v", err)
	}
	if stored.AccountID != "wallet-shop" {
		t.Fatal("смена кода оторвала работника от его дела")
	}
}

// Вход через Google по коду счёта закрепляет за делом так же, как вход по
// паролю. Раньше здесь искали только среди семей, и работник, которому дали
// код дела, получал «семья не найдена» при верном коде.
func TestGoogleJoinByAccountCode(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")
	shop, err := repo.CreateAccount(ctx, boss.FamilyID, "wallet-shop", "Магазин", "SHOPCODE")
	if err != nil {
		t.Fatalf("создать счёт: %v", err)
	}

	seller, err := repo.JoinFamilyWithGoogle(ctx, "SHOPCODE", "seller@example.com",
		"Далер", "google-sub-1", "seller@example.com")
	if err != nil {
		t.Fatalf("прийти по коду счёта через Google: %v", err)
	}
	if seller.AccountID != shop.ID {
		t.Fatalf("работник закреплён за %q, ждали %q", seller.AccountID, shop.ID)
	}
	if seller.Status != domain.StatusPending {
		t.Fatalf("статус %q, ждали ожидание подтверждения", seller.Status)
	}

	// Счёт доезжает и до чтения: приложение узнаёт из него, в каком деле работать.
	stored, err := repo.UserByID(ctx, seller.ID)
	if err != nil {
		t.Fatalf("прочитать работника: %v", err)
	}
	if stored.AccountID != shop.ID {
		t.Fatalf("прочитанный работник закреплён за %q", stored.AccountID)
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

// Работника переводят с дела на дело. Привязка ставилась только при
// регистрации, и поменять её было нечем: дал не тот код, закрыл бизнес, решил
// поменять людей местами — и упёрся.
func TestMovingPersonBetweenBusinesses(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	boss := makeFamily(t, repo, "1")
	if _, err := repo.CreateAccount(ctx, boss.FamilyID, "shop", "Магазин", "SHOPCODE"); err != nil {
		t.Fatalf("создать счёт: %v", err)
	}
	if _, err := repo.CreateAccount(ctx, boss.FamilyID, "cafe", "Кафе", "CAFECODE"); err != nil {
		t.Fatalf("создать счёт: %v", err)
	}

	seller, err := repo.JoinAccount(ctx, "SHOPCODE", "seller", "Далер", "hash")
	if err != nil {
		t.Fatalf("прийти по коду: %v", err)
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
	if _, err := repo.CreateAccount(ctx, stranger.FamilyID, "chuzhoe", "Чужое", "OTHERCODE"); err != nil {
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
	if _, err := repo.CreateAccount(ctx, boss.FamilyID, "shop", "Магазин", "SHOPCODE"); err != nil {
		t.Fatalf("создать счёт: %v", err)
	}
	if _, err := repo.JoinAccount(ctx, "SHOPCODE", "seller", "Далер", "hash"); err != nil {
		t.Fatalf("прийти по коду: %v", err)
	}

	members, err := repo.Members(ctx, boss.FamilyID)
	if err != nil {
		t.Fatalf("список участников: %v", err)
	}

	var found bool
	for _, member := range members {
		if member.Login == "seller" {
			found = true
			if member.AccountID != "shop" {
				t.Fatalf("в списке работник без дела: %q", member.AccountID)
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
