import 'package:flutter/material.dart';
import 'package:uuid/uuid.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/utils/units.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/core/widgets/time_quick_picker.dart';
import 'package:dear_baby/features/care/growth_curve_page.dart';
import 'package:dear_baby/features/care/record_utils.dart';

class GrowthSheet extends StatefulWidget {
  const GrowthSheet({
    super.key,
    this.existing,
    this.fromCurvePage = false,
  });

  final GrowthMeasurement? existing;
  final bool fromCurvePage;

  @override
  State<GrowthSheet> createState() => _GrowthSheetState();
}

class _GrowthSheetState extends State<GrowthSheet> {
  final _heightController = TextEditingController();
  final _weightController = TextEditingController();
  final _headController = TextEditingController();

  late GrowthWeightUnit _weightUnit;
  late DateTime _measuredAt;
  bool _initialized = false;
  bool _moreExpanded = false;
  bool _customTime = false;
  bool _busy = false;
  String? _error;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_initialized) return;
    _initialized = true;
    final store = StoreProvider.read(context);
    _weightUnit = store.settings.weightUnit;

    final existing = widget.existing;
    final latestWeight = store.latestGrowth(metric: 'weight');
    final latestHeight = store.latestGrowth(metric: 'height');
    final latestHead = store.latestGrowth(metric: 'head');

    final initHeight = existing?.heightCm ?? latestHeight?.heightCm;
    final initWeightKg = existing?.weightKg ?? latestWeight?.weightKg;
    final initHead = existing?.headCm ?? latestHead?.headCm;

    if (initHeight != null) {
      _heightController.text = initHeight.toStringAsFixed(1);
    }
    if (initWeightKg != null) {
      _weightController.text =
          kgToWeightInput(initWeightKg, _weightUnit).toStringAsFixed(2);
    }
    if (initHead != null) {
      _headController.text = initHead.toStringAsFixed(1);
    }
    _measuredAt =
        existing?.measuredAt ?? initialTimeForSelectedDate(store.selectedDate);
  }

  @override
  void dispose() {
    _heightController.dispose();
    _weightController.dispose();
    _headController.dispose();
    super.dispose();
  }

  void _toggleWeightUnit(AppStore store, GrowthWeightUnit next) {
    if (next == _weightUnit) return;
    final currentRaw = double.tryParse(_weightController.text.trim());
    if (currentRaw != null) {
      final kg = weightInputToKg(currentRaw, _weightUnit);
      _weightController.text =
          kgToWeightInput(kg, next).toStringAsFixed(2);
    }
    setState(() {
      _weightUnit = next;
      _error = null;
    });
    store.setWeightUnit(next);
  }

  Future<void> _save() async {
    final store = StoreProvider.read(context);
    final heightText = _heightController.text.trim();
    final weightText = _weightController.text.trim();
    final headText = _headController.text.trim();

    final height = heightText.isEmpty ? null : double.tryParse(heightText);
    final weightRaw = weightText.isEmpty ? null : double.tryParse(weightText);
    final weightKg =
        weightRaw == null ? null : weightInputToKg(weightRaw, _weightUnit);
    final head = headText.isEmpty ? null : double.tryParse(headText);

    if (heightText.isNotEmpty &&
        (height == null || height < 25.0 || height > 150.0)) {
      setState(() => _error = '请填写 25.0–150.0 cm 之间的身高');
      return;
    }
    if (weightText.isNotEmpty &&
        (weightKg == null || weightKg < 0.3 || weightKg > 50.0)) {
      setState(() => _error = '体重需在 0.3–50.0 kg（0.6–100 斤）之间');
      return;
    }
    if (headText.isNotEmpty &&
        (head == null || head < 20.0 || head > 65.0)) {
      setState(() => _error = '头围需在 20.0–65.0 cm 之间');
      return;
    }
    if (height == null && weightKg == null && head == null) {
      setState(() => _error = '请至少填写身高、体重或头围中的一项');
      return;
    }

    final existing = widget.existing;
    final isBackfill =
        existing == null && !isSameDate(_measuredAt, DateTime.now());
    if (isBackfill) {
      final confirmed = await confirmBackfillSave(context, _measuredAt);
      if (!confirmed || !mounted) return;
    }

    final roundedHeight =
        height == null ? null : (height * 10).round() / 10.0;
    final roundedWeight =
        weightKg == null ? null : (weightKg * 100).round() / 100.0;
    final roundedHead = head == null ? null : (head * 10).round() / 10.0;

    setState(() {
      _error = null;
      _busy = true;
    });

    try {
      String savedId;
      if (existing != null) {
        final updated = existing.copyWith(
          measuredAt: _measuredAt,
          heightCm: roundedHeight,
          clearHeight: roundedHeight == null,
          weightKg: roundedWeight,
          clearWeight: roundedWeight == null,
          headCm: roundedHead,
          clearHead: roundedHead == null,
        );
        savedId = updated.id;
        await store.updateGrowthMeasurement(updated);
      } else {
        final created = GrowthMeasurement(
          id: const Uuid().v4(),
          babyId: store.baby.id,
          creatorId: store.currentMemberId,
          recorder: store.currentMemberName,
          measuredAt: _measuredAt,
          heightCm: roundedHeight,
          weightKg: roundedWeight,
          headCm: roundedHead,
        );
        savedId = created.id;
        await store.addGrowthMeasurement(created);
      }
      if (!mounted) return;
      Navigator.of(context).pop();
      showToast(
        context,
        saveSuccessMessage(
          store,
          savedId,
          existing != null
              ? '成长测量已更新'
              : isBackfill
                  ? '已补录到 ${formatMonthDay(_measuredAt)}'
                  : '已记录成长测量',
        ),
      );
    } on ApiException catch (e) {
      if (!mounted) return;
      if (e.isPreconditionFailed) {
        Navigator.of(context).maybePop();
        showToast(context, '数据已被家人更新，已为你刷新最新状态');
        return;
      }
      setState(() {
        _error = e.message;
        _busy = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = '保存失败：$e';
        _busy = false;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final store = StoreProvider.of(context);
    final palette = AppPalette.of(context);
    final existing = widget.existing;
    final latestWeight = store.latestGrowth(metric: 'weight');
    final latestHeight = store.latestGrowth(metric: 'height');
    final latestHead = store.latestGrowth(metric: 'head');

    final lastWeightStr = latestWeight?.weightKg != null
        ? formatGrowthWeight(latestWeight!.weightKg!, _weightUnit)
        : '—';
    final lastHeightStr = latestHeight?.heightCm != null
        ? '${latestHeight!.heightCm!.toStringAsFixed(1)}cm'
        : '—';
    final lastDate = latestWeight?.measuredAt ?? latestHeight?.measuredAt;
    final isPast = existing == null && !isSameDate(_measuredAt, DateTime.now());

    return SheetFrame(
      title: existing != null ? '编辑成长测量' : '记录成长',
      subtitle: existing != null
          ? '修改后按所选记录日期归档'
          : isPast
              ? '补录 ${formatMonthDay(_measuredAt)} 的测量'
              : '身高、体重与可选的更多测量',
      footer: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (!widget.fromCurvePage) ...[
            SizedBox(
              width: double.infinity,
              child: FilledButton.tonalIcon(
                onPressed: () {
                  Navigator.of(context).pop();
                  Navigator.of(context).push(
                    MaterialPageRoute(
                      builder: (_) => const GrowthCurvePage(),
                    ),
                  );
                },
                style: FilledButton.styleFrom(
                  backgroundColor: palette.sageSoft,
                  foregroundColor: palette.sageInk,
                  minimumSize: const Size(0, 44),
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(14),
                  ),
                ),
                icon: const Icon(Icons.bar_chart_rounded, size: 18),
                label: const Text(
                  '查看完整生长曲线',
                  style: TextStyle(fontSize: 13, fontWeight: FontWeight.w700),
                ),
              ),
            ),
            const SizedBox(height: 8),
          ],
          SizedBox(
            width: double.infinity,
            child: FilledButton(
              onPressed: _busy ? null : _save,
              child: _busy
                  ? const SizedBox(
                      width: 18,
                      height: 18,
                      child: CircularProgressIndicator(
                        strokeWidth: 2,
                        color: Colors.white,
                      ),
                    )
                  : Text(isPast ? '保存补录' : '保存测量'),
            ),
          ),
        ],
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (isPast) BackfillBanner(date: _measuredAt),
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
            decoration: BoxDecoration(
              color: palette.sageSoft,
              borderRadius: BorderRadius.circular(14),
            ),
            child: Row(
              children: [
                Icon(
                  Icons.info_outline_rounded,
                  size: 16,
                  color: palette.sageInk,
                ),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    '默认带出上次测量值，确认或微调后保存。测量记录会进入首页时间轴。',
                    style: TextStyle(
                      fontSize: 11.5,
                      height: 1.5,
                      fontWeight: FontWeight.w600,
                      color: palette.sageInk,
                    ),
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(height: 12),
          Row(
            children: [
              Expanded(
                child: _metricBox(
                  palette: palette,
                  fieldKey: const ValueKey('growth_height_field'),
                  label: '身高',
                  unitTag: Text(
                    'cm',
                    style: TextStyle(fontSize: 11, color: palette.muted2),
                  ),
                  controller: _heightController,
                  unitSuffix: 'cm',
                  hintText: '60.8',
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: _metricBox(
                  palette: palette,
                  fieldKey: const ValueKey('growth_weight_field'),
                  label: '体重',
                  unitTag: Container(
                    decoration: BoxDecoration(
                      color: palette.card,
                      borderRadius: BorderRadius.circular(8),
                      border: Border.all(color: palette.line),
                    ),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        _unitBtn(
                          palette,
                          'kg',
                          _weightUnit == GrowthWeightUnit.kg,
                          () => _toggleWeightUnit(store, GrowthWeightUnit.kg),
                        ),
                        _unitBtn(
                          palette,
                          '斤',
                          _weightUnit == GrowthWeightUnit.jin,
                          () => _toggleWeightUnit(store, GrowthWeightUnit.jin),
                        ),
                      ],
                    ),
                  ),
                  controller: _weightController,
                  unitSuffix: _weightUnit == GrowthWeightUnit.jin ? '斤' : 'kg',
                  hintText: _weightUnit == GrowthWeightUnit.jin ? '11.84' : '5.92',
                ),
              ),
            ],
          ),
          const SizedBox(height: 10),
          Container(
            width: double.infinity,
            padding: const EdgeInsets.symmetric(horizontal: 11, vertical: 9),
            decoration: BoxDecoration(
              color: palette.card,
              borderRadius: BorderRadius.circular(12),
              border: Border.all(color: palette.lineStrong),
            ),
            child: Text(
              '上次测量：$lastWeightStr / $lastHeightStr'
              '${lastDate != null ? ' · ${formatMonthDay(lastDate)}' : ''}'
              '。kg / 斤 只在本机切换，服务端统一存 kg。',
              style: TextStyle(
                fontSize: 11,
                height: 1.5,
                color: palette.muted,
              ),
            ),
          ),
          const SizedBox(height: 11),
          Container(
            decoration: BoxDecoration(
              color: palette.card,
              borderRadius: BorderRadius.circular(14),
              border: Border.all(color: palette.line),
            ),
            child: Column(
              children: [
                InkWell(
                  borderRadius: BorderRadius.circular(14),
                  onTap: () => setState(() => _moreExpanded = !_moreExpanded),
                  child: Padding(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 13,
                      vertical: 12,
                    ),
                    child: Row(
                      children: [
                        Expanded(
                          child: Text(
                            '更多测量（可选头围）',
                            style: TextStyle(
                              fontSize: 12.5,
                              fontWeight: FontWeight.w700,
                              color: palette.ink,
                            ),
                          ),
                        ),
                        Text(
                          latestHead?.headCm != null
                              ? '上次 ${latestHead!.headCm!.toStringAsFixed(1)}cm'
                              : '未记录',
                          style: TextStyle(
                            fontSize: 11.5,
                            color: palette.muted2,
                          ),
                        ),
                        const SizedBox(width: 4),
                        Icon(
                          _moreExpanded
                              ? Icons.expand_less_rounded
                              : Icons.expand_more_rounded,
                          size: 18,
                          color: palette.muted,
                        ),
                      ],
                    ),
                  ),
                ),
                if (_moreExpanded)
                  Padding(
                    padding: const EdgeInsets.fromLTRB(12, 0, 12, 12),
                    child: _metricBox(
                      palette: palette,
                      fieldKey: const ValueKey('growth_head_field'),
                      label: '头围',
                      unitTag: Text(
                        'cm',
                        style: TextStyle(fontSize: 11, color: palette.muted2),
                      ),
                      controller: _headController,
                      unitSuffix: 'cm',
                      hintText: '39.4',
                    ),
                  ),
              ],
            ),
          ),
          const SizedBox(height: 12),
          TimeQuickPicker(
            value: _measuredAt,
            firstDate: dateOnly(store.baby.birthday),
            lastDate: dateOnly(DateTime.now()),
            isCustomSelected: _customTime,
            onCustomChanged: (v) => setState(() => _customTime = v),
            onChanged: (next) => setState(() => _measuredAt = next),
          ),
          if (_error != null) ...[
            const SizedBox(height: 10),
            Row(
              children: [
                Icon(Icons.error_outline_rounded,
                    size: 16, color: palette.danger),
                const SizedBox(width: 6),
                Expanded(
                  child: Text(
                    _error!,
                    style: TextStyle(fontSize: 12, color: palette.danger),
                  ),
                ),
              ],
            ),
          ],
        ],
      ),
    );
  }

  Widget _metricBox({
    required AppPalette palette,
    Key? fieldKey,
    required String label,
    required Widget unitTag,
    required TextEditingController controller,
    required String unitSuffix,
    required String hintText,
  }) {
    return Container(
      padding: const EdgeInsets.fromLTRB(12, 10, 12, 10),
      decoration: BoxDecoration(
        color: palette.bgDeep,
        borderRadius: BorderRadius.circular(15),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Text(
                label,
                style: TextStyle(
                  fontSize: 11.5,
                  fontWeight: FontWeight.w700,
                  color: palette.muted,
                ),
              ),
              const Spacer(),
              unitTag,
            ],
          ),
          const SizedBox(height: 4),
          Row(
            crossAxisAlignment: CrossAxisAlignment.baseline,
            textBaseline: TextBaseline.alphabetic,
            children: [
              Expanded(
                child: TextField(
                  key: fieldKey,
                  controller: controller,
                  keyboardType:
                      const TextInputType.numberWithOptions(decimal: true),
                  onChanged: (_) {
                    if (_error != null) setState(() => _error = null);
                  },
                  style: TextStyle(
                    fontSize: 25,
                    fontWeight: FontWeight.w800,
                    color: palette.ink,
                    fontFeatures: const [FontFeature.tabularFigures()],
                  ),
                  decoration: InputDecoration(
                    hintText: hintText,
                    hintStyle: TextStyle(
                      fontSize: 22,
                      fontWeight: FontWeight.w700,
                      color: palette.muted2.withValues(alpha: .55),
                    ),
                    border: InputBorder.none,
                    enabledBorder: InputBorder.none,
                    focusedBorder: InputBorder.none,
                    isDense: true,
                    contentPadding: EdgeInsets.zero,
                    filled: false,
                  ),
                ),
              ),
              const SizedBox(width: 4),
              Text(
                unitSuffix,
                style: TextStyle(
                  fontSize: 12,
                  fontWeight: FontWeight.w700,
                  color: palette.muted,
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }

  Widget _unitBtn(
    AppPalette palette,
    String label,
    bool active,
    VoidCallback onTap,
  ) {
    return GestureDetector(
      onTap: onTap,
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
        decoration: BoxDecoration(
          color: active ? palette.coralSoft : Colors.transparent,
          borderRadius: BorderRadius.circular(7),
        ),
        child: Text(
          label,
          style: TextStyle(
            fontSize: 10.5,
            fontWeight: FontWeight.w700,
            color: active ? palette.coralInk : palette.muted,
          ),
        ),
      ),
    );
  }
}
