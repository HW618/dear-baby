import 'dart:convert';
import 'dart:io';
import 'dart:isolate';
import 'dart:math' as math;
import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter/services.dart' show rootBundle;

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/utils/units.dart';
import 'package:dear_baby/features/care/growth_chart.dart';

class DailyMilkStat {
  const DailyMilkStat({
    required this.day,
    required this.label,
    required this.totalMl,
    required this.bottleCount,
    required this.breastCount,
    required this.solidsCount,
  });

  final DateTime day;
  final String label;
  final int totalMl;
  final int bottleCount;
  final int breastCount;
  final int solidsCount;
}

class DailySleepStat {
  const DailySleepStat({
    required this.day,
    required this.label,
    required this.minutes,
  });

  final DateTime day;
  final String label;
  final int minutes;

  double get hours => minutes / 60.0;
}

class StoolColorStat {
  const StoolColorStat({
    required this.key,
    required this.name,
    required this.hex,
    required this.count,
    required this.isRiskColor,
  });

  final String key;
  final String name;
  final String hex;
  final int count;
  final bool isRiskColor;

  bool get alert => isRiskColor && count > 0;
}

class TemperaturePoint {
  const TemperaturePoint({
    required this.at,
    required this.label,
    required this.celsius,
    this.note,
  });

  final DateTime at;
  final String label;
  final double celsius;
  final String? note;

  bool get elevated => celsius >= 37.5;
}

class MedicalReportData {
  const MedicalReportData({
    required this.baby,
    required this.start,
    required this.end,
    required this.rangeLabel,
    required this.volumeUnit,
    required this.temperatureUnit,
    this.weightUnit = GrowthWeightUnit.kg,
    this.weightRange = GrowthTrendRange.all,
    this.heightRange = GrowthTrendRange.all,
    this.weightTrendPoints = const [],
    this.heightTrendPoints = const [],
    required this.recordersLabel,
    required this.dailyMilk,
    required this.dailySleep,
    required this.stoolCells,
    required this.temperaturePoints,
    required this.skinRecords,
    required this.medicineRecords,
    required this.spitUpRecords,
    required this.latestFeed,
    required this.totalPeeCount,
    required this.totalPoopCount,
    required this.rashCount,
    required this.generatedAt,
    this.healthDocuments = const [],
  });

  final BabyProfile baby;
  final DateTime start;
  final DateTime end;
  final String rangeLabel;
  final VolumeUnit volumeUnit;
  final TemperatureUnit temperatureUnit;
  final GrowthWeightUnit weightUnit;
  final GrowthTrendRange weightRange;
  final GrowthTrendRange heightRange;
  final List<GrowthChartPoint> weightTrendPoints;
  final List<GrowthChartPoint> heightTrendPoints;
  final String recordersLabel;
  final List<DailyMilkStat> dailyMilk;
  final List<DailySleepStat> dailySleep;
  final List<StoolColorStat> stoolCells;
  final List<TemperaturePoint> temperaturePoints;
  final List<CareRecord> skinRecords;
  final List<CareRecord> medicineRecords;
  final List<CareRecord> spitUpRecords;
  final CareRecord? latestFeed;
  final int totalPeeCount;
  final int totalPoopCount;
  final int rashCount;
  final DateTime generatedAt;
  final List<HealthDocument> healthDocuments;

  List<HealthDocument> get healthDocumentsInRange {
    final first = dateOnly(start);
    final last = dateOnly(end);
    final filtered = healthDocuments
        .where((doc) =>
            !dateOnly(doc.documentDate).isBefore(first) &&
            !dateOnly(doc.documentDate).isAfter(last))
        .toList()
      ..sort((a, b) => b.documentDate.compareTo(a.documentDate));
    return filtered;
  }

  int get dayCount => dailyMilk.length;

  int get totalMilkMl =>
      dailyMilk.fold(0, (sum, item) => sum + item.totalMl);

  int get avgMilkMl => dayCount == 0 ? 0 : (totalMilkMl / dayCount).round();

  int get totalBreastCount =>
      dailyMilk.fold(0, (sum, item) => sum + item.breastCount);

  int get totalSolidsCount =>
      dailyMilk.fold(0, (sum, item) => sum + item.solidsCount);

  int get totalSleepMinutes =>
      dailySleep.fold(0, (sum, item) => sum + item.minutes);

  int get avgSleepMinutes =>
      dayCount == 0 ? 0 : (totalSleepMinutes / dayCount).round();

  List<StoolColorStat> get abnormalStools =>
      stoolCells.where((cell) => cell.alert).toList();

  bool get hasAnyAbnormalStool => abnormalStools.isNotEmpty;

  String get dateSpanLabel =>
      '${formatFullDate(start)} – ${formatFullDate(end)}';

  factory MedicalReportData.fromStore(
    AppStore store, {
    required DateTime start,
    required DateTime end,
    required String rangeLabel,
    GrowthTrendRange weightRange = GrowthTrendRange.all,
    GrowthTrendRange heightRange = GrowthTrendRange.all,
    DateTime? now,
    List<HealthDocument> healthDocuments = const [],
  }) {
    final first = dateOnly(start);
    final last = dateOnly(end);
    final days = <DateTime>[];
    var cursor = first;
    while (!cursor.isAfter(last)) {
      days.add(cursor);
      cursor = cursor.add(const Duration(days: 1));
    }

    final rangeRecords = store.activeRecords.where((record) {
      final anchor = record.type == CareType.sleep && record.endAt != null
          ? dateOnly(record.endAt!)
          : dateOnly(record.at);
      return !anchor.isBefore(first) && !anchor.isAfter(last);
    }).toList();

    final dailyMilk = <DailyMilkStat>[];
    final dailySleep = <DailySleepStat>[];

    for (final day in days) {
      final label = '${day.month}/${day.day}';
      final dayFeeds = rangeRecords.where(
        (record) => record.type == CareType.feeding && isSameDate(record.at, day),
      );
      final bottleFeeds = dayFeeds.where(
        (record) =>
            record.feedingMethod == FeedingMethod.formula ||
            record.feedingMethod == FeedingMethod.bottle,
      );
      final breastCount = dayFeeds
          .where((record) => record.feedingMethod == FeedingMethod.breast)
          .length;
      final solidsCount = dayFeeds
          .where((record) => record.feedingMethod == FeedingMethod.solids)
          .length;
      final ml = bottleFeeds
          .fold<double>(0, (sum, r) => sum + (r.amountMl ?? 0))
          .round();
      dailyMilk.add(
        DailyMilkStat(
          day: day,
          label: label,
          totalMl: ml,
          bottleCount: bottleFeeds.length,
          breastCount: breastCount,
          solidsCount: solidsCount,
        ),
      );

      dailySleep.add(
        DailySleepStat(
          day: day,
          label: label,
          minutes: store.sleepMinutesOn(day),
        ),
      );
    }

    const stoolPalette = [
      ('金黄', '金黄', 0xFFE4B24E, false),
      ('黄绿', '黄绿', 0xFFB6B45B, false),
      ('墨绿', '墨绿', 0xFF526B3A, false),
      ('灰白', '灰白陶土', 0xFFD7CEC0, true),
      ('红色', '红色带血丝', 0xFFB94C45, true),
      ('黑色', '黑色', 0xFF2F2B2A, true),
    ];

    final stoolCountMap = <String, int>{
      for (final item in stoolPalette) item.$1: 0,
    };

    var totalPee = 0;
    var totalPoop = 0;
    var rashCount = 0;
    for (final record in rangeRecords) {
      if (record.type != CareType.diaper) continue;
      if (record.diaperKind == DiaperKind.pee ||
          record.diaperKind == DiaperKind.both) {
        totalPee += 1;
      }
      if (record.diaperKind == DiaperKind.poop ||
          record.diaperKind == DiaperKind.both) {
        totalPoop += 1;
        final color = record.stoolColor ?? '';
        for (final entry in stoolPalette) {
          if (color.contains(entry.$1)) {
            stoolCountMap[entry.$1] = (stoolCountMap[entry.$1] ?? 0) + 1;
            break;
          }
        }
      }
      if (record.rash) rashCount += 1;
    }

    final stoolCells = [
      for (final entry in stoolPalette)
        StoolColorStat(
          key: entry.$1,
          name: entry.$2,
          hex: '#${entry.$3.toRadixString(16).substring(2).toUpperCase()}',
          count: stoolCountMap[entry.$1] ?? 0,
          isRiskColor: entry.$4,
        ),
    ];

    final temps = rangeRecords
        .where(
          (record) =>
              record.type == CareType.temperature &&
              record.temperatureC != null,
        )
        .toList()
      ..sort((a, b) => a.at.compareTo(b.at));
    final temperaturePoints = temps
        .map(
          (r) => TemperaturePoint(
            at: r.at,
            label: '${r.at.month}/${r.at.day} ${formatClock(r.at)}',
            celsius: r.temperatureC!,
            note: r.note,
          ),
        )
        .toList();

    final skinRecords = rangeRecords
        .where((record) => record.type == CareType.skin)
        .toList()
      ..sort((a, b) => b.at.compareTo(a.at));

    final medicineRecords = rangeRecords
        .where((record) => record.type == CareType.medicine)
        .toList()
      ..sort((a, b) => b.at.compareTo(a.at));

    final spitUpRecords = rangeRecords
        .where((record) => record.type == CareType.spitUp)
        .toList()
      ..sort((a, b) => b.at.compareTo(a.at));

    final feedsInRange = rangeRecords
        .where((record) => record.type == CareType.feeding)
        .toList()
      ..sort((a, b) => b.at.compareTo(a.at));
    final latestFeed = feedsInRange.isEmpty ? null : feedsInRange.first;

    final recorderSet = <String>{
      for (final r in rangeRecords)
        if (r.recorder.trim().isNotEmpty) r.recorder.trim(),
    };
    if (recorderSet.isEmpty) {
      for (final m in store.members) {
        if (m.status != 'disabled' && m.name.trim().isNotEmpty) {
          recorderSet.add(m.name.trim());
        }
      }
    }

    final weightTrendPoints = GrowthTrendHelper.buildPoints(
      baby: store.baby,
      measurements: store.activeGrowthMeasurements,
      metric: GrowthTrendMetric.weight,
      range: weightRange,
      endCutoff: last,
    );
    final heightTrendPoints = GrowthTrendHelper.buildPoints(
      baby: store.baby,
      measurements: store.activeGrowthMeasurements,
      metric: GrowthTrendMetric.height,
      range: heightRange,
      endCutoff: last,
    );

    return MedicalReportData(
      baby: store.baby,
      start: first,
      end: last,
      rangeLabel: rangeLabel,
      volumeUnit: store.settings.volumeUnit,
      temperatureUnit: store.settings.temperatureUnit,
      weightUnit: store.settings.weightUnit,
      weightRange: weightRange,
      heightRange: heightRange,
      weightTrendPoints: weightTrendPoints,
      heightTrendPoints: heightTrendPoints,
      recordersLabel: recorderSet.isEmpty ? '妈妈' : recorderSet.join(' / '),
      dailyMilk: dailyMilk,
      dailySleep: dailySleep,
      stoolCells: stoolCells,
      temperaturePoints: temperaturePoints,
      skinRecords: skinRecords,
      medicineRecords: medicineRecords,
      spitUpRecords: spitUpRecords,
      latestFeed: latestFeed,
      totalPeeCount: totalPee,
      totalPoopCount: totalPoop,
      rashCount: rashCount,
      generatedAt: now ?? DateTime.now(),
      healthDocuments: healthDocuments,
    );
  }
}

class ReportPhoto {
  const ReportPhoto({required this.label, required this.dataUrl});

  final String label;
  final String dataUrl;
}

class VisitReportHtmlRenderer {
  static const String templateAssetPath = 'assets/templates/visit_report.html';

  static Future<String> loadTemplate() async {
    try {
      return await rootBundle.loadString(templateAssetPath);
    } catch (_) {
      final localFile = File(templateAssetPath);
      if (await localFile.exists()) {
        return await localFile.readAsString();
      }
      return _fallbackTemplate;
    }
  }

  static Future<String> render(
    MedicalReportData data, {
    List<ReportPhoto> abnormalPhotos = const [],
  }) async {
    final template = await loadTemplate();
    return renderWithTemplate(template, data, abnormalPhotos: abnormalPhotos);
  }

  static String renderWithTemplate(
    String template,
    MedicalReportData data, {
    List<ReportPhoto> abnormalPhotos = const [],
  }) {
    final photoGridHtml = abnormalPhotos.isEmpty
        ? ''
        : '<section class="rd-section">'
            '<h2>异常记录照片</h2>'
            '<p class="note">仅收录便便颜色异常、皮肤异常或喷射性吐奶时拍摄的照片，供就诊时对照说明。</p>'
            '<div class="photo-grid">'
            '${abnormalPhotos.map((p) => '<figure><img src="${p.dataUrl}" alt=""><figcaption>${_htmlEsc(p.label)}</figcaption></figure>').join()}'
            '</div>'
            '</section>';
    final initial = data.baby.name.isEmpty
        ? '宝'
        : data.baby.name.substring(0, 1);
    final generated =
        '${formatFullDate(data.generatedAt)} ${formatClock(data.generatedAt)}';

    final patientCells = [
      ('宝宝小名', data.baby.name),
      ('月龄', formatAge(data.baby.birthday)),
      ('性别', data.baby.sex),
      ('过敏原', data.baby.allergy.isEmpty ? '暂无' : data.baby.allergy),
      ('喂养方式', data.baby.feeding),
      ('家庭记录人', data.recordersLabel),
    ];
    final patientGridHtml = patientCells
        .map(
          (cell) =>
              '<div><span>${_htmlEsc(cell.$1)}</span><strong>${_htmlEsc(cell.$2)}</strong></div>',
        )
        .join('');

    final milkSvg = buildMilkChartSvg(data);
    final milkLegendHtml = [
      '<span><i style="background:#E9895B"></i>每日奶量 (${data.volumeUnit == VolumeUnit.oz ? 'oz' : 'ml'})</span>',
      '<span>累计 ${formatVolume(data.totalMilkMl.toDouble(), data.volumeUnit)}</span>',
      '<span>日均 ${formatVolume(data.avgMilkMl.toDouble(), data.volumeUnit)}</span>',
      if (data.totalBreastCount > 0) '<span>亲喂 ${data.totalBreastCount} 次</span>',
      if (data.totalSolidsCount > 0) '<span>辅食/水 ${data.totalSolidsCount} 次</span>',
    ].join('');

    final stoolGridHtml = data.stoolCells
        .map(
          (cell) =>
              '<div class="stool-cell${cell.alert ? ' alert' : ''}">'
              '<span class="stool-swatch" style="background:${cell.hex}"></span>'
              '<div><strong>${_htmlEsc(cell.name)}</strong><span>${cell.count} 次</span></div>'
              '</div>',
        )
        .join('');

    final abnormalNames =
        data.abnormalStools.map((cell) => cell.name).join('、');
    final stoolAlertHtml = data.hasAnyAbnormalStool
        ? '<p class="alert-note">提示：记录中出现了 ${_htmlEsc(abnormalNames)} 便便，建议就诊时主动告知医生。</p>'
        : '<p class="note">本周期未记录到灰白、带血丝或黑色便便。</p>';

    final maxSleepHours = math.max(
      14.0,
      data.dailySleep.fold<double>(
        0,
        (best, item) => math.max(best, item.hours),
      ),
    );
    final sleepBarsHtml = data.dailySleep.map((item) {
      final pct = ((item.hours / maxSleepHours) * 100).clamp(0, 100).round();
      return '<div class="rd-sleep-row">'
          '<span class="rd-day">${_htmlEsc(item.label)}</span>'
          '<span class="rd-sleep-bar"><i style="width:$pct%"></i></span>'
          '<strong>${item.hours.toStringAsFixed(1)}h</strong>'
          '</div>';
    }).join('');

    final growthTrendsHtml = buildGrowthTrendsHtml(data);
    final tempHtml = buildTempSectionHtml(data);
    final careObsHtml = buildCareObservationsHtml(data);
    final summaryHtml = buildSummaryListHtml(data);
    final healthArchiveHtml = buildHealthArchiveHtml(data);

    return template
        .replaceAll('{{BABY_NAME}}', _htmlEsc(data.baby.name))
        .replaceAll('{{BABY_INITIAL}}', _htmlEsc(initial))
        .replaceAll('{{RANGE_LABEL}}', _htmlEsc(data.rangeLabel))
        .replaceAll('{{DATE_SPAN}}', _htmlEsc(data.dateSpanLabel))
        .replaceAll('{{GENERATED_AT}}', _htmlEsc(generated))
        .replaceAll('{{PATIENT_GRID_HTML}}', patientGridHtml)
        .replaceAll('{{MILK_CHART_SVG}}', milkSvg)
        .replaceAll('{{MILK_LEGEND_HTML}}', milkLegendHtml)
        .replaceAll('{{GROWTH_TRENDS_HTML}}', growthTrendsHtml)
        .replaceAll('{{STOOL_GRID_HTML}}', stoolGridHtml)
        .replaceAll('{{STOOL_ALERT_HTML}}', stoolAlertHtml)
        .replaceAll('{{SLEEP_BARS_HTML}}', sleepBarsHtml)
        .replaceAll('{{TEMP_SECTION_HTML}}', tempHtml)
        .replaceAll('{{CARE_OBS_HTML}}', careObsHtml)
        .replaceAll('{{PHOTO_GRID_HTML}}', photoGridHtml)
        .replaceAll('{{SUMMARY_LIST_HTML}}', summaryHtml)
        .replaceAll('{{HEALTH_ARCHIVE_HTML}}', healthArchiveHtml);
  }

  static String buildMilkChartSvg(MedicalReportData data) {
    const width = 520.0;
    const height = 180.0;
    const left = 46.0;
    const right = 12.0;
    const top = 24.0;
    const bottom = 148.0;
    const plotW = width - left - right;
    const plotH = bottom - top;

    final maxMl = data.dailyMilk.fold<int>(0, (m, e) => math.max(m, e.totalMl));
    final axisMaxMl = math.max(240, ((maxMl + 99) ~/ 100) * 100);
    final maxDisplay = data.volumeUnit == VolumeUnit.oz
        ? '${mlToOz(axisMaxMl.toDouble()).toStringAsFixed(1)}oz'
        : '${axisMaxMl}ml';
    final midDisplay = data.volumeUnit == VolumeUnit.oz
        ? '${mlToOz(axisMaxMl / 2).toStringAsFixed(1)}oz'
        : '${(axisMaxMl / 2).round()}ml';

    final count = math.max(1, data.dailyMilk.length);
    final slot = plotW / count;
    final barW = math.min(34.0, math.max(10.0, slot * 0.56));
    final showEveryLabel = count > 8 ? 2 : 1;

    final buf = StringBuffer()
      ..write(
        '<svg class="report-chart" viewBox="0 0 $width $height" role="img" aria-label="每日奶量趋势柱状图">',
      )
      ..write(
        '<line x1="$left" y1="$bottom" x2="${width - right}" y2="$bottom" stroke="#EFE2D6" stroke-width="1"></line>',
      )
      ..write(
        '<line x1="$left" y1="${top + plotH / 2}" x2="${width - right}" y2="${top + plotH / 2}" stroke="#F5EBE2" stroke-width="1" stroke-dasharray="3 4"></line>',
      )
      ..write(
        '<line x1="$left" y1="$top" x2="${width - right}" y2="$top" stroke="#F5EBE2" stroke-width="1" stroke-dasharray="3 4"></line>',
      )
      ..write(
        '<text x="4" y="${top + 4}" font-size="9" fill="#8A7566">$maxDisplay</text>',
      )
      ..write(
        '<text x="4" y="${top + plotH / 2 + 4}" font-size="9" fill="#8A7566">$midDisplay</text>',
      )
      ..write(
        '<text x="4" y="$bottom" font-size="9" fill="#8A7566">0</text>',
      );

    for (var i = 0; i < data.dailyMilk.length; i++) {
      final item = data.dailyMilk[i];
      final ratio = axisMaxMl == 0 ? 0.0 : item.totalMl / axisMaxMl;
      final barH = item.totalMl == 0
          ? 3.0
          : math.max(10.0, ratio * plotH);
      final x = left + i * slot + (slot - barW) / 2;
      final y = bottom - barH;
      final rx = math.min(8.0, barW / 2);
      final fill = item.totalMl == 0 ? '#EFE2D6' : '#E9895B';
      buf.write(
        '<rect x="${x.toStringAsFixed(1)}" y="${y.toStringAsFixed(1)}" width="${barW.toStringAsFixed(1)}" height="${barH.toStringAsFixed(1)}" rx="${rx.toStringAsFixed(1)}" fill="$fill"></rect>',
      );
      final valueLabel = data.volumeUnit == VolumeUnit.oz
          ? mlToOz(item.totalMl.toDouble()).toStringAsFixed(1)
          : '${item.totalMl}';
      if (item.totalMl > 0 && (count <= 7 || i % 2 == 0 || item.totalMl == maxMl)) {
        buf.write(
          '<text x="${(x + barW / 2).toStringAsFixed(1)}" y="${(y - 5).toStringAsFixed(1)}" text-anchor="middle" font-size="9" fill="#776354">$valueLabel</text>',
        );
      }
      if (i % showEveryLabel == 0 || i == data.dailyMilk.length - 1) {
        buf.write(
          '<text x="${(x + barW / 2).toStringAsFixed(1)}" y="${bottom + 16}" text-anchor="middle" font-size="9" fill="#8A7566">${_htmlEsc(item.label)}</text>',
        );
      }
    }
    buf.write('</svg>');
    return buf.toString();
  }

  static String buildGrowthTrendsHtml(MedicalReportData data) {
    String cardFor({
      required String title,
      required List<GrowthChartPoint> points,
      required GrowthTrendMetric metric,
      required GrowthTrendRange range,
    }) {
      final rangeText = GrowthTrendHelper.rangeLabel(range, forReport: true);
      final delta = GrowthTrendHelper.formatDelta(
        points,
        metric,
        weightUnit: data.weightUnit,
      );
      final meta = delta.isEmpty ? rangeText : '$rangeText · $delta';
      final svg = GrowthTrendHelper.buildSvg(
        points: points,
        metric: metric,
        weightUnit: data.weightUnit,
      );
      return '<section class="rd-section">'
          '<h2>${_htmlEsc(title)}</h2>'
          '<div class="report-trend">'
          '<div class="rt-head"><strong>${_htmlEsc(title)}</strong><span>${_htmlEsc(meta)}</span></div>'
          '$svg'
          '</div>'
          '</section>';
    }

    return cardFor(
          title: '体重变化趋势',
          points: data.weightTrendPoints,
          metric: GrowthTrendMetric.weight,
          range: data.weightRange,
        ) +
        cardFor(
          title: '身高变化趋势',
          points: data.heightTrendPoints,
          metric: GrowthTrendMetric.height,
          range: data.heightRange,
        );
  }

  static String buildTempSectionHtml(MedicalReportData data) {
    final points = data.temperaturePoints;
    if (points.isEmpty) {
      return '<p class="note">本周期内暂无体温测量记录。</p>';
    }
    final buf = StringBuffer();
    if (points.length >= 2) {
      const width = 520.0;
      const height = 150.0;
      const left = 44.0;
      const right = 18.0;
      const top = 20.0;
      const bottom = 118.0;
      const plotW = width - left - right;
      const plotH = bottom - top;
      const minC = 35.5;
      final maxC = math.max(
        39.0,
        points.fold<double>(38.0, (m, p) => math.max(m, p.celsius + 0.4)),
      );
      double yFor(double c) {
        final ratio = ((c - minC) / (maxC - minC)).clamp(0.0, 1.0);
        return bottom - ratio * plotH;
      }

      final thresholdY = yFor(37.5);
      final thresholdLabel = data.temperatureUnit == TemperatureUnit.fahrenheit
          ? '99.5℉'
          : '37.5℃';
      final topLabel = formatTemperature(maxC, data.temperatureUnit);
      final lowLabel = formatTemperature(minC, data.temperatureUnit);

      buf.write(
        '<svg class="report-chart" viewBox="0 0 $width $height" role="img" aria-label="体温变化趋势图">',
      );
      buf.write(
        '<line x1="$left" y1="$bottom" x2="${width - right}" y2="$bottom" stroke="#EFE2D6" stroke-width="1"></line>',
      );
      buf.write(
        '<line x1="$left" y1="${thresholdY.toStringAsFixed(1)}" x2="${width - right}" y2="${thresholdY.toStringAsFixed(1)}" stroke="#E9895B" stroke-width="1" stroke-dasharray="4 4"></line>',
      );
      buf.write(
        '<text x="4" y="${top + 4}" font-size="8.5" fill="#8A7566">$topLabel</text>',
      );
      buf.write(
        '<text x="4" y="${(thresholdY + 3).toStringAsFixed(1)}" font-size="8.5" fill="#B85E33">$thresholdLabel</text>',
      );
      buf.write(
        '<text x="4" y="$bottom" font-size="8.5" fill="#8A7566">$lowLabel</text>',
      );

      final coords = <(double, double)>[];
      for (var i = 0; i < points.length; i++) {
        final x = points.length == 1
            ? left + plotW / 2
            : left + (plotW * i / (points.length - 1));
        final y = yFor(points[i].celsius);
        coords.add((x, y));
      }
      final pathPoints =
          coords.map((c) => '${c.$1.toStringAsFixed(1)},${c.$2.toStringAsFixed(1)}').join(' ');
      buf.write(
        '<polyline fill="none" stroke="#E9895B" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round" points="$pathPoints"></polyline>',
      );
      for (var i = 0; i < points.length; i++) {
        final p = points[i];
        final c = coords[i];
        final dotColor = p.elevated ? '#B94A3B' : '#9CB380';
        final valText = formatTemperature(p.celsius, data.temperatureUnit);
        buf.write(
          '<circle cx="${c.$1.toStringAsFixed(1)}" cy="${c.$2.toStringAsFixed(1)}" r="4.2" fill="$dotColor" stroke="#FFFDF9" stroke-width="1.5"></circle>',
        );
        buf.write(
          '<text x="${c.$1.toStringAsFixed(1)}" y="${(c.$2 - 8).toStringAsFixed(1)}" text-anchor="middle" font-size="8.5" font-weight="700" fill="${p.elevated ? '#B94A3B' : '#5A4437'}">$valText</text>',
        );
        if (points.length <= 6 || i == 0 || i == points.length - 1 || i % 2 == 0) {
          buf.write(
            '<text x="${c.$1.toStringAsFixed(1)}" y="${bottom + 16}" text-anchor="middle" font-size="8" fill="#8A7566">${_htmlEsc('${p.at.month}/${p.at.day}')}</text>',
          );
        }
      }
      buf.write('</svg>');
    }
    buf.write('<div class="rd-list">');
    for (final p in points.reversed) {
      final noteSuffix = (p.note != null && p.note!.isNotEmpty) ? ' · ${p.note}' : '';
      final valText = formatTemperature(p.celsius, data.temperatureUnit);
      buf.write(
        '<div class="rd-list-row"><span>${_htmlEsc(p.label)}${_htmlEsc(noteSuffix)}</span>'
        '<strong style="color:${p.elevated ? '#B94A3B' : '#3E2C23'}">${_htmlEsc(valText)}</strong></div>',
      );
    }
    buf.write('</div>');
    return buf.toString();
  }

  static String buildCareObservationsHtml(MedicalReportData data) {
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
      return '<p class="note">本周期未记录皮肤异常、用药或吐奶情况。</p>';
    }
    return '<div class="rd-list">${rows.map((row) => '<div class="rd-list-row"><span>${_htmlEsc(row.$1)}</span><span>${_htmlEsc(row.$2)}</span></div>').join('')}</div>';
  }

  static String buildHealthArchiveHtml(MedicalReportData data) {
    final docs = data.healthDocumentsInRange;
    if (docs.isEmpty) return '';
    final rows = docs
        .map((doc) => '<div class="rd-list-row">'
            '<span>${_htmlEsc(_healthDocTypeLabel(doc.docType))} · ${_htmlEsc(doc.title)}</span>'
            '<span>${_htmlEsc('${doc.documentDate.year}-${_two(doc.documentDate.month)}-${_two(doc.documentDate.day)}')}'
            '${(doc.organization ?? '').trim().isEmpty ? '' : ' · ${_htmlEsc(doc.organization!.trim())}'}</span>'
            '</div>')
        .join();
    return '<section class="rd-section"><h2>健康档案索引</h2>'
        '<p class="note">仅列出报告周期内的档案元数据，文件内容请在 App「健康档案」中打开。</p>'
        '<div class="rd-list">$rows</div></section>';
  }

  static String _healthDocTypeLabel(HealthDocType type) {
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

  static String _two(int value) => value.toString().padLeft(2, '0');

  static String buildSummaryListHtml(MedicalReportData data) {
    final latestFeedText = data.latestFeed == null
        ? '—'
        : _feedSummary(data.latestFeed!, data.volumeUnit);
    final abnormalText = <String>[
      if (data.hasAnyAbnormalStool)
        '异常便色：${data.abnormalStools.map((e) => e.name).join('、')}',
      if (data.temperaturePoints.any((p) => p.elevated))
        '偏高体温：${formatTemperature(data.temperaturePoints.map((e) => e.celsius).reduce(math.max), data.temperatureUnit)}',
      if (data.rashCount > 0) '红屁屁 ${data.rashCount} 次',
    ];
    final rows = <(String, String)>[
      ('最近一次喂养', latestFeedText),
      ('周期排泄统计', '嘘嘘 ${data.totalPeeCount} 次 · 便便 ${data.totalPoopCount} 次'),
      ('日均睡眠时长', '${(data.avgSleepMinutes / 60).toStringAsFixed(1)} h / 天'),
      ('需要留意的状况', abnormalText.isEmpty ? '暂未发现明显异常标注' : abnormalText.join('；')),
    ];
    return rows
        .map(
          (r) =>
              '<div class="rd-list-row"><span>${_htmlEsc(r.$1)}</span><span>${_htmlEsc(r.$2)}</span></div>',
        )
        .join('');
  }

  static String _feedSummary(CareRecord record, VolumeUnit unit) {
    final time = '${record.at.month}/${record.at.day} ${formatClock(record.at)}';
    if (record.feedingMethod == FeedingMethod.breast) {
      final mins =
          (((record.leftSeconds ?? 0) + (record.rightSeconds ?? 0)) / 60).ceil();
      return '$time · 亲喂 $mins分';
    }
    if (record.feedingMethod == FeedingMethod.solids) {
      return '$time · 辅食 ${record.foodName ?? ''}';
    }
    return '$time · ${feedingMethodLabel(record.feedingMethod)} ${formatVolume(record.amountMl ?? 0, unit)}';
  }

  static String _htmlEsc(String input) => input
      .replaceAll('&', '&amp;')
      .replaceAll('<', '&lt;')
      .replaceAll('>', '&gt;')
      .replaceAll('"', '&quot;')
      .replaceAll("'", '&#39;');

  static const String _fallbackTemplate = '''<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8" />
<title>{{BABY_NAME}} · 健康报告</title>
<style>
body{font-family:"PingFang SC","Noto Sans SC",sans-serif;background:#FFFDF9;color:#3E2C23;margin:0;padding:16px}
.report-doc{max-width:680px;margin:0 auto}
.rd-patient{display:grid;grid-template-columns:1fr 1fr;gap:8px;background:#FDF4E8;padding:12px;border-radius:12px}
.rd-section{margin-top:14px;padding-top:12px;border-top:1px solid #EFE2D6}
.stool-grid{display:grid;grid-template-columns:repeat(3,1fr);gap:6px}
.stool-cell{display:flex;align-items:center;gap:6px;padding:6px;background:#FDF4E8;border-radius:8px}
.stool-cell.alert{background:#F9E4DF}
.stool-swatch{width:16px;height:16px;border-radius:4px}
.rd-sleep-row{display:flex;align-items:center;gap:8px;margin-bottom:6px}
.rd-sleep-bar{flex:1;height:8px;background:#EDF2E5;border-radius:99px;overflow:hidden}
.rd-sleep-bar i{display:block;height:100%;background:#9CB380}
.rd-list-row{display:flex;justify-content:space-between;padding:5px 0;border-bottom:1px dashed #EFE2D6}
</style>
</head>
<body>
<main class="report-doc">
<div class="rd-brand"><span class="rd-brand-mark">{{BABY_INITIAL}}</span><div><div class="rd-kicker">QINQIN BABY · VISIT REPORT</div></div></div>
<h1>{{BABY_NAME}} · 生长发育记录</h1>
<p>报告范围：{{RANGE_LABEL}}（{{DATE_SPAN}}） · 生成于 {{GENERATED_AT}}</p>
<section class="rd-patient">{{PATIENT_GRID_HTML}}</section>
<section class="rd-section"><h2>每日奶量趋势</h2>{{MILK_CHART_SVG}}<div class="report-legend">{{MILK_LEGEND_HTML}}</div></section>
{{GROWTH_TRENDS_HTML}}
<section class="rd-section"><h2>排便异常色卡统计</h2><div class="stool-grid">{{STOOL_GRID_HTML}}</div>{{STOOL_ALERT_HTML}}</section>
<section class="rd-section"><h2>每日睡眠时长</h2>{{SLEEP_BARS_HTML}}</section>
<section class="rd-section"><h2>体温记录与变化</h2>{{TEMP_SECTION_HTML}}</section>
<section class="rd-section"><h2>皮肤观察与用药 / 吐奶</h2>{{CARE_OBS_HTML}}</section>
<section class="rd-section"><h2>周期记录摘要</h2><div class="rd-list">{{SUMMARY_LIST_HTML}}</div></section>
{{HEALTH_ARCHIVE_HTML}}
<footer class="rd-footer">本报告由「亲亲宝贝」家庭记录自动汇总生成，仅供就诊沟通参考，不能替代医生诊断。</footer>
</main>
</body>
</html>''';
}

/// Pure-Dart multi-page A4 PDF encoder that embeds high-DPI report slices so
/// Chinese typography, vector charts, and color swatches match the HTML report
/// cleanly across mobile platforms without requiring native WebView printing.
class VisitReportPdfEncoder {
  static Future<Uint8List> imageToPdfBytes(ui.Image image) async {
    final byteData =
        await image.toByteData(format: ui.ImageByteFormat.rawRgba);
    if (byteData == null) {
      throw StateError('Failed to extract RGBA bytes from report image');
    }
    final rgba = byteData.buffer.asUint8List();
    final width = image.width;
    final height = image.height;
    // Pixel conversion + zlib are CPU-bound; keep them off the UI isolate.
    return Isolate.run(() => _encodeRgbaToPdf(rgba, width, height));
  }

  static Uint8List _encodeRgbaToPdf(Uint8List rgba, int width, int height) {
    // A4 page 595 x 842 pt with 24pt horizontal/vertical margins -> content ratio 547:794.
    const contentRatio = 794.0 / 547.0;
    final sliceHeight = math.max(1, (width * contentRatio).round());
    final pages = <({int width, int height, Uint8List rgbBytes})>[];

    for (var yStart = 0; yStart < height; yStart += sliceHeight) {
      final currentH = math.min(sliceHeight, height - yStart);
      final rgb = Uint8List(width * sliceHeight * 3);
      // Fill background white (#FFFFFF) for trailing whitespace on last page.
      rgb.fillRange(0, rgb.length, 255);
      for (var y = 0; y < currentH; y++) {
        final srcRow = ((yStart + y) * width) * 4;
        final dstRow = (y * width) * 3;
        for (var x = 0; x < width; x++) {
          final si = srcRow + x * 4;
          final di = dstRow + x * 3;
          final a = rgba[si + 3] / 255.0;
          rgb[di] = (rgba[si] * a + 255 * (1 - a)).round().clamp(0, 255);
          rgb[di + 1] =
              (rgba[si + 1] * a + 255 * (1 - a)).round().clamp(0, 255);
          rgb[di + 2] =
              (rgba[si + 2] * a + 255 * (1 - a)).round().clamp(0, 255);
        }
      }
      pages.add((width: width, height: sliceHeight, rgbBytes: rgb));
    }
    return encodeRgbPagesToPdf(pages);
  }

  static Uint8List encodeRgbPagesToPdf(
    List<({int width, int height, Uint8List rgbBytes})> pages,
  ) {
    if (pages.isEmpty) {
      throw ArgumentError('PDF must contain at least one page');
    }
    const pageW = 595.0;
    const pageH = 842.0;
    const margin = 24.0;
    final drawW = pageW - margin * 2;
    final drawH = pageH - margin * 2;

    final out = BytesBuilder(copy: false);
    void writeAscii(String s) => out.add(latin1.encode(s));

    writeAscii('%PDF-1.4\n%\xE2\xE3\xCF\xD3\n');

    final offsets = <int>[0]; // 1-based object index

    int nextObjectId() {
      offsets.add(out.length);
      return offsets.length - 1;
    }

    // Reserve object IDs:
    // 1 = Catalog, 2 = Pages, then per page: (contentId, imageId, pageId)
    final pageCount = pages.length;
    final pageIds = <int>[];
    for (var i = 0; i < pageCount; i++) {
      pageIds.add(3 + i * 3 + 2);
    }

    // Object 1: Catalog
    nextObjectId();
    writeAscii('1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n');

    // Object 2: Pages
    nextObjectId();
    final kids = pageIds.map((id) => '$id 0 R').join(' ');
    writeAscii('2 0 obj\n<< /Type /Pages /Kids [$kids] /Count $pageCount >>\nendobj\n');

    final codec = ZLibCodec();
    for (var i = 0; i < pageCount; i++) {
      final page = pages[i];
      final contentId = 3 + i * 3;
      final imageId = contentId + 1;
      final pageId = contentId + 2;

      final streamText =
          'q\n${drawW.toStringAsFixed(2)} 0 0 ${drawH.toStringAsFixed(2)} ${margin.toStringAsFixed(2)} ${margin.toStringAsFixed(2)} cm\n/Im$i Do\nQ\n';
      final streamBytes = latin1.encode(streamText);

      // Content stream object
      nextObjectId();
      writeAscii('$contentId 0 obj\n<< /Length ${streamBytes.length} >>\nstream\n');
      out.add(streamBytes);
      writeAscii('\nendstream\nendobj\n');

      // Image XObject
      final compressed = Uint8List.fromList(codec.encode(page.rgbBytes));
      nextObjectId();
      writeAscii(
        '$imageId 0 obj\n'
        '<< /Type /XObject /Subtype /Image /Width ${page.width} /Height ${page.height} '
        '/ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /FlateDecode /Length ${compressed.length} >>\n'
        'stream\n',
      );
      out.add(compressed);
      writeAscii('\nendstream\nendobj\n');

      // Page object
      nextObjectId();
      writeAscii(
        '$pageId 0 obj\n'
        '<< /Type /Page /Parent 2 0 R /MediaBox [0 0 ${pageW.toStringAsFixed(0)} ${pageH.toStringAsFixed(0)}] '
        '/Resources << /XObject << /Im$i $imageId 0 R >> >> '
        '/Contents $contentId 0 R >>\n'
        'endobj\n',
      );
    }

    final xrefOffset = out.length;
    writeAscii('xref\n0 ${offsets.length}\n');
    writeAscii('0000000000 65535 f \n');
    for (var i = 1; i < offsets.length; i++) {
      writeAscii('${offsets[i].toString().padLeft(10, '0')} 00000 n \n');
    }
    writeAscii(
      'trailer\n<< /Size ${offsets.length} /Root 1 0 R >>\n'
      'startxref\n$xrefOffset\n%%EOF\n',
    );
    return out.toBytes();
  }
}
