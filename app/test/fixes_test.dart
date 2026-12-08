import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/widgets/time_quick_picker.dart';
import 'package:dear_baby/features/care/daily_sheet.dart';
import 'package:dear_baby/features/care/feeding_sheet.dart';
import 'package:dear_baby/features/home/home_page.dart';
import 'package:dear_baby/features/vaccine/vaccine_page.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  test('AppStore helpers: formula brand, breast side, wake time, RBAC',
      () async {
    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();

    expect(store.lastFormulaBrand, '爱他美 1 段');
    expect(store.recommendedBreastSide, 1);

    await store.addRecord(
      CareRecord(
        id: 'breast-1',
        type: CareType.feeding,
        at: DateTime.now(),
        recorder: '妈妈',
        feedingMethod: FeedingMethod.breast,
        leftSeconds: 300,
        rightSeconds: 0,
      ),
      endedBreastSide: 1,
    );
    expect(store.recommendedBreastSide, 2);

    await store.loginAs(memberName: '爸爸', role: '记录者');
    final momRecord = store.activeRecords.firstWhere((r) => r.recorder == '妈妈');
    expect(store.canModifyRecord(momRecord), isFalse);
    final dadRecord = store.activeRecords.firstWhere((r) => r.recorder == '爸爸');
    expect(store.canModifyRecord(dadRecord), isTrue);

    await store.loginAs(memberName: '姥爷', role: '只读');
    expect(store.canRecord, isFalse);
    expect(store.canModifyRecord(dadRecord), isFalse);

    final past = dateOnly(DateTime.now()).subtract(const Duration(days: 2));
    final anchored = initialTimeForSelectedDate(past);
    expect(isSameDate(anchored, past), isTrue);

    store.dispose();
  });

  testWidgets('HomePage live cards open dedicated Last Feed / Last Sleep drawers',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();
    await store.loginAs(memberName: '妈妈', role: '管理员');

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: const HomePage(),
        ),
      ),
    );
    await tester.pump();

    // Tap active sleep card -> must open "上次睡眠" drawer (completed sleep),
    // NOT the active in-progress sleep!
    await tester.tap(find.text('正在睡觉'));
    await tester.pumpAndSettle();
    expect(find.text('上次睡眠'), findsOneWidget);
    expect(find.text('最近一次已完成的睡眠'), findsOneWidget);

    await tester.tap(find.byIcon(Icons.close_rounded).last);
    await tester.pumpAndSettle();

    // Tap last feed card -> opens "上次喂奶" drawer.
    await tester.tap(find.text('距上次喂奶'));
    await tester.pumpAndSettle();
    expect(find.text('上次喂奶'), findsOneWidget);
    expect(find.text('最近一次喂养的完整信息'), findsOneWidget);

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets('FeedingSheet shows aligned bottle ticks, formula brand & 推荐先喂',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();
    await store.loginAs(memberName: '妈妈', role: '管理员');

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: const Scaffold(
            body: FeedingSheet(initialMethod: FeedingMethod.formula),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('240ml'), findsOneWidget);
    expect(find.text('180ml'), findsOneWidget);
    expect(find.text('120ml'), findsWidgets);
    expect(find.text('60ml'), findsOneWidget);
    expect(find.text('最近三次'), findsOneWidget);

    await tester.tap(find.text('亲喂'));
    await tester.pumpAndSettle();
    expect(find.text('推荐先喂'), findsOneWidget);

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets('DailySheet skin custom inline input & fallback works',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();
    await store.loginAs(memberName: '妈妈', role: '管理员');

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: const Scaffold(
            body: DailySheet(initialType: CareType.skin),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    await tester.tap(find.text('＋自定义'));
    await tester.pumpAndSettle();

    await tester.enterText(
      find.widgetWithText(TextField, '输入皮肤状况，最多 20 字（如：下巴口水疹）'),
      '下巴口水疹',
    );
    await tester.tap(find.widgetWithText(FilledButton, '保存'));
    await tester.pumpAndSettle();

    expect(find.text('下巴口水疹'), findsOneWidget);

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets('VaccineDetailSheet saves reaction text on completion',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();
    await store.loginAs(memberName: '妈妈', role: '管理员');

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: const Scaffold(
            body: VaccineDetailSheet(vaccineId: 'v3'),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    await tester.tap(find.widgetWithText(FilledButton, '登记接种'));
    await tester.pumpAndSettle();

    await tester.enterText(
      find.widgetWithText(TextField, '例如：局部轻微红肿，无发热'),
      '轻微红肿无发热',
    );
    await tester.tap(find.widgetWithText(FilledButton, '保存接种记录'));
    await tester.pumpAndSettle();

    final updated = store.vaccines.firstWhere((v) => v.id == 'v3');
    expect(updated.status, VaccineStatus.done);
    expect(updated.note, contains('轻微红肿无发热'));

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });
}
