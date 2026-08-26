import 'package:drift/drift.dart' hide isNull, isNotNull;
import 'package:drift/native.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hamyon/database/tables.dart';
import 'package:hamyon/struct/businessAccounts.dart';
import 'package:hamyon/struct/databaseGlobal.dart';
import 'package:hamyon/struct/syncClient.dart';
import 'package:hamyon/struct/settings.dart';
import 'package:shared_preferences/shared_preferences.dart';

// Работник, закреплённый за одним делом, не должен трогать чужие счета.
//
// Проверка живёт в базе, а не на экране: записать операцию можно из полусотни
// мест — список, свайп, быстрый ввод, шаблон, повтор запланированной, — и
// закрывать их по одному значило бы однажды забыть. Поэтому и проверяем здесь,
// на настоящей базе, а не на подделке.

late FinanceDatabase db;

Transaction operation({
  required String pk,
  required String walletFk,
  double amount = -100,
}) =>
    Transaction(
      transactionPk: pk,
      name: "",
      amount: amount,
      note: "",
      categoryFk: "eda",
      walletFk: walletFk,
      dateCreated: DateTime(2026, 8, 1),
      income: false,
      paid: true,
      skipPaid: false,
    );

Future<Transaction?> find(String pk) async => (await (db.select(db.transactions)
          ..where((t) => t.transactionPk.equals(pk)))
        .get())
    .firstOrNull;

// При вставке база выдаёт записи новый ключ, а не тот, что мы передали.
// Поэтому появление записи проверяем по счёту, на который она легла.
Future<int> countOn(String walletFk) async => (await (db.select(db.transactions)
          ..where((t) => t.walletFk.equals(walletFk)))
        .get())
    .length;

void workerOf(String account) {
  appStateSettings = {
    "familyServerUrl": "http://example.com",
    "familyServerToken": "token",
    "familyServerRole": "member",
    "familyServerAccountId": account,
    "familyServerLogin": "rabotnik",
    "sharedBudgets": false,
  };
}

void main() {
  setUp(() async {
    TestWidgetsFlutterBinding.ensureInitialized();
    SharedPreferences.setMockInitialValues({});
    sharedPreferences = await SharedPreferences.getInstance();

    db = FinanceDatabase(NativeDatabase.memory());
    database = db;

    // Два дела руководителя: магазин с кассой внутри и кафе.
    await db.into(db.wallets).insert(WalletsCompanion.insert(
        walletPk: const Value("shop"), name: "Магазин", order: 0));
    await db.into(db.wallets).insert(WalletsCompanion.insert(
        walletPk: const Value("shop-cash"),
        name: "Касса",
        order: 1,
        mainWalletPk: const Value("shop")));
    await db.into(db.wallets).insert(WalletsCompanion.insert(
        walletPk: const Value("cafe"), name: "Кафе", order: 2));
    await db.into(db.categories).insert(CategoriesCompanion.insert(
        categoryPk: const Value("eda"), name: "Еда", order: 0));

    // Чужая запись, уже приехавшая на устройство при обмене.
    await db
        .into(db.transactions)
        .insert(operation(pk: "chuzhaya", walletFk: "cafe"));
    // И своя.
    await db
        .into(db.transactions)
        .insert(operation(pk: "svoya", walletFk: "shop"));

    workerOf("shop");
  });

  tearDown(() async {
    onForeignAccountWrite = null;
    await db.close();
  });

  test("в своё дело и в подсчёт внутри него писать можно", () async {
    expect(await countOn("shop"), 1);

    await db.createOrUpdateTransaction(
        operation(pk: "novaya", walletFk: "shop"),
        insert: true);
    expect(await countOn("shop"), 2);

    await db.createOrUpdateTransaction(
        operation(pk: "v-kassu", walletFk: "shop-cash"),
        insert: true);
    expect(await countOn("shop-cash"), 1,
        reason: "подсчёт внутри своего дела оказался закрыт");
  });

  test("в чужое дело записать нельзя, и человеку об этом говорят", () async {
    int explained = 0;
    onForeignAccountWrite = () => explained++;

    await expectLater(
      db.createOrUpdateTransaction(operation(pk: "v-chuzhoe", walletFk: "cafe"),
          insert: true),
      throwsA(isA<ForeignAccountException>()),
    );
    expect(await countOn("cafe"), 1,
        reason: "запись всё-таки легла в чужое дело");
    expect(explained, 1, reason: "отказ прошёл молча");
  });

  test("чужую запись нельзя и поправить", () async {
    await expectLater(
      db.createOrUpdateTransaction(
          operation(pk: "chuzhaya", walletFk: "cafe", amount: -999)),
      throwsA(isA<ForeignAccountException>()),
    );
    expect((await find("chuzhaya"))?.amount, -100,
        reason: "чужая запись изменилась");
  });

  test("чужую запись нельзя удалить", () async {
    // Запрет на правку без запрета на удаление не стоил бы ничего: не сумев
    // поправить чужой расход, работник просто стёр бы его.
    await expectLater(
      db.deleteTransaction("chuzhaya"),
      throwsA(isA<ForeignAccountException>()),
    );
    expect(await find("chuzhaya"), isNotNull, reason: "чужая запись стёрта");
  });

  test("чужую запись нельзя стереть и скопом вместе со своей", () async {
    // Выделить всё и удалить разом — самый быстрый способ навредить.
    await expectLater(
      db.deleteTransactions(["svoya", "chuzhaya"]),
      throwsA(isA<ForeignAccountException>()),
    );
    expect(await find("chuzhaya"), isNotNull, reason: "чужая запись стёрта");
    expect(await find("svoya"), isNotNull,
        reason: "отказ должен отменить всё разом, а не удалить половину");
  });

  test("свою запись удалить можно", () async {
    await db.deleteTransaction("svoya");
    expect(await find("svoya"), isNull);
  });

  test("руководителю открыты все дела", () async {
    appStateSettings["familyServerRole"] = "owner";
    appStateSettings["familyServerAccountId"] = "";

    await db.createOrUpdateTransaction(
        operation(pk: "ot-rukovoditelya", walletFk: "cafe"),
        insert: true);
    expect(await countOn("cafe"), 2, reason: "руководителю закрыли чужое дело");

    await db.deleteTransaction("chuzhaya");
    expect(await find("chuzhaya"), isNull);
  });

  test("отчёт за период берёт только записи этого периода", () async {
    // Страница счёта показывает доход с расходом за выбранный период. Если
    // выданное и остаток считать за всё время, числа на одном экране перестают
    // сходиться друг с другом.
    await db.into(db.transactions).insert(Transaction(
          transactionPk: "staraya",
          name: "",
          amount: -70,
          note: "",
          categoryFk: "eda",
          walletFk: "shop",
          dateCreated: DateTime(2026, 6, 15),
          income: false,
          paid: true,
          skipPaid: false,
        ));

    final List<Transaction> august = await db.watchTransactionsOfWallets(
      ["shop"],
      period: DateTimeRange(
          start: DateTime(2026, 8, 1), end: DateTime(2026, 8, 31)),
    ).first;
    expect(august.any((t) => t.transactionPk == "staraya"), false,
        reason: "июньская запись попала в августовский отчёт");
    expect(august.any((t) => t.transactionPk == "svoya"), true,
        reason: "августовская запись из отчёта пропала");

    final List<Transaction> allTime =
        await db.watchTransactionsOfWallets(["shop"]).first;
    expect(allTime.length, august.length + 1,
        reason: "без периода должны попасть все записи счёта");
  });

  test("чужие правки, приехавшие при обмене, запрет не трогает", () async {
    // Слияние идёт своим путём, мимо этих проверок: иначе устройство работника
    // отказывалось бы принимать записи других дел и разошлось бы с семьёй.
    await db.processSyncLogs([
      SyncLog(
        updateLogType: UpdateLogType.Transaction,
        pk: "prishla-izvne",
        transactionDateTime: DateTime(2026, 8, 2),
        itemToUpdate: operation(pk: "prishla-izvne", walletFk: "cafe"),
      ),
    ]);
    expect(await countOn("cafe"), 2,
        reason: "обмен сломался о запрет на запись");
  });
}
