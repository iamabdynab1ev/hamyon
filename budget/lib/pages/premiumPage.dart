import 'package:flutter/material.dart';

// Платных возможностей в проекте нет: всё доступно всем. От прежнего владельца
// здесь оставалась страница подписки на полторы тысячи строк со ссылками на
// его товары в магазинах — она была недостижима, потому что все окна о покупке
// и так отвечали «можно».
//
// Заглушки оставлены, чтобы места вызова не переписывать: они спрашивают
// «можно ли», и ответ всегда «да».

bool hidePremiumPopup() => true;

Future<bool> premiumPopupPushRoute(BuildContext context) async => true;

Future<bool> premiumPopupBudgets(BuildContext context) async => true;

Future<bool> premiumPopupObjectives(BuildContext context,
        {bool isDifferenceOnlyLoan = false, dynamic objectiveType}) async =>
    true;

Future<bool> premiumPopupPastBudgets(BuildContext context,
        {bool dismissIfNotPremium = false}) async =>
    true;

Future<bool> premiumPopupAddTransaction(BuildContext context) async => true;

bool premiumPopupEnabled() => false;

// Экран покупок исчез, но ключ на него держит навигация — пустая заглушка
// проще, чем разбирать всю систему переходов.
class ProductsState extends State<Products> {
  void refreshState() {}

  @override
  Widget build(BuildContext context) => const SizedBox.shrink();
}

class Products extends StatefulWidget {
  const Products({super.key});

  @override
  State<Products> createState() => ProductsState();
}

// Ниже — то, чем прежде закрывали платные возможности. Всё доступно, поэтому
// замки ничего не закрывают, а баннер о подписке ничего не показывает.

class PremiumBanner extends StatelessWidget {
  const PremiumBanner({this.onTap, super.key});

  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) => const SizedBox.shrink();
}

// Раньше затемняла и запирала недоступное. Теперь просто показывает содержимое.
class FadeOutAndLockFeature extends StatelessWidget {
  const FadeOutAndLockFeature({
    required this.child,
    this.actionAfter,
    this.lock = false,
    this.showLock = false,
    this.hasInitiallyDismissed = false,
    super.key,
  });

  final Widget child;
  final VoidCallback? actionAfter;
  final bool lock;
  final bool showLock;
  final bool hasInitiallyDismissed;

  @override
  Widget build(BuildContext context) => child;
}

class LockedFeature extends StatelessWidget {
  const LockedFeature({required this.child, this.actionAfter, super.key});

  final Widget child;
  final VoidCallback? actionAfter;

  @override
  Widget build(BuildContext context) => child;
}

Future<void> initializeStoreAndPurchases(
        {BuildContext? context, bool popRouteWithPurchase = false}) async {}
