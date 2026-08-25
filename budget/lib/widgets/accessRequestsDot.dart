import 'package:flutter/material.dart';
import 'package:hamyon/struct/familyRequests.dart';

// Красная точка на разделе, через который руководитель открывает доступ.
//
// Без неё о пришедшем по коду узнать неоткуда: уведомлений нет, а сам он ждёт
// на экране подтверждения и работать не может.
class AccessRequestsDot extends StatelessWidget {
  const AccessRequestsDot({this.size = 10, super.key});

  final double size;

  @override
  Widget build(BuildContext context) {
    return ValueListenableBuilder<int>(
      valueListenable: pendingAccessRequests,
      builder: (context, waiting, child) {
        if (waiting <= 0) return const SizedBox.shrink();

        return Container(
          width: size,
          height: size,
          decoration: BoxDecoration(
            color: Theme.of(context).colorScheme.error,
            shape: BoxShape.circle,
          ),
        );
      },
    );
  }
}
