import 'dart:math' as math;

import 'package:flutter/material.dart';

import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/utils/units.dart';

enum GrowthTrendMetric { weight, height, head }

/// Human label for a chart metric.
String growthMetricLabel(GrowthTrendMetric metric) => switch (metric) {
      GrowthTrendMetric.weight => '体重',
      GrowthTrendMetric.height => '身高',
      GrowthTrendMetric.head => '头围',
    };

class GrowthChartPoint {
  const GrowthChartPoint({
    required this.at,
    required this.value,
    this.isBirth = false,
  });

  final DateTime at;
  final double value;
  final bool isBirth;
}

class GrowthTrendHelper {
  const GrowthTrendHelper._();

  static double? parseBirthMetric(BabyProfile baby, GrowthTrendMetric metric) {
    final raw = switch (metric) {
      GrowthTrendMetric.weight => baby.birthWeight,
      GrowthTrendMetric.height => baby.birthLength,
      GrowthTrendMetric.head => '',
    };
    if (raw.trim().isEmpty) return null;
    final match = RegExp(r'(\d+(?:\.\d+)?)').firstMatch(raw.trim());
    if (match == null) return null;
    return double.tryParse(match.group(1)!);
  }

  /// Builds chronologically sorted trend points from the baby's birth baseline
  /// and recorded [measurements] up to [endCutoff] (inclusive of that day).
  static List<GrowthChartPoint> buildPoints({
    required BabyProfile baby,
    required List<GrowthMeasurement> measurements,
    required GrowthTrendMetric metric,
    required GrowthTrendRange range,
    DateTime? endCutoff,
  }) {
    final cutoffEnd = endCutoff == null
        ? null
        : DateTime(endCutoff.year, endCutoff.month, endCutoff.day, 23, 59, 59);
    final points = <GrowthChartPoint>[];
    final birthVal = parseBirthMetric(baby, metric);
    if (birthVal != null) {
      final birthAt = DateTime(
        baby.birthday.year,
        baby.birthday.month,
        baby.birthday.day,
        10,
      );
      if (cutoffEnd == null || !birthAt.isAfter(cutoffEnd)) {
        points.add(GrowthChartPoint(at: birthAt, value: birthVal, isBirth: true));
      }
    }

    for (final m in measurements) {
      if (m.isDeleted) continue;
      if (cutoffEnd != null && m.measuredAt.isAfter(cutoffEnd)) continue;
      final v = switch (metric) {
        GrowthTrendMetric.weight => m.weightKg,
        GrowthTrendMetric.height => m.heightCm,
        GrowthTrendMetric.head => m.headCm,
      };
      if (v != null) {
        points.add(GrowthChartPoint(at: m.measuredAt, value: v));
      }
    }
    points.sort((a, b) => a.at.compareTo(b.at));

    if (range == GrowthTrendRange.all) return points;
    final refEnd = cutoffEnd ?? DateTime.now();
    final days = range == GrowthTrendRange.days90 ? 90 : 30;
    final rangeStart = refEnd.subtract(Duration(days: days));
    return points.where((p) => !p.at.isBefore(rangeStart)).toList();
  }

  static String rangeLabel(GrowthTrendRange range, {bool forReport = false}) {
    switch (range) {
      case GrowthTrendRange.days90:
        return forReport ? '近 3 个月' : '近 3 月';
      case GrowthTrendRange.days30:
        return forReport ? '近 1 个月' : '近 1 月';
      case GrowthTrendRange.all:
        return forReport ? '出生至报告截止日' : '全部';
    }
  }

  static String formatDelta(
    List<GrowthChartPoint> points,
    GrowthTrendMetric metric, {
    GrowthWeightUnit weightUnit = GrowthWeightUnit.kg,
  }) {
    if (points.length < 2) return '';
    final deltaKgOrCm = points.last.value - points.first.value;
    if (metric == GrowthTrendMetric.weight) {
      final converted = kgToWeightInput(deltaKgOrCm, weightUnit);
      final sign = converted >= 0 ? '+' : '';
      final suffix = weightUnit == GrowthWeightUnit.jin ? '斤' : 'kg';
      return '$sign${converted.toStringAsFixed(2)}$suffix';
    }
    final sign = deltaKgOrCm >= 0 ? '+' : '';
    return '$sign${deltaKgOrCm.toStringAsFixed(1)}cm';
  }

  static String formatMetricValue(
    double kgOrCm,
    GrowthTrendMetric metric, {
    GrowthWeightUnit weightUnit = GrowthWeightUnit.kg,
    bool includeUnit = false,
  }) {
    if (metric == GrowthTrendMetric.weight) {
      final v = kgToWeightInput(kgOrCm, weightUnit);
      final text = v.toStringAsFixed(2);
      if (!includeUnit) return text;
      return '$text${weightUnit == GrowthWeightUnit.jin ? '斤' : 'kg'}';
    }
    final text = kgOrCm.toStringAsFixed(1);
    return includeUnit ? '${text}cm' : text;
  }

  static (double min, double max) computeBounds(
    List<GrowthChartPoint> points,
    GrowthTrendMetric metric,
  ) {
    final values = points.map((p) => p.value).toList();
    var minVal = values.reduce(math.min);
    var maxVal = values.reduce(math.max);
    final minSpan = metric == GrowthTrendMetric.weight ? 0.4 : 2.0;
    if (maxVal - minVal < minSpan) {
      minVal -= minSpan / 2;
      maxVal += minSpan / 2;
    } else {
      final pad = (maxVal - minVal) * 0.14;
      minVal -= pad;
      maxVal += pad;
    }
    return (minVal, maxVal);
  }

  static String buildSvg({
    required List<GrowthChartPoint> points,
    required GrowthTrendMetric metric,
    GrowthWeightUnit weightUnit = GrowthWeightUnit.kg,
  }) {
    const width = 320.0;
    const height = 136.0;
    const left = 36.0;
    const right = 12.0;
    const top = 18.0;
    const bottom = 112.0;
    final color = metric == GrowthTrendMetric.weight ? '#E9895B' : '#9CB380';
    final ariaLabel = switch (metric) {
      GrowthTrendMetric.weight => '体重变化趋势图',
      GrowthTrendMetric.height => '身高变化趋势图',
      GrowthTrendMetric.head => '头围变化趋势图',
    };

    if (points.isEmpty) {
      return '<svg class="report-chart" viewBox="0 0 $width $height" role="img" aria-label="$ariaLabel">'
          '<text x="${width / 2}" y="70" text-anchor="middle" font-size="11" fill="#8A7566">还没有测量记录</text>'
          '</svg>';
    }

    final (minVal, maxVal) = computeBounds(points, metric);
    final startMs = points.first.at.millisecondsSinceEpoch;
    final endMs = points.last.at.millisecondsSinceEpoch;
    final spanMs = math.max(1, endMs - startMs);
    final plotW = width - left - right;
    final plotH = bottom - top;

    double xFor(DateTime dt) {
      if (points.length == 1 || startMs == endMs) {
        return left + plotW / 2;
      }
      return left + (dt.millisecondsSinceEpoch - startMs) / spanMs * plotW;
    }

    double yFor(double v) =>
        bottom - (v - minVal) / math.max(0.0001, maxVal - minVal) * plotH;

    final buf = StringBuffer()
      ..write(
        '<svg class="report-chart" viewBox="0 0 $width $height" role="img" aria-label="$ariaLabel">',
      )
      ..write(
        '<line x1="$left" y1="$bottom" x2="${width - right}" y2="$bottom" stroke="#EFE2D6" stroke-width="1"></line>',
      )
      ..write(
        '<line x1="$left" y1="$top" x2="${width - right}" y2="$top" stroke="#F5EBE2" stroke-width="1" stroke-dasharray="3 4"></line>',
      )
      ..write(
        '<line x1="$left" y1="${(top + bottom) / 2}" x2="${width - right}" y2="${(top + bottom) / 2}" stroke="#F5EBE2" stroke-width="1" stroke-dasharray="3 4"></line>',
      )
      ..write(
        '<text x="4" y="${top + 3}" font-size="7" fill="#8A7566">${formatMetricValue(maxVal, metric, weightUnit: weightUnit)}</text>',
      )
      ..write(
        '<text x="4" y="$bottom" font-size="7" fill="#8A7566">${formatMetricValue(minVal, metric, weightUnit: weightUnit)}</text>',
      );

    final pathParts = <String>[];
    final dotsBuf = StringBuffer();
    final valBuf = StringBuffer();
    // Same de-overlap rule as the on-screen painter: skip value labels
    // that would overprint a placed one (e.g. a measurement taken within
    // days of the birth point).
    final axisMinRect = Rect.fromLTWH(
      4,
      bottom - 7,
      _estimateTextWidth(
        formatMetricValue(minVal, metric, weightUnit: weightUnit),
        7,
      ),
      7,
    );
    final placedValueRects = <Rect>[
      Rect.fromLTWH(
        4,
        top + 3 - 7,
        _estimateTextWidth(
          formatMetricValue(maxVal, metric, weightUnit: weightUnit),
          7,
        ),
        7,
      ),
      axisMinRect,
    ];
    for (var i = 0; i < points.length; i++) {
      final p = points[i];
      final x = xFor(p.at);
      final y = yFor(p.value);
      pathParts.add('${i == 0 ? 'M' : 'L'}${x.toStringAsFixed(1)} ${y.toStringAsFixed(1)}');
      dotsBuf.write(
        '<circle cx="${x.toStringAsFixed(1)}" cy="${y.toStringAsFixed(1)}" r="3.4" fill="$color" stroke="#FFFDF9" stroke-width="1.6"></circle>',
      );
      final label = formatMetricValue(p.value, metric, weightUnit: weightUnit);
      final labelW = _estimateTextWidth(label, 7.5);
      final cx = _clampCenterX(x, labelW, width);
      final rect = Rect.fromLTWH(cx - labelW / 2, y - 14, labelW, 8);
      if (_labelCollides(rect, placedValueRects)) continue;
      placedValueRects.add(rect);
      valBuf.write(
        '<text x="${cx.toStringAsFixed(1)}" y="${(y - 7).toStringAsFixed(1)}" text-anchor="middle" font-size="7.5" font-weight="700" fill="#776354">$label</text>',
      );
    }

    if (points.length >= 2) {
      buf.write(
        '<path d="${pathParts.join(' ')}" fill="none" stroke="$color" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"></path>',
      );
    }
    buf.write(dotsBuf.toString());
    buf.write(valBuf.toString());

    String dateLabel(GrowthChartPoint p) =>
        p.isBirth ? '出生' : '${p.at.month}/${p.at.day}';

    // First/last date labels win over the mid label when points cluster
    // near the birth date (see painter).
    final dateCandidates = <int>[
      0,
      if (points.length > 1) points.length - 1,
      if (points.length > 2) points.length ~/ 2,
    ];
    final placedDateRects = <Rect>[axisMinRect];
    for (final idx in dateCandidates) {
      final label = dateLabel(points[idx]);
      final labelW = _estimateTextWidth(label, 7);
      final cx = _clampCenterX(xFor(points[idx].at), labelW, width);
      final rect = Rect.fromLTWH(cx - labelW / 2, 126 - 7, labelW, 7);
      if (_labelCollides(rect, placedDateRects)) continue;
      placedDateRects.add(rect);
      buf.write(
        '<text x="${cx.toStringAsFixed(1)}" y="126" text-anchor="middle" font-size="7" fill="#8A7566">$label</text>',
      );
    }

    buf.write('</svg>');
    return buf.toString();
  }
}

/// Clean dual-metric growth trend painter without WHO percentile bands.
class GrowthTrendChartPainter extends CustomPainter {
  GrowthTrendChartPainter({
    required this.points,
    required this.metric,
    this.weightUnit = GrowthWeightUnit.kg,
    this.lineColor,
    this.gridColor = const Color(0xFFEFE2D6),
    this.labelColor = const Color(0xFF8A7566),
    this.valueColor = const Color(0xFF776354),
    this.dotStrokeColor = const Color(0xFFFFFDF9),
  });

  final List<GrowthChartPoint> points;
  final GrowthTrendMetric metric;
  final GrowthWeightUnit weightUnit;
  final Color? lineColor;
  final Color gridColor;
  final Color labelColor;
  final Color valueColor;
  final Color dotStrokeColor;

  @override
  void paint(Canvas canvas, Size size) {
    if (points.isEmpty) {
      _drawCenteredText(
        canvas,
        '还没有测量记录',
        Offset(size.width / 2, size.height / 2 - 7),
        11.5,
        labelColor,
      );
      return;
    }

    const left = 36.0;
    const right = 12.0;
    const top = 18.0;
    // Reserve a little more room below the axis so the date labels sit
    // clear of the axis min label in the bottom-left corner.
    final bottom = size.height - 24.0;
    final plotW = math.max(1.0, size.width - left - right);
    final plotH = math.max(1.0, bottom - top);
    final color = lineColor ??
        (metric == GrowthTrendMetric.weight
            ? const Color(0xFFE9895B)
            : const Color(0xFF9CB380));

    final (minVal, maxVal) = GrowthTrendHelper.computeBounds(points, metric);
    final startMs = points.first.at.millisecondsSinceEpoch;
    final endMs = points.last.at.millisecondsSinceEpoch;
    final spanMs = math.max(1, endMs - startMs);

    double xFor(DateTime dt) {
      if (points.length == 1 || startMs == endMs) {
        return left + plotW / 2;
      }
      return left + (dt.millisecondsSinceEpoch - startMs) / spanMs * plotW;
    }

    double yFor(double v) =>
        bottom - (v - minVal) / math.max(0.0001, maxVal - minVal) * plotH;

    canvas.drawLine(
      Offset(left, bottom),
      Offset(size.width - right, bottom),
      Paint()
        ..color = gridColor
        ..strokeWidth = 1,
    );

    final dashPaint = Paint()
      ..color = gridColor.withValues(alpha: .75)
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

    // Axis labels occupy the left margin; reserve their rects so point
    // value/date labels near the edges never paint over them.
    final reservedRects = <Rect>[];
    for (final (text, offset) in <(String, Offset)>[
      (
        GrowthTrendHelper.formatMetricValue(maxVal, metric,
            weightUnit: weightUnit),
        const Offset(2, top - 5),
      ),
      (
        GrowthTrendHelper.formatMetricValue(minVal, metric,
            weightUnit: weightUnit),
        Offset(2, bottom - 7),
      ),
    ]) {
      final painter = _measureLabel(text, 8.0, labelColor);
      painter.paint(canvas, offset);
      reservedRects.add(
        Rect.fromLTWH(offset.dx, offset.dy, painter.width, painter.height),
      );
    }
    final axisMinRect = reservedRects.last;

    final coords = <Offset>[
      for (final p in points) Offset(xFor(p.at), yFor(p.value)),
    ];

    if (coords.length >= 2) {
      final path = Path()..moveTo(coords.first.dx, coords.first.dy);
      for (var i = 1; i < coords.length; i++) {
        path.lineTo(coords[i].dx, coords[i].dy);
      }
      canvas.drawPath(
        path,
        Paint()
          ..color = color
          ..style = PaintingStyle.stroke
          ..strokeWidth = 2.3
          ..strokeCap = StrokeCap.round
          ..strokeJoin = StrokeJoin.round,
      );
    }

    // Points taken shortly after birth sit almost on top of the birth
    // point, so their value labels would collide. Measure each label and
    // skip any that overlap an already placed one (dots/lines still draw).
    final placedValueRects = <Rect>[...reservedRects];
    for (var i = 0; i < points.length; i++) {
      final p = points[i];
      final pos = coords[i];
      canvas.drawCircle(pos, 3.8, Paint()..color = color);
      canvas.drawCircle(
        pos,
        3.8,
        Paint()
          ..color = dotStrokeColor
          ..style = PaintingStyle.stroke
          ..strokeWidth = 1.6,
      );
      final text = GrowthTrendHelper.formatMetricValue(
        p.value,
        metric,
        weightUnit: weightUnit,
      );
      final painter = _measureLabel(text, 8.2, valueColor, bold: true);
      final centerX = _clampCenterX(pos.dx, painter.width, size.width);
      final labelTop = (pos.dy - 14).clamp(0.0, size.height);
      final rect = Rect.fromLTWH(
        centerX - painter.width / 2,
        labelTop,
        painter.width,
        painter.height,
      );
      if (_labelCollides(rect, placedValueRects)) continue;
      placedValueRects.add(rect);
      painter.paint(
        canvas,
        Offset(centerX - painter.width / 2, labelTop),
      );
    }

    String dateLabel(GrowthChartPoint p) =>
        p.isBirth ? '出生' : '${p.at.month}/${p.at.day}';

    // Date labels: first/last win over the mid label. The mid point is
    // often a measurement taken days after birth, so its date sits a few
    // pixels from "出生" and the two used to overprint each other.
    final dateCandidates = <int>[
      0,
      if (points.length > 1) points.length - 1,
      if (points.length > 2) points.length ~/ 2,
    ];
    final placedDateRects = <Rect>[axisMinRect];
    for (final idx in dateCandidates) {
      final painter = _measureLabel(dateLabel(points[idx]), 8.0, labelColor);
      final centerX = _clampCenterX(coords[idx].dx, painter.width, size.width);
      final labelTop = bottom + 6;
      final rect = Rect.fromLTWH(
        centerX - painter.width / 2,
        labelTop,
        painter.width,
        painter.height,
      );
      if (_labelCollides(rect, placedDateRects)) continue;
      placedDateRects.add(rect);
      painter.paint(
        canvas,
        Offset(centerX - painter.width / 2, labelTop),
      );
    }
  }

  @override
  bool shouldRepaint(covariant GrowthTrendChartPainter oldDelegate) =>
      oldDelegate.points != points ||
      oldDelegate.metric != metric ||
      oldDelegate.weightUnit != weightUnit ||
      oldDelegate.lineColor != lineColor;
}

class GrowthSparklinePainter extends CustomPainter {
  GrowthSparklinePainter({
    required this.points,
    required this.color,
  });

  final List<GrowthChartPoint> points;
  final Color color;

  @override
  void paint(Canvas canvas, Size size) {
    if (points.length < 2) return;
    final values = points.map((p) => p.value).toList();
    final minVal = values.reduce(math.min);
    final maxVal = values.reduce(math.max);
    final span = math.max(0.01, maxVal - minVal);
    final path = Path();
    for (var i = 0; i < points.length; i++) {
      final x = i / (points.length - 1) * size.width;
      final y = size.height - 2 - (points[i].value - minVal) / span * (size.height - 4);
      if (i == 0) {
        path.moveTo(x, y);
      } else {
        path.lineTo(x, y);
      }
    }
    canvas.drawPath(
      path,
      Paint()
        ..color = color
        ..style = PaintingStyle.stroke
        ..strokeWidth = 1.5
        ..strokeCap = StrokeCap.round
        ..strokeJoin = StrokeJoin.round,
    );
  }

  @override
  bool shouldRepaint(covariant GrowthSparklinePainter oldDelegate) =>
      oldDelegate.points != points || oldDelegate.color != color;
}

TextPainter _measureLabel(
  String text,
  double fontSize,
  Color color, {
  bool bold = false,
}) {
  return TextPainter(
    text: TextSpan(
      text: text,
      style: TextStyle(
        fontSize: fontSize,
        fontWeight: bold ? FontWeight.w700 : FontWeight.w500,
        color: color,
      ),
    ),
    textDirection: TextDirection.ltr,
  )..layout();
}

/// Clamps a centered label so it stays fully inside the canvas instead of
/// spilling past the left/right edge (first/last points sit at the edges).
double _clampCenterX(double centerX, double labelWidth, double canvasWidth) {
  if (labelWidth >= canvasWidth) return canvasWidth / 2;
  return centerX.clamp(labelWidth / 2, canvasWidth - labelWidth / 2);
}

/// True when [rect] (with a small gap) hits any already placed label.
bool _labelCollides(Rect rect, List<Rect> placed, {double gap = 2}) =>
    placed.any((other) => rect.inflate(gap).overlaps(other));

void _drawCenteredText(
  Canvas canvas,
  String text,
  Offset centerTop,
  double fontSize,
  Color color, {
  bool bold = false,
}) {
  final painter = _measureLabel(text, fontSize, color, bold: bold);
  painter.paint(canvas, Offset(centerTop.dx - painter.width / 2, centerTop.dy));
}

/// Rough text width estimate for the SVG export, where no TextPainter
/// measurement is available: Latin glyphs ~0.62em, CJK glyphs ~1em.
double _estimateTextWidth(String text, double fontSize) => text.runes.fold(
      0.0,
      (sum, rune) => sum + (rune > 0xFF ? fontSize : fontSize * 0.62),
    );
