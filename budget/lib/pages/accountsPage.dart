import 'package:hamyon/pages/familyServerPage.dart';
import 'package:hamyon/struct/familyServer.dart';
import 'package:hamyon/struct/settings.dart';
import 'package:hamyon/widgets/framework/pageFramework.dart';
import 'package:hamyon/widgets/openBottomSheet.dart';
import 'package:hamyon/widgets/outlinedButtonStacked.dart';
import 'package:hamyon/widgets/settingsContainers.dart';
import 'package:easy_localization/easy_localization.dart';
import 'package:hamyon/colors.dart';
import 'package:hamyon/widgets/textWidgets.dart';
import 'package:flutter/material.dart';

// Раздел «учётная запись». Раньше это был вход в Google, через который шли
// копии в Drive. Ключи доступа были выписаны на прежнего владельца проекта,
// поэтому вход не проходил ни у кого, и весь раздел никуда не вёл.
//
// Теперь здесь семейный сервер: он же хранит копии и раздаёт изменения между
// устройствами. Всё управление входом и участниками живёт в FamilyServerPage,
// сюда вынесен только короткий обзор.

class AccountsPage extends StatefulWidget {
  const AccountsPage({Key? key}) : super(key: key);

  @override
  State<AccountsPage> createState() => AccountsPageState();
}

class AccountsPageState extends State<AccountsPage> {
  void refreshState() {
    setState(() {});
  }

  Future<void> openFamilyServer() async {
    await openBottomSheet(context, const FamilyServerPage());
    refreshState();
  }

  @override
  Widget build(BuildContext context) {
    return PageFramework(
      title: "family-server".tr(),
      listWidgets: [
        const SizedBox(height: 10),
        if (FamilyServer.isSignedIn)
          SettingsContainer(
            title: FamilyServer.currentUserName,
            description: FamilyServer.currentUserLogin +
                " · " +
                (FamilyServer.isOwner ? "role-owner".tr() : "role-member".tr()),
            icon: appStateSettings["outlinedIcons"]
                ? Icons.person_outlined
                : Icons.person_rounded,
            onTap: openFamilyServer,
          )
        else ...[
          Padding(
            padding: const EdgeInsetsDirectional.symmetric(
                horizontal: 20, vertical: 10),
            child: Column(
              children: [
                TextFont(
                  text: "not-signed-in".tr(),
                  fontSize: 20,
                  fontWeight: FontWeight.bold,
                  textAlign: TextAlign.center,
                  maxLines: 2,
                ),
                const SizedBox(height: 6),
                TextFont(
                  text: "family-server-description".tr(),
                  fontSize: 14,
                  textAlign: TextAlign.center,
                  maxLines: 5,
                  textColor: getColor(context, "textLight"),
                ),
              ],
            ),
          ),
          SettingsContainerOutlined(
            title: "sign-in-or-register".tr(),
            icon: appStateSettings["outlinedIcons"]
                ? Icons.person_add_outlined
                : Icons.person_add_rounded,
            isExpanded: false,
            onTap: openFamilyServer,
          ),
        ],
        if (FamilyServer.isSignedIn)
          SettingsContainer(
            title: "server".tr(),
            description: FamilyServer.baseUrl,
            icon: appStateSettings["outlinedIcons"]
                ? Icons.dns_outlined
                : Icons.dns_rounded,
            onTap: openFamilyServer,
          ),
      ],
    );
  }
}

class SyncCloudBackupButton extends StatelessWidget {
  const SyncCloudBackupButton({super.key, required this.onTap});
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return OutlinedButtonStacked(
      text: "sync".tr(),
      iconData: appStateSettings["outlinedIcons"]
          ? Icons.cloud_sync_outlined
          : Icons.cloud_sync_rounded,
      onTap: onTap,
    );
  }
}

class BackupsCloudBackupButton extends StatelessWidget {
  const BackupsCloudBackupButton({super.key, required this.onTap});

  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return OutlinedButtonStacked(
      text: "backups".tr(),
      iconData: appStateSettings["outlinedIcons"]
          ? Icons.folder_outlined
          : Icons.folder_rounded,
      onTap: onTap,
    );
  }
}
