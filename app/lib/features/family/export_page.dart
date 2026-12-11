import 'dart:convert';
import 'dart:math' as math;
import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';

import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/utils/report_delivery.dart';
import 'package:dear_baby/core/utils/units.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/features/care/growth_chart.dart';
import 'package:dear_baby/features/family/visit_report_builder.dart';

enum _ExportKind { png, pdf, html }

class ExportPage extends StatefulWidget {
  const ExportPage({super.key});

  @override
  State<ExportPage> createState() => _ExportPageState();
}

class _ExportPageState extends State<ExportPage> {
  final _captureKey = GlobalKey();
  int _presetDays = 3;
  bool _custom = false;
  DateTime? _customStart;
  DateTime? _customEnd;
  _ExportKind? _busyKind;
  String? _lastHydratedRangeKey;
  GrowthTrendRange _weightRange = GrowthTrendRange.all;
  GrowthTrendRange _heightRange = GrowthTrendRange.all;
  List<HealthDocument> _healthDocuments = const [];
  String? _healthDocsRequestKey;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _scheduleRangeHydration();
    _loadHealthDocuments();
  }

  Future<void> _loadHealthDocuments() async {
    final store = StoreProvider.read(context);
    if (!store.isOnlineMode) return;
    final key = store.baby.id;
    if (_healthDocsRequestKey == key) return;
    _healthDocsRequestKey = key;
    try {
      final docs = await store.api.listHealthDocuments(store.baby.id);
      if (!mounted) return;
      setState(() => _healthDocuments = docs);
    } catch (_) {
      if (mounted) setState(() => _healthDocsRequestKey = null);
    }
  }

  void _scheduleRangeHydration() {
    final store = StoreProvider.read(context);
    if (!store.isOnlineMode) return;
    final (start, end) = _range();
    final key = '${dateKey(start)}..${dateKey(end)}';
    if (_lastHydratedRangeKey == key) return;
    _lastHydratedRangeKey = key;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) {
        store.ensureDateRangeLoaded(start, end);
      }
    });
  }

  String _rangeLabel(DateTime start, DateTime end) {
    if (_custom) {
      return '自定义 · ${formatMonthDay(start)}–${formatMonthDay(end)}';
    }
    return '近 $_presetDays 天';
  }

  @override
  Widget build(BuildContext context) {
    final store = StoreProvider.of(context);
    final palette = AppPalette.of(context);
    final (start, end) = _range();
    final rangeLabel = _rangeLabel(start, end);
    final data = MedicalReportData.fromStore(
      store,
      start: start,
      end: end,
      rangeLabel: rangeLabel,
      weightRange: _weightRange,
      heightRange: _heightRange,
      healthDocuments: _healthDocuments,
    );
    final canExport = store.canRecord;

    return Stack(
      children: [
        // Hidden behind the opaque Scaffold so RepaintBoundary always lays out
        // and paints at full document height for crisp PNG / PDF export.
        Positioned(
          left: 0,
          top: 0,
          width: 390,
          child: IgnorePointer(
            child: MediaQuery(
              data: MediaQuery.of(context)
                  .copyWith(textScaler: TextScaler.noScaling),
              child: SingleChildScrollView(
                physics: const NeverScrollableScrollPhysics(),
                child: RepaintBoundary(
                  key: _captureKey,
                  child: VisitReportDocument(data: data),
                ),
              ),
            ),
          ),
        ),
        Positioned.fill(
          child: Scaffold(
            body: SafeArea(
              child: Column(
                children: [
                  Padding(
                    padding: const EdgeInsets.fromLTRB(10, 6, 14, 4),
                    child: Row(
                      children: [
                        SquareIconButton(
                          icon: Icons.chevron_left_rounded,
                          onTap: () => Navigator.of(context).pop(),
                        ),
                        const SizedBox(width: 4),
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(
                                '健康数据导出',
                                style: TextStyle(
                                  fontSize: 22,
                                  fontWeight: FontWeight.w700,
                                  color: palette.ink,
                                ),
                              ),
                              Text(
                                '含趋势图表与异常标注，方便儿科就诊沟通',
                                style: TextStyle(
                                  fontSize: 11.5,
                                  color: palette.muted,
                                ),
                              ),
                            ],
                          ),
                        ),
                      ],
                    ),
                  ),
                  Expanded(
                    child: SingleChildScrollView(
                      padding: const EdgeInsets.fromLTRB(16, 10, 16, 24),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          if (!canExport) ...[
                            Container(
                              width: double.infinity,
                              margin: const EdgeInsets.only(bottom: 12),
                              padding: const EdgeInsets.all(12),
                              decoration: BoxDecoration(
                                color: palette.amberSoft,
                                borderRadius: BorderRadius.circular(14),
                              ),
                              child: Row(
                                children: [
                                  Icon(
                                    Icons.lock_outline_rounded,
                                    size: 18,
                                    color: palette.amberInk,
                                  ),
                                  const SizedBox(width: 8),
                                  Expanded(
                                    child: Text(
                                      '当前为「只读」身份，仅管理员或记录者可导出健康报告。',
                                      style: TextStyle(
                                        fontSize: 12,
                                        color: palette.amberInk,
                                      ),
                                    ),
                                  ),
                                ],
                              ),
                            ),
                          ],
                          AppCard(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Container(
                                  padding: const EdgeInsets.all(4),
                                  decoration: BoxDecoration(
                                    color: palette.bgDeep,
                                    borderRadius: BorderRadius.circular(14),
                                  ),
                                  child: Row(
                                    children: [
                                      _rangeTab('近 3 天', 3, palette),
                                      _rangeTab('近 7 天', 7, palette),
                                      _rangeTab('自定义', 0, palette),
                                    ],
                                  ),
                                ),
                                if (_custom) ...[
                                  const SizedBox(height: 12),
                                  Row(
                                    children: [
                                      Expanded(
                                        child: _dateField(
                                          context,
                                          palette,
                                          '开始日期',
                                          _customStart ?? start,
                                          (value) {
                                            setState(
                                              () => _customStart = value,
                                            );
                                            _scheduleRangeHydration();
                                          },
                                        ),
                                      ),
                                      const SizedBox(width: 10),
                                      Expanded(
                                        child: _dateField(
                                          context,
                                          palette,
                                          '结束日期',
                                          _customEnd ?? end,
                                          (value) {
                                            setState(
                                              () => _customEnd = value,
                                            );
                                            _scheduleRangeHydration();
                                          },
                                        ),
                                      ),
                                    ],
                                  ),
                                ],
                                const SizedBox(height: 12),
                                _PreviewSummaryCard(
                                  data: data,
                                  palette: palette,
                                  onViewFull: () =>
                                      _openFullReportSheet(context, data, canExport),
                                ),
                                const SizedBox(height: 10),
                                Text(
                                  '${formatMonthDay(start)} – ${formatMonthDay(end)} · 最多支持 14 天 · 基于 HTML 模板生成',
                                  style: TextStyle(
                                    fontSize: 11,
                                    color: palette.muted2,
                                  ),
                                ),
                              ],
                            ),
                          ),
                          const SizedBox(height: 12),
                          _GrowthTrendRangeCard(
                            palette: palette,
                            weightRange: _weightRange,
                            heightRange: _heightRange,
                            onWeightRangeChanged: (next) =>
                                setState(() => _weightRange = next),
                            onHeightRangeChanged: (next) =>
                                setState(() => _heightRange = next),
                          ),
                          const SizedBox(height: 14),
                          Row(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Icon(
                                Icons.info_outline_rounded,
                                size: 17,
                                color: palette.sageInk,
                              ),
                              const SizedBox(width: 7),
                              Expanded(
                                child: Text(
                                  '报告采用 HTML 图表模板生成，包含每日奶量柱状图、体重与身高趋势、排便异常色卡统计、每日睡眠柱条与体温变化趋势，可直接导出高清长图、PDF 或独立 HTML 文件。',
                                  style: TextStyle(
                                    fontSize: 11.5,
                                    color: palette.muted,
                                    height: 1.55,
                                  ),
                                ),
                              ),
                            ],
                          ),
                          const SizedBox(height: 14),
                          SizedBox(
                            width: double.infinity,
                            child: FilledButton.icon(
                              onPressed: !canExport || _busyKind != null
                                  ? null
                                  : () => _export(_ExportKind.png, data),
                              icon: _busyKind == _ExportKind.png
                                  ? const SizedBox(
                                      width: 18,
                                      height: 18,
                                      child: CircularProgressIndicator(
                                        strokeWidth: 2,
                                        color: Colors.white,
                                      ),
                                    )
                                  : const Icon(Icons.download_rounded, size: 19),
                              label: Text(
                                _busyKind == _ExportKind.png
                                    ? '正在生成长图…'
                                    : '保存报告长图 (PNG)',
                              ),
                            ),
                          ),
                          const SizedBox(height: 10),
                          Row(
                            children: [
                              Expanded(
                                child: OutlinedButton.icon(
                                  onPressed: !canExport || _busyKind != null
                                      ? null
                                      : () => _export(_ExportKind.pdf, data),
                                  icon: _busyKind == _ExportKind.pdf
                                      ? const SizedBox(
                                          width: 16,
                                          height: 16,
                                          child: CircularProgressIndicator(
                                            strokeWidth: 2,
                                          ),
                                        )
                                      : const Icon(
                                          Icons.picture_as_pdf_rounded,
                                          size: 18,
                                        ),
                                  label: Text(
                                    _busyKind == _ExportKind.pdf
                                        ? '生成中…'
                                        : '导出 PDF',
                                  ),
                                ),
                              ),
                              const SizedBox(width: 10),
                              Expanded(
                                child: OutlinedButton.icon(
                                  onPressed: !canExport || _busyKind != null
                                      ? null
                                      : () => _export(_ExportKind.html, data),
                                  icon: _busyKind == _ExportKind.html
                                      ? const SizedBox(
                                          width: 16,
                                          height: 16,
                                          child: CircularProgressIndicator(
                                            strokeWidth: 2,
                                          ),
                                        )
                                      : const Icon(Icons.code_rounded, size: 18),
                                  label: Text(
                                    _busyKind == _ExportKind.html
                                        ? '生成中…'
                                        : '导出 HTML',
                                  ),
                                ),
                              ),
                            ],
                          ),
                        ],
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ),
        ),
      ],
    );
  }

  (DateTime, DateTime) _range() {
    final now = DateTime.now();
    final end =
        _custom && _customEnd != null ? dateOnly(_customEnd!) : dateOnly(now);
    var start = _custom && _customStart != null
        ? dateOnly(_customStart!)
        : end.subtract(Duration(days: _presetDays - 1));
    if (start.isAfter(end)) start = end;
    if (end.difference(start).inDays > 13) {
      start = end.subtract(const Duration(days: 13));
    }
    return (start, end);
  }

  Widget _rangeTab(String label, int days, AppPalette palette) {
    final active = days == 0 ? _custom : (!_custom && _presetDays == days);
    return Expanded(
      child: GestureDetector(
        onTap: () {
          setState(() {
            if (days == 0) {
              _custom = true;
              _customStart ??= DateTime.now().subtract(const Duration(days: 2));
              _customEnd ??= DateTime.now();
            } else {
              _custom = false;
              _presetDays = days;
            }
          });
          _scheduleRangeHydration();
        },
        child: AnimatedContainer(
          duration: const Duration(milliseconds: 160),
          height: 38,
          alignment: Alignment.center,
          decoration: BoxDecoration(
            color: active ? palette.card : palette.card.withValues(alpha: 0),
            borderRadius: BorderRadius.circular(11),
            boxShadow: active
                ? [
                    BoxShadow(
                      color: palette.shadow,
                      blurRadius: 8,
                      offset: const Offset(0, 2),
                    )
                  ]
                : null,
          ),
          child: Text(
            label,
            style: TextStyle(
              fontSize: 12.5,
              fontWeight: active ? FontWeight.w700 : FontWeight.w500,
              color: active ? palette.coralInk : palette.muted,
            ),
          ),
        ),
      ),
    );
  }

  Widget _dateField(
    BuildContext context,
    AppPalette palette,
    String label,
    DateTime value,
    ValueChanged<DateTime> onChanged,
  ) {
    return GestureDetector(
      onTap: () async {
        final picked = await showDatePicker(
          context: context,
          initialDate: value,
          firstDate: DateTime(DateTime.now().year - 2),
          lastDate: dateOnly(DateTime.now()),
          helpText: label,
          cancelText: '取消',
          confirmText: '确定',
        );
        if (picked != null) onChanged(picked);
      },
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 11),
        decoration: BoxDecoration(
          color: palette.cardSoft,
          borderRadius: BorderRadius.circular(14),
          border: Border.all(color: palette.line),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(label, style: TextStyle(fontSize: 10.5, color: palette.muted)),
            const SizedBox(height: 2),
            Text(
              formatMonthDay(value),
              style: TextStyle(
                fontSize: 13.5,
                fontWeight: FontWeight.w600,
                color: palette.ink,
              ),
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _openFullReportSheet(
    BuildContext context,
    MedicalReportData data,
    bool canExport,
  ) async {
    final palette = AppPalette.of(context);
    await showAppSheet(
      context,
      SheetFrame(
        title: '健康报告',
        subtitle: '${data.rangeLabel} · 完整长图预览',
        footer: canExport
            ? Row(
                children: [
                  Expanded(
                    child: OutlinedButton(
                      onPressed: () => Navigator.of(context).pop(),
                      style: OutlinedButton.styleFrom(
                        padding: const EdgeInsets.symmetric(horizontal: 8),
                      ),
                      child: const Text('关闭'),
                    ),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: OutlinedButton.icon(
                      onPressed: () async {
                        Navigator.of(context).pop();
                        await _export(_ExportKind.pdf, data);
                      },
                      style: OutlinedButton.styleFrom(
                        padding: const EdgeInsets.symmetric(horizontal: 8),
                      ),
                      icon: const Icon(Icons.picture_as_pdf_rounded, size: 16),
                      label: const Text('导出 PDF'),
                    ),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    flex: 2,
                    child: FilledButton.icon(
                      onPressed: () async {
                        Navigator.of(context).pop();
                        await _export(_ExportKind.png, data);
                      },
                      style: FilledButton.styleFrom(
                        padding: const EdgeInsets.symmetric(horizontal: 10),
                      ),
                      icon: const Icon(Icons.download_rounded, size: 18),
                      label: const Text('保存长图'),
                    ),
                  ),
                ],
              )
            : SizedBox(
                width: double.infinity,
                child: OutlinedButton(
                  onPressed: () => Navigator.of(context).pop(),
                  child: const Text('关闭'),
                ),
              ),
        child: Container(
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(20),
            border: Border.all(color: palette.line),
          ),
          child: ClipRRect(
            borderRadius: BorderRadius.circular(20),
            child: VisitReportDocument(data: data),
          ),
        ),
      ),
    );
  }

  Future<List<ReportPhoto>> _collectAbnormalPhotos(
    MedicalReportData data,
    List<CareRecord> records,
    Future<Uint8List> Function(String url)? download,
  ) async {
    final hits = records.where((record) {
      final day = dateOnly(record.at);
      if (day.isBefore(dateOnly(data.start)) ||
          day.isAfter(dateOnly(data.end))) {
        return false;
      }
      if (record.photos.isEmpty) return false;
      if (record.type == CareType.diaper &&
          const {'灰白', '红色', '黑色'}.contains(record.stoolColor)) {
        return true;
      }
      if (record.type == CareType.skin &&
          (record.skinStatus ?? '正常').trim() != '正常') {
        return true;
      }
      return record.type == CareType.spitUp && record.spitAmount == '喷射性';
    }).toList()
      ..sort((a, b) => b.at.compareTo(a.at));

    final photos = <ReportPhoto>[];
    for (final record in hits) {
      if (photos.length >= 6) break;
      final photo = record.photos.first;
      final contentType = photo.contentType ?? 'image/jpeg';
      final label = _photoLabel(record);
      final local = photo.localBytes;
      if (local != null && local.isNotEmpty) {
        photos.add(ReportPhoto(
          label: label,
          dataUrl: 'data:$contentType;base64,${base64Encode(local)}',
        ));
        continue;
      }
      final url = photo.url;
      if (download == null || url == null || url.isEmpty) continue;
      try {
        final remote = await download(url)
            .timeout(const Duration(seconds: 3));
        if (remote.isEmpty) continue;
        photos.add(ReportPhoto(
          label: label,
          dataUrl: 'data:$contentType;base64,${base64Encode(remote)}',
        ));
      } catch (_) {
        // 网络超时或失败时跳过该图，不阻塞报告生成。
      }
    }
    return photos;
  }

  String _photoLabel(CareRecord record) {
    final what = switch (record.type) {
      CareType.skin => (record.skinStatus ?? '皮肤异常').trim(),
      CareType.spitUp => '喷射性吐奶',
      _ => '便便${record.stoolColor ?? ''}',
    };
    return '$what · ${record.at.month}/${record.at.day}';
  }

  Future<void> _export(_ExportKind kind, MedicalReportData data) async {
    setState(() => _busyKind = kind);
    try {
      if (kind == _ExportKind.html) {
        final store = StoreProvider.read(context);
        Future<Uint8List> Function(String url)? download;
        try {
          download = store.api.downloadMediaBytes;
        } on StateError {
          download = null;
        }
        final photos = await _collectAbnormalPhotos(
          data,
          store.activeRecords,
          download,
        );
        final html = await VisitReportHtmlRenderer.render(
          data,
          abnormalPhotos: photos,
        );
        final res = await ReportDeliveryService.deliver(
          format: ReportExportFormat.html,
          bytes: Uint8List.fromList(utf8.encode(html)),
          babyName: data.baby.name,
        );
        if (!mounted) return;
        showToast(context, 'HTML 报告已保存至${res.savedLocation}');
        return;
      }

      await Future<void>.delayed(const Duration(milliseconds: 60));
      final boundary = _captureKey.currentContext?.findRenderObject()
          as RenderRepaintBoundary?;
      if (boundary == null) throw StateError('report not rendered');
      final image = await boundary.toImage(
        pixelRatio: kind == _ExportKind.png ? 2.4 : 2.0,
      );
      try {
        if (kind == _ExportKind.png) {
          final bytes = await image.toByteData(format: ui.ImageByteFormat.png);
          if (bytes == null) throw StateError('png encode failed');
          final res = await ReportDeliveryService.deliver(
            format: ReportExportFormat.png,
            bytes: bytes.buffer.asUint8List(),
            babyName: data.baby.name,
          );
          if (!mounted) return;
          showToast(context, '报告长图已保存至${res.savedLocation}');
        } else {
          final pdfBytes = await VisitReportPdfEncoder.imageToPdfBytes(image);
          final res = await ReportDeliveryService.deliver(
            format: ReportExportFormat.pdf,
            bytes: pdfBytes,
            babyName: data.baby.name,
          );
          if (!mounted) return;
          showToast(context, 'PDF 报告已保存至${res.savedLocation}');
        }
      } finally {
        image.dispose();
      }
    } catch (_) {
      if (mounted) showToast(context, '生成报告失败，请稍后重试');
    } finally {
      if (mounted) setState(() => _busyKind = null);
    }
  }
}

class _PreviewSummaryCard extends StatelessWidget {
  const _PreviewSummaryCard({
    required this.data,
    required this.palette,
    required this.onViewFull,
  });

  final MedicalReportData data;
  final AppPalette palette;
  final VoidCallback onViewFull;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.all(13),
      decoration: BoxDecoration(
        color: palette.bgDeep,
        borderRadius: BorderRadius.circular(18),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.center,
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  'VISIT REPORT',
                  style: TextStyle(
                    fontSize: 9.5,
                    fontWeight: FontWeight.w700,
                    letterSpacing: 1.4,
                    color: palette.coralInk,
                  ),
                ),
                const SizedBox(height: 4),
                Text(
                  '${data.baby.name} · ${data.rangeLabel}记录',
                  style: TextStyle(
                    fontSize: 16,
                    fontWeight: FontWeight.w800,
                    color: palette.ink,
                    height: 1.3,
                  ),
                ),
                const SizedBox(height: 5),
                Text(
                  '包含每日奶量柱状图、体重与身高趋势、排便色卡、睡眠时长与体温变化。',
                  style: TextStyle(
                    fontSize: 11,
                    color: palette.muted,
                    height: 1.5,
                  ),
                ),
                const SizedBox(height: 12),
                FilledButton.tonalIcon(
                  onPressed: onViewFull,
                  icon: const Icon(Icons.open_in_new_rounded, size: 15),
                  label: const Text('查看完整报告'),
                  style: FilledButton.styleFrom(
                    backgroundColor: palette.coralSoft,
                    foregroundColor: palette.coralInk,
                    minimumSize: const Size(0, 40),
                    padding: const EdgeInsets.symmetric(
                      horizontal: 13,
                      vertical: 8,
                    ),
                    shape: RoundedRectangleBorder(
                      borderRadius: BorderRadius.circular(12),
                    ),
                    textStyle: const TextStyle(
                      fontSize: 11.5,
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(width: 12),
          GestureDetector(
            onTap: onViewFull,
            child: _MiniReportThumb(data: data),
          ),
        ],
      ),
    );
  }
}

class _MiniReportThumb extends StatelessWidget {
  const _MiniReportThumb({required this.data});

  final MedicalReportData data;

  @override
  Widget build(BuildContext context) {
    final maxMilk = math.max(
      1,
      data.dailyMilk.fold<int>(0, (m, e) => math.max(m, e.totalMl)),
    );
    final maxSleep = math.max(
      60,
      data.dailySleep.fold<int>(0, (m, e) => math.max(m, e.minutes)),
    );
    return Container(
      width: 106,
      height: 168,
      padding: const EdgeInsets.fromLTRB(8, 9, 8, 8),
      decoration: BoxDecoration(
        color: Colors.white,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: const Color(0x1F3E2C23)),
        boxShadow: const [
          BoxShadow(
            color: Color(0x1E5C3E28),
            blurRadius: 16,
            offset: Offset(0, 6),
          )
        ],
      ),
      child: Stack(
        children: [
          Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                '${data.baby.name} · 健康报告',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: const TextStyle(
                  fontSize: 7,
                  fontWeight: FontWeight.w800,
                  color: Color(0xFF3E2C23),
                ),
              ),
              Text(
                '${data.rangeLabel} · ${formatAge(data.baby.birthday)}',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: const TextStyle(
                  fontSize: 5,
                  color: Color(0xFF8A7566),
                ),
              ),
              Container(
                height: 1,
                margin: const EdgeInsets.symmetric(vertical: 4),
                color: const Color(0xFFEFE2D6),
              ),
              const Text(
                '每日奶量',
                style: TextStyle(fontSize: 5, color: Color(0xFF8A7566)),
              ),
              const SizedBox(height: 3),
              SizedBox(
                height: 26,
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.end,
                  children: [
                    for (final day in data.dailyMilk.take(7))
                      Expanded(
                        child: Container(
                          margin: const EdgeInsets.symmetric(horizontal: 1.2),
                          height: day.totalMl == 0
                              ? 3
                              : (day.totalMl / maxMilk * 24).clamp(4.0, 24.0),
                          decoration: BoxDecoration(
                            color: day.totalMl == 0
                                ? const Color(0xFFEFE2D6)
                                : const Color(0xFFE9895B),
                            borderRadius: const BorderRadius.vertical(
                              top: Radius.circular(2),
                            ),
                          ),
                        ),
                      ),
                  ],
                ),
              ),
              const SizedBox(height: 5),
              const Text(
                '排便色卡',
                style: TextStyle(fontSize: 5, color: Color(0xFF8A7566)),
              ),
              const SizedBox(height: 3),
              Row(
                children: [
                  for (final cell in data.stoolCells)
                    Expanded(
                      child: Container(
                        height: 7,
                        margin: const EdgeInsets.symmetric(horizontal: 1),
                        decoration: BoxDecoration(
                          color: _hexColor(cell.hex),
                          borderRadius: BorderRadius.circular(2),
                        ),
                      ),
                    ),
                ],
              ),
              const SizedBox(height: 5),
              const Text(
                '睡眠',
                style: TextStyle(fontSize: 5, color: Color(0xFF8A7566)),
              ),
              const SizedBox(height: 3),
              for (final s in data.dailySleep.take(3))
                Container(
                  height: 3.5,
                  margin: const EdgeInsets.only(bottom: 2.5),
                  width: (s.minutes / maxSleep * 78).clamp(12.0, 78.0),
                  decoration: BoxDecoration(
                    color: const Color(0xFF9CB380),
                    borderRadius: BorderRadius.circular(2),
                  ),
                ),
              const SizedBox(height: 4),
              _miniTrendRow(
                label: '体重',
                points: data.weightTrendPoints,
                color: const Color(0xFFE9895B),
              ),
              const SizedBox(height: 3),
              _miniTrendRow(
                label: '身高',
                points: data.heightTrendPoints,
                color: const Color(0xFF9CB380),
              ),
            ],
          ),
          Positioned(
            right: 0,
            bottom: 0,
            child: Container(
              padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 1),
              decoration: BoxDecoration(
                color: const Color(0xFFFBE8DD),
                borderRadius: BorderRadius.circular(3),
              ),
              child: const Text(
                '长图',
                style: TextStyle(
                  fontSize: 6.5,
                  fontWeight: FontWeight.w700,
                  color: Color(0xFFA85332),
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _miniTrendRow({
    required String label,
    required List<GrowthChartPoint> points,
    required Color color,
  }) {
    return Row(
      children: [
        SizedBox(
          width: 18,
          child: Text(
            label,
            style: const TextStyle(fontSize: 4.5, color: Color(0xFF8A7566)),
          ),
        ),
        Expanded(
          child: points.length < 2
              ? const Text(
                  '数据不足',
                  style: TextStyle(fontSize: 4.5, color: Color(0xFF8A7566)),
                )
              : SizedBox(
                  height: 10,
                  child: CustomPaint(
                    painter: GrowthSparklinePainter(
                      points: points,
                      color: color,
                    ),
                  ),
                ),
        ),
      ],
    );
  }
}

class _GrowthTrendRangeCard extends StatelessWidget {
  const _GrowthTrendRangeCard({
    required this.palette,
    required this.weightRange,
    required this.heightRange,
    required this.onWeightRangeChanged,
    required this.onHeightRangeChanged,
  });

  final AppPalette palette;
  final GrowthTrendRange weightRange;
  final GrowthTrendRange heightRange;
  final ValueChanged<GrowthTrendRange> onWeightRangeChanged;
  final ValueChanged<GrowthTrendRange> onHeightRangeChanged;

  @override
  Widget build(BuildContext context) {
    return AppCard(
      padding: const EdgeInsets.fromLTRB(14, 12, 14, 13),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Text(
                '生长趋势范围',
                style: TextStyle(
                  fontSize: 13,
                  fontWeight: FontWeight.w700,
                  color: palette.ink,
                ),
              ),
              const Spacer(),
              Text(
                '体重与身高独立调整 · 默认全部',
                style: TextStyle(fontSize: 10.5, color: palette.muted2),
              ),
            ],
          ),
          const SizedBox(height: 10),
          Row(
            children: [
              Expanded(
                child: _column(
                  '体重变化趋势',
                  weightRange,
                  onWeightRangeChanged,
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: _column(
                  '身高变化趋势',
                  heightRange,
                  onHeightRangeChanged,
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }

  Widget _column(
    String title,
    GrowthTrendRange active,
    ValueChanged<GrowthTrendRange> onChanged,
  ) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          title,
          style: TextStyle(
            fontSize: 11,
            fontWeight: FontWeight.w700,
            color: palette.ink,
          ),
        ),
        const SizedBox(height: 6),
        Wrap(
          spacing: 5,
          runSpacing: 5,
          children: [
            for (final range in GrowthTrendRange.values)
              GestureDetector(
                onTap: () => onChanged(range),
                child: Container(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 9,
                    vertical: 5,
                  ),
                  decoration: BoxDecoration(
                    color: active == range ? palette.coralSoft : palette.bgDeep,
                    borderRadius: BorderRadius.circular(8),
                  ),
                  child: Text(
                    GrowthTrendHelper.rangeLabel(range),
                    style: TextStyle(
                      fontSize: 10.5,
                      fontWeight: FontWeight.w700,
                      color: active == range ? palette.coralInk : palette.muted,
                    ),
                  ),
                ),
              ),
          ],
        ),
      ],
    );
  }
}

/// Visual paper-style medical visit report widget mirroring
/// `assets/templates/visit_report.html` and the product prototype.
String _healthDocTypeLabel(HealthDocType type) {
  switch (type) {
    case HealthDocType.vaccineBook:
      return '疫苗本';
    case HealthDocType.labReport:
      return '化验单';
    case HealthDocType.visitRecord:
      return '就诊记录';
    case HealthDocType.other:
      return '其他';
  }
}

class VisitReportDocument extends StatelessWidget {
  const VisitReportDocument({super.key, required this.data});

  final MedicalReportData data;

  @override
  Widget build(BuildContext context) {
    final initial = data.baby.name.isEmpty
        ? '宝'
        : data.baby.name.substring(0, 1);
    final abnormalNames =
        data.abnormalStools.map((cell) => cell.name).join('、');
    final maxSleepHours = math.max(
      14.0,
      data.dailySleep.fold<double>(0, (b, e) => math.max(b, e.hours)),
    );

    return Container(
      width: double.infinity,
      color: const Color(0xFFFFFDF9),
      padding: const EdgeInsets.fromLTRB(18, 20, 18, 20),
      child: DefaultTextStyle(
        style: const TextStyle(color: Color(0xFF3E2C23), fontSize: 11),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Container(
                  width: 32,
                  height: 32,
                  alignment: Alignment.center,
                  decoration: BoxDecoration(
                    color: const Color(0xFFFBE8DD),
                    borderRadius: BorderRadius.circular(10),
                  ),
                  child: Text(
                    initial,
                    style: const TextStyle(
                      fontSize: 13,
                      fontWeight: FontWeight.w800,
                      color: Color(0xFFB85E33),
                    ),
                  ),
                ),
                const SizedBox(width: 9),
                const Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        'QINQIN BABY · VISIT REPORT',
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          fontSize: 8.5,
                          letterSpacing: 1.5,
                          color: Color(0xFF8A7566),
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                      Text(
                        '家庭记录 · 就诊参考',
                        style:
                            TextStyle(fontSize: 8.5, color: Color(0xFF8A7566)),
                      ),
                    ],
                  ),
                ),
              ],
            ),
            const SizedBox(height: 11),
            Text(
              '${data.baby.name} · 生长发育记录',
              style: const TextStyle(
                fontSize: 20,
                fontWeight: FontWeight.w800,
                color: Color(0xFF3E2C23),
                height: 1.25,
              ),
            ),
            const SizedBox(height: 4),
            Text(
              '报告范围：${data.rangeLabel}（${data.dateSpanLabel}） · 生成于 ${formatFullDate(data.generatedAt)} ${formatClock(data.generatedAt)}',
              style: const TextStyle(
                fontSize: 10,
                color: Color(0xFF776354),
                height: 1.5,
              ),
            ),
            const SizedBox(height: 11),
            Container(
              padding: const EdgeInsets.all(11),
              decoration: BoxDecoration(
                color: const Color(0xFFFDF4E8),
                borderRadius: BorderRadius.circular(13),
              ),
              child: Column(
                children: [
                  Row(
                    children: [
                      _patientCell('宝宝小名', data.baby.name),
                      const SizedBox(width: 10),
                      _patientCell('月龄', formatAge(data.baby.birthday)),
                    ],
                  ),
                  const SizedBox(height: 8),
                  Row(
                    children: [
                      _patientCell('性别', data.baby.sex),
                      const SizedBox(width: 10),
                      _patientCell(
                        '过敏原',
                        data.baby.allergy.isEmpty ? '暂无' : data.baby.allergy,
                      ),
                    ],
                  ),
                  const SizedBox(height: 8),
                  Row(
                    children: [
                      _patientCell('喂养方式', data.baby.feeding),
                      const SizedBox(width: 10),
                      _patientCell('家庭记录人', data.recordersLabel),
                    ],
                  ),
                ],
              ),
            ),
            _sectionHeader('每日奶量趋势'),
            SizedBox(
              height: 146,
              width: double.infinity,
              child: CustomPaint(painter: _MilkBarChartPainter(data)),
            ),
            const SizedBox(height: 6),
            Wrap(
              spacing: 12,
              runSpacing: 4,
              children: [
                Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Container(
                      width: 8,
                      height: 8,
                      decoration: BoxDecoration(
                        color: const Color(0xFFE9895B),
                        borderRadius: BorderRadius.circular(2),
                      ),
                    ),
                    const SizedBox(width: 4),
                    Text(
                      '奶量 (${data.volumeUnit == VolumeUnit.oz ? 'oz' : 'ml'})',
                      style: const TextStyle(
                        fontSize: 9.5,
                        color: Color(0xFF776354),
                      ),
                    ),
                  ],
                ),
                Text(
                  '共 ${formatVolume(data.totalMilkMl.toDouble(), data.volumeUnit)}',
                  style: const TextStyle(fontSize: 9.5, color: Color(0xFF776354)),
                ),
                Text(
                  '日均 ${formatVolume(data.avgMilkMl.toDouble(), data.volumeUnit)}',
                  style: const TextStyle(fontSize: 9.5, color: Color(0xFF776354)),
                ),
                if (data.totalBreastCount > 0)
                  Text(
                    '亲喂 ${data.totalBreastCount} 次',
                    style: const TextStyle(
                      fontSize: 9.5,
                      color: Color(0xFF776354),
                    ),
                  ),
                if (data.totalSolidsCount > 0)
                  Text(
                    '辅食/水 ${data.totalSolidsCount} 次',
                    style: const TextStyle(
                      fontSize: 9.5,
                      color: Color(0xFF776354),
                    ),
                  ),
              ],
            ),
            _sectionHeader('体重变化趋势'),
            _buildReportGrowthTrendCard(
              title: '体重变化趋势',
              points: data.weightTrendPoints,
              metric: GrowthTrendMetric.weight,
              range: data.weightRange,
              weightUnit: data.weightUnit,
            ),
            _sectionHeader('身高变化趋势'),
            _buildReportGrowthTrendCard(
              title: '身高变化趋势',
              points: data.heightTrendPoints,
              metric: GrowthTrendMetric.height,
              range: data.heightRange,
              weightUnit: data.weightUnit,
            ),
            _sectionHeader('排便异常色卡统计'),
            const Text(
              '对照大便颜色卡统计周期内排便情况，异常颜色会用浅红底标出。',
              style: TextStyle(fontSize: 10, color: Color(0xFF776354)),
            ),
            const SizedBox(height: 7),
            GridView.count(
              crossAxisCount: 3,
              crossAxisSpacing: 6,
              mainAxisSpacing: 6,
              shrinkWrap: true,
              physics: const NeverScrollableScrollPhysics(),
              childAspectRatio: 2.35,
              children: [
                for (final cell in data.stoolCells)
                  Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 6,
                      vertical: 5,
                    ),
                    decoration: BoxDecoration(
                      color: cell.alert
                          ? const Color(0xFFF9E4DF)
                          : const Color(0xFFFDF4E8),
                      borderRadius: BorderRadius.circular(8),
                      border: Border.all(
                        color: cell.alert
                            ? const Color(0x40B94A3B)
                            : Colors.transparent,
                      ),
                    ),
                    child: Row(
                      children: [
                        Container(
                          width: 15,
                          height: 15,
                          decoration: BoxDecoration(
                            color: _hexColor(cell.hex),
                            borderRadius: BorderRadius.circular(4),
                            border: Border.all(color: const Color(0x1A3E2C23)),
                          ),
                        ),
                        const SizedBox(width: 5),
                        Expanded(
                          child: Column(
                            mainAxisAlignment: MainAxisAlignment.center,
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(
                                cell.name,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: const TextStyle(
                                  fontSize: 9,
                                  fontWeight: FontWeight.w700,
                                  color: Color(0xFF3E2C23),
                                ),
                              ),
                              Text(
                                '${cell.count} 次',
                                style: const TextStyle(
                                  fontSize: 8.5,
                                  color: Color(0xFF776354),
                                ),
                              ),
                            ],
                          ),
                        ),
                      ],
                    ),
                  ),
              ],
            ),
            const SizedBox(height: 6),
            Text(
              data.hasAnyAbnormalStool
                  ? '提示：记录中出现了 $abnormalNames 便便，建议就诊时主动告知医生。'
                  : '本周期未记录到灰白、带血丝或黑色便便。',
              style: TextStyle(
                fontSize: 10,
                fontWeight:
                    data.hasAnyAbnormalStool ? FontWeight.w700 : FontWeight.w400,
                color: data.hasAnyAbnormalStool
                    ? const Color(0xFFB94A3B)
                    : const Color(0xFF776354),
              ),
            ),
            _sectionHeader('每日睡眠时长'),
            for (final item in data.dailySleep)
              Padding(
                padding: const EdgeInsets.only(bottom: 6),
                child: Row(
                  children: [
                    SizedBox(
                      width: 36,
                      child: Text(
                        item.label,
                        style: const TextStyle(
                          fontSize: 9.5,
                          color: Color(0xFF776354),
                        ),
                      ),
                    ),
                    Expanded(
                      child: ClipRRect(
                        borderRadius: BorderRadius.circular(99),
                        child: LinearProgressIndicator(
                          value: (item.hours / maxSleepHours).clamp(0.0, 1.0),
                          minHeight: 8,
                          backgroundColor: const Color(0xFFEDF2E5),
                          valueColor: const AlwaysStoppedAnimation<Color>(
                            Color(0xFF9CB380),
                          ),
                        ),
                      ),
                    ),
                    SizedBox(
                      width: 36,
                      child: Text(
                        '${item.hours.toStringAsFixed(1)}h',
                        textAlign: TextAlign.right,
                        style: const TextStyle(
                          fontSize: 9.5,
                          fontWeight: FontWeight.w700,
                          color: Color(0xFF3E2C23),
                        ),
                      ),
                    ),
                  ],
                ),
              ),
            const Text(
              '睡眠包含夜间睡眠与白天小睡，跨夜睡眠整段归属醒来日统计。',
              style: TextStyle(fontSize: 9.5, color: Color(0xFF776354)),
            ),
            _sectionHeader('体温记录与变化'),
            if (data.temperaturePoints.isEmpty)
              const Text(
                '本周期内暂无体温测量记录。',
                style: TextStyle(fontSize: 10, color: Color(0xFF776354)),
              )
            else ...[
              if (data.temperaturePoints.length >= 2)
                Padding(
                  padding: const EdgeInsets.only(bottom: 8),
                  child: SizedBox(
                    height: 120,
                    width: double.infinity,
                    child: CustomPaint(painter: _TempChartPainter(data)),
                  ),
                ),
              for (final point in data.temperaturePoints.reversed)
                _docListRow(
                  '${point.label}${point.note != null && point.note!.isNotEmpty ? ' · ${point.note}' : ''}',
                  formatTemperature(point.celsius, data.temperatureUnit),
                  highlight: point.elevated,
                ),
            ],
            _sectionHeader('皮肤观察与用药 / 吐奶'),
            ..._buildObservationRows(),
            if (data.healthDocumentsInRange.isNotEmpty) ...[
              _sectionHeader('健康档案索引'),
              for (final doc in data.healthDocumentsInRange)
                _docListRow(
                  '${_healthDocTypeLabel(doc.docType)} · ${doc.title}',
                  '${doc.documentDate.year}-${doc.documentDate.month.toString().padLeft(2, '0')}-${doc.documentDate.day.toString().padLeft(2, '0')}${(doc.organization ?? '').trim().isEmpty ? '' : ' · ${doc.organization!.trim()}'}',
                ),
            ],
            _sectionHeader('周期记录摘要'),
            ..._buildSummaryRows(),
            const SizedBox(height: 14),
            Container(
              width: double.infinity,
              padding: const EdgeInsets.only(top: 10),
              decoration: const BoxDecoration(
                border: Border(top: BorderSide(color: Color(0xFFEFE2D6))),
              ),
              child: Text(
                '本报告由「亲亲宝贝」家庭记录自动汇总生成，仅供就诊沟通参考，不能替代医生诊断。统计范围：${data.rangeLabel}（${data.dateSpanLabel}）。',
                style: const TextStyle(
                  fontSize: 8.5,
                  color: Color(0xFF8A7566),
                  height: 1.55,
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _patientCell(String label, String value) {
    return Expanded(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            label,
            style: const TextStyle(fontSize: 8.5, color: Color(0xFF8A7566)),
          ),
          const SizedBox(height: 1),
          Text(
            value,
            maxLines: 2,
            overflow: TextOverflow.ellipsis,
            style: const TextStyle(
              fontSize: 10.5,
              fontWeight: FontWeight.w700,
              color: Color(0xFF3E2C23),
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildReportGrowthTrendCard({
    required String title,
    required List<GrowthChartPoint> points,
    required GrowthTrendMetric metric,
    required GrowthTrendRange range,
    required GrowthWeightUnit weightUnit,
  }) {
    final rangeText = GrowthTrendHelper.rangeLabel(range, forReport: true);
    final delta = GrowthTrendHelper.formatDelta(
      points,
      metric,
      weightUnit: weightUnit,
    );
    final meta = delta.isEmpty ? rangeText : '$rangeText · $delta';
    return Container(
      padding: const EdgeInsets.fromLTRB(10, 9, 10, 8),
      decoration: BoxDecoration(
        color: const Color(0xFFFBF5EE),
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: const Color(0xFFEFE2D6)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Text(
                title,
                style: const TextStyle(
                  fontSize: 10.5,
                  fontWeight: FontWeight.w800,
                  color: Color(0xFF3E2C23),
                ),
              ),
              const Spacer(),
              Text(
                meta,
                style: const TextStyle(
                  fontSize: 8.5,
                  fontWeight: FontWeight.w600,
                  color: Color(0xFF8A7566),
                ),
              ),
            ],
          ),
          const SizedBox(height: 6),
          SizedBox(
            height: 122,
            width: double.infinity,
            child: CustomPaint(
              painter: GrowthTrendChartPainter(
                points: points,
                metric: metric,
                weightUnit: weightUnit,
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _sectionHeader(String title) {
    return Container(
      width: double.infinity,
      margin: const EdgeInsets.only(top: 14, bottom: 7),
      padding: const EdgeInsets.only(top: 11),
      decoration: const BoxDecoration(
        border: Border(top: BorderSide(color: Color(0xFFEFE2D6))),
      ),
      child: Text(
        title,
        style: const TextStyle(
          fontSize: 13,
          fontWeight: FontWeight.w800,
          color: Color(0xFF3E2C23),
        ),
      ),
    );
  }

  Widget _docListRow(String left, String right, {bool highlight = false}) {
    return Container(
      padding: const EdgeInsets.symmetric(vertical: 5),
      decoration: const BoxDecoration(
        border: Border(bottom: BorderSide(color: Color(0xFFEFE2D6))),
      ),
      child: Row(
        children: [
          Expanded(
            child: Text(
              left,
              style: const TextStyle(fontSize: 10, color: Color(0xFF5A4437)),
            ),
          ),
          const SizedBox(width: 8),
          Flexible(
            child: Text(
              right,
              textAlign: TextAlign.right,
              style: TextStyle(
                fontSize: 10,
                fontWeight: highlight ? FontWeight.w700 : FontWeight.w500,
                color: highlight
                    ? const Color(0xFFB94A3B)
                    : const Color(0xFF776354),
              ),
            ),
          ),
        ],
      ),
    );
  }

  List<Widget> _buildObservationRows() {
    final rows = <(String, String)>[];
    for (final r in data.skinRecords.take(6)) {
      final note = (r.note != null && r.note!.isNotEmpty) ? ' (${r.note})' : '';
      rows.add((
        '${r.at.month}/${r.at.day} ${formatClock(r.at)} · 皮肤',
        '${r.skinStatus ?? '皮肤记录'}$note',
      ));
    }
    for (final r in data.medicineRecords.take(6)) {
      final dose = (r.medicineDose != null && r.medicineDose!.isNotEmpty)
          ? ' · ${r.medicineDose}'
          : '';
      rows.add((
        '${r.at.month}/${r.at.day} ${formatClock(r.at)} · 用药',
        '${r.medicineName ?? '用药'}$dose',
      ));
    }
    for (final r in data.spitUpRecords.take(6)) {
      final note = (r.note != null && r.note!.isNotEmpty) ? ' · ${r.note}' : '';
      rows.add((
        '${r.at.month}/${r.at.day} ${formatClock(r.at)} · 吐奶',
        '${r.spitAmount ?? '吐奶'}$note',
      ));
    }
    if (rows.isEmpty) {
      return const [
        Text(
          '本周期未记录皮肤异常、用药或吐奶情况。',
          style: TextStyle(fontSize: 10, color: Color(0xFF776354)),
        ),
      ];
    }
    return [for (final row in rows) _docListRow(row.$1, row.$2)];
  }

  List<Widget> _buildSummaryRows() {
    final latest = data.latestFeed;
    final latestText = latest == null
        ? '—'
        : latest.feedingMethod == FeedingMethod.breast
            ? '${latest.at.month}/${latest.at.day} ${formatClock(latest.at)} · 亲喂 ${(((latest.leftSeconds ?? 0) + (latest.rightSeconds ?? 0)) / 60).ceil()}分'
            : latest.feedingMethod == FeedingMethod.solids
                ? '${latest.at.month}/${latest.at.day} ${formatClock(latest.at)} · 辅食 ${latest.foodName ?? ''}'
                : '${latest.at.month}/${latest.at.day} ${formatClock(latest.at)} · ${feedingMethodLabel(latest.feedingMethod)} ${formatVolume(latest.amountMl ?? 0, data.volumeUnit)}';

    final alerts = <String>[
      if (data.hasAnyAbnormalStool)
        '异常便色：${data.abnormalStools.map((e) => e.name).join('、')}',
      if (data.temperaturePoints.any((p) => p.elevated))
        '偏高体温：${formatTemperature(data.temperaturePoints.map((e) => e.celsius).reduce(math.max), data.temperatureUnit)}',
      if (data.rashCount > 0) '红屁屁 ${data.rashCount} 次',
    ];
    return [
      _docListRow('最近一次喂养', latestText),
      _docListRow(
        '周期排泄统计',
        '嘘嘘 ${data.totalPeeCount} 次 · 便便 ${data.totalPoopCount} 次',
      ),
      _docListRow(
        '日均睡眠时长',
        '${(data.avgSleepMinutes / 60).toStringAsFixed(1)} h / 天',
      ),
      _docListRow(
        '需要留意的状况',
        alerts.isEmpty ? '暂未发现明显异常标注' : alerts.join('；'),
        highlight: alerts.isNotEmpty,
      ),
    ];
  }
}

class _MilkBarChartPainter extends CustomPainter {
  _MilkBarChartPainter(this.data);

  final MedicalReportData data;

  @override
  void paint(Canvas canvas, Size size) {
    const left = 40.0;
    const right = 6.0;
    const top = 16.0;
    final bottom = size.height - 20.0;
    final plotW = size.width - left - right;
    final plotH = bottom - top;

    final maxMl = data.dailyMilk.fold<int>(0, (m, e) => math.max(m, e.totalMl));
    final axisMaxMl = math.max(240, ((maxMl + 99) ~/ 100) * 100);
    final maxText = data.volumeUnit == VolumeUnit.oz
        ? '${mlToOz(axisMaxMl.toDouble()).toStringAsFixed(1)}oz'
        : '${axisMaxMl}ml';
    final midText = data.volumeUnit == VolumeUnit.oz
        ? '${mlToOz(axisMaxMl / 2).toStringAsFixed(1)}oz'
        : '${(axisMaxMl / 2).round()}ml';

    final axisPaint = Paint()
      ..color = const Color(0xFFEFE2D6)
      ..strokeWidth = 1;
    canvas.drawLine(Offset(left, bottom), Offset(size.width - right, bottom), axisPaint);

    final dashPaint = Paint()
      ..color = const Color(0xFFF3E7DC)
      ..strokeWidth = 1;
    for (final y in [top, top + plotH / 2]) {
      for (var x = left; x < size.width - right; x += 7) {
        canvas.drawLine(
          Offset(x, y),
          Offset(math.min(x + 3.5, size.width - right), y),
          dashPaint,
        );
      }
    }

    _drawText(canvas, maxText, const Offset(0, top - 5), 8.5, const Color(0xFF8A7566));
    _drawText(
      canvas,
      midText,
      Offset(0, top + plotH / 2 - 5),
      8.5,
      const Color(0xFF8A7566),
    );
    _drawText(canvas, '0', Offset(0, bottom - 6), 8.5, const Color(0xFF8A7566));

    final count = math.max(1, data.dailyMilk.length);
    final slot = plotW / count;
    final barW = math.min(28.0, math.max(8.0, slot * 0.56));
    final showEvery = count > 8 ? 2 : 1;

    for (var i = 0; i < data.dailyMilk.length; i++) {
      final item = data.dailyMilk[i];
      final barH = item.totalMl == 0
          ? 3.0
          : math.max(8.0, (item.totalMl / axisMaxMl) * plotH);
      final x = left + i * slot + (slot - barW) / 2;
      final y = bottom - barH;
      final r = math.min(7.0, barW / 2);
      canvas.drawRRect(
        RRect.fromRectAndCorners(
          Rect.fromLTWH(x, y, barW, barH),
          topLeft: Radius.circular(r),
          topRight: Radius.circular(r),
        ),
        Paint()
          ..color = item.totalMl == 0
              ? const Color(0xFFEFE2D6)
              : const Color(0xFFE9895B),
      );
      if (item.totalMl > 0 && (count <= 7 || i % 2 == 0 || item.totalMl == maxMl)) {
        final label = data.volumeUnit == VolumeUnit.oz
            ? mlToOz(item.totalMl.toDouble()).toStringAsFixed(1)
            : '${item.totalMl}';
        _drawCenteredText(
          canvas,
          label,
          Offset(x + barW / 2, y - 12),
          8.0,
          const Color(0xFF776354),
        );
      }
      if (i % showEvery == 0 || i == data.dailyMilk.length - 1) {
        _drawCenteredText(
          canvas,
          item.label,
          Offset(x + barW / 2, bottom + 5),
          8.0,
          const Color(0xFF8A7566),
        );
      }
    }
  }

  @override
  bool shouldRepaint(covariant _MilkBarChartPainter oldDelegate) =>
      oldDelegate.data != data;
}

class _TempChartPainter extends CustomPainter {
  _TempChartPainter(this.data);

  final MedicalReportData data;

  @override
  void paint(Canvas canvas, Size size) {
    final points = data.temperaturePoints;
    if (points.length < 2) return;
    const left = 40.0;
    const right = 14.0;
    const top = 16.0;
    final bottom = size.height - 20.0;
    final plotW = size.width - left - right;
    final plotH = bottom - top;
    const minC = 35.5;
    final maxC = math.max(
      39.0,
      points.fold<double>(38.0, (m, p) => math.max(m, p.celsius + 0.4)),
    );
    double yFor(double c) =>
        bottom - (((c - minC) / (maxC - minC)).clamp(0.0, 1.0) * plotH);

    canvas.drawLine(
      Offset(left, bottom),
      Offset(size.width - right, bottom),
      Paint()
        ..color = const Color(0xFFEFE2D6)
        ..strokeWidth = 1,
    );

    final threshY = yFor(37.5);
    final threshPaint = Paint()
      ..color = const Color(0xFFE9895B)
      ..strokeWidth = 1;
    for (var x = left; x < size.width - right; x += 8) {
      canvas.drawLine(
        Offset(x, threshY),
        Offset(math.min(x + 4, size.width - right), threshY),
        threshPaint,
      );
    }

    _drawText(
      canvas,
      formatTemperature(maxC, data.temperatureUnit),
      const Offset(0, top - 5),
      8,
      const Color(0xFF8A7566),
    );
    _drawText(
      canvas,
      data.temperatureUnit == TemperatureUnit.fahrenheit ? '99.5℉' : '37.5℃',
      Offset(0, threshY - 5),
      8,
      const Color(0xFFB85E33),
    );
    _drawText(
      canvas,
      formatTemperature(minC, data.temperatureUnit),
      Offset(0, bottom - 6),
      8,
      const Color(0xFF8A7566),
    );

    final coords = <Offset>[];
    for (var i = 0; i < points.length; i++) {
      final x = left + (plotW * i / (points.length - 1));
      coords.add(Offset(x, yFor(points[i].celsius)));
    }
    final path = Path()..moveTo(coords.first.dx, coords.first.dy);
    for (var i = 1; i < coords.length; i++) {
      path.lineTo(coords[i].dx, coords[i].dy);
    }
    canvas.drawPath(
      path,
      Paint()
        ..color = const Color(0xFFE9895B)
        ..style = PaintingStyle.stroke
        ..strokeWidth = 2.2
        ..strokeCap = StrokeCap.round
        ..strokeJoin = StrokeJoin.round,
    );

    for (var i = 0; i < points.length; i++) {
      final p = points[i];
      final pos = coords[i];
      canvas.drawCircle(
        pos,
        4.2,
        Paint()
          ..color = p.elevated ? const Color(0xFFB94A3B) : const Color(0xFF9CB380),
      );
      canvas.drawCircle(
        pos,
        4.2,
        Paint()
          ..color = const Color(0xFFFFFDF9)
          ..style = PaintingStyle.stroke
          ..strokeWidth = 1.4,
      );
      _drawCenteredText(
        canvas,
        formatTemperature(p.celsius, data.temperatureUnit),
        Offset(pos.dx, pos.dy - 14),
        8,
        p.elevated ? const Color(0xFFB94A3B) : const Color(0xFF5A4437),
        bold: true,
      );
      if (points.length <= 6 || i == 0 || i == points.length - 1 || i % 2 == 0) {
        _drawCenteredText(
          canvas,
          '${p.at.month}/${p.at.day}',
          Offset(pos.dx, bottom + 5),
          8,
          const Color(0xFF8A7566),
        );
      }
    }
  }

  @override
  bool shouldRepaint(covariant _TempChartPainter oldDelegate) =>
      oldDelegate.data != data;
}

void _drawText(
  Canvas canvas,
  String text,
  Offset offset,
  double fontSize,
  Color color,
) {
  final painter = TextPainter(
    text: TextSpan(
      text: text,
      style: TextStyle(fontSize: fontSize, color: color),
    ),
    textDirection: TextDirection.ltr,
  )..layout();
  painter.paint(canvas, offset);
}

void _drawCenteredText(
  Canvas canvas,
  String text,
  Offset centerTop,
  double fontSize,
  Color color, {
  bool bold = false,
}) {
  final painter = TextPainter(
    text: TextSpan(
      text: text,
      style: TextStyle(
        fontSize: fontSize,
        color: color,
        fontWeight: bold ? FontWeight.w700 : FontWeight.w400,
      ),
    ),
    textDirection: TextDirection.ltr,
  )..layout();
  painter.paint(canvas, Offset(centerTop.dx - painter.width / 2, centerTop.dy));
}

Color _hexColor(String hex) {
  final clean = hex.replaceFirst('#', '');
  return Color(int.parse('FF$clean', radix: 16));
}
