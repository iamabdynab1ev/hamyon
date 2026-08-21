import 'package:hamyon/struct/familyServer.dart';

// Устройства обмениваются изменениями через свой сервер семьи: каждое
// выкладывает свой файл, остальные его забирают. Остальной код работает через
// эти функции и про устройство хранилища ничего не знает.
//
// Раньше здесь была вторая ветка — Google Drive. Она осталась от прежнего
// владельца проекта: ключи доступа были выписаны на него, поэтому вход в
// Google не мог пройти ни у кого, и ветка никогда не выполнялась.

bool get isUsingFamilyServer => FamilyServer.isSignedIn;

class RemoteBackupFile {
  RemoteBackupFile({
    required this.name,
    required this.id,
    required this.modifiedTime,
    this.sizeBytes = 0,
    this.ownerName = "",
  });

  final String name;

  // Файл адресуется именем. Для остального кода это непрозрачная ссылка.
  final String id;

  final DateTime modifiedTime;
  final int sizeBytes;
  final String ownerName;
}

Future<List<RemoteBackupFile>> listRemoteBackupFiles() async {
  if (isUsingFamilyServer == false) return [];

  final List<FamilySyncFile> files = await FamilyServer.listFiles();
  return [
    for (FamilySyncFile file in files)
      RemoteBackupFile(
        name: file.name,
        id: file.name,
        modifiedTime: file.updatedAt,
        sizeBytes: file.sizeBytes,
        ownerName: file.ownerName,
      )
  ];
}

Future<List<int>> downloadRemoteBackupFile(RemoteBackupFile file) async {
  _requireFamilyServer();
  return await FamilyServer.downloadFile(file.name);
}

Future<void> uploadRemoteBackupFile(String name, List<int> bytes) async {
  _requireFamilyServer();
  await FamilyServer.uploadFile(name, bytes);
}

Future<void> deleteRemoteBackupFile(RemoteBackupFile file) async {
  _requireFamilyServer();
  await FamilyServer.deleteFile(file.name);
}

void _requireFamilyServer() {
  if (isUsingFamilyServer) return;
  // Молчаливый возврат здесь означал бы «копия создана», хотя её нет.
  throw FamilyServerException("Вход на семейный сервер не выполнен",
      statusCode: 401);
}
