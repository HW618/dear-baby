import 'package:flutter/material.dart';

import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/widgets/common.dart';

/// Builds the initial timestamp for a newly created record anchored to
/// [selectedDate] with the current wall-clock hour/minute.
DateTime initialTimeForSelectedDate(DateTime selectedDate) {
  final now = DateTime.now();
  return DateTime(
    selectedDate.year,
    selectedDate.month,
    selectedDate.day,
    now.hour,
    now.minute,
  );
}

/// Shared amber notice displayed at the top of record sheets when the user is
/// backfilling a past calendar day.
class BackfillBanner extends StatelessWidget {
  const BackfillBanner({super.key, required this.date});

  final DateTime date;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return Container(
      width: double.infinity,
      margin: const EdgeInsets.only(bottom: 12),
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 9),
      decoration: BoxDecoration(
        color: palette.amberSoft,
        borderRadius: BorderRadius.circular(14),
      ),
      child: Row(
        children: [
          Icon(Icons.history_rounded, size: 17, color: palette.amberInk),
          const SizedBox(width: 7),
          Expanded(
            child: Text(
              '补录 ${formatMonthDay(date)} · 保存后会单独归档，不计入今天',
              style: TextStyle(
                fontSize: 11.5,
                fontWeight: FontWeight.w700,
                color: palette.amberInk,
              ),
            ),
          ),
        ],
      ),
    );
  }
}

/// Asks for explicit confirmation before saving a new backfill record onto a
/// past calendar date.
Future<bool> confirmBackfillSave(BuildContext context, DateTime selectedDate) {
  return showConfirmDialog(
    context,
    title: '这是补录，不是今天',
    message: '将保存到 ${formatMonthDay(selectedDate)}，不会计入今天的汇总。确认保存？',
    confirmText: '确认保存',
    cancelText: '取消',
  );
}

/// Shared quick time picker used by feeding / diaper / sleep / daily panels.
class TimeQuickPicker extends StatelessWidget {
  const TimeQuickPicker({
    super.key,
    required this.value,
    required this.onChanged,
    required this.date,
    this.allowFuture = false,
    this.isCustomSelected = false,
    this.onCustomChanged,
  });

  final DateTime value;
  final ValueChanged<DateTime> onChanged;
  final DateTime date;
  final bool allowFuture;
  final bool isCustomSelected;
  final ValueChanged<bool>? onCustomChanged;

  static const List<int> presets = [0, 5, 10, 15, 20, 30];

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final now = DateTime.now();
    final base = DateTime(date.year, date.month, date.day, now.hour, now.minute);

    void setOffset(int minutes) {
      var target = base.subtract(Duration(minutes: minutes));
      if (!allowFuture && isToday(date) && target.isAfter(now)) {
        target = DateTime(now.year, now.month, now.day, now.hour, now.minute);
      }
      onCustomChanged?.call(false);
      onChanged(target);
    }

    Future<void> pickCustom() async {
      final picked = await showTimePicker(
        context: context,
        initialTime: TimeOfDay.fromDateTime(value),
        helpText: '选择记录时间',
        cancelText: '取消',
        confirmText: '确定',
      );
      if (picked == null) return;
      var target =
          DateTime(date.year, date.month, date.day, picked.hour, picked.minute);
      final currentNow = DateTime.now();
      if (!allowFuture && isToday(date) && target.isAfter(currentNow)) {
        target = DateTime(
          currentNow.year,
          currentNow.month,
          currentNow.day,
          currentNow.hour,
          currentNow.minute,
        );
        if (context.mounted) showToast(context, '不能晚于现在');
      }
      onCustomChanged?.call(true);
      onChanged(target);
    }

    final normalizedValue =
        DateTime(value.year, value.month, value.day, value.hour, value.minute);
    final currentOffset = base.difference(normalizedValue).inMinutes;
    final matchedPreset =
        !isCustomSelected && presets.contains(currentOffset);

    return Container(
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: palette.cardSoft,
        borderRadius: BorderRadius.circular(18),
        border: Border.all(color: palette.line),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Text(
                '记录时间',
                style: TextStyle(
                  fontSize: 12.5,
                  fontWeight: FontWeight.w600,
                  color: palette.inkSoft,
                ),
              ),
              const Spacer(),
              Text(
                '${value.month}月${value.day}日 ${formatClock(value)}',
                style: TextStyle(
                  fontSize: 12,
                  fontWeight: FontWeight.w700,
                  color: palette.coralInk,
                ),
              ),
            ],
          ),
          const SizedBox(height: 9),
          SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            child: Row(
              children: [
                for (final offset in presets)
                  Padding(
                    padding: const EdgeInsets.only(right: 6),
                    child: TagPill(
                      label: offset == 0 ? '现在' : '-$offset 分',
                      dense: true,
                      isActive: !isCustomSelected && currentOffset == offset,
                      onTap: () => setOffset(offset),
                    ),
                  ),
                TagPill(
                  label: (!matchedPreset || isCustomSelected)
                      ? formatClock(value)
                      : '自定义',
                  dense: true,
                  isActive: !matchedPreset || isCustomSelected,
                  onTap: pickCustom,
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}
