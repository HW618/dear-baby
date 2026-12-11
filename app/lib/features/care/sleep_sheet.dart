import 'dart:async';

import 'package:flutter/material.dart';
import 'package:uuid/uuid.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/core/widgets/time_quick_picker.dart';
import 'package:dear_baby/features/care/record_utils.dart';

class SleepSheet extends StatefulWidget {
  const SleepSheet({super.key, this.existing});

  final CareRecord? existing;

  @override
  State<SleepSheet> createState() => _SleepSheetState();
}

class _SleepSheetState extends State<SleepSheet> {
  late AppStore _store;
  late DateTime _start;
  late DateTime _end;
  late TextEditingController _note;
  Timer? _ticker;
  String? _error;

  @override
  void initState() {
    super.initState();
    _store = StoreProvider.read(context);
    final existing = widget.existing;
    final defaultEnd =
        existing?.endAt ?? initialTimeForSelectedDate(_store.selectedDate);
    _start = existing?.at ?? defaultEnd.subtract(const Duration(hours: 1));
    _end = defaultEnd;
    _note = TextEditingController(text: existing?.note ?? '');
    _ticker = Timer.periodic(const Duration(seconds: 1), (_) {
      if (_store.isSleeping) setState(() {});
    });
  }

  @override
  void dispose() {
    _ticker?.cancel();
    _note.dispose();
    super.dispose();
  }

  Future<void> _pickStart() async {
    final picked = await _pickDateTime(_start);
    if (picked != null) {
      setState(() {
        _start = picked;
        if (_end.isBefore(_start)) {
          _end = _start.add(const Duration(hours: 1));
        }
      });
    }
  }

  Future<void> _pickEnd() async {
    final picked = await _pickDateTime(_end);
    if (picked != null) setState(() => _end = picked);
  }

  Future<DateTime?> _pickDateTime(DateTime initial) async {
    final now = DateTime.now();
    final date = await showDatePicker(
      context: context,
      initialDate: initial,
      firstDate: dateOnly(_store.baby.birthday),
      lastDate: dateOnly(now),
      helpText: '选择日期',
      cancelText: '取消',
      confirmText: '下一步',
    );
    if (date == null || !mounted) return null;
    final time = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.fromDateTime(initial),
      helpText: '选择时间',
      cancelText: '取消',
      confirmText: '确定',
    );
    if (time == null) return null;
    return DateTime(date.year, date.month, date.day, time.hour, time.minute);
  }

  String _sleepKind(DateTime start, int minutes) {
    if (start.hour >= 20 || start.hour < 6) return '夜间睡眠';
    return minutes >= 60 ? '午睡' : '小睡';
  }

  Future<void> _stopActiveSleep() async {
    final active = _store.activeSleepRecord;
    if (active == null) return;
    final duration = DateTime.now().difference(active.at);
    final confirmed = await showConfirmDialog(
      context,
      title: '结束本次睡眠？',
      message: '本次已睡 ${formatDurationHm(duration.inMinutes, compact: false)}',
      confirmText: '结束睡眠',
    );
    if (!confirmed || !mounted) return;
    if (duration.inMinutes < 5) {
      final keep = await showConfirmDialog(
        context,
        title: '睡眠时间过短',
        message: formatShortSleepMessage(duration.inMinutes),
        confirmText: '仍然记录',
        cancelText: '不记录',
      );
      try {
        await _store.stopSleep(keep: keep);
        if (!mounted) return;
        Navigator.of(context).pop();
        showToast(
          context,
          keep
              ? saveSuccessMessage(_store, active.id, '已记录本次睡眠')
              : '已丢弃本次短睡眠',
        );
      } on ApiException catch (e) {
        if (mounted) showToast(context, e.message);
      }
      return;
    }
    try {
      await _store.stopSleep(keep: true);
      if (!mounted) return;
      Navigator.of(context).pop();
      showToast(
        context,
        saveSuccessMessage(
          _store,
          active.id,
          '已记录本次睡眠 · ${formatDurationHm(duration.inMinutes)}',
        ),
      );
    } on ApiException catch (e) {
      if (mounted) showToast(context, e.message);
    }
  }

  Future<void> _startSleepNow() async {
    try {
      if (isToday(_store.selectedDate)) {
        await _store.startSleep();
      } else {
        final now = DateTime.now();
        await _store.startSleep(
          at: DateTime(
            _store.selectedDate.year,
            _store.selectedDate.month,
            _store.selectedDate.day,
            now.hour,
            now.minute,
          ),
        );
      }
      if (!mounted) return;
      Navigator.of(context).pop();
      showToast(context, '宝宝开始睡觉啦');
    } on ApiException catch (e) {
      if (mounted) showToast(context, e.message);
    }
  }

  Future<void> _saveBackfill() async {
    final minutes = _end.difference(_start).inMinutes;
    String? error;
    if (!_end.isAfter(_start)) {
      error = '醒来时间必须晚于入睡时间';
    } else if (minutes > 24 * 60) {
      error = '单段睡眠不能超过 24 小时';
    }
    if (error != null) {
      setState(() => _error = error);
      return;
    }
    final isBackfill =
        widget.existing == null && !isSameDate(_end, DateTime.now());
    if (isBackfill) {
      final confirmed = await confirmBackfillSave(context, _end);
      if (!confirmed || !mounted) return;
    }
    if (minutes < 5) {
      final keep = await showConfirmDialog(
        context,
        title: '睡眠时间过短',
        message: formatShortSleepMessage(minutes),
        confirmText: '仍然记录',
        cancelText: '不记录',
      );
      if (!mounted) return;
      if (!keep) {
        Navigator.of(context).pop();
        showToast(context, '已结束，本次未记录');
        return;
      }
    }
    final existing = widget.existing;
    final record = CareRecord(
      id: existing?.id ?? const Uuid().v4(),
      type: CareType.sleep,
      at: _start,
      endAt: _end,
      recorder: existing?.recorder ?? _store.currentMemberName,
      endedBy: existing?.endedBy ?? _store.currentMemberName,
      version: existing?.version ?? 1,
      isBackfill: existing?.isBackfill ?? true,
      createdAt: existing?.createdAt,
      sleepKind: _sleepKind(_start, minutes),
      note: _note.text.trim().isEmpty ? null : _note.text.trim(),
      tags: existing?.tags ?? const [],
    );
    final ok = await saveCareRecordWithGuards(
      context,
      _store,
      record,
      isEdit: existing != null,
    );
    if (!ok || !mounted) return;
    Navigator.of(context).pop();
    showToast(
      context,
      saveSuccessMessage(
        _store,
        record.id,
        existing != null
            ? '已更新睡眠记录'
            : isBackfill
                ? '已补录到 ${formatMonthDay(_end)}'
                : '已补录睡眠',
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final active = _store.activeSleepRecord;
    final duration = active == null
        ? Duration.zero
        : DateTime.now().difference(active.at);
    final backfillMinutes = _end.difference(_start).inMinutes;
    final editing = widget.existing != null;
    final isPast = !editing && !isSameDate(_end, DateTime.now());
    return SheetFrame(
      title: editing ? '编辑睡眠记录' : (isPast ? '补录睡眠' : '睡眠记录'),
      subtitle: isPast
          ? '补录 ${formatMonthDay(_end)} 的睡眠区间'
          : '实时睡眠全家庭同步；跨夜睡眠整段计入醒来日',
      footer: SizedBox(
        width: double.infinity,
        child: FilledButton(
          onPressed: _saveBackfill,
          child: Text(editing ? '保存修改' : '保存补录记录'),
        ),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (isPast) BackfillBanner(date: _end),
          if (!editing && !isPast) ...[
            if (active != null)
              Container(
                padding: const EdgeInsets.all(16),
                decoration: BoxDecoration(
                  color: palette.blueSoft,
                  borderRadius: BorderRadius.circular(20),
                ),
                child: Row(
                  children: [
                    Icon(Icons.bedtime_rounded, color: palette.blueInk, size: 28),
                    const SizedBox(width: 12),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            '宝宝正在睡觉',
                            style: TextStyle(
                              fontSize: 15,
                              fontWeight: FontWeight.w700,
                              color: palette.blueInk,
                            ),
                          ),
                          const SizedBox(height: 3),
                          Text(
                            '${active.recorder} ${formatClock(active.at)} 开始 · ${formatDurationHm(duration.inMinutes, compact: false)}',
                            style: TextStyle(
                              fontSize: 12,
                              color: palette.blueInk,
                            ),
                          ),
                        ],
                      ),
                    ),
                    FilledButton(
                      onPressed: _stopActiveSleep,
                      style: FilledButton.styleFrom(
                        backgroundColor: palette.blueInk,
                        minimumSize: const Size(74, 44),
                      ),
                      child: const Text('醒了'),
                    ),
                  ],
                ),
              )
            else
              SizedBox(
                width: double.infinity,
                child: FilledButton.icon(
                  onPressed: _startSleepNow,
                  icon: const Icon(Icons.bedtime_rounded, size: 20),
                  label: const Text('现在开始睡觉'),
                ),
              ),
            const SizedBox(height: 18),
            Row(
              children: [
                Expanded(child: Divider(color: palette.line)),
                Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 10),
                  child: Text(
                    '或补录一段睡眠',
                    style: TextStyle(fontSize: 11.5, color: palette.muted2),
                  ),
                ),
                Expanded(child: Divider(color: palette.line)),
              ],
            ),
            const SizedBox(height: 12),
          ],
          _field(
            palette,
            label: '入睡时间',
            value: _start,
            onTap: _pickStart,
          ),
          const SizedBox(height: 10),
          _field(
            palette,
            label: '醒来时间',
            value: _end,
            onTap: _pickEnd,
          ),
          const SizedBox(height: 10),
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
            decoration: BoxDecoration(
              color: palette.sageSoft,
              borderRadius: BorderRadius.circular(14),
            ),
            child: Row(
              children: [
                Icon(Icons.auto_graph_rounded, size: 18, color: palette.sageInk),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    '共 ${formatDurationHm(backfillMinutes, compact: false)} · 整段计入醒来日 ${_end.month}月${_end.day}日',
                    style: TextStyle(fontSize: 12.2, color: palette.sageInk),
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(height: 14),
          TextField(
            controller: _note,
            minLines: 1,
            maxLines: 3,
            decoration: const InputDecoration(hintText: '备注（可选）'),
          ),
          if (_error != null) ...[
            const SizedBox(height: 10),
            Text(_error!, style: TextStyle(color: palette.danger, fontSize: 12.5)),
          ],
        ],
      ),
    );
  }

  Widget _field(
    AppPalette palette, {
    required String label,
    required DateTime value,
    required VoidCallback onTap,
  }) {
    return Material(
      color: palette.cardSoft,
      borderRadius: BorderRadius.circular(16),
      child: InkWell(
        borderRadius: BorderRadius.circular(16),
        onTap: onTap,
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 13),
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(16),
            border: Border.all(color: palette.line),
          ),
          child: Row(
            children: [
              Text(
                label,
                style: TextStyle(fontSize: 13, color: palette.muted),
              ),
              const Spacer(),
              Text(
                '${value.month}月${value.day}日 ${formatClock(value)}',
                style: TextStyle(
                  fontSize: 14,
                  fontWeight: FontWeight.w700,
                  color: palette.ink,
                ),
              ),
              const SizedBox(width: 6),
              Icon(Icons.chevron_right_rounded,
                  size: 18, color: palette.muted2),
            ],
          ),
        ),
      ),
    );
  }
}
