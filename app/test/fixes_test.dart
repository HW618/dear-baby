import 'package:dear_baby/core/data/api_mapper.dart';
import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/core/widgets/time_quick_picker.dart';
import 'package:dear_baby/features/care/daily_sheet.dart';
import 'package:dear_baby/features/care/feeding_sheet.dart';
import 'package:dear_baby/features/care/record_utils.dart';
import 'package:dear_baby/features/home/home_page.dart';
import 'package:dear_baby/features/vaccine/vaccine_page.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  test('AppStore helpers: formula brand, side limit default, wake time, RBAC',
      () async {
    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();

    expect(store.lastFormulaBrand, '爱他美 1 段');
    expect(store.settings.breastSideLimitMin, 15);

    await store.setBreastSideLimitMin(10);
    expect(store.settings.breastSideLimitMin, 10);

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
    );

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

    // Tap last feed card -> opens "上次喂养" drawer.
    await tester.tap(find.text('距上次喂养'));
    await tester.pumpAndSettle();
    expect(find.text('上次喂养'), findsOneWidget);
    expect(find.text('最近一次喂养的完整信息'), findsOneWidget);

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets(
      'FeedingSheet shows aligned bottle ticks, formula brand & breast side limit',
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
    expect(find.text('推荐先喂'), findsNothing);
    expect(find.text('单边最长时长'), findsOneWidget);
    expect(find.text('15 分钟'), findsOneWidget);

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

  testWidgets('FeedingSheet bottle tick labels match drag targets in ml and oz',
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

    final bottleGesture = find.byWidgetPredicate(
      (w) => w is GestureDetector && w.onVerticalDragStart != null,
    );
    final bottleBox = tester.getRect(bottleGesture);

    for (final entry in <(String, String)>[
      ('240ml', '240'),
      ('180ml', '180'),
      ('120ml', '120'),
      ('60ml', '60'),
      ('0ml', '0'),
    ]) {
      final tickY = tester.getCenter(find.text(entry.$1).first).dy;
      // Start drag near middle, then move directly to the tick's Y coordinate.
      final start = Offset(bottleBox.center.dx, bottleBox.center.dy);
      final gesture = await tester.startGesture(start);
      await gesture.moveBy(const Offset(0, -24));
      await tester.pump();
      await gesture.moveBy(Offset(0, tickY - (start.dy - 24)));
      await tester.pump();
      expect(find.text(entry.$2), findsOneWidget);
      // Floating drag pill inside the bottle should display the exact tick label.
      expect(
        find.descendant(of: bottleGesture, matching: find.text(entry.$1)),
        findsOneWidget,
      );
      await gesture.up();
      await tester.pump();
    }

    // Switch to oz and pump a fresh FeedingSheet in oz mode.
    await store.setVolumeUnit(VolumeUnit.oz);
    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: const Scaffold(
            body: FeedingSheet(
              key: ValueKey('oz'),
              initialMethod: FeedingMethod.formula,
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    final ozBottleGesture = find.byWidgetPredicate(
      (w) => w is GestureDetector && w.onVerticalDragStart != null,
    );
    final ozBottleBox = tester.getRect(ozBottleGesture);

    for (final entry in <(String, String)>[
      ('8oz', '8.0'),
      ('6oz', '6.0'),
      ('4oz', '4.0'),
      ('2oz', '2.0'),
      ('0oz', '0.0'),
    ]) {
      final tickY = tester.getCenter(find.text(entry.$1).first).dy;
      final start = Offset(ozBottleBox.center.dx, ozBottleBox.center.dy);
      final gesture = await tester.startGesture(start);
      await gesture.moveBy(const Offset(0, -24));
      await tester.pump();
      await gesture.moveBy(Offset(0, tickY - (start.dy - 24)));
      await tester.pump();
      expect(find.text(entry.$2), findsOneWidget);
      expect(
        find.descendant(of: ozBottleGesture, matching: find.text(entry.$1)),
        findsOneWidget,
      );
      await gesture.up();
      await tester.pump();
    }

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets('SheetFrame isolates scrollable content for RecordDetailSheet',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    final theme = buildAppTheme(AppPalette.light, brightness: Brightness.light);
    expect(theme.splashFactory, InkRipple.splashFactory);
    expect(theme.bottomSheetTheme.modalElevation, 0);

    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();
    await store.loginAs(memberName: '爸爸', role: '管理员');
    final record = CareRecord(
      id: 'diaper-detail-1',
      type: CareType.diaper,
      at: DateTime.now(),
      recorder: '爸爸',
      diaperKind: DiaperKind.poop,
      stoolAmount: '中量',
      stoolColor: '金黄',
      stoolConsistency: const ['糊状/软便'],
    );
    await store.addRecord(record);

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: theme,
          home: Builder(
            builder: (context) => Scaffold(
              body: Center(
                child: FilledButton(
                  onPressed: () => showRecordDetail(context, record),
                  child: const Text('open'),
                ),
              ),
            ),
          ),
        ),
      ),
    );
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();

    expect(find.text('记录详情'), findsOneWidget);
    expect(find.text('版本'), findsOneWidget);
    final sheetFrame = find.byType(SheetFrame);
    expect(sheetFrame, findsOneWidget);
    expect(
      find.descendant(of: sheetFrame, matching: find.byType(ClipRRect)),
      findsWidgets,
    );
    expect(
      find.descendant(
        of: sheetFrame,
        matching: find.ancestor(
          of: find.byType(SingleChildScrollView),
          matching: find.byType(RepaintBoundary),
        ),
      ),
      findsWidgets,
    );

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  test('diaper record keeps photo attachments', () {
    final record = CareRecord(
      id: 'd1',
      type: CareType.diaper,
      at: DateTime.utc(2026, 12, 10, 8),
      recorder: '妈妈',
      diaperKind: DiaperKind.pee,
      photos: const [MediaAttachment(storageObjectId: 'p1')],
    );
    expect(record.photos.single.storageObjectId, 'p1');
  });

  test('voice draft maps to a care record', () {
    final record = ApiMapper.careRecordFromVoiceDraft({
      'action': 'create_care',
      'category': 'feeding',
      'sub_type': 'formula',
      'start_time': '2026-12-10T09:00:00Z',
      'detail_payload': {'amount_ml': 120},
      'summary': '奶粉 120ml',
    });
    expect(record, isNotNull);
    expect(record!.type, CareType.feeding);
    expect(record.amountMl, 120);
  });
}
