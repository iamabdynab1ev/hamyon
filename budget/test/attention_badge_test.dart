import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hamyon/struct/familyRequests.dart';
import 'package:hamyon/struct/familyServer.dart';
import 'package:hamyon/widgets/attentionBadge.dart';

// Отметка на панели — единственное, из чего человек узнаёт, что его ждут:
// уведомлений на телефон нет. Работник, пришедший по коду, до подтверждения
// сидит на экране ожидания и работать не может, а вопрос руководителя «что это
// за расход?» без отметки останется без ответа.
//
// Поэтому проверяем ровно то, от чего это зависит: пусто — отметки нет,
// появилось хоть что-то — отметка есть, и число на ней складывает и запросы на
// доступ, и непрочитанные сообщения.

TransactionComment message(String id) => TransactionComment(
      id: id,
      transactionPk: "1",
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

  testWidgets("ждущий доступа зажигает отметку", (WidgetTester tester) async {
    await tester.pumpWidget(underTest());
    pendingAccessRequests.value = 1;
    await tester.pump();

    expect(find.text("1"), findsOneWidget);
  });

  testWidgets("непрочитанное сообщение зажигает отметку",
      (WidgetTester tester) async {
    await tester.pumpWidget(underTest());
    unreadComments.value = [message("a"), message("b")];
    await tester.pump();

    expect(find.text("2"), findsOneWidget);
  });

  testWidgets("число складывает запросы и сообщения",
      (WidgetTester tester) async {
    await tester.pumpWidget(underTest());
    pendingAccessRequests.value = 2;
    unreadComments.value = [message("a")];
    await tester.pump();

    expect(find.text("3"), findsOneWidget);
  });

  testWidgets("разобрались — отметка гаснет", (WidgetTester tester) async {
    pendingAccessRequests.value = 3;
    unreadComments.value = [message("a")];
    await tester.pumpWidget(underTest());
    expect(find.text("4"), findsOneWidget);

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
      TransactionComment(
        id: "a",
        transactionPk: "операция-1",
        authorId: "автор",
        authorName: "Руководитель",
        body: "что это за расход?",
        createdAt: DateTime(2026, 1, 1),
        isRead: false,
      ),
      TransactionComment(
        id: "b",
        transactionPk: "операция-2",
        authorId: "автор",
        authorName: "Руководитель",
        body: "а это?",
        createdAt: DateTime(2026, 1, 1),
        isRead: false,
      ),
    ];
    await tester.pumpWidget(underTest());
    expect(find.text("2"), findsOneWidget);

    forgetUnreadCommentsOf("операция-1");
    await tester.pump();

    expect(find.text("1"), findsOneWidget);
  });

  testWidgets("значок раздела виден и с отметкой", (WidgetTester tester) async {
    await tester.pumpWidget(underTest());
    pendingAccessRequests.value = 1;
    await tester.pump();

    // Отметка не должна закрывать собой сам раздел — иначе непонятно, куда
    // нажимать.
    expect(find.byIcon(Icons.more_horiz), findsOneWidget);
  });
}
