import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:provider/provider.dart';
import 'package:hamyon/database/tables.dart';
import 'package:hamyon/functions.dart';
import 'package:hamyon/struct/businessAccounts.dart';
import 'package:hamyon/struct/familyServer.dart';
import 'package:hamyon/struct/settings.dart';
import 'package:hamyon/widgets/globalSnackbar.dart';
import 'package:hamyon/widgets/openPopup.dart';
import 'package:hamyon/widgets/openSnackbar.dart';
import 'package:hamyon/widgets/settingsContainers.dart';

// Код приглашения на счёт бизнеса.
//
// Руководитель диктует его тому, кто будет вести это дело: работник вводит код
// при регистрации и сразу оказывается закреплён за этим счётом. Показываем
// только руководителю и только у главного счёта — у подсчетов своего кода нет,
// они живут внутри дела.
//
// Код берётся с сервера при каждом открытии, а не хранится в приложении: он
// может смениться с другого устройства, и показать устаревший означало бы
// продиктовать код, по которому уже не пускают.
class BusinessAccountCode extends StatefulWidget {
  const BusinessAccountCode({required this.wallet, super.key});

  final TransactionWallet wallet;

  @override
  State<BusinessAccountCode> createState() => _BusinessAccountCodeState();
}

class _BusinessAccountCodeState extends State<BusinessAccountCode> {
  String joinCode = "";
  bool isBusy = false;

  bool get isShown =>
      FamilyServer.isSignedIn &&
      FamilyServer.isOwner &&
      isMainAccount(widget.wallet);

  @override
  void initState() {
    super.initState();
    if (isShown) loadCode();
  }

  Future<void> loadCode() async {
    try {
      final List<FamilyAccount> accounts = await accountsCached();
      String found = "";
      for (final FamilyAccount account in accounts) {
        if (account.id == widget.wallet.walletPk) found = account.joinCode;
      }

      // Счёт мог не завестись на сервере при создании — например, связи тогда
      // не было. Заводим сейчас: повторный вызов второе дело не создаёт и
      // возвращает прежний код.
      if (found.isEmpty) found = await registerAccountOnServer(widget.wallet);

      if (mounted) setState(() => joinCode = found);
    } catch (error) {
      // Без связи кода просто не будет — строка не покажется. Ошибку сюда не
      // выносим: человек пришёл править счёт, а не разбираться с сервером.
      print("Код счёта не получен: " + error.toString());
    }
  }

  Future<void> issueNewCode() async {
    setState(() => isBusy = true);
    try {
      final FamilyAccount account =
          await FamilyServer.replaceAccountCode(widget.wallet.walletPk);
      // Код только что изменился — запомненный список устарел.
      forgetAccounts();
      if (mounted) setState(() => joinCode = account.joinCode);
    } catch (error) {
      openSnackbar(SnackbarMessage(
        title: "sign-in-error".tr(),
        description: error.toString(),
        icon: Icons.error_outline_rounded,
      ));
    } finally {
      if (mounted) setState(() => isBusy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    if (!isShown || joinCode.isEmpty) return const SizedBox.shrink();

    return Column(
      children: [
        SettingsContainer(
          title: "business-account-code".tr(),
          description:
              joinCode + "\n" + "business-account-code-description".tr(),
          icon: appStateSettings["outlinedIcons"]
              ? Icons.key_outlined
              : Icons.key_rounded,
          onTap: () {
            Clipboard.setData(ClipboardData(text: joinCode));
            openSnackbar(SnackbarMessage(
              title: "copied-to-clipboard".tr(),
              icon: Icons.copy_rounded,
            ));
          },
        ),
        SettingsContainer(
          title: "new-business-account-code".tr(),
          description: "new-business-account-code-description".tr(),
          icon: appStateSettings["outlinedIcons"]
              ? Icons.autorenew_outlined
              : Icons.autorenew_rounded,
          onTap: isBusy
              ? () {}
              : () {
                  openPopup(
                    context,
                    title: "new-business-account-code".tr(),
                    description: "new-business-account-code-description".tr(),
                    icon: Icons.autorenew_rounded,
                    onCancelLabel: "cancel".tr(),
                    onCancel: () => popRoute(context),
                    onSubmitLabel: "ok".tr(),
                    onSubmit: () {
                      popRoute(context);
                      issueNewCode();
                    },
                  );
                },
        ),
      ],
    );
  }
}

// showBusinessAccountCode показывает код приглашения сразу после того, как
// руководитель открыл новое дело.
//
// Без этого получалось глухо: счёт заводится, код на сервере есть, а человек
// его не видит — надо догадаться открыть карточку счёта заново. Момент, когда
// код нужен, — именно этот: дело только что открыто, и его надо кому-то
// поручить. Так же показывается код восстановления при регистрации.
Future<void> showBusinessAccountCode(BuildContext context, String code) async {
  await openPopup(
    context,
    icon: appStateSettings["outlinedIcons"]
        ? Icons.key_outlined
        : Icons.key_rounded,
    title: "business-account-code".tr(),
    description: "business-account-code-description".tr(),
    descriptionWidget: Padding(
      padding: const EdgeInsetsDirectional.symmetric(vertical: 12),
      child: SelectableText(
        code,
        textAlign: TextAlign.center,
        style: const TextStyle(
          fontSize: 22,
          fontWeight: FontWeight.bold,
          letterSpacing: 2,
        ),
      ),
    ),
    onSubmitLabel: "copy".tr(),
    onSubmit: () {
      Clipboard.setData(ClipboardData(text: code));
      openSnackbar(SnackbarMessage(
        title: "copied".tr(),
        icon: Icons.check_rounded,
      ));
    },
    onCancelLabel: "ok".tr(),
    onCancel: () => popRoute(context),
  );
}

// Пометка о том, что этот счёт живёт внутри дела.
//
// Без неё подсчёт на экране ничем не отличался от главного счёта, и человек не
// понимал, почему у одного есть код приглашения, а у другого нет. Показываем
// имя дела, внутри которого он заведён.
class SubAccountNote extends StatelessWidget {
  const SubAccountNote({required this.wallet, super.key});

  final TransactionWallet wallet;

  @override
  Widget build(BuildContext context) {
    if (isMainAccount(wallet)) return const SizedBox.shrink();

    final AllWallets allWallets = Provider.of<AllWallets>(context);
    final String mainName =
        allWallets.indexedByPk[accountPkOf(wallet)]?.name ?? "";
    if (mainName.isEmpty) return const SizedBox.shrink();

    return SettingsContainer(
      title: "sub-account".tr(),
      description: "sub-account-of".tr() + " " + mainName,
      icon: appStateSettings["outlinedIcons"]
          ? Icons.subdirectory_arrow_right_outlined
          : Icons.subdirectory_arrow_right_rounded,
    );
  }
}
