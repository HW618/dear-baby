import 'package:dear_baby/app.dart';
import 'package:dear_baby/core/data/app_store.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  testWidgets('demo login lands on the care dashboard', (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();

    await tester.pumpWidget(DearBabyApp(store: store));
    await tester.pump();

    expect(find.text('亲亲宝贝'), findsWidgets);
    expect(find.text('填入演示账号'), findsOneWidget);

    await tester.ensureVisible(find.text('填入演示账号'));
    await tester.tap(find.text('填入演示账号'));
    await tester.pump();
    await tester.ensureVisible(find.widgetWithText(FilledButton, '登录'));
    await tester.tap(find.widgetWithText(FilledButton, '登录'));
    await tester.pump(const Duration(milliseconds: 500));
    await tester.pump(const Duration(milliseconds: 100));

    expect(find.text('宝宝养成'), findsWidgets);
    expect(find.text('我的家'), findsWidgets);

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });
}
