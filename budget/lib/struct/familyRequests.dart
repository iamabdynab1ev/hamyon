import 'package:flutter/foundation.dart';
import 'package:hamyon/struct/familyServer.dart';

// Новые сообщения в обсуждениях операций: вопрос руководителя работнику
// («что это за расход?») и ответ работника.
//
// Уведомлений на телефон нет, поэтому человек узнаёт о вопросе по отметке на
// панели и по полосе в настройках. Держим списком, а не числом: отметку рисует
// длина, а полосу — сам текст, кто написал и что. Ходить на сервер дважды за
// одним и тем же незачем, поэтому запрос один, а читают его оба места.
//
// Запросов на доступ здесь больше нет и быть не может: работника заводит сам
// руководитель, когда открывает дело, а входит тот по коду — ждать согласия
// стало нечему.
final ValueNotifier<List<TransactionComment>> unreadComments =
    ValueNotifier<List<TransactionComment>>(const []);

// refreshUnreadComments обновляет список. Ошибки глотает молча: сервер может
// быть недоступен, и это не повод показывать ругань на главном экране —
// сообщения подождут до следующего раза.
Future<void> refreshUnreadComments() async {
  if (!FamilyServer.isSignedIn) {
    unreadComments.value = const [];
    return;
  }

  try {
    unreadComments.value = await FamilyServer.unreadComments();
  } catch (_) {
    // Обрыв связи не повод гасить отметку: сообщения никуда не делись.
  }
}

// Гасит отметку при выходе: чужая переписка следующему вошедшему не
// показывается даже на миг.
void forgetFamilySignals() {
  unreadComments.value = const [];
}

// Обсуждение открыли — значит прочитали. Убираем сообщения этой операции из
// отметки сразу и не переспрашивая сервер: он об этом уже знает, а человек не
// должен видеть напоминание о том, что только что прочитал. Иначе отметка
// висела бы до следующего обмена и человек ходил бы проверять пустоту.
void forgetUnreadCommentsOf(String transactionPk) {
  unreadComments.value = unreadComments.value
      .where((comment) => comment.transactionPk != transactionPk)
      .toList(growable: false);
}
