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
}
