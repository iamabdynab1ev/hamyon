import 'package:flutter_test/flutter_test.dart';
import 'package:hamyon/database/tables.dart';
import 'package:hamyon/struct/businessAccounts.dart';
import 'package:hamyon/struct/settings.dart';

// Разделение счетов по делам: у работника одно дело, внутри него подсчета,
// руководитель видит все дела сразу.
//
// Проверяется чистая логика — та, что решает, кому что показывать и куда
// можно писать. База и сеть здесь не нужны: всё решается по счёту и по тому,
// за каким делом закреплён вошедший.

TransactionWallet wallet(String pk, {String? insideAccount}) =>
    TransactionWallet(
      walletPk: pk,
      name: pk,
      dateCreated: DateTime(2026, 1, 1),
      order: 0,
      decimals: 2,
      mainWalletPk: insideAccount,
    );

void signedInAs({required String role, String account = ""}) {
  appStateSettings = {
    "familyServerUrl": "http://example.com",
    "familyServerToken": "token",
    "familyServerRole": role,
    "familyServerAccountId": account,
  };
}

void signedOut() {
  appStateSettings = {
    "familyServerUrl": "",
    "familyServerToken": "",
    "familyServerRole": "",
    "familyServerAccountId": "",
  };
}

void main() {
  // Три дела руководителя: магазин с кассой и картой внутри, кафе, склад.
  final TransactionWallet shop = wallet("shop");
  final TransactionWallet shopCash = wallet("shop-cash", insideAccount: "shop");
  final TransactionWallet shopCard = wallet("shop-card", insideAccount: "shop");
  final TransactionWallet cafe = wallet("cafe");
  final TransactionWallet store = wallet("store");
  final List<TransactionWallet> all = [shop, shopCash, shopCard, cafe, store];

  test("подсчёт относится к своему делу, главный счёт — к себе", () {
    expect(isMainAccount(shop), true);
    expect(isMainAccount(shopCash), false);
    expect(accountPkOf(shop), "shop");
    expect(accountPkOf(shopCash), "shop");
    expect(accountPkOf(cafe), "cafe");
  });

  test("работник видит своё дело с подсчетами и не видит чужие", () {
    signedInAs(role: "member", account: "shop");

    final List<String> visible =
        visibleWallets(all).map((w) => w.walletPk).toList();
    expect(visible, ["shop", "shop-cash", "shop-card"]);
    expect(visible.contains("cafe"), false);
    expect(visible.contains("store"), false);
  });

  test("руководитель видит все дела", () {
    signedInAs(role: "owner");
    expect(visibleWallets(all).length, all.length);
  });

  test("работник пишет только в своё дело", () {
    signedInAs(role: "member", account: "shop");

    // Своё дело и всё внутри него.
    expect(canWriteToWallet(shop), true);
    expect(canWriteToWallet(shopCash), true);
    expect(canWriteToWallet(shopCard), true);

    // Чужие дела — нет. Проверка нужна и здесь, а не только в списке счетов:
    // в чужое дело можно попасть мимо списка — повтором прошлой операции или
    // шаблоном, где счёт уже проставлен.
    expect(canWriteToWallet(cafe), false);
    expect(canWriteToWallet(store), false);
  });

  test("руководителю открыты все дела на запись", () {
    signedInAs(role: "owner");
    for (final TransactionWallet w in all) {
      expect(canWriteToWallet(w), true, reason: w.walletPk);
    }
  });

  test("без сервера семьи ничего не ограничено", () {
    signedOut();
    expect(visibleWallets(all).length, all.length);
    expect(canWriteToWallet(cafe), true);
    // И новый счёт ни во что не вкладывается: дел здесь нет.
    expect(mainWalletPkForNewWallet(), null);
  });

  test("новый счёт работника ложится внутрь его дела, у руководителя — нет",
      () {
    signedInAs(role: "member", account: "shop");
    expect(mainWalletPkForNewWallet(), "shop");

    signedInAs(role: "owner");
    expect(mainWalletPkForNewWallet(), null);
  });

  test("отказ объясняет себя, а не молчит", () {
    signedInAs(role: "member", account: "shop");

    // Записать операцию можно из полусотни мест. Ловить отказ в каждом значило
    // бы однажды забыть, и человек увидел бы, что кнопка просто не сработала.
    // Поэтому проверка сама зовёт показ объяснения.
    int explained = 0;
    onForeignAccountWrite = () => explained++;

    expect(
        () => refuseForeignAccount(), throwsA(isA<ForeignAccountException>()));
    expect(explained, 1, reason: "отказ прошёл молча");

    onForeignAccountWrite = null;
  });

  test("дело целиком — это главный счёт и всё внутри него", () {
    final List<String> parts =
        walletsOfAccount(all, "shop").map((w) => w.walletPk).toList();
    expect(parts, ["shop", "shop-cash", "shop-card"]);
    expect(walletsOfAccount(all, "cafe").map((w) => w.walletPk).toList(),
        ["cafe"]);
  });
}
