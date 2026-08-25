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
