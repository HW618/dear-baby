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
    for (var i = 0; i < points.length; i++) {
      final p = points[i];
      final x = xFor(p.at);
      final y = yFor(p.value);
      pathParts.add('${i == 0 ? 'M' : 'L'}${x.toStringAsFixed(1)} ${y.toStringAsFixed(1)}');
      dotsBuf.write(
        '<circle cx="${x.toStringAsFixed(1)}" cy="${y.toStringAsFixed(1)}" r="3.4" fill="$color" stroke="#FFFDF9" stroke-width="1.6"></circle>',
      );
      valBuf.write(
        '<text x="${x.toStringAsFixed(1)}" y="${(y - 7).toStringAsFixed(1)}" text-anchor="middle" font-size="7.5" font-weight="700" fill="#776354">${formatMetricValue(p.value, metric, weightUnit: weightUnit)}</text>',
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

    if (points.length == 1) {
      final x = xFor(points.first.at).toStringAsFixed(1);
      buf.write(
        '<text x="$x" y="126" text-anchor="middle" font-size="7" fill="#8A7566">${dateLabel(points.first)}</text>',
      );
    } else {
      buf.write(
        '<text x="${xFor(points.first.at).toStringAsFixed(1)}" y="126" text-anchor="middle" font-size="7" fill="#8A7566">${dateLabel(points.first)}</text>',
      );
      if (points.length > 2) {
        final mid = points[points.length ~/ 2];
        buf.write(
          '<text x="${xFor(mid.at).toStringAsFixed(1)}" y="126" text-anchor="middle" font-size="7" fill="#8A7566">${dateLabel(mid)}</text>',
        );
      }
      buf.write(
        '<text x="${xFor(points.last.at).toStringAsFixed(1)}" y="126" text-anchor="middle" font-size="7" fill="#8A7566">${dateLabel(points.last)}</text>',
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
    final bottom = size.height - 22.0;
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

    _drawText(
      canvas,
      GrowthTrendHelper.formatMetricValue(maxVal, metric, weightUnit: weightUnit),
      const Offset(2, top - 5),
      8.0,
      labelColor,
    );
    _drawText(
      canvas,
      GrowthTrendHelper.formatMetricValue(minVal, metric, weightUnit: weightUnit),
      Offset(2, bottom - 6),
      8.0,
      labelColor,
    );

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
      _drawCenteredText(
        canvas,
        GrowthTrendHelper.formatMetricValue(
          p.value,
          metric,
          weightUnit: weightUnit,
        ),
        Offset(pos.dx, pos.dy - 14),
        8.2,
        valueColor,
        bold: true,
      );
    }

    String dateLabel(GrowthChartPoint p) =>
        p.isBirth ? '出生' : '${p.at.month}/${p.at.day}';

    if (points.length == 1) {
      _drawCenteredText(
        canvas,
        dateLabel(points.first),
        Offset(coords.first.dx, bottom + 5),
        8.0,
        labelColor,
      );
    } else {
      _drawCenteredText(
        canvas,
        dateLabel(points.first),
        Offset(coords.first.dx, bottom + 5),
        8.0,
        labelColor,
      );
      if (points.length > 2) {
        final midIdx = points.length ~/ 2;
        _drawCenteredText(
          canvas,
          dateLabel(points[midIdx]),
          Offset(coords[midIdx].dx, bottom + 5),
          8.0,
          labelColor,
        );
      }
      _drawCenteredText(
        canvas,
        dateLabel(points.last),
        Offset(coords.last.dx, bottom + 5),
        8.0,
        labelColor,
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
        fontWeight: bold ? FontWeight.w700 : FontWeight.w500,
        color: color,
      ),
    ),
    textDirection: TextDirection.ltr,
  )..layout();
  painter.paint(canvas, Offset(centerTop.dx - painter.width / 2, centerTop.dy));
}
