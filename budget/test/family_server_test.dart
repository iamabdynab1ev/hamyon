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
    };
  });

  test("адрес сервера приводится к единому виду", () {
    expect(FamilyServer.normalizeServerUrl("example.com/"), "https://example.com");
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
    expect(await FamilyServer.downloadFile("sync-owner-$stamp.sqlite"), payload);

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
    expect(await FamilyServer.downloadFile("sync-owner-$stamp.sqlite"), payload);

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
}
