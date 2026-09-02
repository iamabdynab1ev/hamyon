import 'dart:io';
import 'dart:math';

import 'package:flutter_test/flutter_test.dart';
import 'package:hamyon/struct/databaseGlobal.dart';
import 'package:hamyon/struct/familyServer.dart';
import 'package:hamyon/struct/settings.dart';
import 'package:shared_preferences/shared_preferences.dart';

// Обмен файлами между двумя устройствами одного человека.
//
// Что здесь проверяется: два устройства выкладывают свои изменения под разными
// именами, видят файлы друг друга и не затирают чужой. Это транспорт — то, что
// я переделывал, когда убирал Google.
//
// Чего здесь НЕТ: слияния самих записей. Оно живёт в приложении и требует его
// запуска с базой и настройками, а те висят на платформенных вызовах, которых
// в обычном тесте не существует. Для слияния нужен integration_test на
// настоящем устройстве — это отдельная работа.
//
//   flutter test --dart-define=SERVER_URL=http://127.0.0.1:8090
const String serverUrl = String.fromEnvironment("SERVER_URL");

// Номер для проверки. Логин на сервере уникален, а база между прогонами не
// чистится: берём случайный, а не производный от времени, иначе два прогона
// подряд наступали бы друг другу на ноги.
String testPhone() => (100000000 + Random().nextInt(900000000)).toString();

void main() {
  setUp(() async {
    TestWidgetsFlutterBinding.ensureInitialized();
    // Тестовая обвязка подменяет сеть заглушкой, отвечающей 400 на всё.
    HttpOverrides.global = null;
    SharedPreferences.setMockInitialValues({});
    sharedPreferences = await SharedPreferences.getInstance();
    // Обычную загрузку настроек звать нельзя: она спрашивает у системы версию
    // приложения, а в тесте системы нет, и вызов не возвращается никогда.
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

  test("два устройства обмениваются файлами и не затирают друг друга", () async {
    final String stamp = DateTime.now().millisecondsSinceEpoch.toString();

    await FamilyServer.registerFamily(
      serverUrl: serverUrl,
      familyName: "Проверка",
      login: testPhone(),
      name: "Хозяин",
      password: "parol12345",
    );

    // Одно устройство выкладывает свои изменения, второе — свои.
    final String fileA = "sync-device-a-$stamp.sqlite";
    final String fileB = "sync-device-b-$stamp.sqlite";
    final List<int> payloadA = List<int>.generate(256, (i) => i % 256);
    final List<int> payloadB = List<int>.generate(512, (i) => (i * 3) % 256);

    await FamilyServer.uploadFile(fileA, payloadA);
    await FamilyServer.uploadFile(fileB, payloadB);

    // Каждое видит файл другого — значит есть что забирать.
    final List<FamilySyncFile> files = await FamilyServer.listFiles();
    final Iterable<String> names = files.map((f) => f.name);
    expect(names, contains(fileA));
    expect(names, contains(fileB));

    // И содержимое приходит именно то, что выложили: перепутанные файлы
    // означали бы, что устройства сливают чужие изменения.
    expect(await FamilyServer.downloadFile(fileA), payloadA);
    expect(await FamilyServer.downloadFile(fileB), payloadB);

    // Повторная выкладка заменяет прежнюю, а не плодит копии.
    final List<int> payloadANew = List<int>.generate(128, (i) => 7);
    await FamilyServer.uploadFile(fileA, payloadANew);
    expect(await FamilyServer.downloadFile(fileA), payloadANew);
    expect(await FamilyServer.downloadFile(fileB), payloadB,
        reason: "выкладка одного устройства испортила файл другого");

    final List<FamilySyncFile> after = await FamilyServer.listFiles();
    expect(after.where((f) => f.name == fileA).length, 1,
        reason: "повторная выкладка создала второй файл вместо замены");

    // Удаление своего файла не трогает чужой.
    await FamilyServer.deleteFile(fileA);
    final Iterable<String> left =
        (await FamilyServer.listFiles()).map((f) => f.name);
    expect(left, isNot(contains(fileA)));
    expect(left, contains(fileB));

    await FamilyServer.signOut();
  }, skip: serverUrl.isEmpty);
}
