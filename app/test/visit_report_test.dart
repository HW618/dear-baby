import 'dart:convert';
import 'dart:typed_data';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/features/family/export_page.dart';
import 'package:dear_baby/features/family/visit_report_builder.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  test('MedicalReportData and HTML template render charts and alerts', () async {
    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();

    final today = dateOnly(DateTime.now());
    final yesterday = today.subtract(const Duration(days: 1));
    await store.addRecord(
      CareRecord(
        id: 'test-stool-alert',
        type: CareType.diaper,
        at: today.add(const Duration(hours: 10)),
        recorder: '妈妈',
        diaperKind: DiaperKind.poop,
        stoolColor: '灰白',
        stoolAmount: '中量',
        stoolConsistency: const ['糊状/软便'],
      ),
    );
    await store.addRecord(
      CareRecord(
        id: 'test-temp-yesterday',
        type: CareType.temperature,
        at: yesterday.add(const Duration(hours: 18)),
        recorder: '妈妈',
        temperatureC: 38.1,
        note: '腋温偏高',
      ),
    );
    await store.addRecord(
      CareRecord(
        id: 'test-skin-custom',
        type: CareType.skin,
        at: today.add(const Duration(hours: 11)),
        recorder: '妈妈',
        skinStatus: '下巴口水疹 <测试>',
      ),
    );

    final start = today.subtract(const Duration(days: 2));
    final data = MedicalReportData.fromStore(
      store,
      start: start,
      end: today,
      rangeLabel: '近 3 天',
    );

    expect(data.dayCount, 3);
    expect(data.hasAnyAbnormalStool, isTrue);
    expect(data.abnormalStools.map((e) => e.key), contains('灰白'));
    expect(data.temperaturePoints.length, greaterThanOrEqualTo(2));
    expect(data.skinRecords.first.skinStatus, '下巴口水疹 <测试>');

    final html = await VisitReportHtmlRenderer.render(data);
    expect(html, contains('<!doctype html>'));
    expect(html, contains('aria-label="每日奶量趋势柱状图"'));
    expect(html, contains('aria-label="体重变化趋势图"'));
    expect(html, contains('aria-label="身高变化趋势图"'));
    expect(html, contains('体重变化趋势'));
    expect(html, contains('身高变化趋势'));
    expect(html, contains('stool-cell alert'));
    expect(html, contains('下巴口水疹 &lt;测试&gt;'));
    expect(html, contains('@media print'));

    store.dispose();
  });

  test('VisitReportPdfEncoder generates valid multi-page PDF 1.4 bytes', () {
    final page1 = Uint8List.fromList(List.filled(4 * 4 * 3, 220));
    final page2 = Uint8List.fromList(List.filled(4 * 4 * 3, 180));
    final pdf = VisitReportPdfEncoder.encodeRgbPagesToPdf([
      (width: 4, height: 4, rgbBytes: page1),
      (width: 4, height: 4, rgbBytes: page2),
    ]);
    final text = latin1.decode(pdf);
    expect(text.startsWith('%PDF-1.4'), isTrue);
    expect(text, contains('/Count 2'));
    expect(text, contains('/Subtype /Image'));
    expect(text, contains('/Filter /FlateDecode'));
    expect(text.trim().endsWith('%%EOF'), isTrue);
  });

  testWidgets('ExportPage previews charts and enforces read-only RBAC',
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
          home: const ExportPage(),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('就医数据导出'), findsOneWidget);
    expect(find.text('生长趋势范围'), findsOneWidget);
    expect(find.text('查看完整报告'), findsOneWidget);
    expect(find.text('保存报告长图 (PNG)'), findsOneWidget);
    expect(find.text('导出 PDF'), findsOneWidget);
    expect(find.text('导出 HTML'), findsOneWidget);

    await tester.tap(find.text('查看完整报告'));
    await tester.pumpAndSettle();

    expect(find.text('就医报告'), findsOneWidget);
    expect(find.text('每日奶量趋势'), findsWidgets);
    expect(find.text('体重变化趋势'), findsWidgets);
    expect(find.text('身高变化趋势'), findsWidgets);
    expect(find.text('排便异常色卡统计'), findsWidgets);
    expect(find.text('每日睡眠时长'), findsWidgets);

    // Close preview sheet, switch to read-only member and check lock banner.
    await tester.tap(find.text('关闭'));
    await tester.pumpAndSettle();

    await store.loginAs(memberName: '爷爷');
    expect(
      store.members.firstWhere((m) => m.name == '爷爷').status,
      'online',
    );

    await store.loginAs(memberName: '姥爷', role: '只读');
    await tester.pumpAndSettle();
    expect(find.textContaining('当前为「只读」身份'), findsOneWidget);

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  test('report renders abnormal record photos as data urls', () async {
    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();
    final today = dateOnly(DateTime.now());
    final data = MedicalReportData.fromStore(
      store,
      start: today.subtract(const Duration(days: 2)),
      end: today,
      rangeLabel: '近 3 天',
    );

    final template = await VisitReportHtmlRenderer.loadTemplate();
    final html = VisitReportHtmlRenderer.renderWithTemplate(
      template,
      data,
      abnormalPhotos: const [
        ReportPhoto(
          label: '红疹 · 12/10',
          dataUrl: 'data:image/png;base64,iVBORw0KGgo=',
        ),
      ],
    );
    expect(html, contains('data:image/png;base64'));
    expect(html, contains('红疹 · 12/10'));
    expect(html, isNot(contains('{{PHOTO_GRID_HTML}}')));
    store.dispose();
  });
}
