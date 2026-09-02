import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hamyon/struct/familyRequests.dart';
import 'package:hamyon/struct/familyServer.dart';
import 'package:hamyon/widgets/attentionBadge.dart';

// Отметка на панели — единственное, из чего работник узнаёт, что руководитель
// спросил его о расходе: уведомлений на телефон нет.
//
// Проверяем ровно то, от чего это зависит: пусто — отметки нет, появилось
// сообщение — отметка есть с их числом, прочитал — гаснет.

TransactionComment message(String id, {String on = "операция-1"}) =>
    TransactionComment(
      id: id,
      transactionPk: on,
      authorId: "автор",
      authorName: "Руководитель",
      body: "что это за расход?",
      createdAt: DateTime(2026, 1, 1),
      isRead: false,
    );

Widget underTest() => MaterialApp(
      home: Scaffold(
        body: AttentionBadge(child: const Icon(Icons.more_horiz)),
      ),
    );

void main() {
  setUp(forgetFamilySignals);
  tearDown(forgetFamilySignals);

  testWidgets("пусто — отметки нет", (WidgetTester tester) async {
    await tester.pumpWidget(underTest());

    expect(find.byType(Badge), findsNothing);
    expect(find.byIcon(Icons.more_horiz), findsOneWidget);
  });

  testWidgets("непрочитанные сообщения зажигают отметку с их числом",
      (WidgetTester tester) async {
    await tester.pumpWidget(underTest());
    unreadComments.value = [message("a"), message("b")];
    await tester.pump();

    expect(find.text("2"), findsOneWidget);
    // Отметка не должна закрывать собой сам раздел — иначе непонятно, куда
    // нажимать.
    expect(find.byIcon(Icons.more_horiz), findsOneWidget);
  });

  testWidgets("разобрались — отметка гаснет", (WidgetTester tester) async {
    unreadComments.value = [message("a")];
    await tester.pumpWidget(underTest());
    expect(find.text("1"), findsOneWidget);

    forgetFamilySignals();
    await tester.pump();

    expect(find.byType(Badge), findsNothing);
  });

  // Легко забыть: человек прочитал вопрос, а отметка висит. Тогда он ходит
  // проверять пустоту, через раз перестаёт на неё смотреть — и пропускает
  // настоящее.
  testWidgets("прочитанное обсуждение уходит из отметки",
      (WidgetTester tester) async {
    unreadComments.value = [
      message("a", on: "операция-1"),
      message("b", on: "операция-2"),
    ];
    await tester.pumpWidget(underTest());
    expect(find.text("2"), findsOneWidget);

    forgetUnreadCommentsOf("операция-1");
    await tester.pump();

    expect(find.text("1"), findsOneWidget);
  });
}
