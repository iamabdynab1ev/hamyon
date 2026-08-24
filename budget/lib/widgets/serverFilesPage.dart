import 'package:hamyon/colors.dart';
import 'package:hamyon/functions.dart';
import 'package:hamyon/struct/familyServer.dart';
import 'package:hamyon/struct/settings.dart';
import 'package:hamyon/widgets/framework/pageFramework.dart';
import 'package:hamyon/widgets/globalSnackbar.dart';
import 'package:hamyon/widgets/openPopup.dart';
import 'package:hamyon/widgets/openSnackbar.dart';
import 'package:hamyon/widgets/settingsContainers.dart';
import 'package:hamyon/widgets/textWidgets.dart';
import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/material.dart';

// Файлы, прикреплённые к операциям, лежат на сервере и раньше не удалялись
// никогда: место копилось, даже когда саму операцию давно стёрли. Здесь их
// видно и можно убрать.
class ServerFilesPage extends StatefulWidget {
  const ServerFilesPage({super.key});

  @override
  State<ServerFilesPage> createState() => _ServerFilesPageState();
}

class _ServerFilesPageState extends State<ServerFilesPage> {
  AttachmentList? files;
  String? loadError;
  bool isBusy = false;

  @override
  void initState() {
    super.initState();
    load();
  }

  Future<void> load() async {
    try {
      final AttachmentList loaded = await FamilyServer.attachments();
      if (mounted) setState(() {
        files = loaded;
        loadError = null;
      });
    } catch (error) {
      if (mounted) setState(() => loadError = error.toString());
    }
  }

  Future<void> remove(StoredAttachment file) async {
    // Ссылка на файл лежит в заметке операции и после удаления перестанет
    // открываться — об этом надо предупредить до, а не после.
    final dynamic confirmed = await openPopup(
      context,
      icon: appStateSettings["outlinedIcons"]
          ? Icons.delete_outlined
          : Icons.delete_rounded,
      title: file.name,
      description: "delete-attachment-warning".tr(),
      onSubmitLabel: "delete".tr(),
      onSubmit: () => popRoute(context, true),
      onCancelLabel: "cancel".tr(),
      onCancel: () => popRoute(context, false),
    );
    if (confirmed != true) return;

    setState(() => isBusy = true);
    try {
      await FamilyServer.deleteAttachment(file.publicKey);
      await load();
    } catch (error) {
      openSnackbar(SnackbarMessage(
        title: "an-error-occured".tr(),
        description: error.toString(),
        icon: Icons.error_outline_rounded,
      ));
    } finally {
      if (mounted) setState(() => isBusy = false);
    }
  }

  String humanSize(int bytes) {
    if (bytes >= 1 << 20) {
      return (bytes / (1 << 20)).toStringAsFixed(1) + " МБ";
    }
    if (bytes >= 1 << 10) {
      return (bytes / (1 << 10)).toStringAsFixed(0) + " КБ";
    }
    return bytes.toString() + " Б";
  }

  @override
  Widget build(BuildContext context) {
    return PageFramework(
      title: "attachments-on-server".tr(),
      listWidgets: [
        if (loadError != null)
          Padding(
            padding: const EdgeInsetsDirectional.all(20),
            child: TextFont(
              text: loadError!,
              fontSize: 14,
              maxLines: 4,
              textColor: getColor(context, "textLight"),
            ),
          )
        else if (files == null)
          const Padding(
            padding: EdgeInsetsDirectional.all(30),
            child: Center(child: CircularProgressIndicator()),
          )
        else ...[
          SettingsContainer(
            title: "space-used".tr(),
            description: humanSize(files!.usedBytes),
            icon: appStateSettings["outlinedIcons"]
                ? Icons.storage_outlined
                : Icons.storage_rounded,
          ),
          if (files!.items.isEmpty)
            Padding(
              padding: const EdgeInsetsDirectional.all(20),
              child: TextFont(
                text: "no-attachments".tr(),
                fontSize: 14,
                textColor: getColor(context, "textLight"),
              ),
            )
          else
            for (StoredAttachment file in files!.items)
              SettingsContainer(
                title: file.name,
                description: humanSize(file.sizeBytes) +
                    " · " +
                    DateFormat.yMd(context.locale.toString())
                        .format(file.createdAt),
                icon: appStateSettings["outlinedIcons"]
                    ? Icons.attach_file_outlined
                    : Icons.attach_file_rounded,
                afterWidget: IconButton(
                  icon: Icon(appStateSettings["outlinedIcons"]
                      ? Icons.delete_outlined
                      : Icons.delete_rounded),
                  onPressed: isBusy ? null : () => remove(file),
                ),
              ),
        ],
      ],
    );
  }
}
