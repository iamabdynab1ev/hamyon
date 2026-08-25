import 'package:hamyon/colors.dart';
import 'package:hamyon/database/tables.dart';
import 'package:hamyon/functions.dart';
import 'package:hamyon/struct/currencyFunctions.dart';
import 'package:hamyon/struct/databaseGlobal.dart';
import 'package:hamyon/widgets/button.dart';
import 'package:hamyon/widgets/framework/pageFramework.dart';
import 'package:hamyon/widgets/settingsContainers.dart';
import 'package:hamyon/widgets/textWidgets.dart';
import 'package:provider/provider.dart';
import 'package:easy_localization/easy_localization.dart';
import 'package:hamyon/widgets/pieChart.dart';
import 'package:flutter/material.dart';

// Сводка для владельца семьи. После синхронизации на его устройстве лежат
// операции всех родных, поэтому всё считается локально, без обращений к серверу.
// Разделение по людям опирается на поле автора, которое проставляется при
// создании операции.

// Переводы между счетами лежат в служебной категории с этим ключом — так их
// заводит createCorrectionTransaction.
const String balanceCorrectionCategoryPk = "0";

enum DashboardPeriod { month, quarter, year }

class OwnerDashboardPage extends StatefulWidget {
  const OwnerDashboardPage({super.key});

  @override
  State<OwnerDashboardPage> createState() => _OwnerDashboardPageState();
}

class _OwnerDashboardPageState extends State<OwnerDashboardPage> {
  DashboardPeriod period = DashboardPeriod.month;
  DashboardTotals? current;
  DashboardTotals? previous;
  Map<String, TransactionCategory> categoriesByPk = {};
  bool isLoading = true;
  String loadError = "";

  @override
  void initState() {
    super.initState();
    load();
  }

  DateTimeRange rangeFor(DashboardPeriod period, {int shiftBack = 0}) {
    final DateTime now = DateTime.now();
    switch (period) {
      case DashboardPeriod.month:
        final DateTime start = DateTime(now.year, now.month - shiftBack, 1);
        return DateTimeRange(
            start: start,
            end: DateTime(start.year, start.month + 1, 1)
                .subtract(const Duration(seconds: 1)));
      case DashboardPeriod.quarter:
        final DateTime start =
            DateTime(now.year, now.month - 2 - shiftBack * 3, 1);
        return DateTimeRange(
            start: start,
            end: DateTime(start.year, start.month + 3, 1)
                .subtract(const Duration(seconds: 1)));
      case DashboardPeriod.year:
        final DateTime start = DateTime(now.year - shiftBack, 1, 1);
        return DateTimeRange(
            start: start,
            end: DateTime(start.year + 1, 1, 1)
                .subtract(const Duration(seconds: 1)));
    }
  }

  Future<void> load() async {
    setState(() {
      isLoading = true;
      loadError = "";
    });

    final AllWallets allWallets =
        Provider.of<AllWallets>(context, listen: false);
    final DateTimeRange currentRange = rangeFor(period);
    final DateTimeRange previousRange = rangeFor(period, shiftBack: 1);

    try {
      final List<Transaction> currentTransactions = await database
          .getPaidTransactionsInRange(currentRange.start, currentRange.end);
      final List<Transaction> previousTransactions = await database
          .getPaidTransactionsInRange(previousRange.start, previousRange.end);
      final List<TransactionCategory> categories =
          await database.getAllCategories();

      if (!mounted) return;
      setState(() {
        current = DashboardTotals.from(currentTransactions, allWallets);
        previous = DashboardTotals.from(previousTransactions, allWallets);
        categoriesByPk = {
          for (TransactionCategory category in categories)
            category.categoryPk: category
        };
        isLoading = false;
      });
    } catch (error) {
      // Без этого сломавшийся запрос оставлял бы крутящийся кружок навсегда.
      if (!mounted) return;
      setState(() {
        loadError = error.toString();
        isLoading = false;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return PageFramework(
      title: "owner-dashboard".tr(),
      listWidgets: [
        Padding(
          padding: const EdgeInsetsDirectional.symmetric(horizontal: 13),
          child: SegmentedButton<DashboardPeriod>(
            segments: [
              ButtonSegment(
                  value: DashboardPeriod.month, label: Text("month".tr())),
              ButtonSegment(
                  value: DashboardPeriod.quarter, label: Text("quarter".tr())),
              ButtonSegment(
                  value: DashboardPeriod.year, label: Text("year".tr())),
            ],
            selected: {period},
            showSelectedIcon: false,
            onSelectionChanged: (selection) {
              setState(() => period = selection.first);
              load();
            },
          ),
        ),
        if (isLoading)
          const Padding(
            padding: EdgeInsetsDirectional.all(30),
            child: Center(child: CircularProgressIndicator()),
          )
        else if (loadError.isNotEmpty || current == null || previous == null)
          Padding(
            padding: const EdgeInsetsDirectional.all(20),
            child: Column(
              children: [
                DashboardEmpty(text: "dashboard-load-error".tr()),
                const SizedBox(height: 10),
                Button(
                  label: "retry".tr(),
                  onTap: load,
                  expandedLayout: true,
                ),
              ],
            ),
          )
        else
          DashboardBody(
            current: current!,
            previous: previous!,
            categoriesByPk: categoriesByPk,
          ),
      ],
    );
  }
}

class PersonTotals {
  double income = 0;
  double expense = 0;
  int count = 0;
}

// Итоги по одному делу. Выданное руководителем держим отдельно от выручки: это
// не заработок бизнеса, а оборотные деньги. Сложи их вместе — и отчёт покажет
// доход там, где дело ничего не заработало.
class AccountTotals {
  double given = 0;
  double returned = 0;
  double income = 0;
  double expense = 0;
  int count = 0;

  // Сколько из выданного ещё не потрачено. Главное число для руководителя:
  // выданное плюс заработанное минус потраченное и сданное обратно.
  double get remaining => given + income - expense - returned;
}

class DashboardTotals {
  DashboardTotals({
    required this.income,
    required this.expense,
    required this.given,
    required this.returned,
    required this.count,
    required this.byPerson,
    required this.byAccount,
    required this.expenseByCategory,
  });

  final double income;
  final double expense;

  // Выдано руководителем на дела и сдано им обратно. Это движение денег между
  // своими счетами, а не доход и расход: бизнес их не заработал и не потратил.
  final double given;
  final double returned;

  final int count;
  final Map<String, PersonTotals> byPerson;
  final Map<String, AccountTotals> byAccount;
  final Map<String, double> expenseByCategory;

  double get net => income - expense;

  factory DashboardTotals.from(
      List<Transaction> transactions, AllWallets allWallets) {
    double income = 0;
    double expense = 0;
    double given = 0;
    double returned = 0;
    final Map<String, PersonTotals> byPerson = {};
    final Map<String, AccountTotals> byAccount = {};
    final Map<String, double> expenseByCategory = {};

    // Перевод между счетами лежит в базе двумя операциями, и ссылка есть только
    // у одной из них — у той, откуда деньги ушли. Чтобы найти вторую сторону с
    // любого конца, заводим указатель в обратную сторону.
    final Map<String, Transaction> pointingAt = {};
    for (Transaction transaction in transactions) {
      final String? paired = transaction.pairedTransactionFk;
      if (paired != null) pointingAt[paired] = transaction;
    }

    String accountOfWallet(String walletPk) {
      final TransactionWallet? wallet = allWallets.indexedByPk[walletPk];
      if (wallet == null) return walletPk;
      return (wallet.mainWalletPk ?? "").isEmpty
          ? wallet.walletPk
          : wallet.mainWalletPk!;
    }

    for (Transaction transaction in transactions) {
      // Счета бывают в разных валютах, а складывать нужно в одной — иначе
      // тысяча сомони и тысяча долларов дадут две тысячи чего-то.
      final double signed = transaction.amount *
          amountRatioToPrimaryCurrencyGivenPk(allWallets, transaction.walletFk);
      final double amount = signed.abs();

      final String business = accountOfWallet(transaction.walletFk);
      final AccountTotals account =
          byAccount.putIfAbsent(business, () => AccountTotals());

      if (transaction.categoryFk == balanceCorrectionCategoryPk) {
        // Вторая сторона перевода: либо на неё ссылается эта операция, либо
        // она ссылается на эту.
        final String? paired = transaction.pairedTransactionFk;
        final Transaction? counterpart = paired != null
            ? transactions
                .where((other) => other.transactionPk == paired)
                .firstOrNull
            : pointingAt[transaction.transactionPk];

        // Пары нет — это поправка остатка, а не перевод. Ею выставляют
        // начальный баланс счёта, деньгами она не двигает.
        if (counterpart == null) continue;

        // Перекладывание внутри своего дела — из кассы на карту — деньгами
        // дела не двигает. Ни доходом, ни выдачей это не считается.
        if (accountOfWallet(counterpart.walletFk) == business) continue;

        // Пришло снаружи — руководитель выдал на дело. Ушло наружу — работник
        // сдал выручку обратно.
        if (signed > 0) {
          given += amount;
          account.given += amount;
        } else {
          returned += amount;
          account.returned += amount;
        }
        continue;
      }

      // Операции, заведённые до подключения сервера, автора не имеют — держим их
      // отдельной строкой, а не приписываем кому-то из родных.
      final String person = (transaction.transactionOwnerEmail ?? "").isEmpty
          ? ""
          : transaction.transactionOwnerEmail!;
      final PersonTotals totals =
          byPerson.putIfAbsent(person, () => PersonTotals());
      totals.count += 1;
      account.count += 1;

      if (transaction.income) {
        income += amount;
        totals.income += amount;
        account.income += amount;
      } else {
        expense += amount;
        totals.expense += amount;
        account.expense += amount;
        expenseByCategory[transaction.categoryFk] =
            (expenseByCategory[transaction.categoryFk] ?? 0) + amount;
      }
    }

    return DashboardTotals(
      income: income,
      expense: expense,
      given: given,
      returned: returned,
      count: byPerson.values.fold(0, (sum, person) => sum + person.count),
      byPerson: byPerson,
      byAccount: byAccount,
      expenseByCategory: expenseByCategory,
    );
  }
}

class DashboardBody extends StatelessWidget {
  const DashboardBody({
    required this.current,
    required this.previous,
    required this.categoriesByPk,
    super.key,
  });

  final DashboardTotals current;
  final DashboardTotals previous;
  final Map<String, TransactionCategory> categoriesByPk;

  @override
  Widget build(BuildContext context) {
    final List<MapEntry<String, PersonTotals>> people = current.byPerson.entries
        .toList()
      ..sort((a, b) => b.value.expense.compareTo(a.value.expense));

    final List<MapEntry<String, double>> categories =
        current.expenseByCategory.entries.toList()
          ..sort((a, b) => b.value.compareTo(a.value));

    final AllWallets allWallets = Provider.of<AllWallets>(context);

    // Дела по обороту: у кого больше движения, тот и выше. Считаем по всему
    // вместе — и по выданному, и по заработанному, и по потраченному, — иначе
    // дело, которое только тратит выданное, оказалось бы внизу списка.
    final List<MapEntry<String, AccountTotals>> businesses =
        current.byAccount.entries.toList()
          ..sort((a, b) => (b.value.given + b.value.income + b.value.expense)
              .compareTo(a.value.given + a.value.income + a.value.expense));

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        const SizedBox(height: 10),
        DashboardAmountRow(
          label: "income".tr(),
          amount: current.income,
          previousAmount: previous.income,
          allWallets: allWallets,
          positiveIsGood: true,
        ),
        DashboardAmountRow(
          label: "expense".tr(),
          amount: current.expense,
          previousAmount: previous.expense,
          allWallets: allWallets,
          positiveIsGood: false,
        ),
        DashboardAmountRow(
          label: "net-total".tr(),
          amount: current.net,
          previousAmount: previous.net,
          allWallets: allWallets,
          positiveIsGood: true,
        ),
        // Выданное на дела и сданное обратно — не доход и не расход, а
        // перекладывание своих же денег. Показываем отдельными строками и
        // только когда такое движение было: у семьи, где деньги никто никому
        // не выдаёт, эти строки только мешали бы.
        if (current.given != 0 || previous.given != 0)
          DashboardAmountRow(
            label: "given-by-owner".tr(),
            amount: current.given,
            previousAmount: previous.given,
            allWallets: allWallets,
            positiveIsGood: true,
          ),
        if (current.returned != 0 || previous.returned != 0)
          DashboardAmountRow(
            label: "returned-to-owner".tr(),
            amount: current.returned,
            previousAmount: previous.returned,
            allWallets: allWallets,
            positiveIsGood: true,
          ),
        if (businesses.length > 1) ...[
          const SizedBox(height: 15),
          DashboardSectionTitle(title: "by-business".tr()),
          for (MapEntry<String, AccountTotals> business in businesses)
            BusinessRow(
              name: allWallets.indexedByPk[business.key]?.name ??
                  "unknown-member".tr(),
              totals: business.value,
              allWallets: allWallets,
            ),
        ],
        const SizedBox(height: 15),
        DashboardSectionTitle(title: "by-member".tr()),
        if (people.isEmpty)
          DashboardEmpty(text: "no-transactions-found".tr())
        else
          for (MapEntry<String, PersonTotals> person in people)
            PersonSpendingRow(
              name: person.key.isEmpty ? "unknown-member".tr() : person.key,
              totals: person.value,
              shareOfTotal: current.expense <= 0
                  ? 0
                  : person.value.expense / current.expense,
              allWallets: allWallets,
            ),
        const SizedBox(height: 15),
        DashboardSectionTitle(title: "spending-by-category".tr()),
        if (categories.isEmpty)
          DashboardEmpty(text: "no-transactions-found".tr())
        else
          SizedBox(
            height: 275,
            child: PieChartWrapper(
              pieChartDisplayStateKey: GlobalKey<PieChartDisplayState>(),
              data: [
                for (MapEntry<String, double> category in categories)
                  if (categoriesByPk[category.key] != null)
                    CategoryWithTotal(
                      category: categoriesByPk[category.key]!,
                      total: category.value,
                    )
              ],
              totalSpent: current.expense,
              setSelectedCategory: (categoryPk, category) {},
            ),
          ),
        const SizedBox(height: 25),
      ],
    );
  }
}

class DashboardSectionTitle extends StatelessWidget {
  const DashboardSectionTitle({required this.title, super.key});

  final String title;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsetsDirectional.only(start: 13, bottom: 5),
      child: TextFont(text: title, fontSize: 16, fontWeight: FontWeight.bold),
    );
  }
}

class DashboardEmpty extends StatelessWidget {
  const DashboardEmpty({required this.text, super.key});

  final String text;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding:
          const EdgeInsetsDirectional.symmetric(horizontal: 13, vertical: 8),
      child: TextFont(
          text: text, fontSize: 14, textColor: getColor(context, "textLight")),
    );
  }
}

class DashboardAmountRow extends StatelessWidget {
  const DashboardAmountRow({
    required this.label,
    required this.amount,
    required this.previousAmount,
    required this.allWallets,
    required this.positiveIsGood,
    super.key,
  });

  final String label;
  final double amount;
  final double previousAmount;
  final AllWallets allWallets;
  final bool positiveIsGood;

  @override
  Widget build(BuildContext context) {
    return SettingsContainer(
      title: label,
      description: convertToMoney(allWallets, amount),
      afterWidget: DashboardChangeLabel(
        amount: amount,
        previousAmount: previousAmount,
        positiveIsGood: positiveIsGood,
      ),
    );
  }
}

class DashboardChangeLabel extends StatelessWidget {
  const DashboardChangeLabel({
    required this.amount,
    required this.previousAmount,
    required this.positiveIsGood,
    super.key,
  });

  final double amount;
  final double previousAmount;
  final bool positiveIsGood;

  @override
  Widget build(BuildContext context) {
    // Без прошлого периода сравнивать не с чем: рост «с нуля» в процентах
    // бесконечен и сбивал бы с толку.
    if (previousAmount == 0) {
      return TextFont(
          text: "—", fontSize: 14, textColor: getColor(context, "textLight"));
    }

    final double change =
        (amount - previousAmount) / previousAmount.abs() * 100;
    final bool isGood = positiveIsGood ? change >= 0 : change <= 0;

    return TextFont(
      text: (change >= 0 ? "+" : "") + change.toStringAsFixed(0) + "%",
      fontSize: 15,
      fontWeight: FontWeight.bold,
      textColor: isGood
          ? getColor(context, "incomeAmount")
          : getColor(context, "expenseAmount"),
    );
  }
}

// Строка человека с полоской доли: числа рядом друг с другом сравнивать трудно,
// а по длине полосок сразу видно, на кого уходит больше.
// Строка одного дела в сводке руководителя: сколько ему выдали, сколько оно
// заработало и потратило, и сколько из выданного осталось.
//
// Четыре числа, а не два, потому что выданное — не заработок: сложи их вместе,
// и отчёт покажет доход там, где дело ничего не заработало.
class BusinessRow extends StatelessWidget {
  const BusinessRow({
    required this.name,
    required this.totals,
    required this.allWallets,
    super.key,
  });

  final String name;
  final AccountTotals totals;
  final AllWallets allWallets;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding:
          const EdgeInsetsDirectional.symmetric(horizontal: 13, vertical: 5),
      child: Container(
        padding: const EdgeInsetsDirectional.all(13),
        decoration: BoxDecoration(
          color: getColor(context, "lightDarkAccentHeavyLight"),
          borderRadius: BorderRadiusDirectional.circular(15),
          boxShadow: boxShadowCheck(boxShadowGeneral(context)),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Expanded(
                  child: TextFont(
                    text: name,
                    fontSize: 16,
                    fontWeight: FontWeight.bold,
                    maxLines: 1,
                  ),
                ),
                TextFont(
                  text: convertToMoney(allWallets, totals.remaining),
                  fontSize: 16,
                  fontWeight: FontWeight.bold,
                  textColor: getColor(context,
                      totals.remaining < 0 ? "expenseAmount" : "incomeAmount"),
                ),
              ],
            ),
            const SizedBox(height: 2),
            TextFont(
              text: "remaining-of-given".tr(),
              fontSize: 13,
              textColor: getColor(context, "textLight"),
            ),
            const SizedBox(height: 8),
            if (totals.given != 0)
              BusinessAmountLine(
                label: "given-by-owner".tr(),
                amount: totals.given,
                allWallets: allWallets,
              ),
            BusinessAmountLine(
              label: "income".tr(),
              amount: totals.income,
              allWallets: allWallets,
              colorKey: "incomeAmount",
            ),
            BusinessAmountLine(
              label: "expense".tr(),
              amount: totals.expense,
              allWallets: allWallets,
              colorKey: "expenseAmount",
            ),
            if (totals.returned != 0)
              BusinessAmountLine(
                label: "returned-to-owner".tr(),
                amount: totals.returned,
                allWallets: allWallets,
              ),
          ],
        ),
      ),
    );
  }
}

class BusinessAmountLine extends StatelessWidget {
  const BusinessAmountLine({
    required this.label,
    required this.amount,
    required this.allWallets,
    this.colorKey,
    super.key,
  });

  final String label;
  final double amount;
  final AllWallets allWallets;
  final String? colorKey;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsetsDirectional.symmetric(vertical: 2),
      child: Row(
        children: [
          Expanded(
            child: TextFont(
              text: label,
              fontSize: 14,
              textColor: getColor(context, "textLight"),
              maxLines: 1,
            ),
          ),
          TextFont(
            text: convertToMoney(allWallets, amount),
            fontSize: 14,
            fontWeight: FontWeight.bold,
            textColor: colorKey == null ? null : getColor(context, colorKey!),
          ),
        ],
      ),
    );
  }
}

class PersonSpendingRow extends StatelessWidget {
  const PersonSpendingRow({
    required this.name,
    required this.totals,
    required this.shareOfTotal,
    required this.allWallets,
    super.key,
  });

  final String name;
  final PersonTotals totals;
  final double shareOfTotal;
  final AllWallets allWallets;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding:
          const EdgeInsetsDirectional.symmetric(horizontal: 13, vertical: 5),
      child: Container(
        padding: const EdgeInsetsDirectional.all(13),
        decoration: BoxDecoration(
          color: getColor(context, "lightDarkAccentHeavyLight"),
          borderRadius: BorderRadiusDirectional.circular(15),
          boxShadow: boxShadowCheck(boxShadowGeneral(context)),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Expanded(
                  child: TextFont(
                    text: name,
                    fontSize: 16,
                    fontWeight: FontWeight.bold,
                    maxLines: 1,
                  ),
                ),
                TextFont(
                  text: convertToMoney(allWallets, totals.expense),
                  fontSize: 16,
                  fontWeight: FontWeight.bold,
                  textColor: getColor(context, "expenseAmount"),
                ),
              ],
            ),
            const SizedBox(height: 8),
            ClipRRect(
              borderRadius: BorderRadiusDirectional.circular(10),
              child: LinearProgressIndicator(
                value: shareOfTotal.clamp(0, 1),
                minHeight: 8,
                backgroundColor: getColor(context, "lightDarkAccent"),
                color: Theme.of(context).colorScheme.primary,
              ),
            ),
            const SizedBox(height: 6),
            TextFont(
              text: (shareOfTotal * 100).toStringAsFixed(0) +
                  "% · " +
                  "income".tr() +
                  ": " +
                  convertToMoney(allWallets, totals.income) +
                  " · " +
                  totals.count.toString(),
              fontSize: 13,
              maxLines: 2,
              textColor: getColor(context, "textLight"),
            ),
          ],
        ),
      ),
    );
  }
}
