import 'dart:io';

import 'package:flutter/material.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/cdn_image.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/utils/units.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/features/care/daily_sheet.dart';
import 'package:dear_baby/features/care/diaper_sheet.dart';
import 'package:dear_baby/features/care/feeding_sheet.dart';
import 'package:dear_baby/features/care/sleep_sheet.dart';

String recordHeadline(CareRecord record, AppStore store) {
  final volumeUnit = store.settings.volumeUnit;
  switch (record.type) {
    case CareType.feeding:
      final method = record.feedingMethod;
      if (method == FeedingMethod.breast) {
        final seconds = (record.leftSeconds ?? 0) + (record.rightSeconds ?? 0);
        return '亲喂 ${(seconds / 60).ceil()}分';
      }
      if (method == FeedingMethod.solids) {
        return '辅食 · ${record.foodName ?? '辅食'}';
      }
      final amount = record.amountMl == null
          ? ''
          : ' ${formatVolume(record.amountMl!, volumeUnit)}';
      return '${feedingMethodLabel(method)}$amount';
    case CareType.diaper:
      final parts = <String>[diaperKindLabel(record.diaperKind)];
      if (record.diaperKind == DiaperKind.poop ||
          record.diaperKind == DiaperKind.both) {
        if (record.stoolColor != null) parts.add(record.stoolColor!);
        if (record.stoolConsistency.isNotEmpty) {
          parts.add(record.stoolConsistency.first);
        }
        if (record.stoolAmount != null) parts.add(record.stoolAmount!);
      } else if (record.diaperKind == DiaperKind.pee) {
        if (record.urineColor != null) parts.add(record.urineColor!);
        if (record.urineAmount != null) parts.add(record.urineAmount!);
      }
      if (record.rash) parts.add('红屁屁');
      return parts.join(' · ');
    case CareType.sleep:
      if (record.endAt == null) return '正在睡觉';
      // Under half an hour reads as a nap; anything longer as sleep.
      final minutes = record.sleepMinutes;
      final label = minutes < 30 ? '小睡' : '睡眠';
      return '$label${formatDurationHm(minutes, compact: false)}';
    case CareType.temperature:
      return record.temperatureC == null
          ? '体温'
          : '体温 ${formatTemperature(record.temperatureC!, store.settings.temperatureUnit)}';
    case CareType.medicine:
      return record.medicineName == null ? '吃药' : '吃药 · ${record.medicineName}';
    case CareType.spitUp:
      return '吐奶${record.spitAmount == null ? '' : ' · ${record.spitAmount}'}';
    case CareType.mood:
      return '情绪${record.mood == null ? '' : ' · ${record.mood}'}';
    case CareType.skin:
      return '皮肤${record.skinStatus == null ? '' : ' · ${record.skinStatus}'}';
    case CareType.illness:
      final parts = <String>['生病'];
      if (record.illnessSymptoms.isNotEmpty) {
        parts.add(record.illnessSymptoms.take(3).join('、'));
      }
      if (record.illnessTemperatureC != null) {
        parts.add(formatTemperature(
            record.illnessTemperatureC!, store.settings.temperatureUnit));
      }
      return parts.join(' · ');
    case CareType.note:
      return record.note?.isNotEmpty == true ? record.note! : '随手记';
  }
}

String recordSubline(CareRecord record, AppStore store,
    {bool includeTags = true}) {
  final buffer = StringBuffer('${record.recorder}记录');
  if (record.type == CareType.sleep &&
      record.endedBy != null &&
      record.endedBy != record.recorder) {
    buffer.write(' · ${record.endedBy}结束');
  }
  switch (record.type) {
    case CareType.feeding:
      buffer.write(' · ${feedingMethodLabel(record.feedingMethod)}');
      if (record.formulaBrand != null) {
        buffer.write(' · ${record.formulaBrand}');
      }
      break;
    case CareType.diaper:
      buffer.write(' · 尿布');
      if (record.barrierCream) buffer.write(' · 已涂护臀膏');
      break;
    case CareType.sleep:
      break;
    default:
      buffer.write(' · ${careTypeLabel(record.type)}');
  }
  if (includeTags) {
    for (final tag in record.tags) {
      buffer.write(' #$tag');
    }
  }
  if (record.isBackfill) buffer.write(' · 补录');
  return buffer.toString();
}

IconData recordIcon(CareRecord record) {
  switch (record.type) {
    case CareType.feeding:
      return Icons.local_drink_rounded;
    case CareType.diaper:
      return Icons.water_drop_rounded;
    case CareType.sleep:
      return Icons.bedtime_rounded;
    case CareType.temperature:
      return Icons.thermostat_rounded;
    case CareType.medicine:
      return Icons.medication_rounded;
    case CareType.spitUp:
      return Icons.sick_rounded;
    case CareType.mood:
      return Icons.sentiment_satisfied_alt_rounded;
    case CareType.skin:
      return Icons.healing_rounded;
    case CareType.illness:
      return Icons.sick_rounded;
    case CareType.note:
      return Icons.edit_note_rounded;
  }
}

Color recordBackground(CareRecord record, AppPalette palette) {
  switch (record.type) {
    case CareType.feeding:
      return palette.coralSoft;
    case CareType.diaper:
      return palette.blueSoft;
    case CareType.sleep:
      return palette.sageSoft;
    case CareType.temperature:
    case CareType.medicine:
      return palette.amberSoft;
    default:
      return palette.bgDeep;
  }
}

Color recordForeground(CareRecord record, AppPalette palette) {
  switch (record.type) {
    case CareType.feeding:
      return palette.coralInk;
    case CareType.diaper:
      return palette.blueInk;
    case CareType.sleep:
      return palette.sageInk;
    case CareType.temperature:
    case CareType.medicine:
      return palette.amberInk;
    default:
      return palette.muted;
  }
}

Future<void> openRecordEditor(BuildContext context, CareRecord record) async {
  switch (record.type) {
    case CareType.feeding:
      await showAppSheet(context, FeedingSheet(existing: record));
      break;
    case CareType.diaper:
      await showAppSheet(context, DiaperSheet(existing: record));
      break;
    case CareType.sleep:
      if (record.endAt == null) {
        showToast(context, '正在进行的睡眠请在首页结束');
        return;
      }
      await showAppSheet(context, SleepSheet(existing: record));
      break;
    default:
      await showAppSheet(context, DailySheet(existing: record));
  }
}

enum RecordDetailAction { edit }

Future<void> showRecordDetail(BuildContext context, CareRecord record) async {
  final action = await showAppSheet<RecordDetailAction>(
    context,
    RecordDetailSheet(recordId: record.id),
  );
  if (action == RecordDetailAction.edit && context.mounted) {
    final store = StoreProvider.read(context);
    final latest =
        store.activeRecords.where((item) => item.id == record.id).toList();
    if (latest.isNotEmpty) {
      await openRecordEditor(context, latest.first);
    }
  }
}

class RecordDetailSheet extends StatelessWidget {
  const RecordDetailSheet({super.key, required this.recordId});

  final String recordId;

  @override
  Widget build(BuildContext context) {
    final store = StoreProvider.of(context);
    final palette = AppPalette.of(context);
    final matches =
        store.activeRecords.where((record) => record.id == recordId).toList();
    if (matches.isEmpty) {
      return const SheetFrame(
        title: '记录详情',
        child: EmptyState(
          icon: Icons.receipt_long_rounded,
          title: '这条记录已被删除',
        ),
      );
    }
    final record = matches.first;
    final canModify = store.canModifyRecord(record);
    final rows = <(String, String)>[
      (
        '记录时间',
        '${record.at.month}月${record.at.day}日 ${formatClock(record.at)}'
      ),
      ('记录人', record.recorder),
      if (record.type == CareType.sleep && record.endAt != null)
        (
          '醒来时间',
          '${record.endAt!.month}月${record.endAt!.day}日 ${formatClock(record.endAt!)}'
        ),
      if (record.type == CareType.sleep && record.endedBy != null)
        ('结束人', record.endedBy!),
      if (record.type == CareType.sleep && record.endAt != null)
        ('睡眠时长', formatDurationHm(record.sleepMinutes, compact: false)),
      if (record.type == CareType.feeding) ..._feedingRows(record, store),
      if (record.type == CareType.diaper) ..._diaperRows(record),
      if (record.type == CareType.temperature && record.temperatureC != null)
        (
          '体温',
          formatTemperature(
              record.temperatureC!, store.settings.temperatureUnit)
        ),
      if (record.medicineName != null) ('药品', record.medicineName!),
      if (record.medicineDose != null) ('剂量', record.medicineDose!),
      if (record.spitAmount != null) ('吐奶量', record.spitAmount!),
      if (record.mood != null) ('情绪', record.mood!),
      if (record.skinStatus != null) ('皮肤', record.skinStatus!),
      if (record.tags.isNotEmpty)
        ('标签', record.tags.map((tag) => '#$tag').join(' ')),
      if (record.isBackfill) ('来源', '补录记录'),
      ('版本', 'v${record.version}'),
    ];

    return SheetFrame(
      title: '记录详情',
      subtitle: '${careTypeLabel(record.type)} · ${formatDateLabel(record.at)}',
      footer: Row(
        children: [
          if (canModify)
            Expanded(
              child: OutlinedButton(
                onPressed: () => _delete(context, store, record),
                style: OutlinedButton.styleFrom(
                  foregroundColor: palette.danger,
                  side: BorderSide(color: palette.danger.withValues(alpha: .4)),
                ),
                child: const Text('删除'),
              ),
            ),
          if (canModify) const SizedBox(width: 10),
          if (canModify)
            Expanded(
              flex: 2,
              child: FilledButton(
                onPressed: () =>
                    Navigator.of(context).pop(RecordDetailAction.edit),
                child: const Text('编辑记录'),
              ),
            ),
          if (!canModify)
            Expanded(
              child: Text(
                '仅记录人、管理员可编辑这条记录',
                textAlign: TextAlign.center,
                style: TextStyle(fontSize: 12, color: palette.muted),
              ),
            ),
        ],
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Container(
            padding: const EdgeInsets.all(16),
            decoration: BoxDecoration(
              color: recordBackground(record, palette),
              borderRadius: BorderRadius.circular(20),
            ),
            child: Row(
              children: [
                SoftIcon(
                  icon: recordIcon(record),
                  background: palette.card.withValues(alpha: .7),
                  foreground: recordForeground(record, palette),
                  size: 48,
                  iconSize: 25,
                ),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        recordHeadline(record, store),
                        style: TextStyle(
                          fontSize: 18,
                          fontWeight: FontWeight.w700,
                          color: palette.ink,
                          height: 1.35,
                        ),
                      ),
                      const SizedBox(height: 3),
                      Text(
                        recordSubline(record, store),
                        style: TextStyle(fontSize: 12, color: palette.muted),
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(height: 14),
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 14),
            decoration: BoxDecoration(
              color: palette.card,
              borderRadius: BorderRadius.circular(18),
            ),
            child: Column(
              children: [
                for (var index = 0; index < rows.length; index++) ...[
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 12),
                    child: Row(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        SizedBox(
                          width: 82,
                          child: Text(
                            rows[index].$1,
                            style:
                                TextStyle(fontSize: 12.5, color: palette.muted),
                          ),
                        ),
                        Expanded(
                          child: Text(
                            rows[index].$2,
                            style: TextStyle(
                              fontSize: 13.5,
                              fontWeight: FontWeight.w500,
                              color: palette.ink,
                              height: 1.5,
                            ),
                          ),
                        ),
                      ],
                    ),
                  ),
                  if (index != rows.length - 1)
                    Container(
                        height: 1, width: double.infinity, color: palette.line),
                ],
              ],
            ),
          ),
          if (record.note != null && record.note!.isNotEmpty) ...[
            const SizedBox(height: 14),
            Container(
              width: double.infinity,
              padding: const EdgeInsets.all(14),
              decoration: BoxDecoration(
                color: palette.cardSoft,
                borderRadius: BorderRadius.circular(16),
                border: Border.all(color: palette.line),
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    '备注',
                    style: TextStyle(fontSize: 12, color: palette.muted),
                  ),
                  const SizedBox(height: 5),
                  Text(
                    record.note!,
                    style: TextStyle(
                        fontSize: 13.5, color: palette.ink, height: 1.6),
                  ),
                ],
              ),
            ),
          ],
          if (record.photos.isNotEmpty) ...[
            const SizedBox(height: 14),
            Text(
              '照片',
              style: TextStyle(
                fontSize: 12,
                fontWeight: FontWeight.w600,
                color: palette.muted,
              ),
            ),
            const SizedBox(height: 8),
            Wrap(
              spacing: 6,
              runSpacing: 6,
              children: [
                for (final photo in record.photos)
                  GestureDetector(
                    onTap: () => showDialog<void>(
                      context: context,
                      builder: (_) => Dialog(
                        backgroundColor: Colors.transparent,
                        child: InteractiveViewer(
                          child: _photoImage(context, photo, original: true),
                        ),
                      ),
                    ),
                    child: ClipRRect(
                      borderRadius: BorderRadius.circular(10),
                      child: SizedBox(
                        width: 72,
                        height: 72,
                        child: _photoImage(
                          context,
                          photo,
                          fit: BoxFit.cover,
                          cacheWidth:
                              (72 * MediaQuery.devicePixelRatioOf(context))
                                  .round(),
                        ),
                      ),
                    ),
                  ),
              ],
            ),
          ],
          if (canModify) ...[
            const SizedBox(height: 14),
            _DetailTagPicker(record: record, store: store),
          ],
        ],
      ),
    );
  }

  List<(String, String)> _feedingRows(CareRecord record, AppStore store) {
    final unit = store.settings.volumeUnit;
    final rows = <(String, String)>[
      ('喂养方式', feedingMethodLabel(record.feedingMethod)),
    ];
    if (record.amountMl != null) {
      rows.add(('奶量', formatVolume(record.amountMl!, unit)));
    }
    if (record.feedingMethod == FeedingMethod.breast) {
      rows.add((
        '左侧 / 右侧',
        '${((record.leftSeconds ?? 0) / 60).ceil()}分 / ${((record.rightSeconds ?? 0) / 60).ceil()}分',
      ));
    }
    if (record.formulaBrand != null) rows.add(('奶粉品牌', record.formulaBrand!));
    if (record.foodName != null) rows.add(('食物', record.foodName!));
    if (record.foodAmount != null) {
      rows.add(('摄入量', '${record.foodAmount}${record.foodUnit ?? ''}'));
    }
    if (record.firstTry) rows.add(('首次尝试', '是 · 72 小时观察期'));
    if (record.acceptance != null) rows.add(('接受度', record.acceptance!));
    return rows;
  }

  List<(String, String)> _diaperRows(CareRecord record) {
    final rows = <(String, String)>[
      ('尿布类型', diaperKindLabel(record.diaperKind)),
    ];
    if (record.urineAmount != null) rows.add(('尿量', record.urineAmount!));
    if (record.urineColor != null) rows.add(('尿色', record.urineColor!));
    if (record.stoolAmount != null) rows.add(('便量', record.stoolAmount!));
    if (record.stoolColor != null) rows.add(('便便颜色', record.stoolColor!));
    if (record.stoolConsistency.isNotEmpty) {
      rows.add(('性状', record.stoolConsistency.join('、')));
    }
    rows.add(('红屁屁', record.rash ? '是' : '否'));
    rows.add(('已涂护臀膏', record.barrierCream ? '是' : '否'));
    return rows;
  }

  Future<void> _delete(
    BuildContext context,
    AppStore store,
    CareRecord record,
  ) async {
    final confirmed = await showConfirmDialog(
      context,
      title: '删除这条记录？',
      message: '删除后统计会立即更新，且无法恢复。',
      confirmText: '删除',
      danger: true,
    );
    if (!confirmed || !context.mounted) return;
    try {
      await store.deleteRecord(record.id);
      if (!context.mounted) return;
      Navigator.of(context).pop();
      showToast(context, '记录已删除');
    } on ApiException catch (e) {
      if (context.mounted) showToast(context, e.message);
    }
  }
}

class _DetailTagPicker extends StatelessWidget {
  const _DetailTagPicker({required this.record, required this.store});

  final CareRecord record;
  final AppStore store;

  Future<void> _toggleTag(BuildContext context, String tag) async {
    final next = [...record.tags];
    if (next.contains(tag)) {
      next.remove(tag);
    } else {
      if (next.length >= 3) {
        showToast(context, '每条记录最多选择 3 个标签');
        return;
      }
      next.add(tag);
    }
    try {
      await store.updateRecord(record.copyWith(tags: next));
    } on ApiException catch (e) {
      if (!context.mounted) return;
      if (e.isPreconditionFailed) {
        Navigator.of(context).maybePop();
        showToast(context, '数据已被家人更新，已为你刷新最新状态');
      } else {
        showToast(context, e.message);
      }
    }
  }

  Future<void> _addCustomTag(BuildContext context) async {
    final name = await showTextInputDialog(
      context,
      title: '新增全家共用标签',
      hintText: '标签名，最多 8 字',
      maxLength: 8,
    );
    if (name == null || name.isEmpty) return;
    try {
      await store.addCustomTag(name);
      if (record.tags.length < 3) {
        await store.updateRecord(record.copyWith(tags: [...record.tags, name]));
      }
    } on ArgumentError catch (error) {
      if (context.mounted) showToast(context, error.message.toString());
    } on ApiException catch (error) {
      if (context.mounted) showToast(context, error.message);
    }
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final allTags = <String>{
      ...defaultCareTags,
      ...store.settings.customTags,
      ...record.tags,
    }.toList();
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: palette.card,
        borderRadius: BorderRadius.circular(18),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Text(
                '标签',
                style: TextStyle(
                  fontSize: 12.5,
                  fontWeight: FontWeight.w700,
                  color: palette.ink,
                ),
              ),
              const SizedBox(width: 6),
              Text(
                '已选 ${record.tags.length}/3 · 点按即时保存',
                style: TextStyle(fontSize: 11, color: palette.muted2),
              ),
            ],
          ),
          const SizedBox(height: 8),
          Wrap(
            spacing: 7,
            runSpacing: 7,
            children: [
              for (final tag in allTags)
                TagPill(
                  label: tag,
                  dense: true,
                  isActive: record.tags.contains(tag),
                  onTap: () => _toggleTag(context, tag),
                ),
              TagPill(
                label: '＋ 自定义',
                dense: true,
                onTap: () => _addCustomTag(context),
              ),
            ],
          ),
        ],
      ),
    );
  }
}

/// Opens the dedicated "上次喂养" drawer (view/edit/delete only, never add).
Future<void> showLastFeedDrawer(BuildContext context) async {
  final store = StoreProvider.read(context);
  final today = store.selectedDateIsToday;
  final last =
      today ? store.lastFeedOverall : store.lastFeedOn(store.selectedDate);
  if (last == null) {
    await showAppSheet(
      context,
      SheetFrame(
        title: '上次喂养',
        subtitle: today
            ? '今天还没有喂养记录'
            : '${formatMonthDay(store.selectedDate)} 没有喂养记录',
        child: const EmptyState(
          icon: Icons.local_drink_rounded,
          title: '还没有喂养记录',
          message: '用首页下方「喂养」按钮记录第一笔。',
        ),
      ),
    );
    return;
  }
  await _showSingleDrawer(
    context,
    title: '上次喂养',
    subtitle: store.selectedDateIsToday
        ? '最近一次喂养的完整信息'
        : '${formatMonthDay(store.selectedDate)} 最后一次喂养',
    recordId: last.id,
  );
}

/// Opens the dedicated "上次睡眠" drawer showing the latest completed sleep
/// on the selected date (never an active in-progress sleep).
Future<void> showLastSleepDrawer(BuildContext context) async {
  final store = StoreProvider.read(context);
  final today = store.selectedDateIsToday;
  final last = today
      ? store.lastCompletedSleepOverall()
      : store.lastCompletedSleepEndingOn(store.selectedDate);
  if (last == null) {
    await showAppSheet(
      context,
      SheetFrame(
        title: '上次睡眠',
        subtitle: today
            ? '今天还没有已完成的睡眠'
            : '${formatMonthDay(store.selectedDate)} 没有已完成的睡眠',
        child: const EmptyState(
          icon: Icons.bedtime_rounded,
          title: '还没有已完成睡眠',
          message: '结束实时睡眠或补录睡眠后，会展示在这里。',
        ),
      ),
    );
    return;
  }
  await _showSingleDrawer(
    context,
    title: '上次睡眠',
    subtitle: store.selectedDateIsToday
        ? '最近一次已完成的睡眠'
        : '${formatMonthDay(store.selectedDate)} 最后一次睡眠',
    recordId: last.id,
  );
}

Future<void> _showSingleDrawer(
  BuildContext context, {
  required String title,
  required String subtitle,
  required String recordId,
}) async {
  final action = await showAppSheet<RecordDetailAction>(
    context,
    _SingleSummaryDrawer(
      title: title,
      subtitle: subtitle,
      recordId: recordId,
    ),
  );
  if (action == RecordDetailAction.edit && context.mounted) {
    final store = StoreProvider.read(context);
    final latest = store.activeRecords.where((r) => r.id == recordId).toList();
    if (latest.isNotEmpty) {
      await openRecordEditor(context, latest.first);
    }
  }
}

class _SingleSummaryDrawer extends StatelessWidget {
  const _SingleSummaryDrawer({
    required this.title,
    required this.subtitle,
    required this.recordId,
  });

  final String title;
  final String subtitle;
  final String recordId;

  @override
  Widget build(BuildContext context) {
    final store = StoreProvider.of(context);
    final palette = AppPalette.of(context);
    final matches = store.activeRecords.where((r) => r.id == recordId).toList();
    if (matches.isEmpty) {
      return SheetFrame(
        title: title,
        child: const EmptyState(
          icon: Icons.receipt_long_rounded,
          title: '这条记录已被删除',
        ),
      );
    }
    final record = matches.first;
    final canModify = store.canModifyRecord(record);
    final unit = store.settings.volumeUnit;
    final rows = <(String, String)>[
      if (record.type == CareType.sleep && record.endAt != null) ...[
        ('睡眠区间', '${formatClock(record.at)}–${formatClock(record.endAt!)}'),
        ('时长', formatDurationHm(record.sleepMinutes, compact: false)),
        ('记录人', record.recorder),
        ('结束人', record.endedBy ?? record.recorder),
      ] else ...[
        (
          '记录时间',
          '${record.at.month}月${record.at.day}日 ${formatClock(record.at)}'
        ),
        ('方式', feedingMethodLabel(record.feedingMethod)),
        if (record.feedingMethod == FeedingMethod.breast) ...[
          (
            '亲喂时长',
            formatDurationHm(
              (((record.leftSeconds ?? 0) + (record.rightSeconds ?? 0)) / 60)
                  .ceil(),
              compact: false,
            )
          ),
          (
            '左右侧',
            '左 ${((record.leftSeconds ?? 0) / 60).round()} 分 · 右 ${((record.rightSeconds ?? 0) / 60).round()} 分'
          ),
        ] else if (record.feedingMethod == FeedingMethod.solids) ...[
          ('吃了什么', record.foodName ?? '辅食'),
          if (record.foodAmount != null)
            ('分量', '${record.foodAmount}${record.foodUnit ?? ''}'),
        ] else if (record.amountMl != null) ...[
          ('奶量', formatVolume(record.amountMl!, unit)),
        ],
        ('记录人', record.recorder),
      ],
      if (record.note != null && record.note!.isNotEmpty) ('备注', record.note!),
      if (record.tags.isNotEmpty) ('标签', record.tags.join('、')),
    ];

    return SheetFrame(
      title: title,
      subtitle: subtitle,
      footer: canModify
          ? Row(
              children: [
                Expanded(
                  child: OutlinedButton(
                    onPressed: () async {
                      final confirmed = await showConfirmDialog(
                        context,
                        title: '删除这条记录？',
                        message: '删除后无法恢复，汇总也会重新计算。',
                        confirmText: '删除记录',
                        danger: true,
                      );
                      if (!confirmed || !context.mounted) return;
                      await store.deleteRecord(record.id);
                      if (!context.mounted) return;
                      Navigator.of(context).pop();
                      showToast(context, '记录已删除');
                    },
                    style: OutlinedButton.styleFrom(
                      foregroundColor: palette.danger,
                      side: BorderSide(
                        color: palette.danger.withValues(alpha: .4),
                      ),
                    ),
                    child: const Text('删除'),
                  ),
                ),
                const SizedBox(width: 10),
                Expanded(
                  flex: 2,
                  child: FilledButton(
                    onPressed: () =>
                        Navigator.of(context).pop(RecordDetailAction.edit),
                    child: const Text('编辑'),
                  ),
                ),
              ],
            )
          : null,
      child: Column(
        children: [
          Container(
            padding: const EdgeInsets.all(14),
            decoration: BoxDecoration(
              color: recordBackground(record, palette),
              borderRadius: BorderRadius.circular(18),
            ),
            child: Row(
              children: [
                SoftIcon(
                  icon: recordIcon(record),
                  background: palette.card.withValues(alpha: .75),
                  foreground: recordForeground(record, palette),
                  size: 46,
                  iconSize: 23,
                ),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        recordHeadline(record, store),
                        style: TextStyle(
                          fontSize: 17,
                          fontWeight: FontWeight.w700,
                          color: palette.ink,
                        ),
                      ),
                      const SizedBox(height: 2),
                      Text(
                        '${formatClock(record.at)} · ${record.recorder}记录',
                        style: TextStyle(fontSize: 11.5, color: palette.muted),
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(height: 12),
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 14),
            decoration: BoxDecoration(
              color: palette.card,
              borderRadius: BorderRadius.circular(18),
            ),
            child: Column(
              children: [
                for (var i = 0; i < rows.length; i++) ...[
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 11),
                    child: Row(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        SizedBox(
                          width: 82,
                          child: Text(
                            rows[i].$1,
                            style:
                                TextStyle(fontSize: 12.5, color: palette.muted),
                          ),
                        ),
                        Expanded(
                          child: Text(
                            rows[i].$2,
                            style: TextStyle(
                              fontSize: 13.5,
                              fontWeight: FontWeight.w500,
                              color: palette.ink,
                            ),
                          ),
                        ),
                      ],
                    ),
                  ),
                  if (i != rows.length - 1)
                    Container(
                        height: 1, width: double.infinity, color: palette.line),
                ],
              ],
            ),
          ),
          const SizedBox(height: 10),
          Text(
            canModify
                ? '这是你可编辑的记录，可以在下方修改或删除。'
                : '这条记录由 ${record.recorder} 填写，仅记录人或管理员可修改。',
            style: TextStyle(fontSize: 11.5, color: palette.muted2),
          ),
        ],
      ),
    );
  }
}

/// Saves or updates a [CareRecord] with full server guard handling:
/// - `409 DUPLICATE_WITHIN_5_MINUTES`: prompts user with creator & minutes_ago, retries with `force: true`.
/// - `412 PRECONDITION_FAILED`: notifies user that family member updated the record.
/// Returns `true` if persisted (or queued offline), `false` if cancelled/failed.
String formatDuplicateLead(int? minutes) {
  if (minutes == null || minutes < 1) return '刚刚';
  return '$minutes 分钟前';
}

String formatShortSleepMessage(int minutes) {
  if (minutes < 1) {
    return '本次睡眠不足 1 分钟，时间过短，是否仍然记录？';
  }
  return '本次睡眠仅 $minutes 分钟，时间过短，是否仍然记录？';
}

String saveSuccessMessage(AppStore store, String recordId, String baseText) {
  if (store.isRecordPendingSync(recordId)) {
    return '$baseText（离线暂存，联网后自动同步）';
  }
  return baseText;
}

Widget _photoImage(
  BuildContext context,
  MediaAttachment photo, {
  BoxFit? fit,
  int? cacheWidth,
  bool original = false,
}) {
  final bytes = photo.localBytes;
  if (bytes != null) {
    return Image.memory(bytes, fit: fit, cacheWidth: cacheWidth);
  }
  final path = photo.localPath;
  if (path != null && File(path).existsSync()) {
    return Image.file(File(path), fit: fit, cacheWidth: cacheWidth);
  }
  final url = photo.url ?? '';
  if (url.isEmpty) {
    return const Icon(Icons.broken_image_outlined);
  }
  if (original) {
    return Image.network(
      CdnImage.resolve(context, url),
      fit: fit,
      cacheWidth: cacheWidth,
      errorBuilder: (_, __, ___) => const Icon(Icons.broken_image_outlined),
    );
  }
  return CdnThumbnail(
    url: photo.previewUrl,
    logicalWidth: 72,
    maxWidth: 480,
    fit: fit ?? BoxFit.cover,
    cacheWidth: cacheWidth,
    errorBuilder: (_, __, ___) => const Icon(Icons.broken_image_outlined),
  );
}

Future<bool> saveCareRecordWithGuards(
  BuildContext context,
  AppStore store,
  CareRecord record, {
  required bool isEdit,
  bool force = false,
}) async {
  try {
    if (isEdit) {
      await store.updateRecord(record);
    } else {
      await store.addRecord(
        record,
        force: force,
      );
    }
    return true;
  } on ApiException catch (e) {
    if (!context.mounted) return false;
    if (e.isDuplicateWithin5Min && !isEdit) {
      final lead = formatDuplicateLead(e.minutesAgo);
      final creator = e.previousRecord?['creator_name'] as String? ?? '家人';
      final typeName = careTypeLabel(record.type);
      final confirmed = await showConfirmDialog(
        context,
        title: '5 分钟内已有同类记录',
        message: '$lead【$creator】刚记录过一次$typeName，是否仍要保存？',
        confirmText: '仍然保存',
        cancelText: '取消',
      );
      if (!confirmed || !context.mounted) return false;
      try {
        await store.addRecord(
          record,
          force: true,
        );
        return true;
      } on ApiException catch (retryErr) {
        if (context.mounted) showToast(context, retryErr.message);
        return false;
      }
    }
    if (e.isPreconditionFailed) {
      if (isEdit) {
        Navigator.of(context).maybePop();
      }
      showToast(context, '数据已被家人更新，已为你刷新最新状态');
      return false;
    }
    showToast(context, e.message);
    return false;
  } catch (e) {
    if (context.mounted) showToast(context, '保存失败：$e');
    return false;
  }
}
