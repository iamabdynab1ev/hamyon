import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/material.dart';
import 'package:hamyon/colors.dart';
import 'package:hamyon/database/tables.dart';
import 'package:hamyon/functions.dart';
import 'package:hamyon/pages/ownerDashboardPage.dart';
import 'package:hamyon/struct/businessAccounts.dart';
import 'package:hamyon/struct/databaseGlobal.dart';
import 'package:hamyon/widgets/textWidgets.dart';
import 'package:provider/provider.dart';

// Отчёт по одному делу: сколько руководитель выдал, сколько дело заработало и
// потратило, сколько из выданного осталось.
//
// Четыре числа, а не два, потому что выданное — не заработок. Руководитель дал
// сто сомони в кафе; кафе их не заработало, ему дали оборотные деньги. Сложи их
// с выручкой — и отчёт покажет доход там, где его не было.
//
// Считается по делу целиком: главный счёт и подсчета внутри него. Иначе
// переложенное в кассу выглядело бы отдельным бизнесом.
class BusinessSummary extends StatefulWidget {
  const BusinessSummary({required this.wallet, this.period, super.key});

  final TransactionWallet wallet;

  // Период, выбранный на странице счёта. Пусто — считаем за всё время.
  //
  // Без него выходило вразнобой: доход с расходом страница показывала за
  // выбранный месяц, а выданное и остаток — за всё время, и числа не сходились
  // друг с другом на одном экране.
  final DateTimeRange? period;

  @override
  State<BusinessSummary> createState() => _BusinessSummaryState();
}

class _BusinessSummaryState extends State<BusinessSummary> {
  // Поток заводится один раз и пересоздаётся, только когда меняются его
  // условия. Создавать его прямо в build нельзя: страница перерисовывается на
  // каждую прокрутку и на каждое изменение счетов, и при каждой перерисовке
  // прежняя подписка рвалась бы, а к базе уходил бы новый запрос. Приложение от
  // этого заметно подтормаживало.
  Stream<List<Transaction>>? operations;
  String? watchedAccount;
  DateTimeRange? watchedPeriod;

  void ensureStream(AllWallets allWallets) {
    final String account = accountPkOf(widget.wallet);
    if (operations != null &&
        watchedAccount == account &&
        watchedPeriod == widget.period) {
      return;
    }

    // Список счетов у работника отфильтрован, поэтому дело собираем по
    // указателю: в нём лежат все счета, включая чужие, и подсчета своего дела
    // из него не пропадут.
    final List<TransactionWallet> parts =
        walletsOfAccount(allWallets.indexedByPk.values.toList(), account);

    watchedAccount = account;
    watchedPeriod = widget.period;
    operations = database.watchTransactionsOfWallets(
        [for (final w in parts) w.walletPk],
        period: widget.period);
  }

  @override
  Widget build(BuildContext context) {
    final AllWallets allWallets = Provider.of<AllWallets>(context);
    ensureStream(allWallets);

    return StreamBuilder<List<Transaction>>(
      stream: operations,
      builder: (context, snapshot) {
        final List<Transaction> rows = snapshot.data ?? [];
        if (rows.isEmpty) return const SizedBox.shrink();

        final AccountTotals totals = DashboardTotals.from(rows, allWallets)
                .byAccount[accountPkOf(widget.wallet)] ??
            AccountTotals();

        // Пока руководитель ничего не выдавал и работник ничего не сдавал,
        // показывать нечего: обычные доход и расход и так стоят выше.
        if (totals.given == 0 && totals.returned == 0) {
          return const SizedBox.shrink();
        }

        return Padding(
          padding: const EdgeInsetsDirectional.symmetric(
              horizontal: 13, vertical: 5),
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
                        text: "remaining-of-given".tr(),
                        fontSize: 15,
                        fontWeight: FontWeight.bold,
                        maxLines: 2,
                      ),
                    ),
                    TextFont(
                      text: convertToMoney(allWallets, totals.remaining),
                      fontSize: 16,
                      fontWeight: FontWeight.bold,
                      textColor: getColor(
                          context,
                          totals.remaining < 0
                              ? "expenseAmount"
                              : "incomeAmount"),
                    ),
                  ],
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
      },
    );
  }
}
