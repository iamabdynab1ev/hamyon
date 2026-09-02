import 'package:hamyon/database/tables.dart';
import 'package:hamyon/struct/familyServer.dart';

// Счета бизнесов и подсчета внутри них.
//
// Руководитель открывает счёт на каждое своё дело, и у счёта появляется код
// приглашения: работник вводит его при регистрации и оказывается закреплён за
// этим делом. Внутри своего дела работник заводит подсчета сам — касса, карта,
// поставщик, — и все они складываются в его счёт.
//
// Кто что заводит, решается само, без лишнего вопроса на экране: у
// руководителя новый счёт — это новое дело, у работника — подсчёт внутри его
// единственного дела. Промахнуться негде.

// ForeignAccountException — попытка тронуть чужое дело. Отдельный тип, а не
// строка: экранам надо показать понятное объяснение, а не текст ошибки.
class ForeignAccountException implements Exception {
  @override
  String toString() => "foreign-account-write";
}

// Сюда приложение подставляет показ сообщения о том, что счёт чужой.
//
// Записать операцию можно из полусотни мест — список, свайп, быстрый ввод,
// шаблон, повтор запланированной, — и ловить отказ в каждом значило бы однажды
// забыть, а человек увидел бы, что кнопка просто не сработала. Поэтому о
// причине сообщает сама проверка, а показывает её тот, кто умеет: этот файл
// про счета, а не про экраны, и в тестах никакого экрана нет.
//
// Ровно так же устроено сообщение о сброшенном входе в FamilyServer.
void Function()? onForeignAccountWrite;

// refuseForeignAccount отказывает и объясняет, почему.
Never refuseForeignAccount() {
  onForeignAccountWrite?.call();
  throw ForeignAccountException();
}

// mainWalletPkForNewWallet — внутри какого счёта окажется новый счёт.
// Пусто у руководителя: он открывает дела, а не подсчета.
String? mainWalletPkForNewWallet() {
  if (!FamilyServer.isBoundToAccount) return null;
  return FamilyServer.currentAccountId;
}

// isMainAccount — это дело целиком, а не подсчёт внутри него.
bool isMainAccount(TransactionWallet wallet) =>
    (wallet.mainWalletPk ?? "").isEmpty;

// accountPkOf — к какому делу относится счёт. Для подсчёта это его главный
// счёт, для главного — он сам.
String accountPkOf(TransactionWallet wallet) =>
    isMainAccount(wallet) ? wallet.walletPk : wallet.mainWalletPk!;

// visibleWallets отбирает счета, с которыми человеку положено работать.
// Работник видит своё дело и подсчета внутри него; руководитель — всё.
//
// Это разделение для удобства, а не для тайны: записи всей семьи всё равно
// приезжают на устройство при обмене. Оно избавляет работника от чужих дел на
// экране и от возможности записать расход не туда.
List<TransactionWallet> visibleWallets(List<TransactionWallet> all) {
  if (!FamilyServer.isBoundToAccount) return all;

  final String account = FamilyServer.currentAccountId;
  return [
    for (final TransactionWallet wallet in all)
      if (accountPkOf(wallet) == account) wallet
  ];
}

// canWriteToWallet — можно ли этому человеку заводить записи на этом счёте.
// Проверяется при сохранении, а не только на экране: попасть в чужое дело
// можно и мимо списка счетов — быстрым вводом, повтором прошлой операции,
// шаблоном.
bool canWriteToWallet(TransactionWallet? wallet) {
  if (wallet == null) return true;
  if (!FamilyServer.isBoundToAccount) return true;
  return accountPkOf(wallet) == FamilyServer.currentAccountId;
}

// Список дел, взятый с сервера, и когда он взят.
//
// Карточка счёта спрашивает его при каждом открытии, чтобы показать код
// приглашения. Без запоминания открытие каждого счёта уходило в сеть, и на
// медленной связи страница появлялась рывками. Список меняется редко —
// руководитель заводит дело раз в несколько месяцев, — поэтому короткой памяти
// достаточно.
List<FamilyAccount>? _cachedAccounts;
DateTime? _cachedAt;

const Duration _accountsFreshFor = Duration(minutes: 5);

// accountsCached отдаёт запомненный список, а сходит на сервер, только если
// запомненное устарело. force заставляет спросить заново — нужен там, где
// список только что изменили: завели дело, сменили код.
Future<List<FamilyAccount>> accountsCached({bool force = false}) async {
  final DateTime? taken = _cachedAt;
  if (!force &&
      _cachedAccounts != null &&
      taken != null &&
      DateTime.now().difference(taken) < _accountsFreshFor) {
    return _cachedAccounts!;
  }

  final List<FamilyAccount> fresh = await FamilyServer.accounts();
  _cachedAccounts = fresh;
  _cachedAt = DateTime.now();
  return fresh;
}

// forgetAccounts сбрасывает запомненное. Зовётся там, где список заведомо
// изменился, и при выходе: чужие дела в памяти следующему вошедшему не нужны.
void forgetAccounts() {
  _cachedAccounts = null;
  _cachedAt = null;
}

// registerAccountOnServer заводит дело на сервере и возвращает его код
// приглашения. Повторный вызов второй счёт не заводит и отдаёт прежний код,
// поэтому звать её можно смело: и сразу после создания счёта, и потом, когда
// связь наконец появилась.
//
// memberName — имя и фамилия того, кто будет вести это дело. Без имени дела на
// сервере не заводим: код существует, только когда есть человек, которому его
// диктуют. Свой счёт руководителя — тоже счёт, и звать в него некого.
//
// Ошибку не глотаем молча, но и счёт из-за неё не теряем: он уже заведён в
// приложении, а код возьмётся при следующем заходе.
Future<String> registerAccountOnServer(
    TransactionWallet wallet, String memberName) async {
  if (!FamilyServer.isSignedIn || !FamilyServer.isOwner) return "";
  if (!isMainAccount(wallet)) return "";

  final String worker = memberName.trim();
  if (worker.isEmpty) return "";

  final FamilyAccount account =
      await FamilyServer.createAccount(wallet.walletPk, wallet.name, worker);
  forgetAccounts();
  return account.joinCode;
}

// syncAccountNameToServer держит название дела на сервере в согласии с
// приложением: работник видит имя своего дела ещё до того, как к нему приедут
// файлы обмена.
Future<void> syncAccountNameToServer(TransactionWallet wallet) async {
  if (!FamilyServer.isSignedIn || !FamilyServer.isOwner) return;
  if (!isMainAccount(wallet)) return;
  await FamilyServer.renameAccount(wallet.walletPk, wallet.name);
  forgetAccounts();
}

// closeAccountOnServer убирает дело с сервера, когда счёт удаляют в приложении.
// Работники остаются в семье, но без дела: выгонять человека из-за закрытого
// бизнеса нельзя, руководитель может дать ему другое.
Future<void> closeAccountOnServer(TransactionWallet wallet) async {
  if (!FamilyServer.isSignedIn || !FamilyServer.isOwner) return;
  if (!isMainAccount(wallet)) return;

  try {
    await FamilyServer.deleteAccount(wallet.walletPk);
    forgetAccounts();
  } on FamilyServerException catch (error) {
    // Дела на сервере может и не быть: счёт завели до появления счетов
    // бизнесов, или связи не было в момент создания. Удалять нечего, и это не
    // повод не дать закрыть счёт в приложении.
    //
    // Всё остальное пробрасываем: если дверь закрыть не удалось, человек
    // должен об этом узнать, а не обнаружить через полгода, что по коду
    // закрытого бизнеса всё ещё приходят.
    if (error.statusCode != 404) rethrow;
  }
}

// walletsOfAccount — дело целиком: главный счёт и все подсчета внутри.
// Нужен отчётам: остаток дела складывается из всех его счетов.
List<TransactionWallet> walletsOfAccount(
    List<TransactionWallet> all, String accountPk) {
  return [
    for (final TransactionWallet wallet in all)
      if (accountPkOf(wallet) == accountPk) wallet
  ];
}
