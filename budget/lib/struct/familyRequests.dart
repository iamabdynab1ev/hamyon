import 'package:flutter/foundation.dart';
import 'package:hamyon/struct/familyServer.dart';

// Сколько человек зарегистрировались по коду руководителя и ждут его согласия.
//
// Уведомлений на телефон в приложении нет, а пришедший по коду до подтверждения
// работать не может: он сидит на экране ожидания, пока руководитель не откроет
// ему доступ. Значит руководитель должен узнать о нём сам, при первом же
// открытии приложения — иначе человек ждёт неизвестно сколько, а руководитель
// даже не знает, что кого-то надо пустить.
//
// Держим одним числом на всё приложение: точку показывают несколько мест
// сразу — кнопка учётной записи в боковом меню и строка в настройках, — и
// каждое из них не должно ходить на сервер отдельно.
final ValueNotifier<int> pendingAccessRequests = ValueNotifier<int>(0);

// refreshPendingAccessRequests обновляет счётчик. Ошибки глотает молча: сервер
// может быть недоступен, и это не повод показывать ругань на главном экране —
// запросы подождут до следующего раза.
Future<void> refreshPendingAccessRequests() async {
  // Запросы видит только руководитель: у клиента их нет и быть не может.
  if (!FamilyServer.isSignedIn || !FamilyServer.isOwner) {
    pendingAccessRequests.value = 0;
    return;
  }

  try {
    final List<FamilyMember> waiting = await FamilyServer.accessRequests();
    pendingAccessRequests.value = waiting.length;
  } catch (_) {
    // Оставляем прежнее значение: обнулять по обрыву связи нельзя — точка
    // пропала бы, а люди остались бы ждать.
  }
}

// Новые сообщения в обсуждениях операций: вопрос руководителя работнику
// («что это за расход?») и ответ работника.
//
// Держим списком, а не числом. Отметку на панели рисует длина, а полосу в
// настройках — сам текст: кто написал и что. Ходить на сервер дважды за одним
// и тем же незачем, поэтому запрос один, а читают его оба места.
final ValueNotifier<List<TransactionComment>> unreadComments =
    ValueNotifier<List<TransactionComment>>(const []);

// refreshUnreadComments обновляет список. Ошибки глотает молча — по тем же
// причинам, что и запросы на доступ.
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

// Всё, что ждёт человека на сервере. Отметку на панели рисует сумма того и
// другого, поэтому обновляются они вместе и разом — сеть ждать дважды подряд
// незачем.
Future<void> refreshFamilySignals() async {
  await Future.wait([
    refreshPendingAccessRequests(),
    refreshUnreadComments(),
  ]);
}

// Гасит отметки при выходе: чужие запросы и чужая переписка следующему
// вошедшему не показываются даже на миг.
void forgetFamilySignals() {
  pendingAccessRequests.value = 0;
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
