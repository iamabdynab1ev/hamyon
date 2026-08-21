import 'package:hamyon/widgets/globalSnackbar.dart';
import 'package:hamyon/widgets/navigationFramework.dart';

openSnackbar(SnackbarMessage message, {bool postIfQueue = true}) {
  // Пока интерфейс не поднялся, показывать сообщение негде. Раньше здесь стоял
  // восклицательный знак, и фоновая задача, успевшая до первого кадра, роняла
  // приложение на запуске.
  snackbarKey.currentState?.post(message, postIfQueue: postIfQueue);
  // ScaffoldMessenger.of(context).showSnackBar(
  //   SnackBar(
  //       behavior: SnackBarBehavior.floating,
  //       margin: EdgeInsetsDirectional.only(bottom: 14, start: 20, end: 90),
  //       padding: EdgeInsetsDirectional.symmetric(horizontal: 15, vertical: 12),
  //       shape: RoundedRectangleBorder(
  //         borderRadius: BorderRadiusDirectional.circular(15),
  //       ),
  //       elevation: 5,
  //       content: TextFont(
  //         text: text,
  //         fontSize: 14,
  //         maxLines: 3,
  //         textColor: isErrorColor == true
  //             ? dynamicPastel(context, Theme.of(context).colorScheme.error,
  //                 amountLight: 0.5)
  //             : (textColor == null
  //                 ? getColor(context, "black")
  //                 : textColor),
  //       ),
  //       backgroundColor: backgroundColor == null
  //           ? getColor(context, "lightDarkAccent")Heavy
  //           : backgroundColor),
  // );
  return;
}
