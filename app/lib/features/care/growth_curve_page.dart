import 'package:flutter/material.dart';

import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/utils/units.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/features/care/growth_chart.dart';
import 'package:dear_baby/features/care/growth_sheet.dart';

class GrowthCurvePage extends StatefulWidget {
  const GrowthCurvePage({super.key, this.embedded = false});

  /// When true the page renders without its own back/title bar so it can be
  /// embedded as the growth-center curve segment.
  final bool embedded;

  @override
  State<GrowthCurvePage> createState() => _GrowthCurvePageState();
}

class _GrowthCurvePageState extends State<GrowthCurvePage> {
  GrowthTrendRange _weightRange = GrowthTrendRange.all;
  GrowthTrendRange _heightRange = GrowthTrendRange.all;

  @override
  Widget build(BuildContext context) {
    final store = StoreProvider.of(context);
    final palette = AppPalette.of(context);
    final weightUnit = store.settings.weightUnit;
    final latestWeight = store.latestGrowth(metric: 'weight');
    final latestHeight = store.latestGrowth(metric: 'height');
    final latestHead = store.latestGrowth(metric: 'head');
    final measurements = store.activeGrowthMeasurements;

    final weightPoints = GrowthTrendHelper.buildPoints(
      baby: store.baby,
      measurements: measurements,
      metric: GrowthTrendMetric.weight,
      range: _weightRange,
    );
    final heightPoints = GrowthTrendHelper.buildPoints(
      baby: store.baby,
      measurements: measurements,
      metric: GrowthTrendMetric.height,
      range: _heightRange,
    );

    return Scaffold(
      body: SafeArea(
        child: Column(
          children: [
            if (!widget.embedded)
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
                            '生长曲线',
                            style: TextStyle(
                              fontSize: 22,
                              fontWeight: FontWeight.w700,
                              color: palette.ink,
                            ),
                          ),
                          Text(
                            '身高与体重变化 · 不含百分位参考带',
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
              child: ListView(
                padding: const EdgeInsets.fromLTRB(16, 10, 16, 20),
                children: [
                  Row(
                    crossAxisAlignment: CrossAxisAlignment.end,
                    children: [
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(
                              '${store.baby.name}的成长',
                              style: TextStyle(
                                fontSize: 20,
                                fontWeight: FontWeight.w800,
                                color: palette.ink,
                              ),
                            ),
                            const SizedBox(height: 2),
                            Text(
                              '默认取出生至今天的全部测量 · 双折线独立范围',
                              style: TextStyle(
                                fontSize: 11,
                                color: palette.muted,
                              ),
                            ),
                          ],
                        ),
                      ),
                      Container(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 10,
                          vertical: 4,
                        ),
                        decoration: BoxDecoration(
                          color: palette.sageSoft,
                          borderRadius: BorderRadius.circular(99),
                        ),
                        child: Text(
                          formatAge(store.baby.birthday),
                          style: TextStyle(
                            fontSize: 11,
                            fontWeight: FontWeight.w700,
                            color: palette.sageInk,
                          ),
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 12),
                  Row(
                    children: [
                      Expanded(
                        child: _summaryPill(
                          palette,
                          label: '最新体重',
                          value: latestWeight?.weightKg != null
                              ? formatGrowthWeight(
                                  latestWeight!.weightKg!,
                                  weightUnit,
                                )
                              : '—',
                        ),
                      ),
                      const SizedBox(width: 8),
                      Expanded(
                        child: _summaryPill(
                          palette,
                          label: '最新身高',
                          value: latestHeight?.heightCm != null
                              ? '${latestHeight!.heightCm!.toStringAsFixed(1)}cm'
                              : '—',
                        ),
                      ),
                      const SizedBox(width: 8),
                      Expanded(
                        child: _summaryPill(
                          palette,
                          label: '头围',
                          value: latestHead?.headCm != null
                              ? '${latestHead!.headCm!.toStringAsFixed(1)}cm'
                              : '—',
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 12),
                  _curveCard(
                    palette: palette,
                    title: '体重变化趋势',
                    subtitle: '不叠加 WHO 百分位色带',
                    points: weightPoints,
                    metric: GrowthTrendMetric.weight,
                    weightUnit: weightUnit,
                    activeRange: _weightRange,
                    onRangeChanged: (next) =>
                        setState(() => _weightRange = next),
                  ),
                  const SizedBox(height: 12),
                  _curveCard(
                    palette: palette,
                    title: '身高变化趋势',
                    subtitle: '不叠加 WHO 百分位色带',
                    points: heightPoints,
                    metric: GrowthTrendMetric.height,
                    weightUnit: weightUnit,
                    activeRange: _heightRange,
                    onRangeChanged: (next) =>
                        setState(() => _heightRange = next),
                  ),
                  const SizedBox(height: 12),
                  Container(
                    padding: const EdgeInsets.all(12),
                    decoration: BoxDecoration(
                      color: palette.bgDeep,
                      borderRadius: BorderRadius.circular(14),
                    ),
                    child: Text(
                      '测量记录会进入首页统一时间轴。出生数据来自宝宝档案，之后每次测量各记一笔；所有数值服务端统一使用 kg 与 cm。',
                      style: TextStyle(
                        fontSize: 11,
                        height: 1.6,
                        color: palette.muted,
                      ),
                    ),
                  ),
                  if (measurements.isNotEmpty) ...[
                    const SizedBox(height: 10),
                    Wrap(
                      spacing: 6,
                      runSpacing: 6,
                      children: [
                        for (final m in measurements.reversed.take(4))
                          GestureDetector(
                            onTap: store.canModifyGrowth(m)
                                ? () => showAppSheet(
                                      context,
                                      GrowthSheet(
                                        existing: m,
                                        fromCurvePage: true,
                                      ),
                                    )
                                : null,
                            child: Container(
                              padding: const EdgeInsets.symmetric(
                                horizontal: 10,
                                vertical: 6,
                              ),
                              decoration: BoxDecoration(
                                color: palette.bgDeep,
                                borderRadius: BorderRadius.circular(99),
                              ),
                              child: Text(
                                _chipText(m, weightUnit),
                                style: TextStyle(
                                  fontSize: 10.5,
                                  fontWeight: FontWeight.w600,
                                  color: palette.inkSoft,
                                ),
                              ),
                            ),
                          ),
                      ],
                    ),
                  ],
                ],
              ),
            ),
            if (store.canRecord)
              Padding(
                padding: const EdgeInsets.fromLTRB(16, 4, 16, 12),
                child: SizedBox(
                  width: double.infinity,
                  child: FilledButton(
                    onPressed: () => showAppSheet(
                      context,
                      const GrowthSheet(fromCurvePage: true),
                    ),
                    child: const Text('记录这次测量'),
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }

  Widget _summaryPill(
    AppPalette palette, {
    required String label,
    required String value,
  }) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 9),
      decoration: BoxDecoration(
        color: palette.card,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: palette.line),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            label,
            style: TextStyle(fontSize: 10.5, color: palette.muted),
          ),
          const SizedBox(height: 2),
          Text(
            value,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(
              fontSize: 16,
              fontWeight: FontWeight.w800,
              color: palette.ink,
              fontFeatures: const [FontFeature.tabularFigures()],
            ),
          ),
        ],
      ),
    );
  }

  Widget _curveCard({
    required AppPalette palette,
    required String title,
    required String subtitle,
    required List<GrowthChartPoint> points,
    required GrowthTrendMetric metric,
    required GrowthWeightUnit weightUnit,
    required GrowthTrendRange activeRange,
    required ValueChanged<GrowthTrendRange> onRangeChanged,
  }) {
    final color = metric == GrowthTrendMetric.weight
        ? palette.coral
        : palette.sage;
    return AppCard(
      padding: const EdgeInsets.fromLTRB(14, 14, 14, 12),
      radius: 18,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            title,
            style: TextStyle(
              fontSize: 13.5,
              fontWeight: FontWeight.w800,
              color: palette.ink,
            ),
          ),
          const SizedBox(height: 2),
          Text(
            subtitle,
            style: TextStyle(fontSize: 10.5, color: palette.muted2),
          ),
          const SizedBox(height: 8),
          SizedBox(
            height: 144,
            width: double.infinity,
            child: CustomPaint(
              painter: GrowthTrendChartPainter(
                points: points,
                metric: metric,
                weightUnit: weightUnit,
                lineColor: color,
                gridColor: palette.line,
                labelColor: palette.muted2,
                valueColor: palette.inkSoft,
                dotStrokeColor: palette.card,
              ),
            ),
          ),
          const SizedBox(height: 6),
          Row(
            children: [
              for (final range in GrowthTrendRange.values) ...[
                _rangePill(
                  palette,
                  label: GrowthTrendHelper.rangeLabel(range),
                  active: activeRange == range,
                  onTap: () => onRangeChanged(range),
                ),
                const SizedBox(width: 6),
              ],
            ],
          ),
        ],
      ),
    );
  }

  Widget _rangePill(
    AppPalette palette, {
    required String label,
    required bool active,
    required VoidCallback onTap,
  }) {
    return GestureDetector(
      onTap: onTap,
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 11, vertical: 6),
        decoration: BoxDecoration(
          color: active ? palette.coralSoft : palette.bgDeep,
          borderRadius: BorderRadius.circular(10),
        ),
        child: Text(
          label,
          style: TextStyle(
            fontSize: 11,
            fontWeight: FontWeight.w700,
            color: active ? palette.coralInk : palette.muted,
          ),
        ),
      ),
    );
  }

  String _chipText(GrowthMeasurement m, GrowthWeightUnit unit) {
    final parts = <String>[
      if (m.heightCm != null) '${m.heightCm!.toStringAsFixed(1)}cm',
      if (m.weightKg != null) formatGrowthWeight(m.weightKg!, unit),
    ];
    return '${formatMonthDay(m.measuredAt)} · ${parts.isEmpty ? '测量' : parts.join(' / ')}';
  }
}
