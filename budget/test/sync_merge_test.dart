import 'package:drift/drift.dart' hide isNull, isNotNull;
import 'package:drift/native.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hamyon/database/tables.dart';
import 'package:hamyon/struct/syncClient.dart';

// Слияние записей двух устройств. Это сердце всей затеи: главный и клиент
// пишут расходы каждый у себя, а сходиться они должны в одну базу без потерь.
//
// Раньше проверялся только транспорт — что файлы долетают. Само слияние
// оставалось на веру. Здесь оно проверяется напрямую: база поднимается в
// памяти, и processSyncLogs скармливаются изменения, будто пришедшие с
// чужого устройства.

late FinanceDatabase db;

Transaction operation({
  required String pk,
  required double amount,
  required DateTime modified,
  String name = "",
}) =>
    Transaction(
      transactionPk: pk,
      name: name,
      amount: amount,
      note: "",
      categoryFk: "eda",
      walletFk: "koshelek",
      dateCreated: DateTime(2026, 8, 1),
      dateTimeModified: modified,
      income: false,
      paid: true,
      skipPaid: false,
    );

Future<Transaction?> find(String pk) async => (await (db.select(db.transactions)
      ..where((tbl) => tbl.transactionPk.equals(pk)))
    .get())
    .firstOrNull;

void main() {
  setUp(() async {
    db = FinanceDatabase(NativeDatabase.memory());
    await db.into(db.wallets).insert(WalletsCompanion.insert(
        walletPk: const Value("koshelek"), name: "Кошелёк", order: 0));
    await db.into(db.categories).insert(CategoriesCompanion.insert(
        categoryPk: const Value("eda"), name: "Еда", order: 0));
  });

  tearDown(() async => await db.close());

  test("свежая чужая правка ложится поверх старой местной", () async {
    await db.into(db.transactions).insert(
        operation(pk: "t1", amount: -100, modified: DateTime(2026, 8, 1, 10)));

    await db.processSyncLogs([
      SyncLog(
        updateLogType: UpdateLogType.Transaction,
        pk: "t1",
        transactionDateTime: DateTime(2026, 8, 1, 12),
        itemToUpdate: operation(
            pk: "t1",
            amount: -250,
            modified: DateTime(2026, 8, 1, 12),
            name: "Обед"),
      ),
    ]);

    final Transaction? after = await find("t1");
    expect(after?.amount, -250);
    expect(after?.name, "Обед");
  });

  test("старая чужая правка не затирает свежую местную", () async {
    // Клиент поправил сумму у себя в полдень. Приходит файл главного, где та же
    // запись правилась утром. Утренняя версия старше — трогать её нельзя.
    await db.into(db.transactions).insert(operation(
        pk: "t2",
        amount: -250,
        modified: DateTime(2026, 8, 1, 12),
        name: "Обед"));

    await db.processSyncLogs([
      SyncLog(
        updateLogType: UpdateLogType.Transaction,
        pk: "t2",
        transactionDateTime: DateTime(2026, 8, 1, 10),
        itemToUpdate: operation(
            pk: "t2",
            amount: -100,
            modified: DateTime(2026, 8, 1, 10),
            name: "Завтрак"),
      ),
    ]);

    final Transaction? after = await find("t2");
    expect(after?.amount, -250, reason: "полуденная правка потеряна");
    expect(after?.name, "Обед");
  });

  test("снятое на другом устройстве поле снимается и здесь", () async {
    // Ради этого прежний автор и писал «заменить целиком»: если на другом
    // устройстве у записи убрали подкатегорию, здесь она тоже должна исчезнуть,
    // а не остаться от старой версии.
    await db.into(db.categories).insert(CategoriesCompanion.insert(
        categoryPk: const Value("obed"), name: "Обед", order: 1));
    await db.into(db.transactions).insert(operation(
            pk: "t6", amount: -100, modified: DateTime(2026, 8, 1, 10))
        .copyWith(subCategoryFk: const Value("obed")));
    expect((await find("t6"))?.subCategoryFk, "obed");

    await db.processSyncLogs([
      SyncLog(
        updateLogType: UpdateLogType.Transaction,
        pk: "t6",
        transactionDateTime: DateTime(2026, 8, 1, 12),
        itemToUpdate: operation(
            pk: "t6", amount: -100, modified: DateTime(2026, 8, 1, 12)),
      ),
    ]);

    expect((await find("t6"))?.subCategoryFk, isNull);
  });

  test("новая чужая запись просто добавляется", () async {
    await db.processSyncLogs([
      SyncLog(
        updateLogType: UpdateLogType.Transaction,
        pk: "t3",
        transactionDateTime: DateTime(2026, 8, 1, 12),
        itemToUpdate: operation(
            pk: "t3", amount: -70, modified: DateTime(2026, 8, 1, 12)),
      ),
    ]);

    expect((await find("t3"))?.amount, -70);
  });

  test("удаление доходит до второго устройства", () async {
    await db.into(db.transactions).insert(
        operation(pk: "t4", amount: -100, modified: DateTime(2026, 8, 1, 10)));

    await db.processSyncLogs([
      SyncLog(
        deleteLogType: DeleteLogType.Transaction,
        pk: "t4",
        transactionDateTime: DateTime(2026, 8, 1, 12),
      ),
    ]);

    expect(await find("t4"), isNull);
  });

  test("старое удаление не уносит запись, поправленную позже", () async {
    // Главный удалил запись утром, клиент поправил её в полдень. Правка новее —
    // значит человек этой записью ещё пользуется, и стирать её нельзя.
    await db.into(db.transactions).insert(
        operation(pk: "t5", amount: -100, modified: DateTime(2026, 8, 1, 12)));

    await db.processSyncLogs([
      SyncLog(
        deleteLogType: DeleteLogType.Transaction,
        pk: "t5",
        transactionDateTime: DateTime(2026, 8, 1, 10),
      ),
    ]);

    expect(await find("t5"), isNotNull, reason: "свежая правка стёрта");
  });
}
