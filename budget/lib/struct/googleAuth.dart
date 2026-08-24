import 'package:google_sign_in/google_sign_in.dart';

// Вход через учётную запись Google.
//
// Приложение только получает от Google подписанный токен и отдаёт его своему
// серверу. Кто пришёл, решает сервер: он проверяет подпись, издателя и то, что
// токен выписан именно нашему приложению. Здесь ничему верить нельзя — всё, что
// приходит от Google в браузер, может быть подменено.

final GoogleSignIn googleSignIn = GoogleSignIn(
  scopes: const ["email", "profile"],
);

// Достаёт токен у уже выбранной учётной записи.
Future<String?> googleIdTokenOf(GoogleSignInAccount? account) async {
  if (account == null) return null;
  final GoogleSignInAuthentication authentication = await account.authentication;
  return authentication.idToken;
}

Future<void> googleSignOut() async {
  try {
    await googleSignIn.signOut();
  } catch (_) {
    // Выход из Google не обязан удаться, чтобы выйти из своего сервера.
  }
}
