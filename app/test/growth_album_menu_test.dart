import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/features/growth/growth_center_page.dart';

void main() {
  testWidgets('album FAB opens the anchored three-option add menu',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    addTearDown(store.dispose);
    await store.load();
    await store.loginAs(memberName: '妈妈', role: '管理员');

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: const GrowthCenterPage(),
        ),
      ),
    );
    await tester.pumpAndSettle();

    await tester.tap(find.text('相册'));
    await tester.pumpAndSettle();

    await tester.tap(find.byType(FloatingActionButton));
    await tester.pumpAndSettle();

    expect(find.text('拍照'), findsOneWidget);
    expect(find.text('拍视频'), findsOneWidget);
    expect(find.text('从相册上传'), findsOneWidget);
  });
}
