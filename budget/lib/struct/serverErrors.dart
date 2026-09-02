import 'package:easy_localization/easy_localization.dart';

// Перевод сообщений об ошибках, приходящих с сервера.
//
// Сервер отвечает по-английски: "not found", "login is required". Приложение
// показывало это как есть, и человек при верном коде приглашения видел
// «not found» — самая частая причина решить, что всё сломано.
//
// Карта ведёт от английской строки к ключу перевода. Прозаический ключ хрупок:
// поменяй сообщение на сервере — и перевод потеряется молча. От этого защищает
// проверка server_errors_test.dart: она читает исходники сервера и падает,
// если появилось сообщение, которого здесь нет.
//
// Незнакомое сообщение показываем как есть: лучше английская фраза, чем пустое
// место или «неизвестная ошибка».
const Map<String, String> _serverErrorKeys = {
  "account is disabled": "srv-account-disabled",
  "account is not active": "srv-account-not-active",
  "comment is empty": "srv-comment-empty",
  "comment is too long": "srv-comment-too-long",
  "current password is wrong": "srv-wrong-current-password",
  "exchange rates are unavailable": "srv-rates-unavailable",
  "family storage limit reached": "srv-storage-full",
  "familyName is too long": "srv-family-name-too-long",
  "file is too large": "srv-file-too-large",
  "file name is too long": "srv-file-name-too-long",
  "forbidden": "srv-forbidden",
  "google sign-in is not configured on this server": "srv-google-off",
  "google sign-in was refused": "srv-google-refused",
  "id is required": "srv-id-required",
  "id is too long": "srv-id-too-long",
  "idToken is required": "srv-idtoken-required",
  "internal error": "srv-internal",
  "invalid file name": "srv-bad-file-name",
  "invalid login or password": "srv-bad-credentials",
  "invalid login or recovery code": "srv-bad-recovery",
  "invalid or expired token": "srv-bad-token",
  "invalid transaction key": "srv-bad-transaction",
  "joinCode is required": "srv-joincode-required",
  "kind must be sync or backup": "srv-bad-kind",
  "login already taken": "srv-login-taken",
  "login and recoveryCode are required": "srv-login-and-recovery-required",
  "memberName is required": "srv-member-name-required",
  "memberName is too long": "srv-member-name-too-long",
  "login is required": "srv-login-required",
  "login is too long": "srv-login-too-long",
  "malformed request body": "srv-bad-request",
  "missing bearer token": "srv-no-token",
  "name is required": "srv-name-required",
  "name is too long": "srv-name-too-long",
  "not found": "srv-not-found",
  "only the owner can approve access": "srv-owner-only-approve",
  "other people have joined you, so you cannot join someone else":
      "srv-has-own-members",
  "only the owner can change account codes": "srv-owner-only-codes",
  "only the owner can close accounts": "srv-owner-only-close",
  "only the owner can delete other devices' files": "srv-owner-only-files",
  "only the owner can manage members": "srv-owner-only-members",
  "only the owner can move people between accounts": "srv-owner-only-move",
  "only the owner can open accounts": "srv-owner-only-open",
  "only the owner can refuse access": "srv-owner-only-reject",
  "only the owner can remove people": "srv-owner-only-remove",
  "only the owner can rename accounts": "srv-owner-only-rename",
  "only the owner can reset passwords": "srv-owner-only-passwords",
  "only the owner can see access requests": "srv-owner-only-requests",
  "password changed, sign in again": "srv-password-changed",
  "password must be at least 8 characters": "srv-password-short",
  "password must be at most 72 bytes": "srv-password-long",
  "this file belongs to another device": "srv-file-another-device",
  "too many attempts, try again later": "srv-too-many",
  "waiting for approval": "srv-waiting-approval",
  "you are already in this family": "srv-already-in-family",
};

String translateServerError(String raw) {
  final String key = _serverErrorKeys[raw.trim()] ?? "";
  if (key.isEmpty) return raw;
  return key.tr();
}

// Известные приложению сообщения. Нужен проверке, которая сверяет их с тем,
// что на самом деле отвечает сервер.
Set<String> get knownServerErrors => _serverErrorKeys.keys.toSet();
