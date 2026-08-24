// Кнопка входа через Google. В браузере её рисует сам Google, на телефоне —
// обычная кнопка, открывающая системный выбор учётной записи.
export 'googleSignInButtonStub.dart'
    if (dart.library.html) 'googleSignInButtonWeb.dart';
