// Проверяет клиент своего сервера семьи против запущенного сервера.
// Запуск:
//   SERVER_URL=http://127.0.0.1:8091 flutter test test/familyServerTest.dart
// Без переменной SERVER_URL тест пропускается, чтобы не падать там, где сервера нет.

import 'package:hamyon/struct/familyServer.dart';
import 'dart:io';

import 'package:hamyon/struct/databaseGlobal.dart';
import 'package:hamyon/struct/settings.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  final String serverUrl =
      const String.fromEnvironment("SERVER_URL", defaultValue: "");

  setUp(() async {
    TestWidgetsFlutterBinding.ensureInitialized();
    // Биндинг тестов подменяет HttpClient заглушкой, которая на всё отвечает 400.
    // Здесь нужен настоящий запрос к серверу, поэтому подмену снимаем.
    HttpOverrides.global = null;
    SharedPreferences.setMockInitialValues({});
    sharedPreferences = await SharedPreferences.getInstance();
    appStateSettings = {
      "familyServerUrl": "",
      "familyServerToken": "",
      "familyServerUserId": "",
      "familyServerFamilyId": "",
      "familyServerLogin": "",
      "familyServerName": "",
      "familyServerRole": "",
      "familyServerJoinCode": "",
      "familyServerAccountId": "",
      "familyServerDeviceLogin": "",
      "familyServerDevicePassword": "",
    };
  });

  test("адрес сервера приводится к единому виду", () {
    expect(
        FamilyServer.normalizeServerUrl("example.com/"), "https://example.com");
    expect(FamilyServer.normalizeServerUrl("http://localhost:8080//"),
        "http://localhost:8080");
    expect(FamilyServer.normalizeServerUrl("  "), "");
  });

  test("семья, приглашение и обмен файлами", () async {
    final String stamp = DateTime.now().microsecondsSinceEpoch.toString();

    final FamilySession owner = await FamilyServer.registerFamily(
      serverUrl: serverUrl,
      familyName: "Оила $stamp",
      login: "owner-$stamp@example.com",
      name: "Папа",
      password: "parol12345",
    );
    expect(owner.role, FamilyServer.ownerRole);
    expect(owner.joinCode.isNotEmpty, true);
    expect(FamilyServer.isSignedIn, true);
    expect(FamilyServer.isOwner, true);

    // Устройство владельца выкладывает изменения и забирает их обратно.
    final List<int> payload = List<int>.generate(512, (i) => i % 256);
    await FamilyServer.uploadFile("sync-owner-$stamp.sqlite", payload);
    expect(
        await FamilyServer.downloadFile("sync-owner-$stamp.sqlite"), payload);

    final List<FamilySyncFile> files = await FamilyServer.listFiles();
    expect(files.any((f) => f.ownerName == "Папа"), true);

    // Клиент регистрируется по коду. Работать он пока не может: запись
    // заведена, но доступ открывает главный.
    final String joinCode = owner.joinCode;
    final String clientLogin = "client-$stamp@example.com";
    await FamilyServer.requestAccess(
      serverUrl: serverUrl,
      joinCode: joinCode,
      login: clientLogin,
      name: "Далер Раҳимов",
      password: "parol12345",
    );

    // Мы всё ещё главный: регистрация клиента вход не подменяет.
    expect(FamilyServer.isOwner, true);

    final List<FamilyMember> requests = await FamilyServer.accessRequests();
    final FamilyMember request =
        requests.where((r) => r.login == clientLogin).single;
    expect(request.isPending, true);

    // До согласия войти нельзя.
    await expectLater(
      FamilyServer.login(
          serverUrl: serverUrl, login: clientLogin, password: "parol12345"),
      throwsA(isA<FamilyServerException>()),
    );

    await FamilyServer.approveAccess(request.id);
    expect((await FamilyServer.accessRequests()).isEmpty, true);

    // Главный спрашивает по операции, клиент получает непрочитанное.
    const String transactionPk = "tx-test";
    await FamilyServer.addComment(transactionPk, "Что это за расход?");

    // Теперь клиент входит.
    final FamilySession client = await FamilyServer.login(
        serverUrl: serverUrl, login: clientLogin, password: "parol12345");
    expect(client.role, "member");
    expect(client.familyId, owner.familyId);
    expect(FamilyServer.isOwner, false);

    // Клиент видит файл главного — синхронизация общая.
    expect(
        await FamilyServer.downloadFile("sync-owner-$stamp.sqlite"), payload);

    // Вопрос главного пришёл клиенту непрочитанным.
    final List<TransactionComment> unread = await FamilyServer.unreadComments();
    expect(unread.any((c) => c.body == "Что это за расход?"), true);

    // Клиент отвечает, и обсуждение видно целиком.
    await FamilyServer.addComment(transactionPk, "Лекарства");
    final List<TransactionComment> thread =
        await FamilyServer.comments(transactionPk);
    expect(thread.length, 2);
    expect(thread.last.body, "Лекарства");

    // Открыл обсуждение — непрочитанное погасло.
    await FamilyServer.markCommentsRead(transactionPk);
    expect((await FamilyServer.unreadComments()).isEmpty, true);

    // Запросы на доступ — только для главного.
    await expectLater(
      FamilyServer.accessRequests(),
      throwsA(isA<FamilyServerException>()),
    );

    await FamilyServer.signOut();
    expect(FamilyServer.isSignedIn, false);
  }, skip: serverUrl.isEmpty ? "SERVER_URL не задан" : false);

  // Выход с устройства обязан убирать не только сессию, но и отметки обмена.
  // Они говорят, до какого момента это устройство уже сверилось с чужими
  // файлами: останься они — следующий вход посчитал бы часть чужих правок
  // применёнными и не забрал бы их.
  test("выход убирает сессию и отметки обмена", () async {
    final String stamp = DateTime.now().microsecondsSinceEpoch.toString();

    await FamilyServer.registerFamily(
      serverUrl: serverUrl,
      familyName: "Оила $stamp",
      login: "vyhod-$stamp@example.com",
      name: "Папа",
      password: "parol12345",
    );
    expect(FamilyServer.isSignedIn, true);

    // Устройство уже с кем-то сверялось.
    appStateSettings["lastSynced"] = DateTime(2026, 8, 1).toString();
    await sharedPreferences.setString("dateOfLastSyncedWithClient",
        '{"other-device":"2026-08-01T10:00:00.000"}');

    await FamilyServer.signOut();

    expect(FamilyServer.isSignedIn, false);
    expect(FamilyServer.token, "");
    expect(FamilyServer.currentAccountId, "",
        reason: "остался счёт прежнего работника");
    expect(appStateSettings["lastSynced"], null,
        reason: "осталась отметка последнего обмена");
    expect(sharedPreferences.getString("dateOfLastSyncedWithClient"), null,
        reason: "остались отметки сверки с чужими устройствами");
  }, skip: serverUrl.isEmpty ? "SERVER_URL не задан" : false);

  // Код приглашения — это то, что главный диктует родным. Раньше он приходил
  // только в ответе на регистрацию, а приложение хранит пришедшее: после
  // повторного входа код затирался пустой строкой, и позвать кого-то было уже
  // нечем — узнать его было неоткуда.
  test("код приглашения не теряется после повторного входа", () async {
    final String stamp = DateTime.now().microsecondsSinceEpoch.toString();
    final String login = "kod-$stamp@example.com";

    final FamilySession registered = await FamilyServer.registerFamily(
      serverUrl: serverUrl,
      familyName: "Оила $stamp",
      login: login,
      name: "Папа",
      password: "parol12345",
    );
    expect(registered.joinCode.isNotEmpty, true);

    await FamilyServer.signOut();

    final FamilySession again = await FamilyServer.login(
        serverUrl: serverUrl, login: login, password: "parol12345");
    expect(again.joinCode, registered.joinCode,
        reason: "при повторном входе главному не вернули код приглашения");
    expect(appStateSettings["familyServerJoinCode"], registered.joinCode,
        reason: "приложение затёрло сохранённый код приглашения");

    // По этому коду действительно можно прийти — значит показывать его есть
    // смысл, а не просто хранить строку.
    await FamilyServer.requestAccess(
      serverUrl: serverUrl,
      joinCode: again.joinCode,
      login: "rodnya-$stamp@example.com",
      name: "Далер",
      password: "parol12345",
    );

    await FamilyServer.signOut();
  }, skip: serverUrl.isEmpty ? "SERVER_URL не задан" : false);

  // Код приглашения диктуют вслух, поэтому в нём оказываются пробелы и
  // дефисы. Верный код с пробелом посередине раньше давал «семья не найдена».
  test("код приглашения принимается, как бы его ни записали", () async {
    final String stamp = DateTime.now().microsecondsSinceEpoch.toString();

    final FamilySession owner = await FamilyServer.registerFamily(
      serverUrl: serverUrl,
      familyName: "Оила $stamp",
      login: "zapis-$stamp@example.com",
      name: "Папа",
      password: "parol12345",
    );
    final String code = owner.joinCode;
    await FamilyServer.signOut();

    final Map<String, String> written = {
      "строчными": code.toLowerCase(),
      "с пробелом посередине": code.substring(0, 4) + " " + code.substring(4),
      "через дефис": code.substring(0, 4) + "-" + code.substring(4),
    };

    int index = 0;
    for (final MapEntry<String, String> entry in written.entries) {
      index++;
      await FamilyServer.requestAccess(
        serverUrl: serverUrl,
        joinCode: entry.value,
        login: "zapis-$stamp-$index@example.com",
        name: "Далер",
        password: "parol12345",
      );
      await FamilyServer.signOut();
    }
  }, skip: serverUrl.isEmpty ? "SERVER_URL не задан" : false);

  // Пароль меняют в том числе потому, что до устройства кто-то добрался.
  // Тогда доступ по прежнему токену обязан оборваться сразу, а не через месяц,
  // — но само устройство, за которым пароль и меняли, должно продолжать
  // работать: сервер выдаёт ему новый токен взамен оборванного.
  test("смена пароля обрывает прежний доступ, но не свой", () async {
    final String stamp = DateTime.now().microsecondsSinceEpoch.toString();
    final String login = "smena-$stamp@example.com";

    await FamilyServer.registerFamily(
      serverUrl: serverUrl,
      familyName: "Оила $stamp",
      login: login,
      name: "Папа",
      password: "parol12345",
    );

    // Запоминаем токен, который был до смены: это и есть «чужой» токен с
    // уведённого устройства.
    final String tokenBefore = FamilyServer.token;
    expect(tokenBefore.isNotEmpty, true);

    await FamilyServer.changePassword("parol12345", "novyparol123");

    // Это устройство продолжает работать: токен подменился на свежий.
    expect(FamilyServer.token != tokenBefore, true,
        reason: "сервер не выдал новый токен взамен оборванного");
    expect((await FamilyServer.members()).isNotEmpty, true);

    // А прежний токен больше не принимается. Подставляем его обратно и ждём
    // отказа: именно так повёл бы себя тот, у кого устройство осталось.
    final String tokenAfter = FamilyServer.token;
    appStateSettings["familyServerToken"] = tokenBefore;
    await expectLater(
      FamilyServer.members(),
      throwsA(isA<FamilyServerException>()),
      reason: "токен, выписанный до смены пароля, всё ещё работает",
    );

    appStateSettings["familyServerToken"] = tokenAfter;
    await FamilyServer.signOut();
  }, skip: serverUrl.isEmpty ? "SERVER_URL не задан" : false);

  // Работник входит по коду дела — без регистрации.
  //
  // Проверяем весь путь целиком, потому что ломается он не там, где пишется:
  // сервер приводит логин к строчным, и пара для перевхода, записанная как
  // есть, перестала бы работать ровно через месяц — когда истечёт первый
  // токен, у человека, который никакого пароля не знает.
  test("вход по коду дела: без регистрации, один раз, с перевходом", () async {
    final String stamp = DateTime.now().microsecondsSinceEpoch.toString();

    await FamilyServer.registerFamily(
      serverUrl: serverUrl,
      familyName: "Дело $stamp",
      login: "boss-$stamp@example.com",
      name: "Руководитель",
      password: "parol12345",
    );

    // Руководитель открывает дело и сразу называет того, кто будет его вести.
    final FamilyAccount account = await FamilyServer.createAccount(
        "wallet-$stamp", "Кафе", "Далер Рахимов");
    expect(account.joinCode.isNotEmpty, true);
    expect(account.memberName, "Далер Рахимов");
    expect(account.codeUsed, false);
    final String code = account.joinCode;

    await FamilyServer.signOut();

    // Работник вводит только код: ни логина, ни пароля, ни имени.
    final FamilySession worker = await FamilyServer.enterByCode(
        serverUrl: serverUrl, joinCode: code);
    expect(worker.name, "Далер Рахимов",
        reason: "имя должно прийти из дела, работник его не вводил");
    expect(worker.accountId, "wallet-$stamp");
    expect(FamilyServer.isSignedIn, true,
        reason: "согласия ждать не надо: руководитель сам завёл этого человека");
    expect(FamilyServer.isOwner, false);
    expect(FamilyServer.isBoundToAccount, true);

    // Пара для перевхода сохранена на устройстве, а не показана человеку.
    final String deviceLogin =
        (appStateSettings["familyServerDeviceLogin"] ?? "").toString();
    final String devicePassword =
        (appStateSettings["familyServerDevicePassword"] ?? "").toString();
    expect(deviceLogin.isNotEmpty && devicePassword.isNotEmpty, true);

    // Так себя поведёт устройство через месяц: токен истёк, пароля человек не
    // знает, приложение входит само.
    await FamilyServer.login(
        serverUrl: serverUrl, login: deviceLogin, password: devicePassword);
    expect(FamilyServer.isSignedIn, true,
        reason: "сохранённой парой войти не удалось — работник заперт");
    expect(FamilyServer.currentAccountId, "wallet-$stamp");

    await FamilyServer.signOut();

    // Код работает один раз: подсмотревший его войти уже не сможет.
    await expectLater(
      FamilyServer.enterByCode(serverUrl: serverUrl, joinCode: code),
      throwsA(isA<FamilyServerException>()),
      reason: "по погашенному коду пустили второй раз",
    );
  }, skip: serverUrl.isEmpty ? "SERVER_URL не задан" : false);
}
