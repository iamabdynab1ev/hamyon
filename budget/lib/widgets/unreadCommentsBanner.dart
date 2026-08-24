import 'package:hamyon/colors.dart';
import 'package:hamyon/struct/familyServer.dart';
import 'package:hamyon/struct/settings.dart';
import 'package:hamyon/widgets/tappable.dart';
import 'package:hamyon/widgets/textWidgets.dart';
import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/material.dart';

// Новые сообщения в обсуждениях операций. Уведомлений на телефон пока нет,
// поэтому человек узнаёт о вопросе здесь — при открытии приложения.
class UnreadCommentsBanner extends StatefulWidget {
  const UnreadCommentsBanner({this.onTap, super.key});

  final VoidCallback? onTap;

  @override
  State<UnreadCommentsBanner> createState() => _UnreadCommentsBannerState();
}

class _UnreadCommentsBannerState extends State<UnreadCommentsBanner> {
  List<TransactionComment> unread = [];

  @override
  void initState() {
    super.initState();
    load();
  }

  Future<void> load() async {
    if (FamilyServer.isSignedIn == false) return;
    try {
      final List<TransactionComment> loaded =
          await FamilyServer.unreadComments();
      if (mounted) setState(() => unread = loaded);
    } catch (_) {
      // Сервер может быть недоступен — это не повод показывать ошибку на
      // главном экране, сообщения просто подождут.
    }
  }

  @override
  Widget build(BuildContext context) {
    if (unread.isEmpty) return const SizedBox.shrink();

    final TransactionComment latest = unread.first;

    return Padding(
      padding: const EdgeInsetsDirectional.symmetric(horizontal: 13, vertical: 5),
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
                    ? Icons.mark_chat_unread_outlined
                    : Icons.mark_chat_unread_rounded,
                color: Theme.of(context).colorScheme.onSecondaryContainer,
              ),
              const SizedBox(width: 12),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    TextFont(
                      text: "unread-messages".tr() +
                          " (" +
                          unread.length.toString() +
                          ")",
                      fontSize: 15,
                      fontWeight: FontWeight.bold,
                      maxLines: 2,
                    ),
                    const SizedBox(height: 2),
                    TextFont(
                      text: latest.authorName + ": " + latest.body,
                      fontSize: 13,
                      maxLines: 2,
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
  }
}
