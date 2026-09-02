import 'package:flutter/material.dart';
import 'package:hamyon/struct/familyRequests.dart';
import 'package:hamyon/struct/familyServer.dart';

// Отметка на значке раздела, за которым лежат новые сообщения в операциях.
//
// Раньше их было видно только внутри настроек — то есть там, куда человек и так
// уже дошёл. Пока он туда не заглянет, вопрос «что это за расход?» остаётся без
// ответа. Уведомлений на телефон нет, значит увидеть его он должен на том
// экране, где и так стоит.
class AttentionBadge extends StatelessWidget {
  const AttentionBadge({required this.child, super.key});

  final Widget child;

  @override
  Widget build(BuildContext context) {
    return ValueListenableBuilder<List<TransactionComment>>(
      valueListenable: unreadComments,
      builder: (context, unread, _) {
        if (unread.isEmpty) return child;

        // Число, а не точка: разница между «одно сообщение» и «семь» решает,
        // бросать ли дела сейчас.
        return Badge.count(count: unread.length, child: child);
      },
    );
  }
}

// То же самое отдельной меткой — для строк, где значка нет и отметку надо
// поставить сбоку, как в боковом меню.
class AttentionDot extends StatelessWidget {
  const AttentionDot({super.key});

  @override
  Widget build(BuildContext context) {
    return ValueListenableBuilder<List<TransactionComment>>(
      valueListenable: unreadComments,
      builder: (context, unread, _) {
        if (unread.isEmpty) return const SizedBox.shrink();

        return Badge.count(count: unread.length);
      },
    );
  }
}
