import 'dart:async';
import 'package:flutter/material.dart';
import 'package:uuid/uuid.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/notifications/reminder_schedule.dart';
import 'package:dear_baby/core/notifications/reminder_service.dart';
import 'package:dear_baby/core/notifications/reminder_sync.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/utils/units.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/core/widgets/time_quick_picker.dart';
import 'package:dear_baby/features/care/record_utils.dart';

class FeedingSheet extends StatefulWidget {
  const FeedingSheet({
    super.key,
    this.existing,
    this.initialMethod,
    this.nowProvider,
  });

  final CareRecord? existing;
  final FeedingMethod? initialMethod;
  final DateTime Function()? nowProvider;

  @override
  State<FeedingSheet> createState() => _FeedingSheetState();
}

class _FeedingSheetState extends State<FeedingSheet> {
  late AppStore _store;
  late FeedingMethod _method;
  late TextEditingController _amount;
  late TextEditingController _brand;
  late TextEditingController _note;
  late TextEditingController _foodName;
  late TextEditingController _foodAmount;
  late TextEditingController _leftMinutes;
  late TextEditingController _rightMinutes;
  late DateTime _at;
  bool _customTime = false;
  bool _breastBackfill = false;
  bool _firstTry = false;
  bool _draggingBottle = false;
  String _foodUnit = '勺';
  String? _acceptance;
  int _leftSeconds = 0;
  int _rightSeconds = 0;
  int? _runningSide;
  int? _lastActiveSide;
  late int _sideLimitMin;
  bool _leftReminded = false;
  bool _rightReminded = false;
  DateTime? _sideStartedAt;
  Timer? _ticker;
  String? _error;

  @override
  void initState() {
    super.initState();
    _store = StoreProvider.read(context);
    final existing = widget.existing;
    final babyMonths = _store.babyAgeMonths;
    var method = existing?.feedingMethod ??
        widget.initialMethod ??
        _store.settings.lastFeedingMethod ??
        FeedingMethod.formula;
    if (method == FeedingMethod.solids && babyMonths < 6 && existing == null) {
      method = FeedingMethod.formula;
    }
    _method = method;
    final unit = _store.settings.volumeUnit;
    final ml = existing?.amountMl ?? (method == FeedingMethod.formula ? 120 : 90);
    _amount = TextEditingController(
      text: _formatInput(mlToInput(ml, unit), unit),
    );
    _brand = TextEditingController(
      text: existing?.formulaBrand ?? _store.lastFormulaBrand ?? '爱他美 1 段',
    );
    _note = TextEditingController(text: existing?.note ?? '');
    _foodName = TextEditingController(text: existing?.foodName ?? '');
    _foodAmount = TextEditingController(text: existing?.foodAmount ?? '1');
    _foodUnit = existing?.foodUnit ?? '勺';
    _acceptance = existing?.acceptance;
    _firstTry = existing?.firstTry ?? false;
    _leftSeconds = existing?.leftSeconds ?? 0;
    _rightSeconds = existing?.rightSeconds ?? 0;
    _sideLimitMin = _store.settings.breastSideLimitMin;
    _breastBackfill = existing != null;
    _leftMinutes = TextEditingController(
      text: ((existing?.leftSeconds ?? 0) / 60).round().toString(),
    );
    _rightMinutes = TextEditingController(
      text: ((existing?.rightSeconds ?? 0) / 60).round().toString(),
    );
    _at = existing?.at ?? initialTimeForSelectedDate(_store.selectedDate);
    _customTime = existing != null;
    _ticker = Timer.periodic(const Duration(seconds: 1), (_) => _tick());
  }

  @override
  void dispose() {
    _ticker?.cancel();
    unawaited(ReminderService.instance.cancel(breastSideReminderId));
    _amount.dispose();
    _brand.dispose();
    _note.dispose();
    _foodName.dispose();
    _foodAmount.dispose();
    _leftMinutes.dispose();
    _rightMinutes.dispose();
    super.dispose();
  }

  String _formatInput(double value, VolumeUnit unit) =>
      unit == VolumeUnit.oz ? value.toStringAsFixed(1) : value.round().toString();

  DateTime _now() => (widget.nowProvider ?? DateTime.now)();

  void _tick() {
    final started = _sideStartedAt;
    if (_runningSide == null || started == null) return;
    final elapsed = _now().difference(started).inSeconds;
    setState(() {
      if (_runningSide == 1) {
        _leftSeconds = _leftBase + elapsed;
      } else {
        _rightSeconds = _rightBase + elapsed;
      }
    });
    final limitMin = _sideLimitMin;
    if (limitMin > 0 && !_breastBackfill) {
      if (_runningSide == 1 &&
          _leftSeconds >= limitMin * 60 &&
          !_leftReminded) {
        _leftReminded = true;
        unawaited(_showSideLimitReminder(1, limitMin));
      } else if (_runningSide == 2 &&
          _rightSeconds >= limitMin * 60 &&
          !_rightReminded) {
        _rightReminded = true;
        unawaited(_showSideLimitReminder(2, limitMin));
      }
    }
  }

  int _leftBase = 0;
  int _rightBase = 0;

  Future<void> _showSideLimitReminder(
    int side,
    int limitMin, {
    bool isPreview = false,
  }) async {
    if (!mounted) return;
    final palette = AppPalette.of(context);
    final sideLabel = side == 1 ? '左侧' : '右侧';
    await showDialog<void>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        backgroundColor: palette.card,
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(24)),
        title: Text(
          '$sideLabel已到 $limitMin 分钟',
          style: TextStyle(
            fontSize: 18,
            fontWeight: FontWeight.w800,
            color: palette.ink,
          ),
        ),
        content: Container(
          padding: const EdgeInsets.all(14),
          decoration: BoxDecoration(
            color: palette.cardSoft,
            borderRadius: BorderRadius.circular(18),
            border: Border.all(color: palette.line),
          ),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Container(
                width: 48,
                height: 48,
                decoration: BoxDecoration(
                  color: palette.amberSoft,
                  borderRadius: BorderRadius.circular(16),
                ),
                child: Icon(
                  Icons.schedule_rounded,
                  size: 26,
                  color: palette.amberInk,
                ),
              ),
              const SizedBox(height: 10),
              Text(
                '已达到你设置的单边提醒时长',
                textAlign: TextAlign.center,
                style: TextStyle(
                  fontSize: 16,
                  fontWeight: FontWeight.w800,
                  color: palette.ink,
                ),
              ),
              const SizedBox(height: 6),
              Text(
                '可以检查宝宝状态，或结束这一侧。计时仍会继续，不会自动暂停。',
                textAlign: TextAlign.center,
                style: TextStyle(
                  fontSize: 12.5,
                  color: palette.muted,
                  height: 1.55,
                ),
              ),
            ],
          ),
        ),
        actionsPadding: const EdgeInsets.fromLTRB(16, 0, 16, 14),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(dialogContext).pop(),
            style: TextButton.styleFrom(foregroundColor: palette.muted),
            child: const Text('继续计时'),
          ),
          FilledButton(
            onPressed: () {
              Navigator.of(dialogContext).pop();
              if (!isPreview && mounted && _runningSide == side) {
                _pauseTimer();
              }
            },
            child: Text('结束$sideLabel'),
          ),
        ],
      ),
    );
  }

  Future<void> _openBreastLimitSettings() async {
    final palette = AppPalette.of(context);
    const presets = [0, 10, 15, 20, 30];
    var selectedLimit = _sideLimitMin;
    var isCustom = !presets.contains(selectedLimit);
    final customController = TextEditingController(
      text: isCustom ? selectedLimit.toString() : '15',
    );
    String? error;

    final savedLimit = await showDialog<int>(
      context: context,
      builder: (dialogContext) => StatefulBuilder(
        builder: (dialogContext, setDialogState) {
          int? parseCurrentValue() {
            if (!isCustom) return selectedLimit;
            final raw = int.tryParse(customController.text.trim());
            return raw;
          }

          return AlertDialog(
            backgroundColor: palette.card,
            shape: RoundedRectangleBorder(
              borderRadius: BorderRadius.circular(24),
            ),
            title: Text(
              '设置单边最长时长',
              style: TextStyle(
                fontSize: 18,
                fontWeight: FontWeight.w800,
                color: palette.ink,
              ),
            ),
            content: SingleChildScrollView(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    '每一侧分别计时。达到时长后会提醒一次，计时不会自动暂停。',
                    style: TextStyle(
                      fontSize: 13,
                      color: palette.muted,
                      height: 1.55,
                    ),
                  ),
                  const SizedBox(height: 12),
                  GridView.count(
                    crossAxisCount: 3,
                    shrinkWrap: true,
                    physics: const NeverScrollableScrollPhysics(),
                    mainAxisSpacing: 8,
                    crossAxisSpacing: 8,
                    childAspectRatio: 2.1,
                    children: [
                      for (final preset in presets)
                        _limitChoiceButton(
                          palette,
                          label: preset == 0 ? '关闭' : '$preset 分钟',
                          active: !isCustom && selectedLimit == preset,
                          onTap: () => setDialogState(() {
                            isCustom = false;
                            selectedLimit = preset;
                            error = null;
                          }),
                        ),
                      _limitChoiceButton(
                        palette,
                        label: '自定义',
                        active: isCustom,
                        onTap: () => setDialogState(() {
                          isCustom = true;
                          error = null;
                        }),
                      ),
                    ],
                  ),
                  if (isCustom) ...[
                    const SizedBox(height: 10),
                    Row(
                      children: [
                        Expanded(
                          child: TextField(
                            controller: customController,
                            keyboardType: TextInputType.number,
                            autofocus: true,
                            onChanged: (_) => setDialogState(() => error = null),
                            decoration: const InputDecoration(
                              hintText: '1–60',
                              contentPadding: EdgeInsets.symmetric(
                                horizontal: 14,
                                vertical: 10,
                              ),
                            ),
                          ),
                        ),
                        const SizedBox(width: 8),
                        Text(
                          '分钟（1–60）',
                          style: TextStyle(fontSize: 12, color: palette.muted),
                        ),
                      ],
                    ),
                  ],
                  const SizedBox(height: 12),
                  Container(
                    padding: const EdgeInsets.all(10),
                    decoration: BoxDecoration(
                      color: palette.sageSoft,
                      borderRadius: BorderRadius.circular(14),
                    ),
                    child: Row(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Icon(
                          Icons.info_outline_rounded,
                          size: 16,
                          color: palette.sageInk,
                        ),
                        const SizedBox(width: 7),
                        Expanded(
                          child: Text(
                            '达到设定时长时，会显示「继续计时 / 结束这一侧」。设置只保存在这台设备，不会同步给其他家人。',
                            style: TextStyle(
                              fontSize: 11.5,
                              color: palette.sageInk,
                              height: 1.5,
                            ),
                          ),
                        ),
                      ],
                    ),
                  ),
                  const SizedBox(height: 4),
                  Center(
                    child: TextButton(
                      onPressed: () {
                        final val = parseCurrentValue();
                        if (val == null || val < 1 || val > 60) {
                          setDialogState(() {
                            error = isCustom
                                ? '自定义时长需为 1–60 分钟'
                                : '请先选择 1–60 分钟以预览提醒';
                          });
                          return;
                        }
                        _showSideLimitReminder(1, val, isPreview: true);
                      },
                      style: TextButton.styleFrom(
                        foregroundColor: palette.coralInk,
                        textStyle: const TextStyle(
                          fontSize: 12,
                          decoration: TextDecoration.underline,
                        ),
                      ),
                      child: const Text('预览提醒对话框'),
                    ),
                  ),
                  if (error != null) ...[
                    const SizedBox(height: 4),
                    Row(
                      children: [
                        Icon(
                          Icons.error_outline_rounded,
                          size: 15,
                          color: palette.danger,
                        ),
                        const SizedBox(width: 5),
                        Expanded(
                          child: Text(
                            error!,
                            style: TextStyle(
                              fontSize: 12,
                              color: palette.danger,
                            ),
                          ),
                        ),
                      ],
                    ),
                  ],
                ],
              ),
            ),
            actionsPadding: const EdgeInsets.fromLTRB(16, 0, 16, 14),
            actions: [
              TextButton(
                onPressed: () => Navigator.of(dialogContext).pop(),
                style: TextButton.styleFrom(foregroundColor: palette.muted),
                child: const Text('取消'),
              ),
              FilledButton(
                onPressed: () {
                  final val = parseCurrentValue();
                  if (val == null ||
                      val < 0 ||
                      val > 60 ||
                      (isCustom && val < 1)) {
                    setDialogState(() {
                      error = isCustom
                          ? '自定义时长需为 1–60 分钟'
                          : '请输入 1–60 分钟，或选择关闭';
                    });
                    return;
                  }
                  Navigator.of(dialogContext).pop(val);
                },
                child: const Text('保存设置'),
              ),
            ],
          );
        },
      ),
    );
    customController.dispose();

    if (savedLimit == null || !mounted) return;
    await _store.setBreastSideLimitMin(savedLimit);
    if (!mounted) return;
    setState(() {
      _sideLimitMin = _store.settings.breastSideLimitMin;
      _leftReminded = false;
      _rightReminded = false;
    });
    showToast(
      context,
      _sideLimitMin > 0
          ? '单边最长时长已设为 $_sideLimitMin 分钟'
          : '单边时长提醒已关闭',
    );
  }

  Widget _limitChoiceButton(
    AppPalette palette, {
    required String label,
    required bool active,
    required VoidCallback onTap,
  }) {
    return Material(
      color: active ? palette.coralSoft : palette.bgDeep,
      borderRadius: BorderRadius.circular(13),
      child: InkWell(
        borderRadius: BorderRadius.circular(13),
        onTap: onTap,
        child: Container(
          alignment: Alignment.center,
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(13),
            border: Border.all(
              color: active
                  ? palette.coral.withValues(alpha: .55)
                  : palette.coral.withValues(alpha: 0),
            ),
          ),
          child: Text(
            label,
            style: TextStyle(
              fontSize: 12.5,
              fontWeight: FontWeight.w700,
              color: active ? palette.coralInk : palette.muted,
            ),
          ),
        ),
      ),
    );
  }

  void _toggleSide(int side) {
    if (_runningSide == side) {
      _pauseTimer();
      return;
    }
    _pauseTimer();
    setState(() {
      _runningSide = side;
      _lastActiveSide = side;
      _sideStartedAt = _now();
      _leftBase = _leftSeconds;
      _rightBase = _rightSeconds;
    });
    _scheduleSideReminder();
  }

  void _scheduleSideReminder() {
    if (!_store.settings.remindersEnabled ||
        !_store.settings.breastSideReminders ||
        _sideLimitMin <= 0 ||
        _breastBackfill) {
      return;
    }
    final accumulated = _runningSide == 1 ? _leftSeconds : _rightSeconds;
    unawaited(ReminderService.instance.schedule(
      id: breastSideReminderId,
      title: '亲喂单边到点',
      body: '本侧已到设定时长，可继续或结束这一侧',
      at: breastSideReminderTimeFromAccumulated(
        now: _now(),
        accumulatedSeconds: accumulated,
        maxMinutes: _sideLimitMin,
      ),
    ));
  }

  void _pauseTimer() {
    if (_runningSide == null) return;
    unawaited(ReminderService.instance.cancel(breastSideReminderId));
    setState(() {
      _leftBase = _leftSeconds;
      _rightBase = _rightSeconds;
      _runningSide = null;
      _sideStartedAt = null;
    });
  }

  void _switchBreastSide() {
    final target = _runningSide == 1
        ? 2
        : _runningSide == 2
            ? 1
            : (_lastActiveSide == 1 ? 2 : 1);
    _toggleSide(target);
  }

  void _adjustAmount(double delta, VolumeUnit unit) {
    final current = double.tryParse(_amount.text) ?? 0;
    var next = current + delta;
    final max = bottleMax(unit);
    next = next.clamp(0, max).toDouble();
    setState(() {
      _amount.text = _formatInput(next, unit);
    });
  }

  double get _amountMl {
    final unit = _store.settings.volumeUnit;
    return inputToMl(double.tryParse(_amount.text) ?? 0, unit);
  }

  void _setBottleFraction(double fraction) {
    final unit = _store.settings.volumeUnit;
    final max = bottleMax(unit);
    final snapped = snapBottleAmount(fraction.clamp(0, 1) * max, unit);
    setState(() => _amount.text = _formatInput(snapped, unit));
  }

  Future<bool> _confirmDuplicate() async {
    final duplicate = _store.findRecentDuplicate(CareType.feeding, _at);
    if (duplicate == null || widget.existing != null) return true;
    final minutes = _at.difference(duplicate.at).abs().inMinutes;
    final lead = formatDuplicateLead(minutes);
    final result = await showConfirmDialog(
      context,
      title: '刚刚记录过一次',
      message: '$lead ${duplicate.recorder} 刚记录过一次喂养，是否仍要保存？',
      confirmText: '仍然保存',
      cancelText: '取消',
    );
    return result;
  }

  Future<void> _save() async {
    String? error;
    if (_method == FeedingMethod.formula || _method == FeedingMethod.bottle) {
      if (_amountMl <= 0 || _amountMl > 500) error = '请填写有效的奶量（1–500ml）';
      if (error == null &&
          _method == FeedingMethod.formula &&
          _brand.text.trim().length > 40) {
        error = '奶粉品牌最多 40 字';
      }
    } else if (_method == FeedingMethod.breast) {
      final total = _breastBackfill
          ? ((int.tryParse(_leftMinutes.text) ?? 0) +
                  (int.tryParse(_rightMinutes.text) ?? 0)) *
              60
          : _leftSeconds + _rightSeconds;
      if (total <= 0) error = '请先开始计时，或切换到补录填写时长';
    } else {
      final foodName = _foodName.text.trim();
      if (foodName.isEmpty) {
        error = '请填写食物名称';
      } else if (foodName.length > 40) {
        error = '食物名称最多 40 字';
      }
    }
    if (error == null && _note.text.trim().length > 500) {
      error = '备注最多 500 字';
    }
    if (error != null) {
      setState(() => _error = error);
      return;
    }
    var forcedByLocalCheck = false;
    final recordIsPast = !isSameDate(_at, DateTime.now());
    final isBackfill = widget.existing == null && recordIsPast;
    if (isBackfill) {
      final confirmed = await confirmBackfillSave(context, _at);
      if (!confirmed || !mounted) return;
    } else {
      final duplicate = _store.findRecentDuplicate(CareType.feeding, _at);
      if (duplicate != null && widget.existing == null) {
        if (!await _confirmDuplicate() || !mounted) return;
        forcedByLocalCheck = true;
      }
    }

    final existing = widget.existing;
    final backfillFlag = existing == null
        ? recordIsPast
        : (isSameDate(existing.at, _at)
            ? existing.isBackfill
            : recordIsPast);
    final unitValue = _amountMl;
    final record = CareRecord(
      id: existing?.id ?? const Uuid().v4(),
      type: CareType.feeding,
      at: _at,
      recorder: existing?.recorder ?? _store.currentMemberName,
      version: existing?.version ?? 1,
      isBackfill: backfillFlag,
      createdAt: existing?.createdAt,
      feedingMethod: _method,
      amountMl: _method == FeedingMethod.formula || _method == FeedingMethod.bottle
          ? unitValue.roundToDouble()
          : null,
      leftSeconds: _method == FeedingMethod.breast
          ? (_breastBackfill
              ? (int.tryParse(_leftMinutes.text) ?? 0) * 60
              : _leftSeconds)
          : null,
      rightSeconds: _method == FeedingMethod.breast
          ? (_breastBackfill
              ? (int.tryParse(_rightMinutes.text) ?? 0) * 60
              : _rightSeconds)
          : null,
      formulaBrand: _method == FeedingMethod.formula
          ? (_brand.text.trim().isEmpty ? null : _brand.text.trim())
          : null,
      foodName: _method == FeedingMethod.solids
          ? _foodName.text.trim()
          : null,
      foodAmount: _method == FeedingMethod.solids
          ? _foodAmount.text.trim()
          : null,
      foodUnit: _method == FeedingMethod.solids ? _foodUnit : null,
      firstTry: _method == FeedingMethod.solids && _firstTry,
      acceptance: _method == FeedingMethod.solids ? _acceptance : null,
      note: _note.text.trim().isEmpty ? null : _note.text.trim(),
      tags: existing?.tags ?? const [],
    );

    final ok = await saveCareRecordWithGuards(
      context,
      _store,
      record,
      isEdit: existing != null,
      force: forcedByLocalCheck,
    );
    if (!ok || !mounted) return;
    unawaited(ReminderService.instance.cancel(breastSideReminderId));
    if (_store.settings.remindersEnabled &&
        _store.settings.foodObservationReminders &&
        _method == FeedingMethod.solids &&
        _firstTry) {
      unawaited(ReminderService.instance.schedule(
        id: foodObservationReminderId,
        title: '辅食观察期结束',
        body: '72 小时观察期已结束，请留意宝宝是否有过敏反应',
        at: foodObservationReminderTime(
          watchUntil: _at.add(const Duration(hours: 72)),
        ),
      ));
    }
    Navigator.of(context).pop();
    showToast(
      context,
      saveSuccessMessage(
        _store,
        record.id,
        existing != null
            ? '已更新喂养记录'
            : isBackfill
                ? '已补录到 ${formatMonthDay(_at)}'
                : '已保存喂养记录',
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final unit = _store.settings.volumeUnit;
    final editing = widget.existing != null;
    final isPast = !editing && !isSameDate(_at, DateTime.now());
    return SheetFrame(
      title: editing ? '编辑喂养记录' : (isPast ? '补录喂养' : '记录喂养'),
      subtitle: editing
          ? '修改后会影响${isToday(_at) ? '今日' : formatMonthDay(_at)}汇总'
          : (isPast
              ? '补录 ${formatMonthDay(_at)} 的喂养'
              : '记录一笔，家人都会看到'),
      scrollPhysics:
          _draggingBottle ? const NeverScrollableScrollPhysics() : null,
      footer: SizedBox(
        width: double.infinity,
        child: FilledButton(
          onPressed: _save,
          child: Text(editing
              ? '保存修改'
              : (isPast ? '保存补录' : '保存喂养记录')),
        ),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (isPast) BackfillBanner(date: _at),
          _methodTabs(palette),
          if (!_store.solidsVisible && !_store.settings.foodHintSeen) ...[
            const SizedBox(height: 7),
            Text(
              '宝宝未满 6 个月，左滑还有「辅食」→',
              style: TextStyle(fontSize: 11.5, color: palette.muted2),
            ),
          ],
          const SizedBox(height: 14),
          if (_method == FeedingMethod.breast)
            _breastBody(palette)
          else if (_method == FeedingMethod.solids)
            _solidsBody(palette)
          else
            _bottleBody(palette, unit),
          const SizedBox(height: 16),
          TimeQuickPicker(
            value: _at,
            firstDate: dateOnly(_store.baby.birthday),
            lastDate: dateOnly(DateTime.now()),
            isCustomSelected: _customTime,
            onCustomChanged: (value) => setState(() => _customTime = value),
            onChanged: (value) => setState(() => _at = value),
          ),
          const SizedBox(height: 14),
          _label('备注（可选）', palette),
          const SizedBox(height: 7),
          TextField(
            controller: _note,
            minLines: 1,
            maxLines: 3,
            decoration: const InputDecoration(hintText: '例如：喝完拍了拍嗝'),
          ),
          if (_error != null) ...[
            const SizedBox(height: 10),
            Text(_error!, style: TextStyle(color: palette.danger, fontSize: 12.5)),
          ],
        ],
      ),
    );
  }

  Widget _methodTabs(AppPalette palette) {
    final methods = [
      FeedingMethod.formula,
      FeedingMethod.breast,
      FeedingMethod.bottle,
      FeedingMethod.solids,
    ];
    return SizedBox(
      height: 46,
      child: LayoutBuilder(
        builder: (context, constraints) {
          if (_store.solidsVisible) {
            return Row(
              children: [
                for (var i = 0; i < methods.length; i++) ...[
                  Expanded(child: _methodTabItem(methods[i], palette)),
                  if (i != methods.length - 1) const SizedBox(width: 6),
                ],
              ],
            );
          }
          final tabWidth = ((constraints.maxWidth - 16) / 3).clamp(88.0, 140.0);
          return NotificationListener<ScrollNotification>(
            onNotification: (notification) {
              if (notification is ScrollStartNotification) {
                _store.markFoodHintSeen();
              }
              return false;
            },
            child: ListView.separated(
              scrollDirection: Axis.horizontal,
              itemCount: methods.length,
              separatorBuilder: (_, __) => const SizedBox(width: 8),
              itemBuilder: (context, index) => SizedBox(
                width: tabWidth,
                child: _methodTabItem(methods[index], palette),
              ),
            ),
          );
        },
      ),
    );
  }

  Widget _methodTabItem(FeedingMethod method, AppPalette palette) {
    final active = _method == method;
    return GestureDetector(
      onTap: () => setState(() {
        _method = method;
        _error = null;
      }),
      child: AnimatedContainer(
        duration: const Duration(milliseconds: 160),
        alignment: Alignment.center,
        decoration: BoxDecoration(
          color: active ? palette.coral : palette.cardSoft,
          borderRadius: BorderRadius.circular(14),
          border: Border.all(
            color: active ? palette.coral : palette.line,
          ),
        ),
        child: Text(
          feedingMethodLabel(method),
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          style: TextStyle(
            fontSize: 13.5,
            fontWeight: active ? FontWeight.w700 : FontWeight.w500,
            color: active ? Colors.white : palette.inkSoft,
          ),
        ),
      ),
    );
  }

  Widget _bottleBody(AppPalette palette, VolumeUnit unit) {
    final recent = _store.activeRecords
        .where((record) =>
            record.type == CareType.feeding &&
            record.amountMl != null &&
            (record.feedingMethod == FeedingMethod.formula ||
                record.feedingMethod == FeedingMethod.bottle))
        .toList()
      ..sort((a, b) => b.at.compareTo(a.at));
    final recentAmounts =
        recent.take(3).map((record) => record.amountMl!).toList();
    final max = bottleMax(unit);
    final fraction = unit == VolumeUnit.oz
        ? ((double.tryParse(_amount.text) ?? 0) / max).clamp(0.0, 1.0)
        : (_amountMl / max).clamp(0.0, 1.0);

    const bottleHeight = _BottleGeometry.height;
    const labelBoxHeight = 18.0;
    const tickFractions = [1.0, 0.75, 0.50, 0.25, 0.0];
    final tickLabels = unit == VolumeUnit.oz
        ? const ['8oz', '6oz', '4oz', '2oz', '0oz']
        : const ['240ml', '180ml', '120ml', '60ml', '0ml'];

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          crossAxisAlignment: CrossAxisAlignment.center,
          children: [
            Column(
              children: [
                Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    SizedBox(
                      width: 42,
                      height: bottleHeight,
                      child: Stack(
                        children: [
                          for (var i = 0; i < tickFractions.length; i++)
                            Positioned(
                              right: 0,
                              top: _BottleGeometry.yForFraction(
                                      tickFractions[i]) -
                                  labelBoxHeight / 2,
                              height: labelBoxHeight,
                              child: Align(
                                alignment: Alignment.centerRight,
                                child: _TickLabel(tickLabels[i]),
                              ),
                            ),
                        ],
                      ),
                    ),
                    const SizedBox(width: 4),
                    GestureDetector(
                      behavior: HitTestBehavior.opaque,
                      onTapDown: (details) =>
                          _handleBottleDrag(details.localPosition),
                      onVerticalDragStart: (details) {
                        setState(() => _draggingBottle = true);
                        _handleBottleDrag(details.localPosition);
                      },
                      onVerticalDragUpdate: (details) =>
                          _handleBottleDrag(details.localPosition),
                      onVerticalDragEnd: (_) =>
                          setState(() => _draggingBottle = false),
                      onVerticalDragCancel: () =>
                          setState(() => _draggingBottle = false),
                      child: SizedBox(
                        width: 118,
                        height: bottleHeight,
                        child: Stack(
                          clipBehavior: Clip.none,
                          children: [
                            Positioned.fill(
                              child: CustomPaint(
                                painter: _BottlePainter(
                                  fraction: fraction,
                                  palette: palette,
                                  dragging: _draggingBottle,
                                ),
                              ),
                            ),
                            if (_draggingBottle)
                              Positioned(
                                top: (_BottleGeometry.yForFraction(fraction) -
                                        30)
                                    .clamp(4.0, bottleHeight - 30),
                                left: 12,
                                right: 12,
                                child: Container(
                                  padding: const EdgeInsets.symmetric(
                                      horizontal: 6, vertical: 3),
                                  alignment: Alignment.center,
                                  decoration: BoxDecoration(
                                    color: palette.ink,
                                    borderRadius: BorderRadius.circular(99),
                                  ),
                                  child: Text(
                                    formatVolume(_amountMl, unit),
                                    style: const TextStyle(
                                      fontSize: 10.5,
                                      fontWeight: FontWeight.w700,
                                      color: Colors.white,
                                    ),
                                  ),
                                ),
                              ),
                          ],
                        ),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 2),
                Padding(
                  padding: const EdgeInsets.only(left: 46),
                  child: Text(
                    '上下拖动奶瓶',
                    style: TextStyle(fontSize: 10, color: palette.muted2),
                  ),
                ),
              ],
            ),
            const SizedBox(width: 6),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      _stepButton(palette, Icons.remove_rounded,
                          () => _adjustAmount(-bottleStep(unit), unit)),
                      Expanded(
                        child: GestureDetector(
                          onTap: _editAmount,
                          child: Row(
                            mainAxisAlignment: MainAxisAlignment.center,
                            crossAxisAlignment: CrossAxisAlignment.baseline,
                            textBaseline: TextBaseline.alphabetic,
                            children: [
                              Flexible(
                                child: FittedBox(
                                  fit: BoxFit.scaleDown,
                                  child: Text(
                                    unit == VolumeUnit.oz
                                        ? (double.tryParse(_amount.text) ?? 0)
                                            .toStringAsFixed(1)
                                        : (double.tryParse(_amount.text) ?? 0)
                                            .round()
                                            .toString(),
                                    maxLines: 1,
                                    style: TextStyle(
                                      fontSize: 30,
                                      fontWeight: FontWeight.w800,
                                      color: palette.ink,
                                      height: 1,
                                    ),
                                  ),
                                ),
                              ),
                              const SizedBox(width: 2),
                              Text(
                                unit == VolumeUnit.oz ? 'oz' : 'ml',
                                style: TextStyle(
                                  fontSize: 12,
                                  color: palette.muted,
                                ),
                              ),
                            ],
                          ),
                        ),
                      ),
                      _stepButton(palette, Icons.add_rounded,
                          () => _adjustAmount(bottleStep(unit), unit)),
                    ],
                  ),
                  const SizedBox(height: 12),
                  Text(
                    '最近三次',
                    style: TextStyle(fontSize: 11.5, color: palette.muted),
                  ),
                  const SizedBox(height: 6),
                  if (recentAmounts.isEmpty)
                    Text(
                      '还没有喂养记录',
                      style: TextStyle(fontSize: 11, color: palette.muted2),
                    )
                  else
                    Row(
                      children: [
                        for (var i = 0; i < recentAmounts.length; i++) ...[
                          Expanded(
                            child: GestureDetector(
                              onTap: () => setState(() {
                                _amount.text = _formatInput(
                                    mlToInput(recentAmounts[i], unit), unit);
                              }),
                              child: Container(
                                height: 34,
                                alignment: Alignment.center,
                                decoration: BoxDecoration(
                                  color: (_amountMl - recentAmounts[i]).abs() < 1
                                      ? palette.coral
                                      : palette.cardSoft,
                                  borderRadius: BorderRadius.circular(999),
                                  border: Border.all(
                                    color:
                                        (_amountMl - recentAmounts[i]).abs() < 1
                                            ? palette.coral
                                            : palette.line,
                                  ),
                                ),
                                child: Text(
                                  formatVolume(recentAmounts[i], unit),
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: TextStyle(
                                    fontSize: 11,
                                    fontWeight: FontWeight.w600,
                                    color:
                                        (_amountMl - recentAmounts[i]).abs() < 1
                                            ? Colors.white
                                            : palette.inkSoft,
                                  ),
                                ),
                              ),
                            ),
                          ),
                          if (i != recentAmounts.length - 1)
                            const SizedBox(width: 5),
                        ],
                        for (var i = recentAmounts.length; i < 3; i++) ...[
                          const SizedBox(width: 5),
                          const Expanded(child: SizedBox.shrink()),
                        ],
                      ],
                    ),
                  const SizedBox(height: 10),
                  Text(
                    '${_method == FeedingMethod.formula ? '奶粉按冲调后实际奶液量记录。' : '瓶喂母乳按实际喝到量记录。'}'
                    '${unit == VolumeUnit.oz ? '0–8.0oz，拖动 0.5oz，按钮 0.2oz；点击数字可输入。' : '0–240ml，拖动 10ml，按钮 5ml；点击数字可输入。'}',
                    style: TextStyle(
                      fontSize: 10.5,
                      color: palette.muted2,
                      height: 1.45,
                    ),
                  ),
                ],
              ),
            ),
          ],
        ),
        if (_method == FeedingMethod.formula) ...[
          const SizedBox(height: 14),
          _label('奶粉品牌 / 段数', palette),
          const SizedBox(height: 7),
          TextField(
            controller: _brand,
            decoration: const InputDecoration(hintText: '默认沿用上次配方奶品牌'),
          ),
        ],
      ],
    );
  }

  void _handleBottleDrag(Offset position) {
    _setBottleFraction(_BottleGeometry.fractionForDy(position.dy));
  }

  Widget _stepButton(AppPalette palette, IconData icon, VoidCallback onTap) {
    return Material(
      color: palette.cardSoft,
      borderRadius: BorderRadius.circular(14),
      child: InkWell(
        borderRadius: BorderRadius.circular(14),
        onTap: onTap,
        child: SizedBox(
          width: 34,
          height: 44,
          child: Icon(icon, size: 20, color: palette.ink),
        ),
      ),
    );
  }

  Future<void> _editAmount() async {
    final unit = _store.settings.volumeUnit;
    final raw = await showTextInputDialog(
      context,
      title: unit == VolumeUnit.oz ? '输入奶量 (0–8.0oz)' : '输入奶量 (0–240ml)',
      initialText: _amount.text,
      suffixText: unit == VolumeUnit.oz ? 'oz' : 'ml',
      keyboardType: const TextInputType.numberWithOptions(decimal: true),
      autofocus: true,
      confirmText: '确定',
    );
    final value = raw == null ? null : double.tryParse(raw);
    if (value == null) return;
    final max = bottleMax(unit);
    final clamped = value.clamp(0, max).toDouble();
    setState(() => _amount.text = _formatInput(clamped, unit));
  }

  Widget _breastBody(AppPalette palette) {
    final left = _breastBackfill
        ? (int.tryParse(_leftMinutes.text) ?? 0) * 60
        : _leftSeconds;
    final right = _breastBackfill
        ? (int.tryParse(_rightMinutes.text) ?? 0) * 60
        : _rightSeconds;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          children: [
            Text('亲喂计时', style: TextStyle(fontSize: 13, color: palette.muted)),
            const Spacer(),
            Text('补录', style: TextStyle(fontSize: 12.5, color: palette.inkSoft)),
            Switch(
              value: _breastBackfill,
              onChanged: (value) => setState(() {
                _pauseTimer();
                if (value) {
                  _leftMinutes.text = (_leftSeconds / 60).round().toString();
                  _rightMinutes.text = (_rightSeconds / 60).round().toString();
                } else {
                  _leftSeconds = (int.tryParse(_leftMinutes.text) ?? 0) * 60;
                  _rightSeconds = (int.tryParse(_rightMinutes.text) ?? 0) * 60;
                  _leftBase = _leftSeconds;
                  _rightBase = _rightSeconds;
                }
                _breastBackfill = value;
              }),
            ),
          ],
        ),
        if (!_breastBackfill) ...[
          Material(
            color: palette.card,
            borderRadius: BorderRadius.circular(16),
            child: InkWell(
              borderRadius: BorderRadius.circular(16),
              onTap: _openBreastLimitSettings,
              child: Container(
                padding:
                    const EdgeInsets.symmetric(horizontal: 11, vertical: 10),
                decoration: BoxDecoration(
                  borderRadius: BorderRadius.circular(16),
                  border: Border.all(color: palette.line),
                ),
                child: Row(
                  children: [
                    Container(
                      width: 34,
                      height: 34,
                      decoration: BoxDecoration(
                        color: palette.sageSoft,
                        borderRadius: BorderRadius.circular(11),
                      ),
                      child: Icon(
                        Icons.schedule_rounded,
                        size: 18,
                        color: palette.sageInk,
                      ),
                    ),
                    const SizedBox(width: 10),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            '单边最长时长',
                            style: TextStyle(
                              fontSize: 12.5,
                              fontWeight: FontWeight.w800,
                              color: palette.ink,
                            ),
                          ),
                          const SizedBox(height: 1),
                          Text(
                            '每侧分别计时，到时提醒；仅保存在本机',
                            style: TextStyle(
                              fontSize: 10,
                              color: palette.muted,
                            ),
                          ),
                        ],
                      ),
                    ),
                    const SizedBox(width: 6),
                    Text(
                      _sideLimitMin > 0 ? '$_sideLimitMin 分钟' : '已关闭',
                      style: TextStyle(
                        fontSize: 11.5,
                        fontWeight: FontWeight.w800,
                        color: palette.coralInk,
                      ),
                    ),
                    const SizedBox(width: 2),
                    Icon(
                      Icons.chevron_right_rounded,
                      size: 16,
                      color: palette.coralInk,
                    ),
                  ],
                ),
              ),
            ),
          ),
          const SizedBox(height: 10),
          Row(
            children: [
              Expanded(
                child: _breastSide(
                  palette,
                  side: 1,
                  label: '左侧',
                  seconds: left,
                ),
              ),
              const SizedBox(width: 12),
              Expanded(
                child: _breastSide(
                  palette,
                  side: 2,
                  label: '右侧',
                  seconds: right,
                ),
              ),
            ],
          ),
          const SizedBox(height: 10),
          Row(
            children: [
              Expanded(
                child: OutlinedButton.icon(
                  onPressed: _runningSide != null ? _pauseTimer : null,
                  icon: Icon(
                    _runningSide != null
                        ? Icons.pause_rounded
                        : Icons.play_arrow_rounded,
                    size: 18,
                  ),
                  label: const Text('暂停'),
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: FilledButton.tonalIcon(
                  onPressed: _runningSide != null ? _switchBreastSide : null,
                  icon: const Icon(Icons.swap_horiz_rounded, size: 18),
                  label: Text(
                    _runningSide != null
                        ? '切换到${_runningSide == 1 ? '右侧' : '左侧'}'
                        : '切换侧别',
                  ),
                  style: FilledButton.styleFrom(
                    backgroundColor: palette.coralSoft,
                    foregroundColor: palette.coralInk,
                    minimumSize: const Size(0, 48),
                    shape: RoundedRectangleBorder(
                      borderRadius: BorderRadius.circular(16),
                    ),
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 8),
          Text(
            '先喂哪一侧由你决定，点圆圈开始或暂停；亲喂按实际吮吸时长记录。',
            style: TextStyle(fontSize: 11.5, color: palette.muted2, height: 1.5),
          ),
        ] else ...[
          Row(
            children: [
              Expanded(
                child: TextField(
                  controller: _leftMinutes,
                  keyboardType: TextInputType.number,
                  onChanged: (_) => setState(() {}),
                  decoration: const InputDecoration(
                    labelText: '左侧时长（分钟）',
                  ),
                ),
              ),
              const SizedBox(width: 12),
              Expanded(
                child: TextField(
                  controller: _rightMinutes,
                  keyboardType: TextInputType.number,
                  onChanged: (_) => setState(() {}),
                  decoration: const InputDecoration(
                    labelText: '右侧时长（分钟）',
                  ),
                ),
              ),
            ],
          ),
        ],
        const SizedBox(height: 10),
        Text(
          '合计 ${((left + right) / 60).ceil()} 分钟',
          style: TextStyle(
            fontSize: 13,
            fontWeight: FontWeight.w600,
            color: palette.ink,
          ),
        ),
      ],
    );
  }

  Widget _breastSide(
    AppPalette palette, {
    required int side,
    required String label,
    required int seconds,
  }) {
    final running = _runningSide == side;
    final statusText = running
        ? '正在计时 · 轻触暂停'
        : seconds > 0
            ? '已暂停'
            : '轻触开始';
    return GestureDetector(
      onTap: () => _toggleSide(side),
      child: AnimatedContainer(
        duration: const Duration(milliseconds: 180),
        constraints: const BoxConstraints(minHeight: 162),
        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 14),
        decoration: BoxDecoration(
          color: running ? palette.coral : palette.cardSoft,
          borderRadius: BorderRadius.circular(24),
          border: Border.all(
            color: running ? palette.coral : palette.line,
            width: 1,
          ),
        ),
        child: Column(
          mainAxisAlignment: MainAxisAlignment.center,
          children: [
            Icon(
              running
                  ? Icons.pause_circle_filled_rounded
                  : Icons.play_circle_fill_rounded,
              size: 32,
              color: running ? Colors.white : palette.coral,
            ),
            const SizedBox(height: 5),
            Text(
              label,
              style: TextStyle(
                fontSize: 13,
                fontWeight: FontWeight.w700,
                color: running ? Colors.white : palette.ink,
              ),
            ),
            const SizedBox(height: 2),
            Text(
              formatTimer(Duration(seconds: seconds)),
              style: TextStyle(
                fontSize: 19,
                fontWeight: FontWeight.w700,
                fontFeatures: const [FontFeature.tabularFigures()],
                color: running ? Colors.white : palette.inkSoft,
              ),
            ),
            const SizedBox(height: 2),
            Text(
              statusText,
              style: TextStyle(
                fontSize: 10,
                color: running ? Colors.white.withValues(alpha: .9) : palette.muted2,
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _solidsBody(AppPalette palette) {
    const foods = ['米糊', '南瓜泥', '苹果泥', '蛋黄', '水'];
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        _label('食物名称', palette),
        const SizedBox(height: 7),
        TextField(
          controller: _foodName,
          decoration: const InputDecoration(hintText: '例如：高铁米糊'),
        ),
        const SizedBox(height: 9),
        Wrap(
          spacing: 7,
          runSpacing: 7,
          children: [
            for (final food in foods)
              TagPill(
                label: food,
                dense: true,
                isActive: _foodName.text == food,
                onTap: () => setState(() => _foodName.text = food),
              ),
          ],
        ),
        const SizedBox(height: 14),
        Row(
          children: [
            Expanded(
              child: TextField(
                controller: _foodAmount,
                keyboardType: const TextInputType.numberWithOptions(decimal: true),
                decoration: const InputDecoration(labelText: '摄入量'),
              ),
            ),
            const SizedBox(width: 10),
            Wrap(
              spacing: 6,
              children: [
                for (final unit in ['勺', 'g', 'ml'])
                  TagPill(
                    label: unit,
                    dense: true,
                    isActive: _foodUnit == unit,
                    onTap: () => setState(() => _foodUnit = unit),
                  ),
              ],
            ),
          ],
        ),
        const SizedBox(height: 12),
        SwitchListTile.adaptive(
          contentPadding: EdgeInsets.zero,
          title: const Text('首次尝试新食材', style: TextStyle(fontSize: 14)),
          subtitle: Text(
            '开启后首页会显示 72 小时过敏观察提醒',
            style: TextStyle(fontSize: 11.5, color: palette.muted),
          ),
          value: _firstTry,
          onChanged: (value) => setState(() => _firstTry = value),
        ),
        const SizedBox(height: 4),
        Text('接受度', style: TextStyle(fontSize: 12.5, color: palette.muted)),
        const SizedBox(height: 7),
        Wrap(
          spacing: 8,
          children: [
            for (final item in ['爱吃', '一般', '抗拒'])
              TagPill(
                label: item,
                dense: true,
                isActive: _acceptance == item,
                onTap: () => setState(() => _acceptance = item),
              ),
          ],
        ),
      ],
    );
  }

  Widget _label(String text, AppPalette palette) => Text(
        text,
        style: TextStyle(fontSize: 12.5, color: palette.muted),
      );
}

class _TickLabel extends StatelessWidget {
  const _TickLabel(this.text);

  final String text;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return Text(
      text,
      style: TextStyle(fontSize: 10.5, color: palette.muted2),
    );
  }
}

class _BottleGeometry {
  static const double height = 200.0;
  static const double bodyTop = height * 0.20;
  static const double bodyBottom = height * 0.94;
  static const double cornerRadius = 16.0;
  static const double scaleTop = bodyTop + cornerRadius;
  static const double scaleBottom = bodyBottom - cornerRadius;
  static const double scaleSpan = scaleBottom - scaleTop;

  static double yForFraction(double fraction) =>
      scaleBottom - scaleSpan * fraction.clamp(0.0, 1.0);

  static double fractionForDy(double dy) =>
      ((scaleBottom - dy) / scaleSpan).clamp(0.0, 1.0);
}

class _BottlePainter extends CustomPainter {
  _BottlePainter({
    required this.fraction,
    required this.palette,
    this.dragging = false,
  });

  final double fraction;
  final AppPalette palette;
  final bool dragging;

  @override
  void paint(Canvas canvas, Size size) {
    final centerX = size.width / 2;
    const bodyTop = _BottleGeometry.bodyTop;
    const bodyBottom = _BottleGeometry.bodyBottom;
    final bodyWidth = size.width * 0.78;
    final bodyLeft = centerX - bodyWidth / 2;
    final bodyRight = centerX + bodyWidth / 2;
    final bodyRect = RRect.fromRectAndRadius(
      Rect.fromLTRB(bodyLeft, bodyTop, bodyRight, bodyBottom),
      const Radius.circular(_BottleGeometry.cornerRadius),
    );

    // Nipple.
    final nipple = RRect.fromRectAndRadius(
      Rect.fromLTWH(
        centerX - bodyWidth * 0.19,
        size.height * 0.06,
        bodyWidth * 0.38,
        size.height * 0.07,
      ),
      Radius.circular(bodyWidth * 0.14),
    );
    canvas.drawRRect(nipple, Paint()..color = const Color(0xFFE8B08A));
    canvas.drawRRect(
      RRect.fromRectAndRadius(
        Rect.fromLTWH(
          centerX - bodyWidth * 0.28,
          size.height * 0.12,
          bodyWidth * 0.56,
          size.height * 0.075,
        ),
        Radius.circular(bodyWidth * 0.10),
      ),
      Paint()..color = palette.coral,
    );

    // Glass body.
    canvas.drawRRect(
      bodyRect,
      Paint()..color = const Color(0xFFF5E7D8),
    );
    canvas.drawRRect(
      bodyRect,
      Paint()
        ..color = const Color(0xFFD9BFA8)
        ..style = PaintingStyle.stroke
        ..strokeWidth = 2,
    );

    // Milk clipped inside glass body, aligned cleanly to scaleY at edges.
    final milkY = _BottleGeometry.yForFraction(fraction);
    if (fraction > 0) {
      final innerBody = bodyRect.deflate(2);
      final waveLeft = bodyLeft + 2;
      final waveRight = bodyRight - 2;
      final waveWidth = waveRight - waveLeft;
      final waveAmplitude = fraction < 0.03 ? 0.8 : 2.2;
      canvas.save();
      canvas.clipRRect(innerBody);
      final milkPath = Path()
        ..moveTo(waveLeft, milkY)
        ..cubicTo(
          waveLeft + waveWidth * 0.25,
          milkY - waveAmplitude,
          waveLeft + waveWidth * 0.75,
          milkY + waveAmplitude,
          waveRight,
          milkY,
        )
        ..lineTo(waveRight, bodyBottom)
        ..lineTo(waveLeft, bodyBottom)
        ..close();
      canvas.drawPath(milkPath, Paint()..color = const Color(0xFFF2D5A8));
      final wave = Path()
        ..moveTo(waveLeft, milkY)
        ..cubicTo(
          waveLeft + waveWidth * 0.25,
          milkY - waveAmplitude,
          waveLeft + waveWidth * 0.75,
          milkY + waveAmplitude,
          waveRight,
          milkY,
        );
      canvas.drawPath(
        wave,
        Paint()
          ..color = const Color(0xFFE9C183)
          ..style = PaintingStyle.stroke
          ..strokeWidth = 2.4,
      );
      canvas.restore();
    }

    // Internal graduation lines matching external tick labels and drag mapping.
    final tickPaint = Paint()
      ..color = const Color(0xFFCDB49E)
      ..strokeWidth = 1.4;
    for (var i = 0; i <= 8; i++) {
      final y = _BottleGeometry.yForFraction(1 - i / 8);
      final long = i % 2 == 0;
      canvas.drawLine(
        Offset(bodyLeft + 7, y),
        Offset(bodyLeft + (long ? 23 : 16), y),
        tickPaint,
      );
    }

    if (dragging) {
      canvas.drawLine(
        Offset(bodyLeft + 3, milkY),
        Offset(bodyRight - 3, milkY),
        Paint()
          ..color = palette.coral.withValues(alpha: .75)
          ..strokeWidth = 1.6,
      );
    }

    // Highlight.
    canvas.drawRRect(
      RRect.fromRectAndRadius(
        Rect.fromLTWH(
          centerX + bodyWidth * 0.18,
          bodyTop + 12,
          bodyWidth * 0.10,
          (bodyBottom - bodyTop) * 0.55,
        ),
        const Radius.circular(99),
      ),
      Paint()..color = Colors.white.withValues(alpha: .35),
    );
  }

  @override
  bool shouldRepaint(covariant _BottlePainter oldDelegate) =>
      oldDelegate.fraction != fraction ||
      oldDelegate.palette != palette ||
      oldDelegate.dragging != dragging;
}
