import 'package:flutter/material.dart';
import 'package:hamyon/struct/familyRequests.dart';

// Отметка на значке раздела, за которым лежит то, что ждёт человека: запросы на
// доступ у руководителя и новые сообщения в операциях у всех.
//
// Раньше и то и другое было видно только внутри настроек — то есть там, куда
// человек и так уже дошёл. Пока он туда не заглянет, работник, пришедший по
// коду, сидит на экране ожидания и работать не может, а вопрос «что это за
// расход?» остаётся без ответа. Уведомлений на телефон нет, значит увидеть это
// он должен на том экране, где и так стоит.
class AttentionBadge extends StatelessWidget {
  const AttentionBadge({required this.child, super.key});

  final Widget child;

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: Listenable.merge([pendingAccessRequests, unreadComments]),
      builder: (BuildContext context, Widget? _) {
        final int waiting =
            pendingAccessRequests.value + unreadComments.value.length;
        if (waiting <= 0) return child;

        // Число, а не точка: разница между «один ждёт» и «ждут семеро» решает,
        // бросать ли дела сейчас.
        return Badge.count(count: waiting, child: child);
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
    return ListenableBuilder(
      listenable: Listenable.merge([pendingAccessRequests, unreadComments]),
      builder: (BuildContext context, Widget? _) {
        final int waiting =
            pendingAccessRequests.value + unreadComments.value.length;
        if (waiting <= 0) return const SizedBox.shrink();

        return Badge.count(count: waiting);
      },
    );
  }
}
