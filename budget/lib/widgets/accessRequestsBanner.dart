import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/material.dart';
import 'package:hamyon/colors.dart';
import 'package:hamyon/struct/familyRequests.dart';
import 'package:hamyon/struct/settings.dart';
import 'package:hamyon/widgets/tappable.dart';
import 'package:hamyon/widgets/textWidgets.dart';

// Кто-то зарегистрировался по коду руководителя и ждёт согласия.
//
// Уведомлений на телефон нет, а до подтверждения человек работать не может —
// он сидит на экране ожидания. Поэтому руководитель узнаёт о нём здесь, при
// открытии приложения, как и о новых сообщениях в обсуждениях.
class AccessRequestsBanner extends StatefulWidget {
  const AccessRequestsBanner({this.onTap, super.key});

  final VoidCallback? onTap;

  @override
  State<AccessRequestsBanner> createState() => _AccessRequestsBannerState();
}

class _AccessRequestsBannerState extends State<AccessRequestsBanner> {
  @override
  void initState() {
    super.initState();
    // Настройки — единственное место, где видно и то и другое, поэтому
    // обновляем обе отметки сразу.
    refreshFamilySignals();
  }

  @override
  Widget build(BuildContext context) {
    return ValueListenableBuilder<int>(
      valueListenable: pendingAccessRequests,
      builder: (context, waiting, child) {
        if (waiting <= 0) return const SizedBox.shrink();

        return Padding(
          padding: const EdgeInsetsDirectional.symmetric(
              horizontal: 13, vertical: 5),
          child: Tappable(
            onTap: widget.onTap ?? () {},
            borderRadius: 15,
            color: Theme.of(context).colorScheme.secondaryContainer,
            child: Padding(
              padding: const EdgeInsetsDirectional.all(13),
              child: Row(
                children: [
                  Icon(
                    appStateSettings["outlinedIcons"]
                        ? Icons.person_add_outlined
                        : Icons.person_add_rounded,
                    color: Theme.of(context).colorScheme.onSecondaryContainer,
                  ),
                  const SizedBox(width: 12),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        TextFont(
                          text: "access-requests-waiting".tr() +
                              " (" +
                              waiting.toString() +
                              ")",
                          fontSize: 15,
                          fontWeight: FontWeight.bold,
                          maxLines: 2,
                        ),
                        const SizedBox(height: 2),
                        TextFont(
                          text: "access-requests-waiting-description".tr(),
                          fontSize: 13,
                          maxLines: 3,
                          textColor: getColor(context, "textLight"),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
            ),
          ),
        );
      },
    );
  }
}
