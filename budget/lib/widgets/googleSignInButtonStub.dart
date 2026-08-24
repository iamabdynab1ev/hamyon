import 'package:hamyon/struct/googleAuth.dart';
import 'package:google_sign_in/google_sign_in.dart';
import 'package:flutter/material.dart';

// На телефоне вход открывает системное окно выбора учётной записи, поэтому
// кнопка своя. В браузере Google требует рисовать свою — там другой файл.
class GoogleSignInButtonForPlatform extends StatelessWidget {
  const GoogleSignInButtonForPlatform({required this.onIdToken, super.key});

  final Future<void> Function(String idToken) onIdToken;

  @override
  Widget build(BuildContext context) {
    return OutlinedButton.icon(
      icon: const Icon(Icons.account_circle_outlined),
      label: const Text("Google"),
      onPressed: () async {
        final GoogleSignInAccount? account = await googleSignIn.signIn();
        final String? idToken = await googleIdTokenOf(account);
        if (idToken != null) await onIdToken(idToken);
      },
    );
  }
}
