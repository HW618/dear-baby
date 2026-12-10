import 'package:flutter/material.dart';
import 'package:uuid/uuid.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/notifications/reminder_schedule.dart';
import 'package:dear_baby/core/notifications/reminder_service.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/widgets/common.dart';

class VaccinePage extends StatefulWidget {
  const VaccinePage({super.key});

  @override
  State<VaccinePage> createState() => _VaccinePageState();
}

class _VaccinePageState extends State<VaccinePage> {
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      _syncVaccineReminders(StoreProvider.read(context).vaccines);
    });
  }

  Future<void> _syncVaccineReminders(List<VaccineRecord> vaccines) async {
    final store = StoreProvider.read(context);
    if (!store.settings.remindersEnabled ||
        !store.settings.vaccineReminders) {
      return;
    }
    for (final v in vaccines) {
      final id = 100000 + v.id.hashCode.abs() % 100000;
      await ReminderService.instance.cancel(id);
      if (v.status == VaccineStatus.done ||
          v.status == VaccineStatus.skipped) {
        continue;
      }
      final times = vaccineReminderTimes(
        now: DateTime.now(),
        scheduledDate: v.dueDate,
      );
      for (var i = 0; i < times.length; i++) {
        await ReminderService.instance.schedule(
          id: id * 10 + i,
          title: '疫苗接种提醒',
          body: '${v.name} · 第${v.dose}剂，请提前安排',
          at: times[i],
        );
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final store = StoreProvider.of(context);
    final palette = AppPalette.of(context);
    final groups = <VaccineStatus, List<VaccineRecord>>{};
    for (final vaccine in store.vaccines) {
      final status = effectiveStatus(vaccine);
      groups.putIfAbsent(status, () => []).add(vaccine);
    }
    for (final list in groups.values) {
      list.sort((a, b) => a.dueDate.compareTo(b.dueDate));
    }
    final due = groups[VaccineStatus.due]?.length ?? 0;
    final booked = groups[VaccineStatus.booked]?.length ?? 0;
    final overdue = groups[VaccineStatus.overdue]?.length ?? 0;

    return Scaffold(
      body: SafeArea(
        child: Column(
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(10, 6, 12, 4),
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
                          '疫苗接种',
                          style: TextStyle(
                            fontSize: 22,
                            fontWeight: FontWeight.w700,
                            color: palette.ink,
                          ),
                        ),
                        Text(
                          '按国家免疫规划整理 · 支持自费疫苗',
                          style: TextStyle(fontSize: 11.5, color: palette.muted),
                        ),
                      ],
                    ),
                  ),
                  if (store.isAdmin)
                    TextButton.icon(
                      onPressed: () =>
                          showAppSheet(context, const _AddVaccineSheet()),
                      icon: const Icon(Icons.add_rounded, size: 18),
                      label: const Text('新增'),
                    ),
                ],
              ),
            ),
            Expanded(
              child: ListView(
                padding: const EdgeInsets.fromLTRB(16, 10, 16, 26),
                children: [
                  Row(
                    children: [
                      _summary(palette, '待接种', due, palette.coralInk,
                          palette.coralSoft),
                      const SizedBox(width: 8),
                      _summary(palette, '已预约', booked, palette.blueInk,
                          palette.blueSoft),
                      const SizedBox(width: 8),
                      _summary(palette, '已逾期', overdue, palette.danger,
                          palette.dangerSoft),
                    ],
                  ),
                  const SizedBox(height: 18),
                  for (final status in const [
                    VaccineStatus.overdue,
                    VaccineStatus.due,
                    VaccineStatus.booked,
                    VaccineStatus.done,
                    VaccineStatus.skipped,
                  ])
                    if ((groups[status] ?? const []).isNotEmpty) ...[
                      _groupHeader(status, groups[status]!.length, palette),
                      const SizedBox(height: 8),
                      for (final vaccine in groups[status]!)
                        Padding(
                          padding: const EdgeInsets.only(bottom: 9),
                          child: _VaccineCard(vaccine: vaccine),
                        ),
                      const SizedBox(height: 8),
                    ],
                  Padding(
                    padding: const EdgeInsets.only(top: 6),
                    child: Text(
                      '接种记录仅作家庭留档，具体接种安排请以接种门诊和医生意见为准。',
                      style: TextStyle(
                        fontSize: 11,
                        color: palette.muted2,
                        height: 1.55,
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _summary(
    AppPalette palette,
    String label,
    int count,
    Color ink,
    Color soft,
  ) {
    return Expanded(
      child: Container(
        padding: const EdgeInsets.symmetric(vertical: 12),
        decoration: BoxDecoration(
          color: soft,
          borderRadius: BorderRadius.circular(16),
        ),
        child: Column(
          children: [
            Text(
              '$count',
              style: TextStyle(
                fontSize: 22,
                fontWeight: FontWeight.w800,
                color: ink,
                height: 1.1,
              ),
            ),
            const SizedBox(height: 2),
            Text(
              label,
              style: TextStyle(fontSize: 10.5, color: ink),
            ),
          ],
        ),
      ),
    );
  }

  Widget _groupHeader(VaccineStatus status, int count, AppPalette palette) {
    final color = _statusInk(status, palette);
    return Row(
      children: [
        Icon(_statusIcon(status), size: 16, color: color),
        const SizedBox(width: 6),
        Text(
          vaccineStatusLabel(status),
          style: TextStyle(
            fontSize: 13.5,
            fontWeight: FontWeight.w700,
            color: palette.ink,
          ),
        ),
        const SizedBox(width: 6),
        Text(
          '$count 项',
          style: TextStyle(fontSize: 10.5, color: palette.muted2),
        ),
      ],
    );
  }
}

VaccineStatus effectiveStatus(VaccineRecord vaccine) {
  if (vaccine.status == VaccineStatus.due && daysUntil(vaccine.dueDate) < 0) {
    return VaccineStatus.overdue;
  }
  return vaccine.status;
}

Color _statusInk(VaccineStatus status, AppPalette palette) {
  switch (status) {
    case VaccineStatus.overdue:
      return palette.danger;
    case VaccineStatus.due:
      return palette.coralInk;
    case VaccineStatus.booked:
      return palette.blueInk;
    case VaccineStatus.done:
      return palette.sageInk;
    case VaccineStatus.skipped:
      return palette.muted2;
  }
}

Color _statusSoft(VaccineStatus status, AppPalette palette) {
  switch (status) {
    case VaccineStatus.overdue:
      return palette.dangerSoft;
    case VaccineStatus.due:
      return palette.coralSoft;
    case VaccineStatus.booked:
      return palette.blueSoft;
    case VaccineStatus.done:
      return palette.sageSoft;
    case VaccineStatus.skipped:
      return palette.bgDeep;
  }
}

IconData _statusIcon(VaccineStatus status) {
  switch (status) {
    case VaccineStatus.overdue:
      return Icons.warning_amber_rounded;
    case VaccineStatus.due:
      return Icons.event_available_rounded;
    case VaccineStatus.booked:
      return Icons.event_note_rounded;
    case VaccineStatus.done:
      return Icons.check_circle_rounded;
    case VaccineStatus.skipped:
      return Icons.remove_circle_outline_rounded;
  }
}

class _VaccineCard extends StatelessWidget {
  const _VaccineCard({required this.vaccine});

  final VaccineRecord vaccine;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final status = effectiveStatus(vaccine);
    final ink = _statusInk(status, palette);
    final soft = _statusSoft(status, palette);
    final days = daysUntil(vaccine.dueDate);
    final dueText = switch (vaccine.status) {
      VaccineStatus.done =>
        '${vaccine.doneAt?.month ?? vaccine.dueDate.month}月${vaccine.doneAt?.day ?? vaccine.dueDate.day}日已完成',
      VaccineStatus.skipped =>
        '原计划 ${vaccine.dueDate.month}月${vaccine.dueDate.day}日 · 已跳过',
      _ => days < 0
          ? '已逾期 ${-days} 天'
          : days == 0
              ? '今天接种'
              : '还有 $days 天',
    };
    return AppCard(
      padding: const EdgeInsets.fromLTRB(13, 12, 12, 12),
      radius: 18,
      onTap: () => showAppSheet(
        context,
        VaccineDetailSheet(vaccineId: vaccine.id),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SoftIcon(
            icon: Icons.vaccines_rounded,
            background: soft,
            foreground: ink,
            size: 42,
            iconSize: 21,
          ),
          const SizedBox(width: 11),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Expanded(
                      child: Text(
                        vaccine.name,
                        style: TextStyle(
                          fontSize: 14.5,
                          fontWeight: FontWeight.w700,
                          color: palette.ink,
                        ),
                      ),
                    ),
                    Container(
                      padding: const EdgeInsets.symmetric(
                          horizontal: 7, vertical: 2),
                      decoration: BoxDecoration(
                        color: vaccine.type == VaccineType.free
                            ? palette.sageSoft
                            : palette.coralSoft,
                        borderRadius: BorderRadius.circular(99),
                      ),
                      child: Text(
                        vaccine.type == VaccineType.free ? '免费 · 一类' : '自费 · 二类',
                        style: TextStyle(
                          fontSize: 9,
                          fontWeight: FontWeight.w600,
                          color: vaccine.type == VaccineType.free
                              ? palette.sageInk
                              : palette.coralInk,
                        ),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 3),
                Text(
                  '第 ${vaccine.dose} 针 / 共 ${vaccine.total} 针 · 应种 ${vaccine.dueDate.month}月${vaccine.dueDate.day}日',
                  style: TextStyle(fontSize: 10.8, color: palette.muted),
                ),
                const SizedBox(height: 4),
                Row(
                  children: [
                    Text(
                      dueText,
                      style: TextStyle(
                        fontSize: 10.8,
                        fontWeight: FontWeight.w600,
                        color: ink,
                      ),
                    ),
                    if (vaccine.note.isNotEmpty && vaccine.note != dueText) ...[
                      const SizedBox(width: 6),
                      Expanded(
                        child: Text(
                          '· ${vaccine.note}',
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                            fontSize: 10.5,
                            color: palette.muted2,
                          ),
                        ),
                      ),
                    ],
                  ],
                ),
              ],
            ),
          ),
          const SizedBox(width: 6),
          Icon(Icons.chevron_right_rounded, size: 18, color: palette.muted2),
        ],
      ),
    );
  }
}

class VaccineDetailSheet extends StatefulWidget {
  const VaccineDetailSheet({super.key, required this.vaccineId});

  final String vaccineId;

  @override
  State<VaccineDetailSheet> createState() => _VaccineDetailSheetState();
}

class _VaccineDetailSheetState extends State<VaccineDetailSheet> {
  int _tab = 0;

  @override
  Widget build(BuildContext context) {
    final store = StoreProvider.of(context);
    final palette = AppPalette.of(context);
    final matches =
        store.vaccines.where((item) => item.id == widget.vaccineId).toList();
    if (matches.isEmpty) {
      return const SheetFrame(
        title: '疫苗详情',
        child: EmptyState(
          icon: Icons.vaccines_rounded,
          title: '疫苗记录不存在',
        ),
      );
    }
    final vaccine = matches.first;
    final status = effectiveStatus(vaccine);
    final ink = _statusInk(status, palette);
    final soft = _statusSoft(status, palette);
    final pre = status == VaccineStatus.done;
    final days = daysUntil(vaccine.dueDate);
    final dueText = switch (vaccine.status) {
      VaccineStatus.done =>
        '${formatMonthDay(vaccine.doneAt ?? vaccine.dueDate)} 已完成',
      VaccineStatus.skipped => '原计划 ${formatMonthDay(vaccine.dueDate)} · 已跳过',
      _ => days < 0
          ? '已逾期 ${-days} 天'
          : days == 0
              ? '今天应种'
              : '建议 ${formatMonthDay(vaccine.dueDate)} 接种 · 还有 $days 天',
    };
    final tabs = switch (status) {
      VaccineStatus.done => ['接种记录', '接种后护理'],
      VaccineStatus.skipped => ['接种前注意', '接种后护理'],
      _ => ['接种前', '接种后'],
    };

    return SheetFrame(
      title: vaccine.name,
      subtitle: '疫苗详情 · ${vaccine.type == VaccineType.free ? '免费 · 一类' : '自费 · 二类'} · 第 ${vaccine.dose} 针 / 共 ${vaccine.total} 针 · 建议 ${formatMonthDay(vaccine.dueDate)}',
      footer: _footer(context, store, vaccine, status),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Container(
                padding:
                    const EdgeInsets.symmetric(horizontal: 9, vertical: 4),
                decoration: BoxDecoration(
                  color: soft,
                  borderRadius: BorderRadius.circular(99),
                ),
                child: Text(
                  vaccineStatusLabel(status),
                  style: TextStyle(
                    fontSize: 10.5,
                    fontWeight: FontWeight.w700,
                    color: ink,
                  ),
                ),
              ),
              const SizedBox(width: 6),
              Container(
                padding:
                    const EdgeInsets.symmetric(horizontal: 9, vertical: 4),
                decoration: BoxDecoration(
                  color: palette.bgDeep,
                  borderRadius: BorderRadius.circular(99),
                ),
                child: Text(
                  vaccine.type == VaccineType.free ? '免费 · 一类' : '自费 · 二类',
                  style: TextStyle(fontSize: 10.5, color: palette.muted),
                ),
              ),
            ],
          ),
          const SizedBox(height: 10),
          Container(
            width: double.infinity,
            padding: const EdgeInsets.all(12),
            decoration: BoxDecoration(
              color: soft,
              borderRadius: BorderRadius.circular(14),
            ),
            child: Text(
              dueText,
              style: TextStyle(
                fontSize: 12.5,
                fontWeight: FontWeight.w600,
                color: ink,
              ),
            ),
          ),
          if (vaccine.note.isNotEmpty && vaccine.note != dueText) ...[
            const SizedBox(height: 8),
            Text(
              vaccine.note,
              style: TextStyle(fontSize: 11.5, color: palette.muted),
            ),
          ],
          const SizedBox(height: 14),
          Container(
            padding: const EdgeInsets.all(4),
            decoration: BoxDecoration(
              color: palette.bgDeep,
              borderRadius: BorderRadius.circular(14),
            ),
            child: Row(
              children: [
                for (var index = 0; index < tabs.length; index++)
                  Expanded(
                    child: GestureDetector(
                      onTap: () => setState(() => _tab = index),
                      child: AnimatedContainer(
                        duration: const Duration(milliseconds: 150),
                        height: 38,
                        alignment: Alignment.center,
                        decoration: BoxDecoration(
                          color: _tab == index ? palette.card : Colors.transparent,
                          borderRadius: BorderRadius.circular(11),
                        ),
                        child: Text(
                          tabs[index],
                          style: TextStyle(
                            fontSize: 12,
                            fontWeight: _tab == index
                                ? FontWeight.w700
                                : FontWeight.w500,
                            color: _tab == index
                                ? palette.coralInk
                                : palette.muted,
                          ),
                        ),
                      ),
                    ),
                  ),
              ],
            ),
          ),
          const SizedBox(height: 12),
          if (pre && _tab == 0) _doneInfo(vaccine, palette),
          if (!pre) _tips(_tab == 0 ? _preTips : _postTips, palette),
          if (pre && _tab == 1) _tips(_postTips, palette),
          const SizedBox(height: 12),
          if (vaccine.reminder != null && vaccine.reminder!.isNotEmpty)
            Container(
              padding: const EdgeInsets.all(12),
              decoration: BoxDecoration(
                color: palette.amberSoft,
                borderRadius: BorderRadius.circular(14),
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      Icon(Icons.lightbulb_rounded,
                          size: 16, color: palette.amberInk),
                      const SizedBox(width: 5),
                      Text(
                        '本疫苗特别提醒',
                        style: TextStyle(
                          fontSize: 11.5,
                          fontWeight: FontWeight.w700,
                          color: palette.amberInk,
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 5),
                  Text(
                    vaccine.reminder!,
                    style: TextStyle(
                      fontSize: 11.5,
                      color: palette.amberInk,
                      height: 1.6,
                    ),
                  ),
                ],
              ),
            ),
          const SizedBox(height: 12),
          Text(
            '以上为一般接种提示，具体以接种门诊和疫苗说明书为准。',
            style: TextStyle(fontSize: 10, color: palette.muted2),
          ),
        ],
      ),
    );
  }

  Widget _doneInfo(VaccineRecord vaccine, AppPalette palette) {
    return Container(
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: palette.sageSoft,
        borderRadius: BorderRadius.circular(14),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(Icons.check_circle_rounded,
                  size: 17, color: palette.sageInk),
              const SizedBox(width: 6),
              Text(
                '已完成接种',
                style: TextStyle(
                  fontSize: 12.5,
                  fontWeight: FontWeight.w700,
                  color: palette.sageInk,
                ),
              ),
            ],
          ),
          const SizedBox(height: 6),
          Text(
            '接种日期 ${formatFullDate(vaccine.doneAt ?? vaccine.dueDate)}',
            style: TextStyle(fontSize: 12, color: palette.sageInk),
          ),
          if (vaccine.note.isNotEmpty) ...[
            const SizedBox(height: 3),
            Text(
              vaccine.note,
              style: TextStyle(fontSize: 11.5, color: palette.sageInk),
            ),
          ],
        ],
      ),
    );
  }

  Widget _tips(List<String> tips, AppPalette palette) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        for (final tip in tips)
          Padding(
            padding: const EdgeInsets.only(bottom: 7),
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Container(
                  width: 5,
                  height: 5,
                  margin: const EdgeInsets.only(top: 7),
                  decoration: BoxDecoration(
                    color: palette.coral,
                    shape: BoxShape.circle,
                  ),
                ),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    tip,
                    style: TextStyle(
                      fontSize: 12.5,
                      color: palette.inkSoft,
                      height: 1.6,
                    ),
                  ),
                ),
              ],
            ),
          ),
      ],
    );
  }

  Widget _footer(
    BuildContext context,
    AppStore store,
    VaccineRecord vaccine,
    VaccineStatus status,
  ) {
    final palette = AppPalette.of(context);
    if (!store.isAdmin) {
      return Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(
            '仅家庭管理员可登记或调整疫苗接种计划',
            style: TextStyle(fontSize: 11.5, color: palette.muted2),
          ),
          const SizedBox(height: 8),
          SizedBox(
            width: double.infinity,
            child: OutlinedButton(
              onPressed: () => Navigator.of(context).pop(),
              child: const Text('关闭'),
            ),
          ),
        ],
      );
    }
    if (status == VaccineStatus.skipped) {
      return SizedBox(
        width: double.infinity,
        child: FilledButton(
          onPressed: () async {
            final confirmed = await showConfirmDialog(
              context,
              title: '恢复 ${vaccine.name}？',
              message: '恢复后会重新进入待接种列表，并按建议日期提醒。',
              confirmText: '恢复',
            );
            if (!confirmed || !context.mounted) return;
            try {
              await store.updateVaccine(
                vaccine.copyWith(status: VaccineStatus.due, note: ''),
              );
              if (context.mounted) {
                Navigator.of(context).pop();
                showToast(context, '已恢复接种计划');
              }
            } on ApiException catch (e) {
              if (context.mounted) showToast(context, e.message);
            }
          },
          child: const Text('恢复接种'),
        ),
      );
    }
    if (status == VaccineStatus.done) {
      return SizedBox(
        width: double.infinity,
        child: OutlinedButton(
          onPressed: () => Navigator.of(context).pop(),
          child: const Text('关闭'),
        ),
      );
    }
    return Row(
      children: [
        Expanded(
          child: FilledButton(
            onPressed: () => showAppSheet(
              context,
              _VaccineDoneSheet(vaccine: vaccine),
            ),
            child: const Text('登记接种'),
          ),
        ),
        const SizedBox(width: 8),
        Expanded(
          child: OutlinedButton(
            onPressed: () async {
              final picked = await showDatePicker(
                context: context,
                initialDate: vaccine.dueDate.isBefore(DateTime.now())
                    ? DateTime.now()
                    : vaccine.dueDate,
                firstDate: dateOnly(DateTime.now()),
                lastDate: DateTime.now().add(const Duration(days: 365)),
                helpText: '选择预约日期',
                cancelText: '取消',
                confirmText: '预约',
              );
              if (picked == null || !context.mounted) return;
              try {
                await store.updateVaccine(
                  vaccine.copyWith(
                    status: VaccineStatus.booked,
                    bookedAt: picked,
                    note: '已预约 ${picked.month}月${picked.day}日',
                  ),
                );
                if (context.mounted) {
                  Navigator.of(context).pop();
                  showToast(context, '已预约 ${picked.month}月${picked.day}日');
                }
              } on ApiException catch (e) {
                if (context.mounted) showToast(context, e.message);
              }
            },
            child: const Text('预约'),
          ),
        ),
        const SizedBox(width: 8),
        Expanded(
          child: OutlinedButton(
            onPressed: () async {
              final confirmed = await showConfirmDialog(
                context,
                title: '跳过 ${vaccine.name}？',
                message: '跳过后不再触发逾期提醒，可在「已跳过」分组中找回。',
                confirmText: '跳过',
                danger: true,
              );
              if (!confirmed || !context.mounted) return;
              try {
                await store.updateVaccine(
                  vaccine.copyWith(
                    status: VaccineStatus.skipped,
                    note: '家长选择跳过',
                  ),
                );
                if (context.mounted) {
                  Navigator.of(context).pop();
                  showToast(context, '已跳过该疫苗');
                }
              } on ApiException catch (e) {
                if (context.mounted) showToast(context, e.message);
              }
            },
            style: OutlinedButton.styleFrom(foregroundColor: palette.muted),
            child: const Text('跳过'),
          ),
        ),
      ],
    );
  }

  static const _preTips = [
    '携带接种证、医保卡 / 身份证和预约码。',
    '宝宝无发热、腹泻、皮疹等不适。',
    '不要空腹，提前洗澡，穿宽松衣服。',
    '家长陪同，如实告知过敏史与既往接种反应。',
  ];

  static const _postTips = [
    '接种后留观 30 分钟再离开。',
    '24 小时内不洗澡，保持接种部位清洁。',
    '饮食清淡，多喝水，保证休息。',
    '局部红肿、低热通常 1–2 天自行缓解。',
    '高热不退、精神差、呼吸异常请及时就医。',
  ];
}

class _VaccineDoneSheet extends StatefulWidget {
  const _VaccineDoneSheet({required this.vaccine});

  final VaccineRecord vaccine;

  @override
  State<_VaccineDoneSheet> createState() => _VaccineDoneSheetState();
}

class _VaccineDoneSheetState extends State<_VaccineDoneSheet> {
  late DateTime _date;
  final _hospital = TextEditingController();
  final _batch = TextEditingController();
  final _reaction = TextEditingController();

  @override
  void initState() {
    super.initState();
    _date = DateTime.now();
  }

  @override
  void dispose() {
    _hospital.dispose();
    _batch.dispose();
    _reaction.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    final store = StoreProvider.read(context);
    final notes = <String>[
      '${_date.month}月${_date.day}日完成',
      if (_hospital.text.trim().isNotEmpty) _hospital.text.trim(),
      if (_batch.text.trim().isNotEmpty) '批号 ${_batch.text.trim()}',
      if (_reaction.text.trim().isNotEmpty) '反应：${_reaction.text.trim()}',
    ].join(' · ');
    try {
      await store.updateVaccine(
        widget.vaccine.copyWith(
          status: VaccineStatus.done,
          doneAt: _date,
          note: notes,
          clinicName: _hospital.text.trim(),
          batchNumber: _batch.text.trim(),
          reactionNote: _reaction.text.trim(),
        ),
      );
      if (!mounted) return;
      Navigator.of(context).pop();
      showToast(context, '${widget.vaccine.name} 已登记接种');
    } on ApiException catch (e) {
      if (mounted) showToast(context, e.message);
    }
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return SheetFrame(
      title: '登记接种',
      subtitle: '${widget.vaccine.name} · 第 ${widget.vaccine.dose} 针',
      footer: SizedBox(
        width: double.infinity,
        child: FilledButton(onPressed: _save, child: const Text('保存接种记录')),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text('接种日期', style: TextStyle(fontSize: 12.5, color: palette.muted)),
          const SizedBox(height: 7),
          Material(
            color: palette.cardSoft,
            borderRadius: BorderRadius.circular(16),
            child: InkWell(
              borderRadius: BorderRadius.circular(16),
              onTap: () async {
                final picked = await showDatePicker(
                  context: context,
                  initialDate: _date,
                  firstDate: dateOnly(DateTime.now().subtract(const Duration(days: 365))),
                  lastDate: dateOnly(DateTime.now()),
                  helpText: '选择接种日期',
                  cancelText: '取消',
                  confirmText: '确定',
                );
                if (picked != null) setState(() => _date = picked);
              },
              child: Container(
                padding:
                    const EdgeInsets.symmetric(horizontal: 14, vertical: 13),
                decoration: BoxDecoration(
                  borderRadius: BorderRadius.circular(16),
                  border: Border.all(color: palette.line),
                ),
                child: Row(
                  children: [
                    Text(
                      formatFullDate(_date),
                      style: TextStyle(fontSize: 14, color: palette.ink),
                    ),
                    const Spacer(),
                    Icon(Icons.calendar_today_rounded,
                        size: 16, color: palette.muted2),
                  ],
                ),
              ),
            ),
          ),
          const SizedBox(height: 12),
          TextField(
            controller: _hospital,
            decoration: const InputDecoration(
              labelText: '接种社区医院（可选）',
            ),
          ),
          const SizedBox(height: 10),
          TextField(
            controller: _batch,
            decoration: const InputDecoration(
              labelText: '疫苗批号 / 厂家（可选）',
            ),
          ),
          const SizedBox(height: 10),
          TextField(
            controller: _reaction,
            minLines: 1,
            maxLines: 3,
            decoration: const InputDecoration(
              labelText: '接种后反应观察（可选）',
              hintText: '例如：局部轻微红肿，无发热',
            ),
          ),
        ],
      ),
    );
  }
}

class _AddVaccineSheet extends StatefulWidget {
  const _AddVaccineSheet();

  @override
  State<_AddVaccineSheet> createState() => _AddVaccineSheetState();
}

class _AddVaccineSheetState extends State<_AddVaccineSheet> {
  late AppStore _store;
  final _name = TextEditingController();
  final _dose = TextEditingController(text: '1');
  final _total = TextEditingController(text: '1');
  final _reminder = TextEditingController();
  VaccineType _type = VaccineType.paid;
  DateTime _due = DateTime.now().add(const Duration(days: 7));
  String? _error;

  @override
  void initState() {
    super.initState();
    _store = StoreProvider.read(context);
  }

  @override
  void dispose() {
    _name.dispose();
    _dose.dispose();
    _total.dispose();
    _reminder.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    if (_name.text.trim().isEmpty) {
      setState(() => _error = '请填写疫苗名称');
      return;
    }
    final dose = int.tryParse(_dose.text) ?? 1;
    final total = int.tryParse(_total.text) ?? 1;
    if (dose < 1 || total < dose) {
      setState(() => _error = '针次需满足 1 ≤ 第几针 ≤ 总针次');
      return;
    }
    try {
      await _store.addVaccine(
        VaccineRecord(
          id: const Uuid().v4(),
          name: _name.text.trim(),
          dose: dose,
          total: total,
          type: _type,
          status: VaccineStatus.due,
          dueDate: _due,
          reminder:
              _reminder.text.trim().isEmpty ? null : _reminder.text.trim(),
        ),
      );
      if (!mounted) return;
      Navigator.of(context).pop();
      showToast(context, '已新增自定义疫苗');
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    }
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return SheetFrame(
      title: '新增疫苗',
      subtitle: '自定义疫苗或为现有计划增加一针',
      footer: SizedBox(
        width: double.infinity,
        child: FilledButton(onPressed: _save, child: const Text('保存疫苗')),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          TextField(
            controller: _name,
            decoration: const InputDecoration(
              labelText: '疫苗名称',
              hintText: '例如：流感疫苗',
            ),
          ),
          const SizedBox(height: 10),
          Row(
            children: [
              Expanded(
                child: TextField(
                  controller: _dose,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: '第几针'),
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: TextField(
                  controller: _total,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: '共几针'),
                ),
              ),
            ],
          ),
          const SizedBox(height: 12),
          Text('费用类型（默认自费 · 二类）',
              style: TextStyle(fontSize: 12.5, color: palette.muted)),
          const SizedBox(height: 7),
          Wrap(
            spacing: 8,
            children: [
              TagPill(
                label: '免费（一类）',
                isActive: _type == VaccineType.free,
                onTap: () => setState(() => _type = VaccineType.free),
              ),
              TagPill(
                label: '自费（二类）',
                isActive: _type == VaccineType.paid,
                onTap: () => setState(() => _type = VaccineType.paid),
              ),
            ],
          ),
          const SizedBox(height: 12),
          Text('建议接种日期', style: TextStyle(fontSize: 12.5, color: palette.muted)),
          const SizedBox(height: 6),
          Material(
            color: palette.cardSoft,
            borderRadius: BorderRadius.circular(16),
            child: InkWell(
              borderRadius: BorderRadius.circular(16),
              onTap: () async {
                final picked = await showDatePicker(
                  context: context,
                  initialDate: _due,
                  firstDate: DateTime.now().subtract(const Duration(days: 365)),
                  lastDate: DateTime.now().add(const Duration(days: 365 * 7)),
                  helpText: '选择建议日期',
                  cancelText: '取消',
                  confirmText: '确定',
                );
                if (picked != null) setState(() => _due = picked);
              },
              child: Container(
                padding:
                    const EdgeInsets.symmetric(horizontal: 14, vertical: 13),
                decoration: BoxDecoration(
                  borderRadius: BorderRadius.circular(16),
                  border: Border.all(color: palette.line),
                ),
                child: Row(
                  children: [
                    Text(
                      formatFullDate(_due),
                      style: TextStyle(fontSize: 14, color: palette.ink),
                    ),
                    const Spacer(),
                    Icon(Icons.calendar_today_rounded,
                        size: 16, color: palette.muted2),
                  ],
                ),
              ),
            ),
          ),
          const SizedBox(height: 12),
          TextField(
            controller: _reminder,
            minLines: 2,
            maxLines: 3,
            maxLength: 200,
            decoration: const InputDecoration(
              labelText: '专属提醒（可选）',
              hintText: '例如：接种后注意观察 48 小时',
              counterText: '',
            ),
          ),
          if (_error != null) ...[
            const SizedBox(height: 10),
            Text(_error!,
                style: TextStyle(color: palette.danger, fontSize: 12.5)),
          ],
        ],
      ),
    );
  }
}
