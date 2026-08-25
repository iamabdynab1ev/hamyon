import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:hamyon/struct/serverErrors.dart';

// Сообщения сервера показываются человеку, и переводятся они по английской
// строке. Ключ-проза хрупок: поменяй сообщение на сервере — и перевод потеряется
// молча, а человек снова увидит английскую фразу.
//
// Поэтому проверка читает исходники сервера и сверяет их с картой в приложении.
// Разойдутся — падает здесь, а не всплывает у человека на экране.

// Все строки из writeError(w, <статус>, "<сообщение>") в коде сервера.
Set<String> serverMessages(Directory serverDir) {
  final RegExp call = RegExp(r'writeError\(w,\s*[^,]+,\s*"([^"]+)"');
  final Set<String> found = {};

  for (final FileSystemEntity entity in serverDir.listSync(recursive: true)) {
    if (entity is! File || !entity.path.endsWith(".go")) continue;
    if (entity.path.endsWith("_test.go")) continue;
    for (final Match m in call.allMatches(entity.readAsStringSync())) {
      found.add(m.group(1)!);
    }
  }
  return found;
}

void main() {
  final Directory serverDir = Directory("../server/internal");

  test("каждое сообщение сервера переведено", () {
    if (!serverDir.existsSync()) {
      // Приложение собирают и отдельно от сервера — тогда сверять не с чем.
      return;
    }

    final Set<String> onServer = serverMessages(serverDir);
    expect(onServer.isNotEmpty, true,
        reason: "не нашли ни одного сообщения — сломался разбор исходников");

    final Set<String> missing = onServer.difference(knownServerErrors);
    expect(missing, isEmpty,
        reason: "сервер отвечает сообщениями, которых нет в переводе:\n"
            "  ${missing.join("\n  ")}\n"
            "Добавьте их в lib/struct/serverErrors.dart и в translations.csv");
  });

  test("в карте нет строк, которых сервер уже не отвечает", () {
    if (!serverDir.existsSync()) return;

    final Set<String> onServer = serverMessages(serverDir);
    final Set<String> stale = knownServerErrors.difference(onServer);
    // Лишнее не ломает человеку экран, но копится и вводит в заблуждение
    // следующего, кто сюда заглянет.
    expect(stale, isEmpty,
        reason:
            "в переводе остались сообщения, которых на сервере больше нет:\n"
            "  ${stale.join("\n  ")}");
  });

  test("у каждого ключа есть русский перевод", () {
    final Map<String, dynamic> ru = json.decode(
        File("assets/translations/generated/ru.json").readAsStringSync());

    final List<String> withoutRussian = [];
    for (final String message in knownServerErrors) {
      final String key = translateServerError(message);
      // translateServerError без загруженной локализации возвращает сам ключ,
      // поэтому проверяем наличие ключа в файле напрямую.
      if (key == message) continue;
      if (!ru.containsKey(key)) withoutRussian.add(key);
    }
    expect(withoutRussian, isEmpty,
        reason: "ключи без русского перевода: ${withoutRussian.join(", ")}");
  });
}
