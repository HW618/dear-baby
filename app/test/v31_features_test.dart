import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/units.dart';
import 'package:dear_baby/features/auth/login_page.dart';
import 'package:dear_baby/features/care/growth_chart.dart';
import 'package:dear_baby/features/home/home_page.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  test('GrowthWeightUnit converts kg <-> jin accurately', () {
    expect(kgToJin(5.92), closeTo(11.84, 0.001));
    expect(jinToKg(11.84), closeTo(5.92, 0.001));
    expect(formatGrowthWeight(5.92, GrowthWeightUnit.kg), '5.92kg');
    expect(formatGrowthWeight(5.92, GrowthWeightUnit.jin), '11.84斤');
  });

  test('AppStore checkFamilyCode validates format, reserved words, and conflicts',
      () async {
    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();

    final bad = await store.checkFamilyCode('______');
    expect(bad.available, isFalse);
    expect(bad.reason, 'INVALID_FORMAT');

    final reserved = await store.checkFamilyCode('admin');
    expect(reserved.available, isFalse);

    final reserved2 = await store.checkFamilyCode('dearbaby');
    expect(reserved2.available, isFalse);
    expect(reserved2.reason, 'RESERVED');
    expect(reserved2.suggestions.length, 3);

    final conflict = await store.checkFamilyCode('628413');
    expect(conflict.available, isFalse);
    expect(conflict.reason, 'CONFLICT');
    expect(conflict.suggestions.length, 3);

    final ok = await store.checkFamilyCode('Chengzi_2026');
    expect(ok.available, isTrue);
    expect(ok.normalizedCode, 'chengzi_2026');

    store.dispose();
  });

  testWidgets(
      'HomePage conditional notification stack dismisses items one by one and supports 7-day mute',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();
    await store.loginAs(memberName: '妈妈', role: '管理员');

    // Add a first-try food observation so the stack has both vaccines and food.
    await store.addRecord(
      CareRecord(
        id: 'food-obs-1',
        type: CareType.feeding,
        at: DateTime.now().subtract(const Duration(minutes: 10)),
        recorder: '妈妈',
        feedingMethod: FeedingMethod.solids,
        foodName: '米糊',
        firstTry: true,
      ),
    );

    final initialCount = store.activeHomeReminders.length;
    expect(initialCount, greaterThanOrEqualTo(2));

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: const HomePage(),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('还有 ${initialCount - 1} 条'), findsOneWidget);

    // Dismiss top item via "本次关闭" -> advances to next item instead of hiding all.
    await tester.tap(find.byIcon(Icons.close_rounded).first);
    await tester.pumpAndSettle();
    await tester.tap(find.text('本次关闭'));
    await tester.pumpAndSettle();

    expect(store.activeHomeReminders.length, initialCount - 1);
    if (initialCount - 1 > 1) {
      expect(find.text('还有 ${initialCount - 2} 条'), findsOneWidget);
    }

    // Mute for 7 days -> hides entire stack.
    await tester.tap(find.byIcon(Icons.close_rounded).first);
    await tester.pumpAndSettle();
    await tester.tap(find.text('7 天内不再提醒'));
    await tester.pumpAndSettle();

    expect(store.activeHomeReminders, isEmpty);
    expect(find.textContaining('还有 '), findsNothing);

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets(
      'GrowthSheet toggles kg/jin locally, saves measurement to unified timeline, and opens GrowthCurvePage',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();
    await store.loginAs(memberName: '妈妈', role: '管理员');

    final beforeCount = store.activeGrowthMeasurements.length;

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: const HomePage(),
        ),
      ),
    );
    await tester.pumpAndSettle();

    // V1.2.1: 成长 moved into the health entry panel.
    await tester.drag(find.byType(ListView).last, const Offset(-200, 0));
    await tester.pumpAndSettle();
    expect(find.text('健康'), findsOneWidget);

    await tester.tap(find.text('健康'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('成长'));
    await tester.pumpAndSettle();

    // Prefilled with latest demo growth (60.8 cm, 5.92 kg)
    final heightField = find.byKey(const ValueKey('growth_height_field'));
    final weightField = find.byKey(const ValueKey('growth_weight_field'));
    final headField = find.byKey(const ValueKey('growth_head_field'));
    expect(tester.widget<TextField>(heightField).controller?.text, '60.8');
    expect(tester.widget<TextField>(weightField).controller?.text, '5.92');

    // Switch weight unit to 斤 -> 5.92 kg becomes 11.84 斤
    await tester.tap(find.text('斤'));
    await tester.pumpAndSettle();
    expect(tester.widget<TextField>(weightField).controller?.text, '11.84');
    expect(store.settings.weightUnit, GrowthWeightUnit.jin);

    // Expand optional head circumference
    await tester.tap(find.text('更多测量（可选头围）'));
    await tester.pumpAndSettle();
    expect(tester.widget<TextField>(headField).controller?.text, '39.4');

    // Enter 12.20 斤 (= 6.10 kg) and save
    await tester.enterText(weightField, '12.20');
    await tester.tap(find.widgetWithText(FilledButton, '保存测量'));
    await tester.pumpAndSettle();

    expect(store.activeGrowthMeasurements.length, beforeCount + 1);
    final saved = store.activeGrowthMeasurements
        .firstWhere((g) => (g.weightKg ?? 0) > 6.0);
    expect(saved.weightKg, closeTo(6.10, 0.01));
    expect(saved.heightCm, 60.8);

    // Unified timeline on HomePage shows the newly saved growth measurement
    expect(find.textContaining('成长 · 60.8cm / 12.20斤'), findsOneWidget);

    // Open GrowthSheet again and tap 查看完整生长曲线 -> navigates to GrowthCurvePage
    await tester.drag(find.byType(ListView).last, const Offset(-200, 0));
    await tester.pumpAndSettle();
    await tester.tap(find.text('健康'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('成长'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('查看完整生长曲线'));
    await tester.pumpAndSettle();

    expect(find.text('生长曲线'), findsOneWidget);
    expect(find.text('体重变化趋势'), findsOneWidget);
    expect(find.text('身高变化趋势'), findsOneWidget);
    expect(find.text('不叠加 WHO 百分位色带'), findsNWidgets(2));
    expect(find.text('记录这次测量'), findsOneWidget);

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets('LoginPage family mode accepts 6-20 char alphanumeric family ID',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();
    store.family = store.family.copyWith(id: 'chengzi_home');

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: const LoginPage(),
        ),
      ),
    );
    await tester.pumpAndSettle();

    await tester.tap(find.text('家庭成员'));
    await tester.pumpAndSettle();

    await tester.enterText(
      find.widgetWithText(TextField, '6–20 位字母、数字或下划线'),
      'CHENGZI_HOME',
    );
    await tester.ensureVisible(find.text('妈妈'));
    await tester.tap(find.text('妈妈'));
    await tester.enterText(
      find.widgetWithText(TextField, '初始密码或自行修改后的密码'),
      '123456',
    );
    await tester.ensureVisible(find.widgetWithText(FilledButton, '登录'));
    await tester.tap(find.widgetWithText(FilledButton, '登录'));
    await tester.pump(const Duration(milliseconds: 500));

    expect(store.loggedIn, isTrue);

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  test('GrowthTrendHelper builds birth-to-cutoff points and respects independent ranges', () {
    final now = DateTime(2026, 12, 9, 12, 0);
    final baby = BabyProfile(
      name: '小橙子',
      fullName: '橙小满',
      birthday: DateTime(2026, 8, 1),
      sex: '女宝宝',
      birthWeight: '3.28kg',
      birthLength: '50cm',
    );
    final measurements = [
      GrowthMeasurement(
        id: 'g1',
        recorder: '妈妈',
        measuredAt: DateTime(2026, 9, 1, 10, 0),
        weightKg: 4.10,
        heightCm: 54.0,
      ),
      GrowthMeasurement(
        id: 'g2',
        recorder: '妈妈',
        measuredAt: DateTime(2026, 11, 20, 10, 0),
        weightKg: 5.80,
        heightCm: 60.0,
      ),
      GrowthMeasurement(
        id: 'g3-future',
        recorder: '妈妈',
        measuredAt: DateTime(2026, 12, 15, 10, 0),
        weightKg: 6.20,
        heightCm: 61.5,
      ),
    ];

    final allPts = GrowthTrendHelper.buildPoints(
      baby: baby,
      measurements: measurements,
      metric: GrowthTrendMetric.weight,
      range: GrowthTrendRange.all,
      endCutoff: now,
    );
    // Birth + g1 + g2 (g3-future excluded by endCutoff)
    expect(allPts.length, 3);
    expect(allPts.first.isBirth, isTrue);
    expect(allPts.first.value, 3.28);
    expect(allPts.last.value, 5.80);

    final last30 = GrowthTrendHelper.buildPoints(
      baby: baby,
      measurements: measurements,
      metric: GrowthTrendMetric.weight,
      range: GrowthTrendRange.days30,
      endCutoff: now,
    );
    expect(last30.length, 1);
    expect(last30.first.value, 5.80);
  });
}
