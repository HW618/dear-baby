import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:dear_baby/features/care/growth_chart.dart';

GrowthChartPoint _point(DateTime at, double value, {bool isBirth = false}) =>
    GrowthChartPoint(at: at, value: value, isBirth: isBirth);

void main() {
  group('GrowthTrendHelper.buildSvg label de-overlap', () {
    test('skips labels that would overprint the birth labels', () {
      // Birth point plus a measurement one day later: both points share
      // (almost) the same x, so the second value label and the mid date
      // label used to paint on top of "出生" / the birth value.
      final points = [
        _point(DateTime(2026, 10, 10, 10), 3.40, isBirth: true),
        _point(DateTime(2026, 10, 11, 10), 3.42),
        _point(DateTime(2026, 12, 20, 10), 6.00),
      ];

      final svg = GrowthTrendHelper.buildSvg(
        points: points,
        metric: GrowthTrendMetric.weight,
      );

      expect(svg, contains('出生'));
      expect(svg, contains('12/20'));
      expect(svg, contains('3.40'));
      expect(svg, contains('6.00'));
      // Colliding labels are dropped instead of overprinting.
      expect(svg, isNot(contains('10/11')));
      expect(svg, isNot(contains('3.42')));
    });

    test('keeps labels when points are well spread out', () {
      final points = [
        _point(DateTime(2026, 10, 10, 10), 3.40, isBirth: true),
        _point(DateTime(2026, 11, 9, 10), 4.80),
        _point(DateTime(2026, 12, 20, 10), 6.00),
      ];

      final svg = GrowthTrendHelper.buildSvg(
        points: points,
        metric: GrowthTrendMetric.weight,
      );

      expect(svg, contains('出生'));
      expect(svg, contains('11/9'));
      expect(svg, contains('12/20'));
      expect(svg, contains('3.40'));
      expect(svg, contains('4.80'));
      expect(svg, contains('6.00'));
    });
  });

  testWidgets('painter draws clustered points without throwing',
      (tester) async {
    final points = [
      _point(DateTime(2026, 10, 10, 10), 3.40, isBirth: true),
      _point(DateTime(2026, 10, 11, 10), 3.42),
      _point(DateTime(2026, 12, 20, 10), 6.00),
    ];

    await tester.pumpWidget(
      MaterialApp(
        home: SizedBox(
          width: 320,
          height: 164,
          child: CustomPaint(
            painter: GrowthTrendChartPainter(
              points: points,
              metric: GrowthTrendMetric.weight,
            ),
          ),
        ),
      ),
    );

    expect(tester.takeException(), isNull);
  });
}
