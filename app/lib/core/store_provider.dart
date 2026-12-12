import 'package:flutter/material.dart';

import 'package:dear_baby/core/data/app_store.dart';

class StoreProvider extends InheritedNotifier<AppStore> {
  const StoreProvider({
    super.key,
    required AppStore store,
    required super.child,
  }) : super(notifier: store);

  static AppStore of(BuildContext context) {
    final provider = context.dependOnInheritedWidgetOfExactType<StoreProvider>();
    assert(provider != null, 'StoreProvider was not found in the widget tree');
    return provider!.notifier!;
  }

  static AppStore read(BuildContext context) {
    final provider = context.getInheritedWidgetOfExactType<StoreProvider>();
    assert(provider != null, 'StoreProvider was not found in the widget tree');
    return provider!.notifier!;
  }

  /// Nullable lookup for low-level widgets that must also render in isolated
  /// widget tests without the app-level provider.
  static AppStore? maybeRead(BuildContext context) {
    return context.getInheritedWidgetOfExactType<StoreProvider>()?.notifier;
  }
}
