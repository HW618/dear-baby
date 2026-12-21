import 'dart:async';

import 'package:flutter/material.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/utils/units.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/core/widgets/horizontal_swipe_detector.dart';
import 'package:dear_baby/features/care/feeding_sheet.dart';
import 'package:dear_baby/features/care/record_utils.dart';
import 'package:dear_baby/features/care/sleep_sheet.dart';
import 'package:dear_baby/features/care/diaper_sheet.dart';

enum StatusKind { milk, pee, poop, sleep }

class StatusPage extends StatelessWidget {
  const StatusPage({super.key, required this.kind});

  final StatusKind kind;

  String _title(AppStore store, bool today) {
    final prefix = today ? '今日' : '${store.selectedDate.month}月${store.selectedDate.day}日';
    switch (kind) {
      case StatusKind.milk:
        return '$prefix奶量';
      case StatusKind.pee:
        return '$prefix嘘嘘';
      case StatusKind.poop:
        return '$prefix便便';
      case StatusKind.sleep:
        return '$prefix睡眠';
    }
  }

  String _subtitle() {
    switch (kind) {
      case StatusKind.milk:
        return '奶粉、母乳瓶喂与奶量都汇总在这里';
      case StatusKind.pee:
        return '合并记录会同时计入嘘嘘和便便';
      case StatusKind.poop:
        return '颜色和性状会进入健康报告';
      case StatusKind.sleep:
        return '跨夜睡眠整段计入醒来日';
    }
  }

  IconData get _icon {
    switch (kind) {
      case StatusKind.milk:
        return Icons.local_drink_rounded;
      case StatusKind.pee:
        return Icons.water_drop_rounded;
      case StatusKind.poop:
        return Icons.water_drop_rounded;
      case StatusKind.sleep:
        return Icons.bedtime_rounded;
    }
  }

  Color _tone(AppPalette palette) {
    switch (kind) {
      case StatusKind.milk:
        return palette.coral;
      case StatusKind.pee:
        return palette.blue;
      case StatusKind.poop:
        return palette.amber;
      case StatusKind.sleep:
        return palette.sage;
    }
  }

  void _shiftSelectedDate(AppStore store, int deltaDays) {
    final first = dateOnly(store.baby.birthday);
    final today = dateOnly(DateTime.now());
    final current = dateOnly(store.selectedDate);
    final target =
        DateTime(current.year, current.month, current.day + deltaDays);
    if (target.isBefore(first) || target.isAfter(today)) return;
    FocusManager.instance.primaryFocus?.unfocus();
    store.selectDate(target);
    unawaited(store.ensureDateRangeLoaded(
      DateTime(target.year, target.month, target.day - 1),
      DateTime(target.year, target.month, target.day + 1),
    ));
  }

  Widget _withDateSwipe(AppStore store, Widget child) {
    return HorizontalSwipeDetector(
      onSwipeLeft: () => _shiftSelectedDate(store, 1),
      onSwipeRight: () => _shiftSelectedDate(store, -1),
      child: child,
    );
  }

  @override
  Widget build(BuildContext context) {
    final store = StoreProvider.of(context);
    final palette = AppPalette.of(context);
    final date = store.selectedDate;
    final today = isToday(date);
    final records = switch (kind) {
      StatusKind.milk => store.feedingRecordsOn(date),
      StatusKind.pee => store.diaperRecordsOn(date, pee: true),
      StatusKind.poop => store.diaperRecordsOn(date, pee: false),
      StatusKind.sleep => store.sleepRecordsOn(date),
    };
    final amount = switch (kind) {
      StatusKind.milk => formatVolume(store.milkMlOn(date).toDouble(), store.settings.volumeUnit),
      StatusKind.pee => '${store.peeCountOn(date)}',
      StatusKind.poop => '${store.poopCountOn(date)}',
      StatusKind.sleep => formatHours(store.sleepMinutesOn(date)),
    };
    final unitLabel = switch (kind) {
      StatusKind.milk => '${records.length} 笔喂养',
      StatusKind.pee => '${records.length} 条记录',
      StatusKind.poop => '${records.length} 条记录',
      StatusKind.sleep => '${records.length} 段已完成睡眠',
    };

    return Scaffold(
      body: SafeArea(
        child: Column(
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(10, 6, 16, 4),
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
                          _title(store, today),
                          style: TextStyle(
                            fontSize: 22,
                            fontWeight: FontWeight.w700,
                            color: palette.ink,
                          ),
                        ),
                        Text(
                          _subtitle(),
                          style: TextStyle(fontSize: 11.5, color: palette.muted),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
            ),
            Expanded(
              child: _withDateSwipe(store, ListView(
                padding: const EdgeInsets.fromLTRB(16, 12, 16, 20),
                children: [
                  Container(
                    padding: const EdgeInsets.all(18),
                    decoration: BoxDecoration(
                      color: palette.card,
                      borderRadius: BorderRadius.circular(24),
                      boxShadow: [
                        BoxShadow(
                          color: palette.shadow,
                          blurRadius: 20,
                          offset: const Offset(0, 8),
                        )
                      ],
                    ),
                    child: Row(
                      children: [
                        SoftIcon(
                          icon: _icon,
                          background: _tone(palette).withValues(alpha: .18),
                          foreground: _tone(palette),
                          size: 52,
                          iconSize: 27,
                        ),
                        const SizedBox(width: 14),
                        Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(
                              switch (kind) {
                                StatusKind.milk => '总奶量',
                                StatusKind.pee => '嘘嘘次数',
                                StatusKind.poop => '便便次数',
                                StatusKind.sleep => '睡眠总时长',
                              },
                              style: TextStyle(fontSize: 12, color: palette.muted),
                            ),
                            const SizedBox(height: 2),
                            Text(
                              amount,
                              style: TextStyle(
                                fontSize: 30,
                                height: 1.1,
                                fontWeight: FontWeight.w800,
                                color: palette.ink,
                              ),
                            ),
                            const SizedBox(height: 2),
                            Text(
                              unitLabel,
                              style: TextStyle(fontSize: 11.5, color: palette.muted2),
                            ),
                          ],
                        ),
                      ],
                    ),
                  ),
                  if (kind == StatusKind.milk) ...[
                    const SizedBox(height: 10),
                    Text(
                      '母乳亲喂按分钟记录，不计入奶量汇总；可在首页时间轴查看。',
                      style: TextStyle(fontSize: 11.5, color: palette.muted2),
                    ),
                  ],
                  if (kind == StatusKind.sleep) ...[
                    const SizedBox(height: 10),
                    Text(
                      '进行中的睡眠不计入已完成时长，醒来后自动归入醒来日。',
                      style: TextStyle(fontSize: 11.5, color: palette.muted2),
                    ),
                  ],
                  const SizedBox(height: 16),
                  Row(
                    children: [
                      Text(
                        today ? '今天的记录' : '${date.month}月${date.day}日的记录',
                        style: TextStyle(
                          fontSize: 16,
                          fontWeight: FontWeight.w700,
                          color: palette.ink,
                        ),
                      ),
                      const Spacer(),
                      Text(
                        '共 ${records.length} 条',
                        style: TextStyle(fontSize: 11.5, color: palette.muted2),
                      ),
                    ],
                  ),
                  const SizedBox(height: 10),
                  if (records.isEmpty)
                    AppCard(
                      child: EmptyState(
                        icon: _icon,
                        title: '还没有记录',
                        message: '点击下方按钮，为这一天记下第一笔。',
                      ),
                    )
                  else
                    for (final record in records)
                      Padding(
                        padding: const EdgeInsets.only(bottom: 9),
                        child: _StatusTile(
                          record: record,
                          store: store,
                          onTap: () => showRecordDetail(context, record),
                        ),
                      ),
                ],
              )),
            ),
            if (store.canRecord)
              Container(
                padding: const EdgeInsets.fromLTRB(16, 10, 16, 12),
                decoration: BoxDecoration(
                  color: palette.bg,
                  border: Border(top: BorderSide(color: palette.line)),
                ),
                child: SafeArea(
                  top: false,
                  child: SizedBox(
                    width: double.infinity,
                    child: FilledButton(
                      onPressed: () => _add(context, store, today),
                      child: Text(today ? '再记一次' : '补录一笔'),
                    ),
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }

  Future<void> _add(BuildContext context, AppStore store, bool today) async {
    switch (kind) {
      case StatusKind.milk:
        await showAppSheet(
          context,
          const FeedingSheet(initialMethod: FeedingMethod.formula),
        );
        break;
      case StatusKind.pee:
        await showAppSheet(
          context,
          const DiaperSheet(initialKind: DiaperKind.pee),
        );
        break;
      case StatusKind.poop:
        await showAppSheet(
          context,
          const DiaperSheet(initialKind: DiaperKind.poop),
        );
        break;
      case StatusKind.sleep:
        await showAppSheet(context, const SleepSheet());
        break;
    }
  }
}

class _StatusTile extends StatelessWidget {
  const _StatusTile({
    required this.record,
    required this.store,
    required this.onTap,
  });

  final CareRecord record;
  final AppStore store;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return AppCard(
      padding: const EdgeInsets.fromLTRB(12, 11, 12, 11),
      radius: 18,
      onTap: onTap,
      child: Row(
        children: [
          SoftIcon(
            icon: recordIcon(record),
            background: recordBackground(record, palette),
            foreground: recordForeground(record, palette),
            size: 42,
            iconSize: 21,
          ),
          const SizedBox(width: 11),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  recordHeadline(record, store),
                  style: TextStyle(
                    fontSize: 14.5,
                    fontWeight: FontWeight.w700,
                    color: palette.ink,
                  ),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                ),
                const SizedBox(height: 2),
                Text(
                  recordSubline(record, store),
                  style: TextStyle(fontSize: 11.2, color: palette.muted),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                ),
              ],
            ),
          ),
          const SizedBox(width: 8),
          Text(
            formatClock(record.at),
            style: TextStyle(
              fontSize: 12.5,
              fontWeight: FontWeight.w600,
              color: palette.muted,
            ),
          ),
        ],
      ),
    );
  }
}
