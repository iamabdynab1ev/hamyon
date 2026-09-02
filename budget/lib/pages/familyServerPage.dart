import 'dart:async';

import 'package:hamyon/main.dart';
import 'package:hamyon/colors.dart';
import 'package:hamyon/functions.dart';
import 'package:hamyon/struct/familyRequests.dart';
import 'package:hamyon/struct/familyServer.dart';
import 'package:hamyon/struct/languageMap.dart';
import 'package:hamyon/struct/settings.dart';
import 'package:hamyon/widgets/accessRequestsDot.dart';
import 'package:hamyon/widgets/button.dart';
import 'package:hamyon/widgets/framework/pageFramework.dart';
import 'package:hamyon/widgets/globalSnackbar.dart';
import 'package:hamyon/widgets/navigationFramework.dart';
import 'package:hamyon/widgets/navigationSidebar.dart';
import 'package:hamyon/widgets/openBottomSheet.dart';
import 'package:hamyon/widgets/googleSignInButton.dart';
import 'package:hamyon/widgets/openSnackbar.dart';
import 'package:hamyon/widgets/settingsContainers.dart';
import 'package:hamyon/widgets/textInput.dart';
import 'package:hamyon/widgets/textWidgets.dart';
import 'package:easy_localization/easy_localization.dart';
import 'package:hamyon/database/tables.dart';
import 'package:hamyon/struct/databaseGlobal.dart';
import 'package:hamyon/widgets/openPopup.dart';
import 'package:hamyon/widgets/framework/popupFramework.dart';
import 'package:hamyon/widgets/serverFilesPage.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart' show Clipboard, ClipboardData;

// Два пути: войти, если запись уже есть, или завести её. При регистрации можно
// вписать код приглашения — тогда человек попадает не к себе, а к тому, кто
// код дал, и ждёт его согласия.
// byCode — вход работника по коду дела: ни логина, ни пароля, ни имени он не
// вводит, всё это за него сделал руководитель, когда открывал дело. Стоит
// первым: работников больше, чем руководителей, и приходят они чаще.
enum FamilyServerFormMode { byCode, signIn, register }

class FamilyServerPage extends StatefulWidget {
  const FamilyServerPage({super.key});

  @override
  State<FamilyServerPage> createState() => _FamilyServerPageState();
}

class _FamilyServerPageState extends State<FamilyServerPage> {
  @override
  Widget build(BuildContext context) {
    return PageFramework(
      title: "family-server".tr(),
      listWidgets: [
        if (FamilyServer.isSignedIn)
          FamilyServerAccount(onChanged: () => setState(() {}))
        else
          FamilyServerSignInForm(onSignedIn: () => setState(() {})),
      ],
    );
  }
}

class FamilyServerSignInForm extends StatefulWidget {
  const FamilyServerSignInForm({required this.onSignedIn, super.key});

  final VoidCallback onSignedIn;

  @override
  State<FamilyServerSignInForm> createState() => _FamilyServerSignInFormState();
}

class _FamilyServerSignInFormState extends State<FamilyServerSignInForm> {
  FamilyServerFormMode mode = FamilyServerFormMode.signIn;
  bool isBusy = false;
  bool googleAvailable = false;

  // Пока главный не согласился, работать нечем. Экран ждёт и сам входит, как
  // только доступ откроют, — человеку не нужно гадать, когда пробовать снова.
  bool waitingForApproval = false;
  Timer? approvalTimer;

  String serverUrl = "";
  // Поле адреса показываем, только когда в сборку он не вшит: иначе человеку
  // пришлось бы вводить то, чего он не знает.
  bool showServerField = false;
  String login = "";
  String password = "";
  String name = "";
  String joinCode = "";

  @override
  void initState() {
    super.initState();
    serverUrl = FamilyServer.baseUrl.isNotEmpty
        ? FamilyServer.baseUrl
        : FamilyServer.defaultServerUrl;
    showServerField = serverUrl.isEmpty;
    checkGoogleAvailable();
  }

  @override
  void dispose() {
    approvalTimer?.cancel();
    super.dispose();
  }

  // Кнопку Google показываем, только если сервер для неё настроен: иначе она
  // вела бы в отказ.
  Future<void> checkGoogleAvailable() async {
    if (serverUrl.trim().isEmpty) return;
    final bool available = await FamilyServer.supportsGoogleSignIn(serverUrl);
    if (mounted) setState(() => googleAvailable = available);
  }

  void showError(Object error) {
    openSnackbar(SnackbarMessage(
      title: "sign-in-error".tr(),
      description:
          error is FamilyServerException ? error.message : error.toString(),
      icon: Icons.error_outline_rounded,
    ));
  }

  Future<void> submit() async {
    setState(() => isBusy = true);
    try {
      if (mode == FamilyServerFormMode.byCode) {
        // Записи с этого устройства уедут к руководителю при первой же
        // синхронизации. Спрашиваем заранее: человек мог вести здесь личные
        // траты и не ждать, что их увидит кто-то ещё.
        final bool? keepRecords = await askWhatToDoWithRecords();
        if (keepRecords == null) return;

        await FamilyServer.enterByCode(
            serverUrl: serverUrl, joinCode: joinCode);
        if (keepRecords == false) await database.deleteEverything();
        // Ждать согласия не надо: руководитель сам завёл этого человека.
        widget.onSignedIn();
        return;
      }

      if (mode == FamilyServerFormMode.signIn) {
        await FamilyServer.login(
            serverUrl: serverUrl, login: login, password: password);
        widget.onSignedIn();
        return;
      }

      if (joinCode.trim().isEmpty) {
        // Без кода человек заводит себя сам и становится главным у себя.
        final FamilySession session = await FamilyServer.registerFamily(
            serverUrl: serverUrl,
            familyName: name,
            login: login,
            name: name,
            password: password);
        // Код показываем сразу и один раз: узнать его потом неоткуда, на
        // сервере лежит только хеш.
        if (mounted && session.recoveryCode.isNotEmpty) {
          await showRecoveryCode(context, session.recoveryCode);
        }
        widget.onSignedIn();
        return;
      }

      // Записи с этого устройства уедут к главному при первой же
      // синхронизации. Спрашиваем заранее: человек мог вести здесь личные
      // траты и не ждать, что их увидит кто-то ещё.
      final bool? keepRecords = await askWhatToDoWithRecords();
      if (keepRecords == null) return;

      await FamilyServer.requestAccess(
          serverUrl: serverUrl,
          joinCode: joinCode,
          login: login,
          name: name,
          password: password);

      if (keepRecords == false) await database.deleteEverything();
      startWaitingForApproval();
    } catch (error) {
      showError(error);
    } finally {
      if (mounted) setState(() => isBusy = false);
    }
  }

  // Возвращает true — перенести записи, false — стереть, null — человек
  // передумал и никуда не идёт.
  Future<bool?> askWhatToDoWithRecords() async {
    // Записей нет — и спрашивать не о чем.
    final List<Transaction> existing =
        await database.getAllNewTransactions(DateTime(2000));
    if (existing.isEmpty) return true;
    // Экран мог закрыться, пока читалась база: показывать окно уже некуда.
    if (!mounted) return null;

    return await openPopup<bool>(
      context,
      icon: appStateSettings["outlinedIcons"]
          ? Icons.help_outline_rounded
          : Icons.help_rounded,
      title: "what-about-your-records".tr(),
      description: "what-about-your-records-description".tr(),
      onSubmitLabel: "keep-my-records".tr(),
      onSubmit: () => popRoute(context, true),
      onCancelLabel: "start-clean".tr(),
      onCancel: () async {
        popRoute(context);
        final dynamic confirmed = await openPopup(
          context,
          icon: appStateSettings["outlinedIcons"]
              ? Icons.warning_outlined
              : Icons.warning_rounded,
          title: "start-clean".tr(),
          description: "start-clean-warning".tr(),
          onSubmitLabel: "start-clean".tr(),
          onSubmit: () => popRoute(context, true),
          onCancelLabel: "cancel".tr(),
          onCancel: () => popRoute(context, null),
        );
        if (mounted && confirmed == true) popRoute(context, false);
      },
    );
  }

  // Возврат доступа по коду восстановления. Клиенту сюда не надо: ему пароль
  // задаёт тот, кто его пригласил, и об этом здесь сказано.
  Future<void> recover() async {
    String recoveryLogin = login;
    String recoveryCode = "";
    String freshPassword = "";

    final dynamic confirmed = await openBottomSheet(
      context,
      PopupFramework(
        title: "recover-access".tr(),
        subtitle: "recover-access-description".tr(),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            TextInput(
              labelText: "login-placeholder".tr(),
              initialValue: recoveryLogin,
              onChanged: (value) => recoveryLogin = value,
              icon: Icons.alternate_email_rounded,
            ),
            const SizedBox(height: 10),
            TextInput(
              labelText: "recovery-code".tr(),
              onChanged: (value) => recoveryCode = value,
              icon: Icons.vpn_key_outlined,
            ),
            const SizedBox(height: 10),
            TextInput(
              labelText: "new-password".tr(),
              onChanged: (value) => freshPassword = value,
              obscureText: true,
              icon: Icons.lock_reset_rounded,
            ),
            const SizedBox(height: 10),
            TextFont(
              text: "clients-have-no-recovery-code".tr(),
              fontSize: 13,
              maxLines: 3,
              textColor: getColor(context, "textLight"),
            ),
            const SizedBox(height: 15),
            Button(
              label: "recover-access".tr(),
              onTap: () => popRoute(context, true),
            ),
          ],
        ),
      ),
    );
    if (confirmed != true || recoveryCode.trim().isEmpty) return;

    setState(() => isBusy = true);
    try {
      final FamilySession session = await FamilyServer.recoverAccess(
        serverUrl: serverUrl,
        login: recoveryLogin,
        recoveryCode: recoveryCode,
        newPassword: freshPassword,
      );
      // Прежний код больше не работает — показываем новый, иначе человек
      // останется без пути назад во второй раз.
      if (mounted && session.recoveryCode.isNotEmpty) {
        await showRecoveryCode(context, session.recoveryCode);
      }
      widget.onSignedIn();
    } catch (error) {
      showError(error);
    } finally {
      if (mounted) setState(() => isBusy = false);
    }
  }

  Future<void> signInWithGoogle(String idToken) async {
    setState(() => isBusy = true);
    try {
      final bool signedIn = await FamilyServer.signInWithGoogle(
          serverUrl: serverUrl, idToken: idToken, joinCode: joinCode);
      if (signedIn) {
        widget.onSignedIn();
      } else {
        startWaitingForApproval(withGoogle: true, idToken: idToken);
      }
    } catch (error) {
      showError(error);
    } finally {
      if (mounted) setState(() => isBusy = false);
    }
  }

  void startWaitingForApproval({bool withGoogle = false, String idToken = ""}) {
    setState(() => waitingForApproval = true);
    approvalTimer?.cancel();
    approvalTimer = Timer.periodic(const Duration(seconds: 5), (_) async {
      try {
        if (withGoogle) {
          final bool signedIn = await FamilyServer.signInWithGoogle(
              serverUrl: serverUrl, idToken: idToken);
          if (!signedIn) return;
        } else {
          await FamilyServer.login(
              serverUrl: serverUrl, login: login, password: password);
        }
        approvalTimer?.cancel();
        if (mounted) widget.onSignedIn();
      } catch (_) {
        // Пока не подтвердили, сервер отвечает отказом — это ожидаемо, ждём
        // дальше и молчим, чтобы не пугать человека каждые пять секунд.
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    if (waitingForApproval) return buildWaiting(context);

    final bool isRegistering = mode == FamilyServerFormMode.register;
    final bool isByCode = mode == FamilyServerFormMode.byCode;

    return Padding(
      padding: const EdgeInsetsDirectional.symmetric(horizontal: 13),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const SizedBox(height: 10),
          TextFont(
            text: "family-server-description".tr(),
            fontSize: 14,
            maxLines: 5,
            textAlign: TextAlign.center,
            textColor: getColor(context, "textLight"),
          ),
          const SizedBox(height: 15),
          SegmentedButton<FamilyServerFormMode>(
            segments: [
              ButtonSegment(
                value: FamilyServerFormMode.byCode,
                label: Text("by-code".tr()),
              ),
              ButtonSegment(
                value: FamilyServerFormMode.signIn,
                label: Text("login".tr()),
              ),
              ButtonSegment(
                value: FamilyServerFormMode.register,
                label: Text("register".tr()),
              ),
            ],
            selected: {mode},
            showSelectedIcon: false,
            onSelectionChanged: (selection) =>
                setState(() => mode = selection.first),
          ),
          const SizedBox(height: 15),
          if (showServerField) ...[
            TextInput(
              labelText: "server-address".tr(),
              initialValue: serverUrl,
              onChanged: (value) {
                serverUrl = value;
                checkGoogleAvailable();
              },
              icon: Icons.dns_outlined,
            ),
            const SizedBox(height: 10),
          ],
          // Вход по коду: одно поле и всё. Ни логина, ни пароля, ни имени —
          // их за работника вписал руководитель, когда открывал дело.
          if (isByCode) ...[
            TextInput(
              labelText: "invite-code".tr(),
              onChanged: (value) => joinCode = value,
              icon: Icons.key_outlined,
            ),
            const SizedBox(height: 5),
            TextFont(
              text: "by-code-explanation".tr(),
              fontSize: 13,
              maxLines: 5,
              textColor: getColor(context, "textLight"),
            ),
          ],
          if (isRegistering) ...[
            TextInput(
              labelText: "full-name".tr(),
              onChanged: (value) => name = value,
              icon: Icons.person_outline_rounded,
            ),
            const SizedBox(height: 10),
            TextInput(
              labelText: "invite-code-optional".tr(),
              onChanged: (value) => joinCode = value,
              icon: Icons.key_outlined,
            ),
            const SizedBox(height: 5),
            TextFont(
              text: "invite-code-explanation".tr(),
              fontSize: 13,
              maxLines: 4,
              textColor: getColor(context, "textLight"),
            ),
            const SizedBox(height: 10),
          ],
          if (isByCode == false) ...[
            TextInput(
              labelText: "login-placeholder".tr(),
              onChanged: (value) => login = value,
              icon: Icons.alternate_email_rounded,
            ),
            const SizedBox(height: 10),
            TextInput(
              labelText: "password".tr(),
              onChanged: (value) => password = value,
              obscureText: true,
              icon: Icons.lock_outline_rounded,
            ),
          ],
          const SizedBox(height: 20),
          Button(
            label: isBusy
                ? "loading".tr()
                : isByCode
                    ? "enter".tr()
                    : (isRegistering ? "register".tr() : "login".tr()),
            onTap: isBusy ? () {} : submit,
          ),
          if (mode == FamilyServerFormMode.signIn)
            Center(
              child: TextButton(
                onPressed: isBusy ? null : recover,
                child: TextFont(
                  text: "forgot-password".tr(),
                  fontSize: 13,
                  textColor: getColor(context, "textLight"),
                ),
              ),
            ),
          // Вошедшему по коду Google не предлагаем: он уже назван поимённо,
          // и заводить себе вторую запись через Google ему незачем.
          if (googleAvailable && isByCode == false) ...[
            const SizedBox(height: 20),
            Center(
              child: TextFont(
                text: "or".tr(),
                fontSize: 14,
                textColor: getColor(context, "textLight"),
              ),
            ),
            const SizedBox(height: 10),
            Center(
              child: GoogleSignInButtonForPlatform(onIdToken: signInWithGoogle),
            ),
          ],
          // Смена адреса сервера — редкий случай, поэтому в самом низу и мелко.
          if (showServerField == false)
            Center(
              child: TextButton(
                onPressed: () => setState(() => showServerField = true),
                child: TextFont(
                  text: "other-server".tr(),
                  fontSize: 13,
                  textColor: getColor(context, "textLight"),
                ),
              ),
            ),
          const SizedBox(height: 10),
        ],
      ),
    );
  }

  Widget buildWaiting(BuildContext context) {
    return Padding(
      padding: const EdgeInsetsDirectional.all(20),
      child: Column(
        children: [
          const SizedBox(height: 20),
          Icon(
            Icons.hourglass_top_rounded,
            size: 60,
            color: getColor(context, "textLight"),
          ),
          const SizedBox(height: 15),
          TextFont(
            text: "waiting-for-approval".tr(),
            fontSize: 20,
            fontWeight: FontWeight.bold,
            textAlign: TextAlign.center,
            maxLines: 3,
          ),
          const SizedBox(height: 10),
          TextFont(
            text: "waiting-for-approval-description".tr(),
            fontSize: 15,
            textAlign: TextAlign.center,
            maxLines: 5,
            textColor: getColor(context, "textLight"),
          ),
          const SizedBox(height: 25),
          const CircularProgressIndicator(),
          const SizedBox(height: 25),
          Button(
            label: "cancel".tr(),
            onTap: () {
              approvalTimer?.cancel();
              setState(() => waitingForApproval = false);
            },
          ),
        ],
      ),
    );
  }
}

class FamilyServerAccount extends StatefulWidget {
  const FamilyServerAccount({required this.onChanged, super.key});

  final VoidCallback onChanged;

  @override
  State<FamilyServerAccount> createState() => _FamilyServerAccountState();
}

class _FamilyServerAccountState extends State<FamilyServerAccount> {
  List<FamilyMember>? members;
  List<FamilyMember> requests = [];

  // Названия дел по их идентификаторам: в списке участников надо показать, кто
  // за каким бизнесом, а сам участник несёт только идентификатор.
  Map<String, String> businessNames = {};
  String? loadError;
  bool isBusy = false;

  @override
  void initState() {
    super.initState();
    loadMembers();
  }

  Future<void> loadMembers() async {
    try {
      final List<FamilyMember> loaded = await FamilyServer.members();
      // Запросы на доступ видит только главный, поэтому у остальных их даже не
      // спрашиваем — сервер всё равно откажет.
      final List<FamilyMember> waiting =
          FamilyServer.isOwner ? await FamilyServer.accessRequests() : [];
      // Список только что перечитан — держим счётчик точки в согласии с ним,
      // иначе она осталась бы гореть после того, как всех уже пустили.
      pendingAccessRequests.value = waiting.length;

      // Названия дел нужны тут же, рядом со списком: иначе участник показан
      // идентификатором счёта, который человеку ничего не говорит.
      Map<String, String> names = {};
      if (FamilyServer.isOwner) {
        for (final FamilyAccount business in await FamilyServer.accounts()) {
          names[business.id] = business.name;
        }
      }
      if (mounted) {
        setState(() {
          members = loaded;
          requests = waiting;
          businessNames = names;
        });
      }
    } on FamilyServerException catch (e) {
      if (mounted) setState(() => loadError = e.message);
    }
  }

  // Уже вошедший вводит чужой код и переходит к тому, кто его дал.
  Future<void> askForOwnerCode() async {
    String entered = "";
    final dynamic result = await openBottomSheet(
      context,
      PopupFramework(
        title: "join-someone".tr(),
        subtitle: "join-someone-description".tr(),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            TextInput(
              labelText: "invite-code".tr(),
              onChanged: (value) => entered = value,
              onSubmitted: (_) => popRoute(context, true),
              icon: Icons.key_outlined,
            ),
            const SizedBox(height: 15),
            Button(
              label: "join-someone".tr(),
              onTap: () => popRoute(context, true),
            ),
          ],
        ),
      ),
    );
    final String code = result == true ? entered : "";
    if (code.trim().isEmpty) return;

    setState(() => isBusy = true);
    try {
      await FamilyServer.linkToOwner(code.trim());
      await loadMembers();
      openSnackbar(SnackbarMessage(
        title: "join-someone".tr(),
        icon: Icons.check_rounded,
      ));
      widget.onChanged();
    } on FamilyServerException catch (e) {
      openSnackbar(SnackbarMessage(
        title: "an-error-occured".tr(),
        description: e.message,
        icon: Icons.error_outline_rounded,
      ));
    } finally {
      if (mounted) setState(() => isBusy = false);
    }
  }

  // Свой пароль меняется только со старым в руках.
  Future<void> changeOwnPassword() async {
    String current = "";
    String fresh = "";

    final dynamic confirmed = await openBottomSheet(
      context,
      PopupFramework(
        title: "change-password".tr(),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            TextInput(
              labelText: "current-password".tr(),
              onChanged: (value) => current = value,
              obscureText: true,
              icon: Icons.lock_outline_rounded,
            ),
            const SizedBox(height: 10),
            TextInput(
              labelText: "new-password".tr(),
              onChanged: (value) => fresh = value,
              obscureText: true,
              icon: Icons.lock_reset_rounded,
            ),
            const SizedBox(height: 15),
            Button(
              label: "change-password".tr(),
              onTap: () => popRoute(context, true),
            ),
          ],
        ),
      ),
    );
    if (confirmed != true || fresh.trim().isEmpty) return;

    await runServerAction(() async {
      await FamilyServer.changePassword(current, fresh);
      openSnackbar(SnackbarMessage(
        title: "password-changed".tr(),
        icon: Icons.check_rounded,
      ));
    });
  }

  // Забытый пароль клиента задаёт главный: почты у клиента может и не быть,
  // и восстановить иначе некому.
  Future<void> resetClientPassword(FamilyMember client) async {
    String fresh = "";

    final dynamic confirmed = await openBottomSheet(
      context,
      PopupFramework(
        title: client.name,
        subtitle: "reset-client-password-description".tr(),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            TextInput(
              labelText: "new-password".tr(),
              onChanged: (value) => fresh = value,
              icon: Icons.lock_reset_rounded,
            ),
            const SizedBox(height: 15),
            Button(
              label: "reset-client-password".tr(),
              onTap: () => popRoute(context, true),
            ),
          ],
        ),
      ),
    );
    if (confirmed != true || fresh.trim().isEmpty) return;

    await runServerAction(() async {
      await FamilyServer.setClientPassword(client.id, fresh);
      openSnackbar(SnackbarMessage(
        title: "password-changed".tr(),
        description: client.name,
        icon: Icons.check_rounded,
      ));
    });
  }

  // Один и тот же порядок для всех обращений к серверу: показать занятость,
  // выполнить, показать ошибку понятным текстом.
  Future<void> runServerAction(Future<void> Function() action) async {
    setState(() => isBusy = true);
    try {
      await action();
    } on FamilyServerException catch (e) {
      openSnackbar(SnackbarMessage(
        title: "an-error-occured".tr(),
        description: e.message,
        icon: Icons.error_outline_rounded,
      ));
    } finally {
      if (mounted) setState(() => isBusy = false);
    }
  }

  // Что можно сделать с клиентом. Отключить доступ и удалить насовсем — разные
  // вещи, и разница между ними должна быть видна до нажатия, а не после.
  // Переводит работника на другое дело. Привязка ставилась только при
  // регистрации, и поменять её было нечем: дал не тот код, закрыл бизнес,
  // решил поменять людей местами — и упёрся.
  //
  // «Все дела» снимает привязку: человек начинает видеть всё, как позванный
  // общим кодом семьи. Стоит последним и назван прямо, чтобы никто не выбрал
  // его по невнимательности.
  Future<void> moveClientToBusiness(FamilyMember client) async {
    List<FamilyAccount> businesses = [];
    try {
      businesses = await FamilyServer.accounts();
    } catch (error) {
      if (mounted) setState(() => loadError = error.toString());
      return;
    }
    if (!mounted) return;

    await openBottomSheet(
      context,
      PopupFramework(
        title: client.name,
        subtitle: "move-to-business".tr(),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            for (final FamilyAccount business in businesses)
              SettingsContainer(
                title: business.name,
                icon: business.id == client.accountId
                    ? Icons.check_circle_rounded
                    : Icons.storefront_rounded,
                onTap: () {
                  popRoute(context);
                  applyBusiness(client, business.id);
                },
              ),
            SettingsContainer(
              title: "all-businesses".tr(),
              description: "no-business".tr(),
              icon: client.accountId.isEmpty
                  ? Icons.check_circle_rounded
                  : Icons.all_inclusive_rounded,
              onTap: () {
                popRoute(context);
                applyBusiness(client, "");
              },
            ),
          ],
        ),
      ),
    );
  }

  Future<void> applyBusiness(FamilyMember client, String accountId) async {
    try {
      await FamilyServer.setMemberAccount(client.id, accountId);
      await loadMembers();
    } catch (error) {
      if (mounted) setState(() => loadError = error.toString());
    }
  }

  Future<void> manageClient(FamilyMember client) async {
    await openBottomSheet(
      context,
      PopupFramework(
        title: client.name,
        subtitle: "manage-client".tr(),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            SettingsContainer(
              title: "toggle-access".tr(),
              description: client.isActive ? "disable".tr() : "enable".tr(),
              icon: client.isActive
                  ? Icons.lock_open_rounded
                  : Icons.lock_rounded,
              onTap: () {
                popRoute(context);
                toggleMember(client);
              },
            ),
            SettingsContainer(
              title: "move-to-business".tr(),
              description: "move-to-business-description".tr(),
              icon: Icons.swap_horiz_rounded,
              onTap: () {
                popRoute(context);
                moveClientToBusiness(client);
              },
            ),
            SettingsContainer(
              title: "reset-client-password".tr(),
              icon: Icons.lock_reset_rounded,
              onTap: () {
                popRoute(context);
                resetClientPassword(client);
              },
            ),
            SettingsContainer(
              title: "remove-client".tr(),
              icon: Icons.person_remove_rounded,
              onTap: () {
                popRoute(context);
                removeClient(client);
              },
            ),
          ],
        ),
      ),
    );
  }

  Future<void> removeClient(FamilyMember client) async {
    // Вместе с человеком уходят его записи, файлы и сообщения — вернуть их
    // будет нельзя, и об этом надо сказать до, а не после.
    final dynamic confirmed = await openPopup(
      context,
      icon: appStateSettings["outlinedIcons"]
          ? Icons.person_remove_outlined
          : Icons.person_remove_rounded,
      title: client.name,
      description: "remove-client-warning".tr(),
      onSubmitLabel: "remove-client".tr(),
      onSubmit: () => popRoute(context, true),
      onCancelLabel: "cancel".tr(),
      onCancel: () => popRoute(context, false),
    );
    if (confirmed != true) return;

    await runServerAction(() async {
      await FamilyServer.removeMember(client.id);
      await loadMembers();
      openSnackbar(SnackbarMessage(
        title: "client-removed".tr(),
        description: client.name,
        icon: Icons.check_rounded,
      ));
    });
  }

  Future<void> decideRequest(FamilyMember request, bool allow) async {
    setState(() => isBusy = true);
    try {
      if (allow) {
        await FamilyServer.approveAccess(request.id);
      } else {
        await FamilyServer.rejectAccess(request.id);
      }
      await loadMembers();
      openSnackbar(SnackbarMessage(
        title: allow ? "approve".tr() : "reject".tr(),
        description: request.name,
        icon: allow ? Icons.check_rounded : Icons.close_rounded,
      ));
    } on FamilyServerException catch (e) {
      openSnackbar(SnackbarMessage(
        title: "an-error-occured".tr(),
        description: e.message,
        icon: Icons.error_outline_rounded,
      ));
    } finally {
      if (mounted) setState(() => isBusy = false);
    }
  }

  Future<void> toggleMember(FamilyMember member) async {
    try {
      await FamilyServer.setMemberActive(member.id, !member.isActive);
      await loadMembers();
    } on FamilyServerException catch (e) {
      openSnackbar(SnackbarMessage(
        title: "an-error-occured".tr(),
        description: e.message,
        icon: Icons.error_outline_rounded,
      ));
    }
  }

  @override
  Widget build(BuildContext context) {
    final String joinCode =
        (appStateSettings["familyServerJoinCode"] ?? "").toString();

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (requests.isNotEmpty) ...[
          Padding(
            padding:
                const EdgeInsetsDirectional.only(start: 13, top: 10, bottom: 5),
            child: TextFont(
              text: "access-requests".tr() +
                  " (" +
                  requests.length.toString() +
                  ")",
              fontSize: 16,
              fontWeight: FontWeight.bold,
            ),
          ),
          for (FamilyMember request in requests)
            AccessRequestRow(
              request: request,
              isBusy: isBusy,
              onDecide: (allow) => decideRequest(request, allow),
            ),
          const SizedBox(height: 15),
        ],
        SettingsContainer(
          title: FamilyServer.currentUserName,
          description: FamilyServer.currentUserLogin +
              " · " +
              (FamilyServer.isOwner ? "role-owner".tr() : "role-member".tr()),
          icon: Icons.person_rounded,
        ),
        SettingsContainer(
          title: "server-address".tr(),
          description: FamilyServer.baseUrl,
          icon: Icons.dns_outlined,
        ),
        SettingsContainer(
          title: "change-password".tr(),
          icon: appStateSettings["outlinedIcons"]
              ? Icons.lock_reset_outlined
              : Icons.lock_reset_rounded,
          onTap: changeOwnPassword,
        ),
        SettingsContainerOpenPage(
          openPage: const ServerFilesPage(),
          title: "attachments-on-server".tr(),
          icon: appStateSettings["outlinedIcons"]
              ? Icons.attach_file_outlined
              : Icons.attach_file_rounded,
        ),
        // Присоединиться к кому-то может только тот, за кем самим ещё никто
        // не идёт: уйдя, он оставил бы своих клиентов без главного.
        if (members != null && members!.length <= 1)
          SettingsContainer(
            title: "join-someone".tr(),
            description: "join-someone-description".tr(),
            icon: appStateSettings["outlinedIcons"]
                ? Icons.link_outlined
                : Icons.link_rounded,
            onTap: askForOwnerCode,
          ),
        // Код приглашения выдаёт сервер только владельцу, поэтому у остальных
        // этой строки просто нет.
        if (FamilyServer.isOwner && joinCode.isNotEmpty)
          SettingsContainer(
            title: "invite-code".tr(),
            description: joinCode,
            icon: Icons.key_outlined,
            onTap: () {
              Clipboard.setData(ClipboardData(text: joinCode));
              openSnackbar(SnackbarMessage(
                title: "copied-to-clipboard".tr(),
                icon: Icons.copy_rounded,
              ));
            },
          ),
        const SizedBox(height: 10),
        Padding(
          padding: const EdgeInsetsDirectional.symmetric(horizontal: 13),
          child: TextFont(
              text: "members".tr(), fontSize: 16, fontWeight: FontWeight.bold),
        ),
        if (loadError != null)
          Padding(
            padding: const EdgeInsetsDirectional.all(13),
            child: TextFont(
                text: loadError!,
                fontSize: 14,
                maxLines: 3,
                textColor: getColor(context, "textLight")),
          ),
        for (FamilyMember member in members ?? [])
          SettingsContainer(
            title: member.name,
            description: member.login +
                " · " +
                (member.isOwner ? "role-owner".tr() : "role-member".tr()) +
                // Чьё дело — главное, что руководителю нужно видеть в списке:
                // с тремя бизнесами перечень имён без этого бесполезен.
                (member.isOwner || member.accountId.isEmpty
                    ? ""
                    : " · " + (businessNames[member.accountId] ?? "")) +
                (member.isActive
                    ? ""
                    : " · " +
                        (member.isPending
                            ? "awaiting-approval".tr()
                            : "disabled".tr())),
            icon: member.isOwner
                ? Icons.star_rounded
                : Icons.person_outline_rounded,
            // С клиентом можно сделать три разных вещи, и вешать их на одно
            // нажатие нельзя: человек сделает не то. Поэтому нажатие открывает
            // список, где каждое действие названо своими словами.
            onTap: FamilyServer.isOwner && !member.isOwner
                ? () => manageClient(member)
                : null,
          ),
        const SizedBox(height: 20),
        Padding(
          padding: const EdgeInsetsDirectional.symmetric(horizontal: 13),
          child: Button(
            label: "logout".tr(),
            onTap: signOut,
          ),
        ),
        const SizedBox(height: 20),
      ],
    );
  }

  // Выход с устройства. Спрашиваем дважды и по делу, а не «вы уверены?»:
  // вернуться можно только с паролем, а записи семьи остаются здесь лежать, и
  // что с ними делать — решает человек, а не приложение.
  //
  // При входе по коду мы задаём такой же вопрос о записях. Не задать его на
  // выходе значило бы, что записи чужой семьи тихо остаются на устройстве
  // того, кто из неё уже ушёл.
  Future<void> signOut() async {
    final dynamic confirmed = await openPopup(
      context,
      icon: appStateSettings["outlinedIcons"]
          ? Icons.logout_outlined
          : Icons.logout_rounded,
      title: "sign-out-confirm".tr(),
      description: "sign-out-confirm-description".tr(),
      onSubmitLabel: "logout".tr(),
      onSubmit: () => popRoute(context, true),
      onCancelLabel: "cancel".tr(),
      onCancel: () => popRoute(context, null),
    );
    if (confirmed != true || !mounted) return;

    final bool? keepRecords = await askWhatToDoWithRecordsOnSignOut();
    if (keepRecords == null) return;

    await FamilyServer.signOut();
    if (keepRecords == false) await database.deleteEverything();
    widget.onChanged();
  }

  // Возвращает true — записи остаются на устройстве, false — стереть,
  // null — человек передумал выходить.
  Future<bool?> askWhatToDoWithRecordsOnSignOut() async {
    // Записей нет — и спрашивать не о чем, выходим молча.
    final List<Transaction> existing =
        await database.getAllNewTransactions(DateTime(2000));
    if (existing.isEmpty) return true;
    if (!mounted) return null;

    return await openPopup<bool>(
      context,
      icon: appStateSettings["outlinedIcons"]
          ? Icons.help_outline_rounded
          : Icons.help_rounded,
      title: "records-after-sign-out".tr(),
      description: "records-after-sign-out-description".tr(),
      onSubmitLabel: "keep-records-here".tr(),
      onSubmit: () => popRoute(context, true),
      onCancelLabel: "start-clean".tr(),
      onCancel: () async {
        popRoute(context);
        // Стирание вернуть нельзя, поэтому спрашиваем ещё раз и словами о
        // последствии, а не о самом действии.
        final dynamic sure = await openPopup(
          context,
          icon: appStateSettings["outlinedIcons"]
              ? Icons.warning_outlined
              : Icons.warning_rounded,
          title: "start-clean".tr(),
          description: "start-clean-warning".tr(),
          onSubmitLabel: "start-clean".tr(),
          onSubmit: () => popRoute(context, true),
          onCancelLabel: "cancel".tr(),
          onCancel: () => popRoute(context, null),
        );
        if (mounted && sure == true) popRoute(context, false);
      },
    );
  }
}

// Кнопка входа в семейный сервер. Стоит в боковом меню и в настройках, на месте
// прежней кнопки входа в Google: показывает, кто вошёл, и открывает страницу
// семьи. Имя класса состояния используется как ключ в navigationFramework.
class FamilyServerLoginButton extends StatefulWidget {
  const FamilyServerLoginButton({
    super.key,
    this.navigationSidebarButton = false,
    this.isButtonSelected = false,
    this.isOutlinedButton = true,
    this.forceButtonName,
  });

  final bool navigationSidebarButton;
  final bool isButtonSelected;
  final bool isOutlinedButton;
  final String? forceButtonName;

  @override
  State<FamilyServerLoginButton> createState() =>
      FamilyServerLoginButtonState();
}

class FamilyServerLoginButtonState extends State<FamilyServerLoginButton> {
  // Считали ли мы ждущих для нынешнего входа. Кнопка живёт на экране и до
  // входа, и после: посчитать один раз в initState мало — там ещё некого
  // спрашивать, и точка так и не загоралась бы до перезапуска приложения.
  bool countedForThisSession = false;

  void refreshState() {
    if (mounted) setState(() {});
    refreshPendingAccessRequests();
  }

  // Считаем один раз на вход и уже после отрисовки: обращаться к сети прямо из
  // build нельзя, а до входа спрашивать не у кого.
  void countWaitingOnce() {
    if (!FamilyServer.isSignedIn) {
      countedForThisSession = false;
      return;
    }
    if (countedForThisSession) return;
    countedForThisSession = true;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      refreshPendingAccessRequests();
    });
  }

  Future<void> openFamilyServer() async {
    // В боковом меню кнопка ведёт на страницу учётной записи, как и остальные
    // его пункты, — иначе разделы открывались бы по-разному.
    if (widget.navigationSidebarButton) {
      pageNavigationFrameworkKey.currentState
          ?.changePage(8, switchNavbar: true);
      appStateKey.currentState?.refreshAppState();
      return;
    }
    await openBottomSheet(context, const FamilyServerPage());
    refreshState();
  }

  String get label {
    if (widget.forceButtonName != null) return widget.forceButtonName!;
    if (FamilyServer.isSignedIn) return FamilyServer.currentUserName;
    // В боковом меню мало места, длинная надпись там обрезается многоточием.
    return widget.navigationSidebarButton
        ? "login".tr()
        : "sign-in-or-register".tr();
  }

  IconData get icon {
    if (FamilyServer.isSignedIn) {
      return appStateSettings["outlinedIcons"]
          ? Icons.person_outlined
          : Icons.person_rounded;
    }
    return appStateSettings["outlinedIcons"]
        ? Icons.person_add_outlined
        : Icons.person_add_rounded;
  }

  @override
  Widget build(BuildContext context) {
    countWaitingOnce();

    if (widget.navigationSidebarButton) {
      return NavigationSidebarButton(
        key: ValueKey(FamilyServer.isSignedIn),
        label: label,
        icon: icon,
        trailing: const AccessRequestsDot(),
        onTap: ({VoidCallback? onNext}) => openFamilyServer(),
        isSelected: widget.isButtonSelected,
      );
    }

    if (widget.isOutlinedButton) {
      return SettingsContainerOutlined(
        title: label,
        icon: icon,
        isExpanded: false,
        onTap: openFamilyServer,
      );
    }

    return SettingsContainer(
      title: label,
      icon: icon,
      onTap: openFamilyServer,
    );
  }
}

// Запрос на доступ: человек зарегистрировался по коду главного и ждёт решения.
// Кнопки рядом с именем, чтобы решать не уходя с экрана.
class AccessRequestRow extends StatelessWidget {
  const AccessRequestRow({
    required this.request,
    required this.isBusy,
    required this.onDecide,
    super.key,
  });

  final FamilyMember request;
  final bool isBusy;
  final void Function(bool allow) onDecide;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding:
          const EdgeInsetsDirectional.symmetric(horizontal: 13, vertical: 4),
      child: Container(
        padding: const EdgeInsetsDirectional.all(13),
        decoration: BoxDecoration(
          color: getColor(context, "lightDarkAccentHeavyLight"),
          borderRadius: BorderRadiusDirectional.circular(15),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            TextFont(
              text: request.name,
              fontSize: 17,
              fontWeight: FontWeight.bold,
              maxLines: 2,
            ),
            const SizedBox(height: 2),
            TextFont(
              text: request.login + " · " + "wants-access".tr(),
              fontSize: 14,
              maxLines: 3,
              textColor: getColor(context, "textLight"),
            ),
            const SizedBox(height: 10),
            Row(
              children: [
                Expanded(
                  child: Button(
                    label: "approve".tr(),
                    onTap: isBusy ? () {} : () => onDecide(true),
                    expandedLayout: true,
                  ),
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: Button(
                    label: "reject".tr(),
                    color: getColor(context, "lightDarkAccent"),
                    textColor: getColor(context, "black"),
                    onTap: isBusy ? () {} : () => onDecide(false),
                    expandedLayout: true,
                  ),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}

// Первый экран приложения, пока вход не выполнен. Учётная запись здесь —
// главное: расходы клиента видит тот, кто дал ему код, поэтому работа
// начинается со входа, а не заканчивается им где-то в настройках.
class WelcomeSignInPage extends StatelessWidget {
  const WelcomeSignInPage({super.key});

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      backgroundColor: Theme.of(context).canvasColor,
      body: SafeArea(
        child: Center(
          child: SingleChildScrollView(
            padding: const EdgeInsetsDirectional.symmetric(
                horizontal: 20, vertical: 30),
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 460),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Container(
                    padding: const EdgeInsetsDirectional.all(18),
                    decoration: BoxDecoration(
                      color: Theme.of(context).colorScheme.primary,
                      borderRadius: BorderRadiusDirectional.circular(22),
                    ),
                    child: Icon(
                      Icons.account_balance_wallet_rounded,
                      size: 38,
                      color: Theme.of(context).colorScheme.onPrimary,
                    ),
                  ),
                  const SizedBox(height: 16),
                  TextFont(
                    text: globalAppName,
                    fontSize: 30,
                    fontWeight: FontWeight.bold,
                    textAlign: TextAlign.center,
                  ),
                  const SizedBox(height: 22),
                  // Карточка собрана тем же рецептом, что остальные блоки
                  // приложения: цвет контейнера и общая тень. Свой цвет и своя
                  // тень выбивались бы из общего вида.
                  Container(
                    decoration: BoxDecoration(
                      color: getColor(context, "lightDarkAccentHeavyLight"),
                      borderRadius: BorderRadiusDirectional.circular(20),
                      boxShadow: boxShadowCheck(boxShadowGeneral(context)),
                    ),
                    padding:
                        const EdgeInsetsDirectional.symmetric(vertical: 10),
                    child: FamilyServerSignInForm(onSignedIn: () {}),
                  ),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}

// Показывает код восстановления так, чтобы его нельзя было пролистать не
// заметив: другого случая увидеть его не будет.
Future<void> showRecoveryCode(BuildContext context, String code) async {
  await openPopup(
    context,
    icon: appStateSettings["outlinedIcons"]
        ? Icons.vpn_key_outlined
        : Icons.vpn_key_rounded,
    title: "recovery-code".tr(),
    description: "recovery-code-description".tr(),
    descriptionWidget: Padding(
      padding: const EdgeInsetsDirectional.symmetric(vertical: 12),
      child: SelectableText(
        code,
        textAlign: TextAlign.center,
        style: const TextStyle(
          fontSize: 20,
          fontWeight: FontWeight.bold,
          letterSpacing: 1.5,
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
