import 'package:flutter_test/flutter_test.dart';
import 'package:hamyon/database/tables.dart';
import 'package:hamyon/pages/ownerDashboardPage.dart';
import 'package:hamyon/struct/settings.dart';

// Сводка владельца — единственное место, где деньги всей семьи складываются в
// одно число. Ошибка здесь тихая: цифра просто получается не та, и заметить это
// можно только сверив вручную. Поэтому подсчёты проверяются отдельно.

TransactionWallet wallet(String pk, String currency) => TransactionWallet(
      walletPk: pk,
      name: pk,
      dateCreated: DateTime(2026, 1, 1),
      order: 0,
      currency: currency,
      decimals: 2,
    );

Transaction operation({
  required double amount,
  required bool income,
  String walletFk = "somoni",
  String categoryFk = "food",
  String? owner,
}) =>
    Transaction(
      transactionPk: "t-${amount}-$income-$categoryFk-$walletFk-$owner",
      name: "",
      amount: amount,
      note: "",
      categoryFk: categoryFk,
      walletFk: walletFk,
      dateCreated: DateTime(2026, 8, 1),
      income: income,
      paid: true,
      skipPaid: false,
      transactionOwnerEmail: owner,
    );

AllWallets twoWallets() {
  final List<TransactionWallet> list = [
    wallet("somoni", "tjs"),
    wallet("dollar", "usd"),
  ];
  return AllWallets(
    list: list,
    indexedByPk: {for (TransactionWallet each in list) each.walletPk: each},
  );
}

void main() {
  setUp(() {
    // Основной счёт — в сомони, доллар стоит 10 сомони. Курсы приложение
    // держит в настройках относительно доллара.
    appStateSettings["selectedWalletPk"] = "somoni";
    appStateSettings["cachedCurrencyExchange"] = {"usd": 1.0, "tjs": 10.0};
    appStateSettings["customCurrencyAmounts"] = {};
  });

  test("суммы со счетов в разных валютах приводятся к основной", () {
    final DashboardTotals totals = DashboardTotals.from([
      operation(amount: -100, income: false, walletFk: "somoni"),
      operation(amount: -10, income: false, walletFk: "dollar"),
    ], twoWallets());

    // Десять долларов — это сто сомони, значит расход двести, а не сто десять.
    expect(totals.expense, closeTo(200, 0.001));
    expect(totals.income, 0);
    expect(totals.net, closeTo(-200, 0.001));
  });

  test("переводы между своими счетами не считаются доходом и расходом", () {
    final DashboardTotals totals = DashboardTotals.from([
      operation(amount: -500, income: false, categoryFk: "food"),
      // Перевод заводится двумя операциями в служебной категории: со счёта
      // ушло и на счёт пришло. Денег у семьи от этого не прибавилось.
      operation(
          amount: -1000,
          income: false,
          categoryFk: balanceCorrectionCategoryPk),
      operation(
          amount: 1000, income: true, categoryFk: balanceCorrectionCategoryPk),
    ], twoWallets());

    expect(totals.expense, closeTo(500, 0.001));
    expect(totals.income, 0);
    expect(totals.count, 1);
    expect(totals.expenseByCategory.containsKey(balanceCorrectionCategoryPk),
        isFalse);
  });

  test("расходы разносятся по людям", () {
    final DashboardTotals totals = DashboardTotals.from([
      operation(amount: -100, income: false, owner: "papa"),
      operation(amount: -50, income: false, owner: "mama"),
      operation(amount: 300, income: true, owner: "papa"),
      // Операция, заведённая до подключения сервера, автора не имеет.
      operation(amount: -20, income: false),
    ], twoWallets());

    expect(totals.byPerson["papa"]!.expense, closeTo(100, 0.001));
    expect(totals.byPerson["papa"]!.income, closeTo(300, 0.001));
    expect(totals.byPerson["papa"]!.count, 2);
    expect(totals.byPerson["mama"]!.expense, closeTo(50, 0.001));
    expect(totals.byPerson[""]!.expense, closeTo(20, 0.001));
    expect(totals.count, 4);
  });

  test("расходы разносятся по категориям, доход туда не попадает", () {
    final DashboardTotals totals = DashboardTotals.from([
      operation(amount: -100, income: false, categoryFk: "food"),
      operation(amount: -40, income: false, categoryFk: "food"),
      operation(amount: -60, income: false, categoryFk: "transport"),
      operation(amount: 500, income: true, categoryFk: "salary"),
    ], twoWallets());

    expect(totals.expenseByCategory["food"], closeTo(140, 0.001));
    expect(totals.expenseByCategory["transport"], closeTo(60, 0.001));
    expect(totals.expenseByCategory.containsKey("salary"), isFalse);
    expect(totals.income, closeTo(500, 0.001));
  });

  test("знак суммы не влияет: считается величина, а не направление", () {
    // Расход в базе лежит отрицательным числом, доход положительным, но
    // встречается и наоборот — направление задаёт поле income.
    final DashboardTotals totals = DashboardTotals.from([
      operation(amount: -100, income: false),
      operation(amount: 100, income: false),
    ], twoWallets());

    expect(totals.expense, closeTo(200, 0.001));
  });

  test("пустой период даёт нули, а не ошибку", () {
    final DashboardTotals totals = DashboardTotals.from([], twoWallets());

    expect(totals.income, 0);
    expect(totals.expense, 0);
    expect(totals.net, 0);
    expect(totals.count, 0);
    expect(totals.byPerson, isEmpty);
    expect(totals.expenseByCategory, isEmpty);
  });

  test("счёт, которого нет в списке, не роняет подсчёт", () {
    final DashboardTotals totals = DashboardTotals.from([
      operation(amount: -100, income: false, walletFk: "удалённый счёт"),
    ], twoWallets());

    // Курс неизвестен — берём один к одному, но сумма не теряется.
    expect(totals.expense, closeTo(100, 0.001));
  });

  group("выданное руководителем и заработанное — разные деньги", () {
    test("выдача на дело не считается доходом дела", () {
      // Руководитель выдал 100 в кафе: пара связанных операций.
      final DashboardTotals totals = DashboardTotals.from([
        move(pk: "in", amount: 100, walletFk: "cafe"),
        move(pk: "out", amount: -100, walletFk: "boss", pairedTo: "in"),
        // Кафе потратило 30 и заработало 50.
        operation(amount: -30, income: false, walletFk: "cafe"),
        operation(amount: 50, income: true, walletFk: "cafe"),
      ], businessWallets());

      expect(totals.given, closeTo(100, 0.001));
      // Доход — только выручка. Выданное сюда попасть не должно.
      expect(totals.income, closeTo(50, 0.001));
      expect(totals.expense, closeTo(30, 0.001));

      final AccountTotals cafe = totals.byAccount["cafe"]!;
      expect(cafe.given, closeTo(100, 0.001));
      expect(cafe.income, closeTo(50, 0.001));
      expect(cafe.expense, closeTo(30, 0.001));
      // Остаток: выдали 100, заработали 50, потратили 30.
      expect(cafe.remaining, closeTo(120, 0.001));
      // В счёт операций идут только настоящие доходы и расходы.
      expect(cafe.count, 2);
    });

    test("сданное руководителю считается отдельной строкой", () {
      final DashboardTotals totals = DashboardTotals.from([
        move(pk: "back", amount: -40, walletFk: "cafe", pairedTo: "got"),
        move(pk: "got", amount: 40, walletFk: "boss"),
      ], businessWallets());

      expect(totals.returned, closeTo(40, 0.001));
      expect(totals.income, closeTo(0, 0.001));
      expect(totals.expense, closeTo(0, 0.001));
      expect(totals.byAccount["cafe"]!.returned, closeTo(40, 0.001));
    });

    test("перекладывание внутри своего дела не считается ничем", () {
      // Из кафе в его же кассу. Денег у дела не прибавилось и не убавилось.
      final DashboardTotals totals = DashboardTotals.from([
        move(pk: "to-cash", amount: 70, walletFk: "cafe-cash"),
        move(
            pk: "from-cafe",
            amount: -70,
            walletFk: "cafe",
            pairedTo: "to-cash"),
      ], businessWallets());

      expect(totals.given, closeTo(0, 0.001));
      expect(totals.returned, closeTo(0, 0.001));
      expect(totals.income, closeTo(0, 0.001));
      expect(totals.expense, closeTo(0, 0.001));
      expect(totals.byAccount["cafe"]!.remaining, closeTo(0, 0.001));
    });

    test("поправка остатка деньгами не двигает", () {
      // Начальный баланс счёта: операция коррекции без пары.
      final DashboardTotals totals = DashboardTotals.from([
        move(pk: "start", amount: 6900, walletFk: "cafe"),
      ], businessWallets());

      expect(totals.given, closeTo(0, 0.001));
      expect(totals.income, closeTo(0, 0.001));
      expect(totals.byAccount["cafe"]!.given, closeTo(0, 0.001));
    });

    test("подсчёт складывается в своё дело, а не считается отдельным", () {
      final DashboardTotals totals = DashboardTotals.from([
        operation(amount: -25, income: false, walletFk: "cafe-cash"),
        operation(amount: -15, income: false, walletFk: "cafe"),
      ], businessWallets());

      expect(totals.byAccount.containsKey("cafe-cash"), false,
          reason: "подсчёт показан отдельным делом");
      expect(totals.byAccount["cafe"]!.expense, closeTo(40, 0.001));
    });

    test("дела руководителя не смешиваются между собой", () {
      final DashboardTotals totals = DashboardTotals.from([
        move(pk: "in-cafe", amount: 100, walletFk: "cafe"),
        move(
            pk: "out-boss",
            amount: -100,
            walletFk: "boss",
            pairedTo: "in-cafe"),
        operation(amount: -30, income: false, walletFk: "cafe"),
        operation(amount: -80, income: false, walletFk: "boss"),
      ], businessWallets());

      expect(totals.byAccount["cafe"]!.expense, closeTo(30, 0.001));
      expect(totals.byAccount["boss"]!.expense, closeTo(80, 0.001));
      expect(totals.byAccount["boss"]!.given, closeTo(0, 0.001));
    });
  });
}

// Деньги, выданные руководителем на дело, — не доход этого дела. Бизнес их не
// заработал, ему дали оборотные средства. Сложи их с выручкой — и отчёт покажет
// заработок там, где его не было.
//
// В базе выдача лежит парой связанных операций с категорией коррекции: одна
// снимает деньги у руководителя, другая кладёт их на счёт дела.
AllWallets businessWallets() {
  final TransactionWallet boss = TransactionWallet(
    walletPk: "boss",
    name: "Руководитель",
    dateCreated: DateTime(2026, 1, 1),
    order: 0,
    currency: "tjs",
    decimals: 2,
  );
  final TransactionWallet cafe = TransactionWallet(
    walletPk: "cafe",
    name: "Кафе",
    dateCreated: DateTime(2026, 1, 1),
    order: 1,
    currency: "tjs",
    decimals: 2,
  );
  // Подсчёт внутри кафе: касса. Перекладывание между кафе и кассой — дело
  // внутреннее, деньгами бизнеса оно не двигает.
  final TransactionWallet cafeCash = TransactionWallet(
    walletPk: "cafe-cash",
    name: "Касса кафе",
    dateCreated: DateTime(2026, 1, 1),
    order: 2,
    currency: "tjs",
    decimals: 2,
    mainWalletPk: "cafe",
  );

  return AllWallets(
    list: [boss, cafe, cafeCash],
    indexedByPk: {"boss": boss, "cafe": cafe, "cafe-cash": cafeCash},
  );
}

Transaction move({
  required String pk,
  required double amount,
  required String walletFk,
  String? pairedTo,
}) =>
    Transaction(
      transactionPk: pk,
      name: "",
      amount: amount,
      note: "",
      categoryFk: "0",
      walletFk: walletFk,
      dateCreated: DateTime(2026, 8, 1),
      income: amount > 0,
      paid: true,
      skipPaid: false,
      pairedTransactionFk: pairedTo,
    );
