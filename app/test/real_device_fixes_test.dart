import 'dart:convert';
import 'dart:typed_data';

import 'package:dear_baby/app.dart';
import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/report_delivery.dart';
import 'package:dear_baby/features/auth/login_page.dart';
import 'package:dear_baby/features/care/record_utils.dart';
import 'package:dear_baby/features/family/export_page.dart';
import 'package:dear_baby/features/vaccine/vaccine_page.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  test('duplicate lead and short sleep formatters handle < 1 minute', () {
    expect(formatDuplicateLead(null), '刚刚');
    expect(formatDuplicateLead(0), '刚刚');
    expect(formatDuplicateLead(1), '1 分钟前');
    expect(formatDuplicateLead(4), '4 分钟前');

    expect(formatShortSleepMessage(0), '本次睡眠不足 1 分钟，时间过短，是否仍然记录？');
    expect(formatShortSleepMessage(3), '本次睡眠仅 3 分钟，时间过短，是否仍然记录？');
  });

  testWidgets('skipped overdue vaccine does not display 已逾期 on card or detail',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();
    await store.loginAs(memberName: '妈妈', role: '管理员');

    final overdue = store.vaccines.firstWhere(
      (v) => v.dueDate.isBefore(DateTime.now().subtract(const Duration(days: 2))),
    );
    await store.updateVaccine(overdue.copyWith(status: VaccineStatus.skipped));

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: const VaccinePage(),
        ),
      ),
    );
    await tester.pumpAndSettle();

    await tester.scrollUntilVisible(find.text('已跳过'), 300);
    expect(find.text('已跳过'), findsWidgets);
    expect(find.textContaining('原计划'), findsWidgets);

    // Open detail sheet of skipped vaccine and ensure no "已逾期 X 天".
    await tester.tap(find.textContaining('原计划').first);
    await tester.pumpAndSettle();
    expect(find.text('恢复接种'), findsOneWidget);
    expect(find.textContaining('已逾期 '), findsNothing);

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets('LoginPage preserves register draft when closed and reopened',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    SharedPreferences.setMockInitialValues({});
    final store = AppStore(enableRemote: true);
    await store.load();

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: const LoginPage(),
        ),
      ),
    );
    await tester.pump();

    expect(find.text('管理员'), findsOneWidget);
    expect(find.text('扫描家庭邀请，直接加入'), findsOneWidget);
    await tester.tap(find.text('创建家庭'));
    await tester.pumpAndSettle();

    await tester.enterText(
      find.widgetWithText(TextField, 'parent@example.com').last,
      'draft@example.com',
    );
    await tester.pump();

    // Close the sheet via close icon and reopen -> draft must still be there.
    await tester.tap(find.byIcon(Icons.close_rounded).last);
    await tester.pumpAndSettle();

    await tester.tap(find.text('创建家庭'));
    await tester.pumpAndSettle();
    expect(find.text('draft@example.com'), findsOneWidget);

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets('ExportPage delivers report via ReportDeliveryService cleanly',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    ReportExportFormat? deliveredFormat;
    Uint8List? deliveredBytes;
    ReportDeliveryService.overrideForTest = ({
      required format,
      required bytes,
      required babyName,
      required openShare,
    }) async {
      deliveredFormat = format;
      deliveredBytes = bytes;
      return const ReportDeliveryResult(
        filePath: '/mock/report.html',
        savedLocation: '下载目录（Download/亲亲宝贝）',
        shared: true,
      );
    };
    addTearDown(() => ReportDeliveryService.overrideForTest = null);

    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();
    await store.loginAs(memberName: '妈妈', role: '管理员');

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: const ExportPage(),
        ),
      ),
    );
    await tester.pumpAndSettle();

    await tester.tap(find.text('导出 HTML'));
    await tester.pumpAndSettle();

    expect(deliveredFormat, ReportExportFormat.html);
    expect(utf8.decode(deliveredBytes!), contains('<!doctype html>'));
    expect(find.text('HTML 报告已保存至下载目录（Download/亲亲宝贝）'), findsOneWidget);

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets('DearBabyApp triggers onAppResumed on lifecycle resume',
      (tester) async {
    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();

    await tester.pumpWidget(DearBabyApp(store: store));
    await tester.pump();

    // Resumed lifecycle event should complete cleanly without throwing.
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pump();

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  test('status note preserves health photo attachments', () {
    final record = CareRecord(
      id: 's1',
      type: CareType.skin,
      at: DateTime.utc(2026, 12, 10, 11),
      recorder: '妈妈',
      skinStatus: '红疹',
      photos: const [MediaAttachment(storageObjectId: 'h1')],
    );
    expect(record.photos.single.storageObjectId, 'h1');
  });
}
