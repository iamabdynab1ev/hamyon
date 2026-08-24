import 'dart:async';

import 'package:hamyon/struct/googleAuth.dart';
import 'package:google_sign_in/google_sign_in.dart';
import 'package:google_sign_in_web/web_only.dart' as web;
import 'package:flutter/material.dart';

// В браузере Google требует, чтобы кнопку рисовал он сам: своя кнопка,
// открывающая вход, там не поддерживается. Выбранная учётная запись приходит
// не из нажатия, а отдельным событием, поэтому мы на него подписываемся.
class GoogleSignInButtonForPlatform extends StatefulWidget {
  const GoogleSignInButtonForPlatform({required this.onIdToken, super.key});

  final Future<void> Function(String idToken) onIdToken;

  @override
  State<GoogleSignInButtonForPlatform> createState() =>
      _GoogleSignInButtonForPlatformState();
}

class _GoogleSignInButtonForPlatformState
    extends State<GoogleSignInButtonForPlatform> {
  StreamSubscription<GoogleSignInAccount?>? subscription;

  @override
  void initState() {
    super.initState();
    subscription = googleSignIn.onCurrentUserChanged.listen((account) async {
      final String? idToken = await googleIdTokenOf(account);
      if (idToken != null && mounted) await widget.onIdToken(idToken);
    });
  }

  @override
  void dispose() {
    subscription?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return web.renderButton();
  }
}
