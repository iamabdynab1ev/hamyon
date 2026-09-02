import 'dart:convert';

import 'package:easy_localization/easy_localization.dart';

import 'package:hamyon/struct/businessAccounts.dart';
import 'package:hamyon/struct/familyRequests.dart';
import 'package:hamyon/struct/databaseGlobal.dart';
import 'package:hamyon/struct/serverErrors.dart';
import 'package:hamyon/struct/settings.dart';
import 'package:http/http.dart' as http;

// Клиент своего сервера семьи. Заменяет Google Drive как место, где устройства
// обмениваются файлами синхронизации, и заодно знает, кто вошёл и с какой ролью.
// Адрес сервера задаётся в настройках, поэтому одно и то же приложение работает
// и с локальным сервером при разработке, и с рабочим.

class FamilyServerException implements Exception {
  FamilyServerException(this.message, {this.statusCode});

  final String message;
  final int? statusCode;

  bool get isUnauthorized => statusCode == 401 || statusCode == 403;

  @override
  String toString() => message;
}

class FamilySession {
  FamilySession({
    required this.token,
    required this.userId,
    required this.familyId,
    required this.login,
    required this.name,
    required this.role,
    this.joinCode = "",
    this.recoveryCode = "",
    this.accountId = "",
    this.deviceLogin = "",
    this.devicePassword = "",
  });

  final String token;
  final String userId;
  final String familyId;
  final String login;
  final String name;
  final String role;
  final String joinCode;

  // Выдаётся один раз: при регистрации и после восстановления. Больше узнать
  // его неоткуда — на сервере лежит только хеш.
  final String recoveryCode;

  // Счёт бизнеса, за которым закреплён работник: он пришёл по коду этого счёта
  // и работает только в нём. Пусто у руководителя и у того, кого позвали общим
  // кодом семьи, — эти видят все дела.
  final String accountId;

  // Пара, которой устройство работника входит заново, когда истёк срок токена.
  // Приезжает один раз — при входе по коду дела. Человек её не видит и не
  // вводит: он вообще не знает, что у него есть пароль.
  final String deviceLogin;
  final String devicePassword;

  factory FamilySession.fromResponse(Map<String, dynamic> body) {
    final Map<String, dynamic> user = body["user"] ?? {};
    return FamilySession(
      token: body["token"]?.toString() ?? "",
      userId: user["id"]?.toString() ?? "",
      familyId: user["familyId"]?.toString() ?? "",
      login: user["login"]?.toString() ?? "",
      name: user["name"]?.toString() ?? "",
      role: user["role"]?.toString() ?? "member",
      joinCode: body["joinCode"]?.toString() ?? "",
      recoveryCode: body["recoveryCode"]?.toString() ?? "",
      accountId: user["accountId"]?.toString() ?? "",
      deviceLogin: body["deviceLogin"]?.toString() ?? "",
      devicePassword: body["devicePassword"]?.toString() ?? "",
    );
  }
}

class FamilyMember {
  FamilyMember({
    required this.id,
    required this.login,
    required this.name,
    required this.role,
    required this.status,
    this.accountId = "",
  });

  final String id;
  final String login;
  final String name;
  final String role;

  // pending — ждёт согласия главного, active — работает, disabled — доступ
  // закрыт. Тремя состояниями, а не признаком «включён»: ждущий согласия и
  // отключённый — разные вещи.
  final String status;

  // Дело, за которым закреплён человек. Пусто у руководителя и у позванного
  // общим кодом семьи: они видят все дела.
  final String accountId;

  bool get isOwner => role == FamilyServer.ownerRole;
  bool get isActive => status == "active";
  bool get isPending => status == "pending";

  factory FamilyMember.fromJson(Map<String, dynamic> json) => FamilyMember(
        id: json["id"]?.toString() ?? "",
        login: json["login"]?.toString() ?? "",
        name: json["name"]?.toString() ?? "",
        role: json["role"]?.toString() ?? "member",
        status: json["status"]?.toString() ?? "active",
        accountId: json["accountId"]?.toString() ?? "",
      );
}

// Счёт бизнеса на сервере. У каждого свой код приглашения: работник вводит его
// при регистрации и оказывается закреплён за этим делом, а не за семьёй вообще.
//
// Подсчета, которые работник заводит внутри своего счёта, сюда не попадают:
// они живут только в приложении. Здесь только главные счета — те, у которых
// есть код.
class FamilyAccount {
  FamilyAccount({
    required this.id,
    required this.name,
    this.memberName = "",
    this.joinCode = "",
    this.codeUsed = false,
  });

  // id совпадает с walletPk счёта в базе приложения: обе стороны говорят об
  // одном счёте одним именем.
  final String id;
  final String name;

  // Имя работника, которое руководитель вписал, открывая дело. Человек по коду
  // о себе ничего не сообщает — под этим именем он и появится.
  final String memberName;

  // Пусто у работника: код от дела показывается только руководителю, звать в
  // чужое дело не работнику.
  final String joinCode;

  // Кодом уже вошли, и второй раз он не сработает. Руководителю это надо
  // показать: иначе он диктует работнику код, которым не войти.
  final bool codeUsed;

  factory FamilyAccount.fromJson(Map<String, dynamic> json) => FamilyAccount(
        id: json["id"]?.toString() ?? "",
        name: json["name"]?.toString() ?? "",
        memberName: json["memberName"]?.toString() ?? "",
        joinCode: json["joinCode"]?.toString() ?? "",
        codeUsed: (json["codeUsedAt"]?.toString() ?? "").isNotEmpty,
      );
}

// Сообщение в обсуждении операции.
class TransactionComment {
  TransactionComment({
    required this.id,
    required this.transactionPk,
    required this.authorId,
    required this.authorName,
    required this.body,
    required this.createdAt,
    required this.isRead,
  });

  final String id;
  final String transactionPk;
  final String authorId;
  final String authorName;
  final String body;
  final DateTime createdAt;
  final bool isRead;

  bool get isMine => authorId == FamilyServer.currentUserId;

  factory TransactionComment.fromJson(Map<String, dynamic> json) =>
      TransactionComment(
        id: json["id"]?.toString() ?? "",
        transactionPk: json["transactionPk"]?.toString() ?? "",
        authorId: json["authorId"]?.toString() ?? "",
        authorName: json["authorName"]?.toString() ?? "",
        body: json["body"]?.toString() ?? "",
        createdAt:
            DateTime.tryParse(json["createdAt"]?.toString() ?? "")?.toLocal() ??
                DateTime.now(),
        isRead: json["isRead"] == true,
      );
}

class FamilySyncFile {
  FamilySyncFile({
    required this.name,
    required this.kind,
    required this.sizeBytes,
    required this.ownerId,
    required this.ownerName,
    required this.updatedAt,
  });

  final String name;
  final String kind;
  final int sizeBytes;
  final String ownerId;
  final String ownerName;
  final DateTime updatedAt;

  factory FamilySyncFile.fromJson(Map<String, dynamic> json) => FamilySyncFile(
        name: json["name"]?.toString() ?? "",
        kind: json["kind"]?.toString() ?? "sync",
        sizeBytes: (json["sizeBytes"] as num?)?.toInt() ?? 0,
        ownerId: json["ownerId"]?.toString() ?? "",
        ownerName: json["ownerName"]?.toString() ?? "",
        updatedAt:
            DateTime.tryParse(json["updatedAt"]?.toString() ?? "")?.toLocal() ??
                DateTime.now(),
      );
}

// Вложение, лежащее на сервере: фото чека или файл, прикреплённый к операции.
class StoredAttachment {
  StoredAttachment({
    required this.publicKey,
    required this.name,
    required this.sizeBytes,
    required this.createdAt,
  });

  final String publicKey;
  final String name;
  final int sizeBytes;
  final DateTime createdAt;

  factory StoredAttachment.fromJson(Map<String, dynamic> json) =>
      StoredAttachment(
        publicKey: json["publicKey"]?.toString() ?? "",
        name: json["name"]?.toString() ?? "",
        sizeBytes: (json["sizeBytes"] as num?)?.toInt() ?? 0,
        createdAt:
            DateTime.tryParse(json["createdAt"]?.toString() ?? "")?.toLocal() ??
                DateTime.now(),
      );
}

class AttachmentList {
  AttachmentList({required this.items, required this.usedBytes});

  final List<StoredAttachment> items;
  final int usedBytes;

  factory AttachmentList.fromJson(Map<String, dynamic> json) {
    final List<dynamic> raw = json["attachments"] ?? [];
    return AttachmentList(
      items: raw
          .map((entry) =>
              StoredAttachment.fromJson(entry as Map<String, dynamic>))
          .toList(),
      usedBytes: (json["usedBytes"] as num?)?.toInt() ?? 0,
    );
  }
}

class FamilyServer {
  static const String ownerRole = "owner";

  // Адрес сервера, вшитый в сборку. Человеку знать его незачем: он вводит имя
  // и пароль, а не адрес. Задаётся при сборке:
  //   flutter build web --dart-define=SERVER_URL=https://hamyon.example.tj
  // Пока не задан, поле адреса показывается — иначе подключаться было бы некуда.
  static const String defaultServerUrl =
      String.fromEnvironment("SERVER_URL", defaultValue: "");
  static const Duration _timeout = Duration(seconds: 30);

  // Сюда приложение подставляет показ сообщения о том, что вход сброшен.
  // Показывать его отсюда напрямую нельзя: этот файл про сеть, а не про экран,
  // и в тестах никакого экрана нет.
  static void Function()? onSessionExpired;

  static String get baseUrl =>
      (appStateSettings["familyServerUrl"] ?? "").toString().trim();

  static String get token =>
      (appStateSettings["familyServerToken"] ?? "").toString();

  static String get currentUserName =>
      (appStateSettings["familyServerName"] ?? "").toString();

  static String get currentUserLogin =>
      (appStateSettings["familyServerLogin"] ?? "").toString();

  static String get currentUserRole =>
      (appStateSettings["familyServerRole"] ?? "").toString();

  // Счёт бизнеса вошедшего работника. Пусто у руководителя и у позванного общим
  // кодом семьи: они работают со всеми делами, а не с одним.
  static String get currentAccountId =>
      (appStateSettings["familyServerAccountId"] ?? "").toString();

  // Закреплён ли вошедший за одним делом. От этого зависит, что ему показывать
  // и куда ложатся его записи.
  static bool get isBoundToAccount =>
      isSignedIn && !isOwner && currentAccountId.isNotEmpty;

  static String get currentUserId =>
      (appStateSettings["familyServerUserId"] ?? "").toString();

  static bool get isSignedIn => baseUrl.isNotEmpty && token.isNotEmpty;

  static bool get isOwner => currentUserRole == ownerRole;

  static Future<FamilySession> registerFamily({
    required String serverUrl,
    required String familyName,
    required String login,
    required String name,
    required String password,
  }) async {
    return _authenticate(serverUrl, "auth/register-family", {
      "familyName": familyName,
      "login": login,
      "name": name,
      "password": password,
    });
  }

  // Регистрация по коду главного. Токена в ответ нет: работать можно будет
  // только после того, как главный подтвердит. Возвращаем логин и пароль,
  // чтобы экран ожидания сам вошёл, как только доступ откроют.
  static Future<void> requestAccess({
    required String serverUrl,
    required String joinCode,
    required String login,
    required String name,
    required String password,
  }) async {
    final String normalized = normalizeServerUrl(serverUrl);
    await _send("POST", "auth/join-family",
        body: {
          "joinCode": joinCode,
          "login": login,
          "name": name,
          "password": password,
        },
        overrideBaseUrl: normalized,
        withAuth: false);
  }

  // Вход работника по коду дела — без регистрации.
  //
  // Руководитель, открывая дело, уже написал, кто в нём работает. Человеку
  // остаётся ввести код: ни логина, ни пароля, ни имени он не придумывает, и
  // согласия ждать не надо — его позвали поимённо.
  //
  // Код одноразовый. Сменил работник телефон — руководитель выдаёт новый.
  static Future<FamilySession> enterByCode({
    required String serverUrl,
    required String joinCode,
  }) async {
    final FamilySession session =
        await _authenticate(serverUrl, "auth/enter-by-code", {
      "joinCode": joinCode,
    });
    await _storeDeviceSecret(session.deviceLogin, session.devicePassword);
    return session;
  }

  // Что умеет этот сервер. Кнопка входа через Google показывается, только если
  // он для неё настроен: иначе она вела бы в отказ.
  static Future<bool> supportsGoogleSignIn(String serverUrl) async {
    try {
      final http.Response response = await _send("GET", "capabilities",
          overrideBaseUrl: normalizeServerUrl(serverUrl), withAuth: false);
      final dynamic body = json.decode(utf8.decode(response.bodyBytes));
      return body?["googleSignIn"] == true;
    } catch (_) {
      return false;
    }
  }

  // Вход через Google. Пустой код означает, что человек заводит себя сам и
  // становится главным; с кодом — ждёт согласия того, кто код дал.
  //
  // Возвращает false, если доступ ещё не подтверждён.
  static Future<bool> signInWithGoogle({
    required String serverUrl,
    required String idToken,
    String joinCode = "",
  }) async {
    final String normalized = normalizeServerUrl(serverUrl);
    final http.Response response = await _send("POST", "auth/google",
        body: {"idToken": idToken, "joinCode": joinCode},
        overrideBaseUrl: normalized,
        withAuth: false);

    if (response.statusCode == 202) return false;

    final FamilySession session = FamilySession.fromResponse(
        json.decode(utf8.decode(response.bodyBytes)));
    await _storeSession(session, normalized);
    return true;
  }

  // Уже вошедший человек вводит чужой код и переходит к тому, кто код дал.
  static Future<void> linkToOwner(String joinCode) async {
    final dynamic body =
        await _request("POST", "family/link", body: {"joinCode": joinCode});
    if (body == null) return;
    // Семья сменилась, значит и токен другой.
    await _storeSession(FamilySession.fromResponse(body), baseUrl);
  }

  // Запросы на доступ — их видит и решает только главный.
  static Future<List<FamilyMember>> accessRequests() async {
    final dynamic body = await _request("GET", "family/requests");
    final List<dynamic> raw = body?["requests"] ?? [];
    return raw
        .map((entry) => FamilyMember.fromJson(entry as Map<String, dynamic>))
        .toList();
  }

  static Future<void> approveAccess(String userId) async {
    await _request("POST", "family/requests/$userId/approve");
  }

  static Future<void> rejectAccess(String userId) async {
    await _request("POST", "family/requests/$userId/reject");
  }

  // Обсуждение операции.
  static Future<List<TransactionComment>> comments(String transactionPk) async {
    final dynamic body = await _request(
        "GET", "transactions/${Uri.encodeComponent(transactionPk)}/comments");
    final List<dynamic> raw = body?["comments"] ?? [];
    return raw
        .map((entry) =>
            TransactionComment.fromJson(entry as Map<String, dynamic>))
        .toList();
  }

  static Future<TransactionComment> addComment(
      String transactionPk, String body) async {
    final dynamic answer = await _request(
        "POST", "transactions/${Uri.encodeComponent(transactionPk)}/comments",
        body: {"body": body});
    return TransactionComment.fromJson(answer as Map<String, dynamic>);
  }

  static Future<void> markCommentsRead(String transactionPk) async {
    await _request("POST",
        "transactions/${Uri.encodeComponent(transactionPk)}/comments/read");
  }

  // Непрочитанное — то, что написали другие и чего я ещё не видел.
  static Future<List<TransactionComment>> unreadComments() async {
    final dynamic body = await _request("GET", "comments/unread");
    final List<dynamic> raw = body?["comments"] ?? [];
    return raw
        .map((entry) =>
            TransactionComment.fromJson(entry as Map<String, dynamic>))
        .toList();
  }

  static Future<FamilySession> login({
    required String serverUrl,
    required String login,
    required String password,
  }) async {
    return _authenticate(serverUrl, "auth/login", {
      "login": login,
      "password": password,
    });
  }

  // Возвращает доступ по коду восстановления. Прежний код после этого
  // перестаёт работать, а в ответ приходит новый.
  static Future<FamilySession> recoverAccess({
    required String serverUrl,
    required String login,
    required String recoveryCode,
    required String newPassword,
  }) async {
    return _authenticate(serverUrl, "auth/recover", {
      "login": login,
      "recoveryCode": recoveryCode,
      "newPassword": newPassword,
    });
  }

  // Выход с устройства. Кроме самой сессии убираем отметки обмена: они говорят,
  // до какого момента это устройство уже сверилось с чужими файлами. Оставь мы
  // их — следующий вход, хоть в ту же семью, хоть в другую, посчитал бы часть
  // чужих правок уже применёнными и не забрал бы их.
  //
  // Записи из базы здесь не трогаем: решает человек, а не этот метод. Спрашивает
  // об этом экран выхода.
  static Future<void> signOut() async {
    // Чужие дела и чужие отметки в памяти следующему вошедшему не нужны.
    forgetAccounts();
    forgetFamilySignals();
    await _forgetDeviceSecret();
    await sharedPreferences.remove("dateOfLastSyncedWithClient");
    appStateSettings["lastSynced"] = null;
    await _storeSession(null, "");
  }

  static Future<List<FamilyMember>> members() async {
    final dynamic body = await _request("GET", "family/members");
    final List<dynamic> raw = body?["members"] ?? [];
    return raw
        .map((entry) => FamilyMember.fromJson(entry as Map<String, dynamic>))
        .toList();
  }

  // Переводит работника на другое дело. Пустой accountId снимает привязку:
  // тогда человек видит все дела, как позванный общим кодом семьи.
  static Future<void> setMemberAccount(String userId, String accountId) async {
    await _request("POST", "family/members/$userId/account",
        body: {"accountId": accountId});
  }

  static Future<void> setMemberActive(String userId, bool isActive) async {
    await _request("POST", "family/members/$userId/active",
        body: {"isActive": isActive});
  }

  static Future<List<FamilySyncFile>> listFiles({String kind = ""}) async {
    final String query = kind.isEmpty ? "" : "?kind=$kind";
    final dynamic body = await _request("GET", "sync/files$query");
    final List<dynamic> raw = body?["files"] ?? [];
    return raw
        .map((entry) => FamilySyncFile.fromJson(entry as Map<String, dynamic>))
        .toList();
  }

  static Future<void> uploadFile(String name, List<int> bytes) async {
    await _request("PUT", "sync/files/${Uri.encodeComponent(name)}",
        rawBody: bytes);
  }

  static Future<List<int>> downloadFile(String name) async {
    final http.Response response = await _send(
        "GET", "sync/files/${Uri.encodeComponent(name)}",
        expectJson: false);
    return response.bodyBytes;
  }

  // Возвращает ссылку на загруженный файл. Её сохраняют в заметке операции,
  // поэтому она должна открываться браузером без токена — сервер отдаёт файл
  // по случайному ключу внутри самой ссылки.
  //
  // Собираем ссылку из адреса, на который вошли. Сервер знает только путь: он
  // видит адрес из заголовка запроса, а заголовок присылает клиент, и доверять
  // ему нельзя. Готовый адрес сервер отдаёт, только если его задали настройкой.
  static Future<String> uploadAttachment(String name, List<int> bytes) async {
    final dynamic body = await _request(
        "POST", "attachments?name=${Uri.encodeQueryComponent(name)}",
        rawBody: bytes);

    final String url = body?["url"]?.toString() ?? "";
    if (url.isNotEmpty) return url;

    final String path = body?["path"]?.toString() ?? "";
    if (path.isEmpty) {
      throw FamilyServerException("Сервер не вернул ссылку на файл");
    }
    return baseUrl + path;
  }

  // Курсы Нацбанка приходят через свой сервер: сайт банка не отдаёт заголовок
  // доступа, и в браузере прямой запрос к нему блокируется.
  static Future<List<int>> nationalBankRates() async {
    final http.Response response =
        await _send("GET", "exchange-rates/national-bank", expectJson: false);
    return response.bodyBytes;
  }

  // Мировые курсы — через свой сервер по той же причине, что и курсы
  // Нацбанка: один запрос на всех и никакой зависимости от чужого адреса.
  static Future<List<int>> worldRates() async {
    final http.Response response =
        await _send("GET", "exchange-rates/world", expectJson: false);
    return response.bodyBytes;
  }

  // Свой пароль меняется только со старым в руках: иначе тот, кто дорвался до
  // чужого открытого приложения, забрал бы учётную запись себе.
  //
  // Сервер обрывает все токены, выписанные до смены пароля, и возвращает
  // взамен новый. Его надо сохранить сразу: со старым это же устройство при
  // следующем запросе получило бы отказ и вышло из семьи, хотя пароль меняли
  // как раз за ним. Остальные устройства переспросят пароль — так и задумано.
  static Future<void> changePassword(
      String currentPassword, String newPassword) async {
    final dynamic body = await _request("POST", "me/password", body: {
      "currentPassword": currentPassword,
      "newPassword": newPassword,
    });

    final String freshToken =
        (body as Map<String, dynamic>)["token"]?.toString() ?? "";
    if (freshToken.isEmpty) return;

    // Обновляем только сам токен, а не всю сессию целиком: в ответе на смену
    // пароля нет ни кода приглашения, ни кода восстановления, и запись сессии
    // поверх затёрла бы их пустыми строками.
    await updateSettings("familyServerToken", freshToken,
        updateGlobalState: false);
  }

  // Забытый пароль клиента задаёт главный: почты у клиента может и не быть.
  static Future<void> setClientPassword(
      String userId, String newPassword) async {
    await _request("POST", "family/members/$userId/password",
        body: {"newPassword": newPassword});
  }

  // Счета бизнесов. Руководителю приходят все со своими кодами приглашения,
  // работнику — только его, и без кода.
  static Future<List<FamilyAccount>> accounts() async {
    final dynamic body = await _request("GET", "accounts");
    final List<dynamic> raw = (body as Map<String, dynamic>)["accounts"] ?? [];
    return [
      for (final dynamic item in raw)
        FamilyAccount.fromJson(item as Map<String, dynamic>)
    ];
  }

  // Открывает счёт на сервере и получает его код приглашения. Идентификатор —
  // walletPk счёта в базе приложения: свой сервер не выдумывает, иначе стороны
  // говорили бы об одном счёте разными именами.
  //
  // Повторный вызов с тем же идентификатором второй счёт не заводит и
  // возвращает прежний код — это нужно, когда связь оборвалась на полпути и
  // приложение повторяет запрос.
  static Future<FamilyAccount> createAccount(
      String walletPk, String name, String memberName) async {
    final dynamic body = await _request("POST", "accounts",
        body: {"id": walletPk, "name": name, "memberName": memberName});
    return FamilyAccount.fromJson(body as Map<String, dynamic>);
  }

  static Future<void> renameAccount(String walletPk, String name) async {
    await _request("POST", "accounts/${Uri.encodeComponent(walletPk)}/name",
        body: {"name": name});
  }

  // Выдаёт счёту новый код. Нужен, когда прежний разошёлся дальше, чем
  // следовало: уже работающих он не трогает, но прийти по старому нельзя.
  static Future<FamilyAccount> replaceAccountCode(String walletPk) async {
    final dynamic body = await _request(
        "POST", "accounts/${Uri.encodeComponent(walletPk)}/code");
    return FamilyAccount.fromJson(body as Map<String, dynamic>);
  }

  static Future<void> deleteAccount(String walletPk) async {
    await _request("DELETE", "accounts/${Uri.encodeComponent(walletPk)}");
  }

  static Future<AttachmentList> attachments() async {
    final dynamic body = await _request("GET", "attachments");
    return AttachmentList.fromJson(body as Map<String, dynamic>);
  }

  static Future<void> deleteAttachment(String publicKey) async {
    await _request("DELETE", "attachments/${Uri.encodeComponent(publicKey)}");
  }

  // Убирает клиента насовсем вместе с его файлами и сообщениями. Отключение
  // доступа только закрывает вход, это другое действие.
  static Future<void> removeMember(String userId) async {
    await _request("DELETE", "family/members/$userId");
  }

  static Future<void> editComment(String commentId, String body) async {
    await _request("PUT", "comments/$commentId", body: {"body": body});
  }

  static Future<void> deleteComment(String commentId) async {
    await _request("DELETE", "comments/$commentId");
  }

  static Future<void> deleteFile(String name) async {
    await _request("DELETE", "sync/files/${Uri.encodeComponent(name)}");
  }

  static Future<FamilySession> _authenticate(
      String serverUrl, String path, Map<String, dynamic> payload) async {
    final String normalized = normalizeServerUrl(serverUrl);
    final http.Response response = await _send("POST", path,
        body: payload, overrideBaseUrl: normalized, withAuth: false);

    final FamilySession session = FamilySession.fromResponse(
        json.decode(utf8.decode(response.bodyBytes)));
    await _storeSession(session, normalized);
    return session;
  }

  static Future<dynamic> _request(String method, String path,
      {Map<String, dynamic>? body, List<int>? rawBody}) async {
    final http.Response response =
        await _send(method, path, body: body, rawBody: rawBody);
    if (response.bodyBytes.isEmpty) return null;
    return json.decode(utf8.decode(response.bodyBytes));
  }

  static Future<http.Response> _send(
    String method,
    String path, {
    Map<String, dynamic>? body,
    List<int>? rawBody,
    String? overrideBaseUrl,
    bool withAuth = true,
    bool expectJson = true,
    bool afterReenter = false,
  }) async {
    final String base = overrideBaseUrl ?? baseUrl;
    if (base.isEmpty) {
      throw FamilyServerException("Адрес сервера не указан");
    }

    final Uri url = Uri.parse("$base/api/v1/$path");
    final Map<String, String> headers = {};
    if (withAuth) {
      if (token.isEmpty) {
        throw FamilyServerException("Вход не выполнен", statusCode: 401);
      }
      headers["Authorization"] = "Bearer $token";
    }
    if (body != null) headers["Content-Type"] = "application/json";
    if (rawBody != null) headers["Content-Type"] = "application/octet-stream";

    final http.Request request = http.Request(method, url);
    request.headers.addAll(headers);
    if (body != null) request.bodyBytes = utf8.encode(json.encode(body));
    if (rawBody != null) request.bodyBytes = rawBody;

    http.Response response;
    try {
      response = await http.Response.fromStream(await request.send())
          .timeout(_timeout);
    } catch (e) {
      throw FamilyServerException("Сервер недоступен: $e");
    }

    if (response.statusCode >= 400) {
      final FamilyServerException failure = FamilyServerException(
          _errorMessage(response),
          statusCode: response.statusCode);

      if (withAuth && failure.isUnauthorized) {
        // У работника, вошедшего по коду, пароля нет — спрашивать его нечего.
        // Пробуем войти заново сохранённой парой и повторяем запрос один раз:
        // истёкший срок для него не событие, а просто время.
        if (!afterReenter && await _reenterWithDeviceSecret()) {
          return _send(method, path,
              body: body,
              rawBody: rawBody,
              overrideBaseUrl: overrideBaseUrl,
              withAuth: withAuth,
              expectJson: expectJson,
              afterReenter: true);
        }

        // Пары нет или она больше не работает — участника исключили или сменили
        // ему доступ. Дальше каждый запрос всё равно получал бы отказ, поэтому
        // вход сбрасываем сразу: приложение возвращается к своей базе и просит
        // войти заново, вместо того чтобы молча не синхронизироваться неделями.
        await signOut();
        onSessionExpired?.call();
      }
      throw failure;
    }
    return response;
  }

  // Сервер отвечает по-английски, а человек читает на своём языке. Переводим
  // здесь, в единственном месте, где ответ сервера превращается в сообщение:
  // иначе при верном коде приглашения он видел бы «not found» и решал, что всё
  // сломано.
  //
  // Незнакомое сообщение показываем как есть — лучше английская фраза, чем
  // пустое место.
  static String _errorMessage(http.Response response) {
    try {
      final dynamic decoded = json.decode(utf8.decode(response.bodyBytes));
      final String message = decoded?["error"]?.toString() ?? "";
      if (message.isNotEmpty) return translateServerError(message);
    } catch (_) {}
    return "server-error".tr() + " (${response.statusCode})";
  }

  // Пара, которой устройство работника входит заново. Живёт отдельно от сессии:
  // перевход перезаписывает сессию целиком, и лежи пара внутри — она стёрлась
  // бы тем самым перевходом, ради которого её и хранят.
  static Future<void> _storeDeviceSecret(String login, String password) async {
    if (login.isEmpty || password.isEmpty) return;
    appStateSettings["familyServerDeviceLogin"] = login;
    await updateSettings("familyServerDevicePassword", password,
        updateGlobalState: false);
  }

  static Future<void> _forgetDeviceSecret() async {
    appStateSettings["familyServerDeviceLogin"] = "";
    await updateSettings("familyServerDevicePassword", "",
        updateGlobalState: false);
  }

  // Срок токена вышел — входим заново молча.
  //
  // Работник, пришедший по коду, никакого пароля не знает: спрашивать у него
  // нечего. Без этого он на тридцать первый день оказался бы заперт и пошёл бы
  // к руководителю за новым кодом — за тем, что приложение умеет само.
  static Future<bool> _reenterWithDeviceSecret() async {
    final String login =
        (appStateSettings["familyServerDeviceLogin"] ?? "").toString();
    final String password =
        (appStateSettings["familyServerDevicePassword"] ?? "").toString();
    if (login.isEmpty || password.isEmpty) return false;

    try {
      await _authenticate(baseUrl, "auth/login", {
        "login": login,
        "password": password,
      });
      // Перевход перезаписал сессию, а пара нужна и в следующий раз.
      await _storeDeviceSecret(login, password);
      return true;
    } catch (_) {
      // Работника исключили или сменили ему доступ — тогда обычный путь: выход
      // и просьба войти заново.
      return false;
    }
  }

  static Future<void> _storeSession(
      FamilySession? session, String serverUrl) async {
    // Пишем напрямую и сохраняем один раз: обновление глобального состояния на
    // каждом ключе перерисовывало бы приложение по пять раз подряд.
    appStateSettings["familyServerUrl"] = serverUrl;
    appStateSettings["familyServerToken"] = session?.token ?? "";
    appStateSettings["familyServerUserId"] = session?.userId ?? "";
    appStateSettings["familyServerLogin"] = session?.login ?? "";
    appStateSettings["familyServerName"] = session?.name ?? "";
    appStateSettings["familyServerRole"] = session?.role ?? "";
    appStateSettings["familyServerJoinCode"] = session?.joinCode ?? "";
    appStateSettings["familyServerAccountId"] = session?.accountId ?? "";
    appStateSettings["familyServerRecoveryCode"] = session?.recoveryCode ?? "";
    await updateSettings("familyServerFamilyId", session?.familyId ?? "",
        updateGlobalState: true);
  }

  // Приводим то, что ввёл пользователь, к виду https://host:port без хвостового
  // слэша: иначе "example.com/" превратится в путь с двойным слэшем.
  static String normalizeServerUrl(String raw) {
    String value = raw.trim();
    if (value.isEmpty) return "";
    if (!value.startsWith("http://") && !value.startsWith("https://")) {
      value = "https://$value";
    }
    while (value.endsWith("/")) {
      value = value.substring(0, value.length - 1);
    }
    return value;
  }
}
