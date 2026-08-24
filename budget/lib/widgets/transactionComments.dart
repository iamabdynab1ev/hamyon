import 'package:hamyon/colors.dart';
import 'package:hamyon/struct/familyServer.dart';
import 'package:hamyon/struct/settings.dart';
import 'package:hamyon/widgets/globalSnackbar.dart';
import 'package:hamyon/widgets/openSnackbar.dart';
import 'package:hamyon/widgets/textInput.dart';
import 'package:hamyon/widgets/textWidgets.dart';
import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/material.dart';

// Обсуждение операции прямо в самой операции: главный спрашивает, что это за
// расход, автор записи отвечает там же. Переписка живёт на сервере, а не в
// файле синхронизации: иначе ответ дошёл бы только к следующему обмену.
class TransactionComments extends StatefulWidget {
  const TransactionComments({required this.transactionPk, super.key});

  final String transactionPk;

  @override
  State<TransactionComments> createState() => _TransactionCommentsState();
}

class _TransactionCommentsState extends State<TransactionComments> {
  List<TransactionComment>? comments;
  final TextEditingController controller = TextEditingController();
  bool isSending = false;
  String? loadError;

  @override
  void initState() {
    super.initState();
    load();
  }

  @override
  void dispose() {
    controller.dispose();
    super.dispose();
  }

  Future<void> load() async {
    try {
      final List<TransactionComment> loaded =
          await FamilyServer.comments(widget.transactionPk);
      if (!mounted) return;
      setState(() {
        comments = loaded;
        loadError = null;
      });
      // Открыл обсуждение — значит прочитал.
      if (loaded.any((comment) => !comment.isRead)) {
        await FamilyServer.markCommentsRead(widget.transactionPk);
      }
    } catch (error) {
      if (mounted) setState(() => loadError = error.toString());
    }
  }

  Future<void> send() async {
    final String body = controller.text.trim();
    if (body.isEmpty || isSending) return;

    setState(() => isSending = true);
    try {
      await FamilyServer.addComment(widget.transactionPk, body);
      controller.clear();
      await load();
    } catch (error) {
      openSnackbar(SnackbarMessage(
        title: "an-error-occured".tr(),
        description: error.toString(),
        icon: Icons.error_outline_rounded,
      ));
    } finally {
      if (mounted) setState(() => isSending = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    // Без входа на сервер обсуждать не с кем: операции живут только здесь.
    if (FamilyServer.isSignedIn == false) return const SizedBox.shrink();

    return Padding(
      padding: const EdgeInsetsDirectional.symmetric(horizontal: 13),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const SizedBox(height: 15),
          TextFont(
            text: "comments".tr(),
            fontSize: 16,
            fontWeight: FontWeight.bold,
          ),
          const SizedBox(height: 8),
          if (loadError != null)
            TextFont(
              text: loadError!,
              fontSize: 14,
              maxLines: 3,
              textColor: getColor(context, "textLight"),
            )
          else if (comments == null)
            const Padding(
              padding: EdgeInsetsDirectional.all(10),
              child: Center(child: CircularProgressIndicator()),
            )
          else if (comments!.isEmpty)
            TextFont(
              text: "no-comments-yet".tr(),
              fontSize: 14,
              textColor: getColor(context, "textLight"),
            )
          else
            for (TransactionComment comment in comments!)
              CommentBubble(comment: comment),
          const SizedBox(height: 10),
          Row(
            children: [
              Expanded(
                child: TextInput(
                  controller: controller,
                  labelText: "write-a-comment".tr(),
                  onSubmitted: (_) => send(),
                ),
              ),
              const SizedBox(width: 8),
              IconButton(
                icon: isSending
                    ? const SizedBox(
                        width: 20,
                        height: 20,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      )
                    : const Icon(Icons.send_rounded),
                tooltip: "send".tr(),
                onPressed: isSending ? null : send,
              ),
            ],
          ),
          const SizedBox(height: 10),
        ],
      ),
    );
  }
}

class CommentBubble extends StatelessWidget {
  const CommentBubble({required this.comment, super.key});

  final TransactionComment comment;

  @override
  Widget build(BuildContext context) {
    // Свои сообщения справа, чужие слева — как в любой переписке.
    final bool mine = comment.isMine;

    return Padding(
      padding: const EdgeInsetsDirectional.only(bottom: 8),
      child: Align(
        alignment: mine ? Alignment.centerRight : Alignment.centerLeft,
        child: Container(
          constraints: const BoxConstraints(maxWidth: 420),
          padding: const EdgeInsetsDirectional.symmetric(
              horizontal: 13, vertical: 10),
          decoration: BoxDecoration(
            color: mine
                ? Theme.of(context).colorScheme.secondaryContainer
                : getColor(context, "lightDarkAccentHeavyLight"),
            borderRadius: BorderRadiusDirectional.circular(15),
          ),
          child: Column(
            crossAxisAlignment:
                mine ? CrossAxisAlignment.end : CrossAxisAlignment.start,
            children: [
              TextFont(
                text: comment.authorName,
                fontSize: 13,
                fontWeight: FontWeight.bold,
                textColor: getColor(context, "textLight"),
              ),
              const SizedBox(height: 2),
              TextFont(
                text: comment.body,
                fontSize: 15,
                maxLines: 20,
              ),
              const SizedBox(height: 2),
              TextFont(
                text: DateFormat.yMd(context.locale.toString())
                        .add_Hm()
                        .format(comment.createdAt),
                fontSize: 11,
                textColor: getColor(context, "textLight"),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
