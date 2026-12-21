import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:image_picker/image_picker.dart';
import 'package:uuid/uuid.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/navigation/home_nav.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/quick_actions.dart';
import 'package:dear_baby/core/storage/session_storage.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/utils/units.dart';
import 'package:dear_baby/core/widgets/avatar_picker.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/features/care/daily_sheet.dart';
import 'package:dear_baby/features/care/diaper_sheet.dart';
import 'package:dear_baby/features/care/feeding_sheet.dart';
import 'package:dear_baby/features/care/growth_curve_page.dart';
import 'package:dear_baby/features/care/growth_sheet.dart';
import 'package:dear_baby/features/care/record_utils.dart';
import 'package:dear_baby/features/care/sleep_sheet.dart';
import 'package:dear_baby/features/care/status_page.dart';
import 'package:dear_baby/features/care/voice_record_sheet.dart';
import 'package:dear_baby/features/family/export_page.dart';
import 'package:dear_baby/features/family/settings_page.dart';
import 'package:dear_baby/features/family/family_page.dart';
import 'package:dear_baby/features/growth/home_photo_preview.dart';
import 'package:dear_baby/features/health/health_archive_page.dart';
import 'package:dear_baby/features/vaccine/vaccine_page.dart';

class HomePage extends StatefulWidget {
  const HomePage({super.key});

  @override
  State<HomePage> createState() => _HomePageState();
}

class _HomePageState extends State<HomePage> {
  late AppStore _store;
  final _noteController = TextEditingController();
  final _noteFocus = FocusNode();
  final _quickBarKey = GlobalKey();
  final _scrollController = ScrollController();
  OverlayEntry? _quickEntry;
  String? _quickPanelActionId;
  Timer? _hintTimer;
  Timer? _reminderTimer;
  int? _reminderTimerInterval;
  int _reminderCursor = 0;
  bool _reminderPointerDown = false;
  bool _reminderMenuOpen = false;
  bool _stripHintVisible = false;
  bool _composerExpanded = false;
  bool _historyRecorderExpanded = false;
  double _pageSwipeDx = 0;
  DateTime? _dateBarShownDate;
  int _dateBarDirection = 1;
  DateTime? _lastObservedDate;
  String _composerTag = '随手记';

  @override
  void initState() {
    super.initState();
    _store = StoreProvider.read(context);
    _stripHintVisible = !_store.settings.quickStripHintSeen;
    if (_stripHintVisible) {
      _hintTimer = Timer(const Duration(seconds: 4), _dismissStripHint);
    }
    _noteFocus.addListener(() {
      if (_noteFocus.hasFocus && !_composerExpanded && mounted) {
        setState(() => _composerExpanded = true);
      }
    });
    homeScrollToTopRequest.addListener(_scrollToTop);
  }

  void _scrollToTop() {
    if (!mounted || !_scrollController.hasClients) return;
    _scrollController.animateTo(
      0,
      duration: const Duration(milliseconds: 220),
      curve: Curves.easeOut,
    );
  }

  @override
  void dispose() {
    homeScrollToTopRequest.removeListener(_scrollToTop);
    _hintTimer?.cancel();
    _reminderTimer?.cancel();
    _quickEntry?.remove();
    _noteController.dispose();
    _noteFocus.dispose();
    _scrollController.dispose();
    super.dispose();
  }

  void _dismissStripHint() {
    if (!_stripHintVisible) return;
    if (mounted) setState(() => _stripHintVisible = false);
    _store.markQuickStripHintSeen();
  }

  @override
  Widget build(BuildContext context) {
    final store = StoreProvider.of(context);
    final palette = AppPalette.of(context);
    if (_lastObservedDate == null ||
        !isSameDate(_lastObservedDate!, store.selectedDate)) {
      _lastObservedDate = store.selectedDate;
      _historyRecorderExpanded = false;
    }
    final activeReminders =
        store.selectedDateIsToday ? store.activeHomeReminders : const <HomeReminder>[];
    _syncReminderCarousel(store, activeReminders);
    return Scaffold(
      body: SafeArea(
        bottom: false,
        child: Column(
          children: [
            Expanded(
              child: GestureDetector(
                behavior: HitTestBehavior.translucent,
                // Whole-page horizontal swipe switches the selected date
                // (V1.4 §4.2): left = next day, right = previous day. This
                // recognizer only wins the gesture arena against vertical
                // scrolling when the drag starts horizontally; it must then
                // travel >=72dp or end with a decisive flick. The bottom
                // quick-action area sits outside this detector, and the
                // reminder banner keeps its own inner horizontal drag.
                onHorizontalDragStart: (_) => _pageSwipeDx = 0,
                onHorizontalDragUpdate: (details) =>
                    _pageSwipeDx += details.delta.dx,
                onHorizontalDragCancel: () => _pageSwipeDx = 0,
                onHorizontalDragEnd: (details) {
                  final velocity = details.primaryVelocity ?? 0;
                  final dx = _pageSwipeDx;
                  _pageSwipeDx = 0;
                  final traveled = dx.abs() >= 72;
                  final flicked = velocity.abs() >= 500 &&
                      dx.sign == velocity.sign &&
                      dx.abs() >= 24;
                  if (!traveled && !flicked) return;
                  if (dx < 0) {
                    _shiftSelectedDate(store, 1);
                  } else {
                    _shiftSelectedDate(store, -1);
                  }
                },
                child: RefreshIndicator(
                  onRefresh: store.syncNow,
                  child: SingleChildScrollView(
                    controller: _scrollController,
                    physics: const AlwaysScrollableScrollPhysics(),
                    padding: const EdgeInsets.only(bottom: 12),
                    child: Column(
                      children: [
                        _header(context, store, palette),
                        if (!store.selectedDateIsToday)
                          _historyDateBar(context, store, palette),
                        if (store.pendingOfflineCount > 0)
                          _offlineBanner(context, store, palette),
                        if (store.pendingDuplicateConflicts.isNotEmpty)
                          _duplicateConflictBanner(context, store, palette),
                        if (store.syncNotices.isNotEmpty)
                          _syncNoticeBanner(context, store, palette),
                        if (store.selectedDateIsToday && store.bannerVisible)
                          _banner(context, store, palette),
                        _summary(context, store, palette),
                        _timeline(context, store, palette),
                      ],
                    ),
                  ),
                ),
              ),
            ),
            _bottomArea(context, store, palette),
          ],
        ),
      ),
    );
  }

  // ------------------------------------------------------------------ header

  Widget _header(BuildContext context, AppStore store, AppPalette palette) {
    final past = !store.selectedDateIsToday;
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 10, 12, 4),
      child: Row(
        children: [
          GestureDetector(
            onTap: () => openBabyAvatarSheet(context, store),
            child: BabyAvatar(
              size: 44,
              avatarPath: store.resolvedBabyAvatarPath,
              showRing: true,
            ),
          ),
          const SizedBox(width: 10),
          Expanded(
            child: GestureDetector(
              onTap: () => openBabyAvatarSheet(context, store),
              behavior: HitTestBehavior.opaque,
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      Flexible(
                        child: Text(
                          store.baby.name,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                            fontSize: 18,
                            fontWeight: FontWeight.w800,
                            color: palette.ink,
                            height: 1.2,
                          ),
                        ),
                      ),
                      if (store.baby.allergy.isNotEmpty) ...[
                        const SizedBox(width: 6),
                        Container(
                          padding: const EdgeInsets.symmetric(
                              horizontal: 7, vertical: 2),
                          decoration: BoxDecoration(
                            color: palette.coralSoft,
                            borderRadius: BorderRadius.circular(99),
                          ),
                          child: Text(
                            store.baby.allergy,
                            style: TextStyle(
                              fontSize: 9.5,
                              fontWeight: FontWeight.w600,
                              color: palette.coralInk,
                            ),
                          ),
                        ),
                      ],
                    ],
                  ),
                  const SizedBox(height: 2),
                  Text(
                    '${formatAge(store.baby.birthday)} · ${store.baby.sex}',
                    style: TextStyle(fontSize: 11.5, color: palette.muted),
                  ),
                ],
              ),
            ),
          ),
          Stack(
            clipBehavior: Clip.none,
            children: [
              SquareIconButton(
                icon: Icons.calendar_today_rounded,
                onTap: () => _pickDate(context, store),
              ),
              if (past)
                Positioned(
                  right: 9,
                  top: 9,
                  child: Container(
                    width: 7,
                    height: 7,
                    decoration: BoxDecoration(
                      color: palette.coral,
                      shape: BoxShape.circle,
                      border: Border.all(color: palette.bg, width: 1.5),
                    ),
                  ),
                ),
            ],
          ),
          SquareIconButton(
            icon: store.isDarkNow
                ? Icons.wb_sunny_rounded
                : Icons.nightlight_round,
            onTap: () => store.toggleNightMode(),
            tooltip: '切换夜间护眼模式',
          ),
          SquareIconButton(
            icon: Icons.more_horiz_rounded,
            onTap: () => _openMoreSheet(context, store),
            tooltip: '更多',
          ),
        ],
      ),
    );
  }

  Future<void> _pickDate(BuildContext context, AppStore store) async {
    FocusManager.instance.primaryFocus?.unfocus();
    final picked = await showAppSheet<DateTime>(
      context,
      _MonthCalendarSheet(
        initialDate: store.selectedDate,
        firstDate: dateOnly(store.baby.birthday),
        lastDate: dateOnly(DateTime.now()),
        recordCountForDate: (date) =>
            store.recordsOn(date).length +
            store.growthMeasurementsOn(date).length,
      ),
    );
    if (picked != null) {
      FocusManager.instance.primaryFocus?.unfocus();
      if (mounted) {
        setState(() {
          _historyRecorderExpanded = false;
          _composerExpanded = false;
        });
      }
      store.selectDate(picked);
      unawaited(store.ensureDateRangeLoaded(
        picked.subtract(const Duration(days: 1)),
        picked.add(const Duration(days: 1)),
      ));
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
    if (mounted) {
      setState(() {
        _historyRecorderExpanded = false;
        _composerExpanded = false;
      });
    }
    store.selectDate(target);
    unawaited(store.ensureDateRangeLoaded(
      DateTime(target.year, target.month, target.day - 1),
      DateTime(target.year, target.month, target.day + 1),
    ));
  }

  Widget _historyDateBar(
    BuildContext context,
    AppStore store,
    AppPalette palette,
  ) {
    final current = dateOnly(store.selectedDate);
    final first = dateOnly(store.baby.birthday);
    final today = dateOnly(DateTime.now());
    final canPrev = current.isAfter(first);
    final canNext = current.isBefore(today);
    const weekdays = ['周一', '周二', '周三', '周四', '周五', '周六', '周日'];
    final label =
        '${current.month}月${current.day}日 ${weekdays[current.weekday - 1]}';
    final shown = _dateBarShownDate;
    if (shown != null && shown != current) {
      _dateBarDirection = current.isAfter(shown) ? 1 : -1;
    }
    _dateBarShownDate = current;
    final direction = _dateBarDirection;
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 4, 16, 2),
      child: Container(
        height: 44,
        decoration: BoxDecoration(
          color: palette.cardSoft,
          borderRadius: BorderRadius.circular(14),
          border: Border.all(color: palette.line),
        ),
        child: Row(
          children: [
            IconButton(
              onPressed: canPrev ? () => _shiftSelectedDate(store, -1) : null,
              icon: const Icon(Icons.chevron_left_rounded, size: 22),
              color: palette.coralInk,
              disabledColor: palette.muted2.withValues(alpha: .4),
              constraints: const BoxConstraints(minWidth: 44, minHeight: 44),
              tooltip: '上一天',
            ),
            Expanded(
              child: GestureDetector(
                onTap: () => _pickDate(context, store),
                behavior: HitTestBehavior.opaque,
                child: Center(
                  // V1.4 §4.2: light directional slide keyed by date.
                  child: AnimatedSwitcher(
                    duration: const Duration(milliseconds: 180),
                    transitionBuilder: (child, animation) => FadeTransition(
                      opacity: animation,
                      child: SlideTransition(
                        position: Tween<Offset>(
                          begin: Offset(0.18 * direction, 0),
                          end: Offset.zero,
                        ).animate(animation),
                        child: child,
                      ),
                    ),
                    child: Text(
                      label,
                      key: ValueKey(current),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        fontSize: 13.5,
                        fontWeight: FontWeight.w700,
                        color: palette.ink,
                      ),
                    ),
                  ),
                ),
              ),
            ),
            IconButton(
              onPressed: canNext ? () => _shiftSelectedDate(store, 1) : null,
              icon: const Icon(Icons.chevron_right_rounded, size: 22),
              color: palette.coralInk,
              disabledColor: palette.muted2.withValues(alpha: .4),
              constraints: const BoxConstraints(minWidth: 44, minHeight: 44),
              tooltip: '下一天',
            ),
          ],
        ),
      ),
    );
  }

  Widget _offlineBanner(
    BuildContext context,
    AppStore store,
    AppPalette palette,
  ) {
    final count = store.pendingOfflineCount;
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 8, 16, 0),
      child: Material(
        color: palette.amberSoft,
        borderRadius: BorderRadius.circular(14),
        child: InkWell(
          borderRadius: BorderRadius.circular(14),
          onTap: store.syncing ? null : store.syncNow,
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 9),
            child: Row(
              children: [
                Icon(Icons.cloud_off_rounded,
                    size: 16, color: palette.amberInk),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    '有 $count 条记录暂存本地，联网后将自动同步',
                    style: TextStyle(
                      fontSize: 12,
                      fontWeight: FontWeight.w600,
                      color: palette.amberInk,
                    ),
                  ),
                ),
                const SizedBox(width: 8),
                Text(
                  store.syncing ? '同步中…' : '立即同步',
                  style: TextStyle(
                    fontSize: 12,
                    fontWeight: FontWeight.w700,
                    color: palette.coralInk,
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }

  Widget _duplicateConflictBanner(
    BuildContext context,
    AppStore store,
    AppPalette palette,
  ) {
    final conflicts = store.pendingDuplicateConflicts;
    if (conflicts.isEmpty) return const SizedBox.shrink();
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 8, 16, 0),
      child: Material(
        color: palette.coralSoft,
        borderRadius: BorderRadius.circular(14),
        child: InkWell(
          borderRadius: BorderRadius.circular(14),
          onTap: () => _resolveDuplicateConflict(context, store, conflicts.first),
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 9),
            child: Row(
              children: [
                Icon(Icons.warning_amber_rounded,
                    size: 16, color: palette.coralInk),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    '有 ${conflicts.length} 条离线记录 5 分钟内存在家人重复，请确认是否保留',
                    style: TextStyle(
                      fontSize: 12,
                      fontWeight: FontWeight.w600,
                      color: palette.coralInk,
                    ),
                  ),
                ),
                const SizedBox(width: 8),
                Text(
                  '立即处理',
                  style: TextStyle(
                    fontSize: 12,
                    fontWeight: FontWeight.w700,
                    color: palette.coralInk,
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }

  Future<void> _resolveDuplicateConflict(
    BuildContext context,
    AppStore store,
    OfflineSyncConflict conflict,
  ) async {
    final palette = AppPalette.of(context);
    final rec = CareRecord.fromJson(conflict.mutation.payload);
    final lead = formatDuplicateLead(conflict.minutesAgo);
    final typeName = careTypeLabel(rec.type);
    final decision = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        backgroundColor: palette.card,
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(24)),
        title: const Text('5 分钟内已有同类记录'),
        content: Text(
          '$lead【${conflict.creatorName}】刚记录过一次$typeName，是否仍要保存这条离线记录？',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(dialogContext).pop(false),
            style: TextButton.styleFrom(foregroundColor: palette.danger),
            child: const Text('放弃记录'),
          ),
          FilledButton(
            onPressed: () => Navigator.of(dialogContext).pop(true),
            child: const Text('仍然保存'),
          ),
        ],
      ),
    );
    if (decision == null || !context.mounted) return;
    try {
      await store.resolveDuplicateConflict(conflict, forceSave: decision);
      if (context.mounted) {
        showToast(context, decision ? '已保留并同步记录' : '已放弃该离线记录');
      }
    } on ApiException catch (e) {
      if (context.mounted) showToast(context, e.message);
    }
  }

  Widget _syncNoticeBanner(
    BuildContext context,
    AppStore store,
    AppPalette palette,
  ) {
    final notices = store.syncNotices;
    if (notices.isEmpty) return const SizedBox.shrink();
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 8, 16, 0),
      child: Material(
        color: palette.amberSoft,
        borderRadius: BorderRadius.circular(14),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 9),
          child: Row(
            children: [
              Icon(Icons.info_outline_rounded,
                  size: 16, color: palette.amberInk),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  notices.first,
                  style: TextStyle(
                    fontSize: 12,
                    fontWeight: FontWeight.w600,
                    color: palette.amberInk,
                  ),
                ),
              ),
              const SizedBox(width: 8),
              GestureDetector(
                onTap: store.dismissSyncNotices,
                child: Text(
                  '知道了',
                  style: TextStyle(
                    fontSize: 12,
                    fontWeight: FontWeight.w700,
                    color: palette.coralInk,
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  // ------------------------------------------------------------------ banner

  void _syncReminderCarousel(AppStore store, List<HomeReminder> items) {
    final shouldRun = store.selectedDateIsToday &&
        items.length >= 2 &&
        !_reminderPointerDown &&
        !_reminderMenuOpen;
    if (!shouldRun) {
      _reminderTimer?.cancel();
      _reminderTimer = null;
      _reminderTimerInterval = null;
      return;
    }
    final interval = store.settings.reminderIntervalSec;
    if (_reminderTimer != null &&
        _reminderTimer!.isActive &&
        _reminderTimerInterval == interval) {
      return;
    }
    _reminderTimer?.cancel();
    _reminderTimerInterval = interval;
    _reminderTimer = Timer.periodic(Duration(seconds: interval), (_) {
      if (!mounted) return;
      final currentItems = _store.activeHomeReminders;
      if (currentItems.length < 2 ||
          !_store.selectedDateIsToday ||
          _reminderPointerDown ||
          _reminderMenuOpen) {
        return;
      }
      setState(() {
        _reminderCursor = (_reminderCursor + 1) % currentItems.length;
      });
    });
  }

  Widget _banner(BuildContext context, AppStore store, AppPalette palette) {
    final items = store.activeHomeReminders;
    if (items.isEmpty) return const SizedBox.shrink();
    final safeIndex = _reminderCursor % items.length;
    final top = items[safeIndex];
    final remaining = items.length - 1;
    final stackCount = remaining.clamp(0, 2);
    final isVaccine = top.kind == 'vaccine';
    final background = isVaccine ? palette.amberSoft : palette.sageSoft;
    final foreground = isVaccine ? palette.amberInk : palette.sageInk;
    final backBorderColor = isVaccine
        ? palette.amber.withValues(alpha: .32)
        : palette.sage.withValues(alpha: .32);

    return Listener(
      onPointerDown: (_) {
        _reminderPointerDown = true;
        _syncReminderCarousel(store, items);
      },
      onPointerUp: (_) {
        _reminderPointerDown = false;
        _syncReminderCarousel(store, items);
      },
      onPointerCancel: (_) {
        _reminderPointerDown = false;
        _syncReminderCarousel(store, items);
      },
      child: GestureDetector(
        onHorizontalDragEnd: items.length > 1
            ? (details) {
                final vx = details.primaryVelocity ?? 0;
                if (vx.abs() < 120) return;
                setState(() {
                  _reminderCursor = vx < 0
                      ? (safeIndex + 1) % items.length
                      : (safeIndex - 1 + items.length) % items.length;
                });
              }
            : null,
        child: Padding(
          padding: EdgeInsets.fromLTRB(
            16,
            10,
            16,
            stackCount == 2 ? 12 : (stackCount == 1 ? 7 : 0),
          ),
          child: AnimatedSwitcher(
            duration: const Duration(milliseconds: 220),
            switchInCurve: Curves.easeOutCubic,
            switchOutCurve: Curves.easeInCubic,
            transitionBuilder: (child, anim) => FadeTransition(
              opacity: anim,
              child: SlideTransition(
                position: Tween<Offset>(
                  begin: const Offset(0, 0.06),
                  end: Offset.zero,
                ).animate(anim),
                child: child,
              ),
            ),
            child: Stack(
              key: ValueKey('${top.id}:$safeIndex:$stackCount'),
              clipBehavior: Clip.none,
              children: [
                if (stackCount >= 2)
                  Positioned(
                    left: 16,
                    right: 16,
                    top: 10,
                    bottom: -10,
                    child: Container(
                      decoration: BoxDecoration(
                        color: background.withValues(alpha: .65),
                        borderRadius: BorderRadius.circular(18),
                        border: Border.all(color: backBorderColor),
                      ),
                    ),
                  ),
                if (stackCount >= 1)
                  Positioned(
                    left: 8,
                    right: 8,
                    top: 5,
                    bottom: -5,
                    child: Container(
                      decoration: BoxDecoration(
                        color: background.withValues(alpha: .85),
                        borderRadius: BorderRadius.circular(18),
                        border: Border.all(color: backBorderColor),
                        boxShadow: [
                          BoxShadow(
                            color: palette.shadow,
                            blurRadius: 10,
                            offset: const Offset(0, 4),
                          ),
                        ],
                      ),
                    ),
                  ),
                Container(
                  decoration: BoxDecoration(
                    color: background,
                    borderRadius: BorderRadius.circular(18),
                    border: Border.all(color: backBorderColor),
                  ),
                  child: Stack(
                    children: [
                      Row(
                        children: [
                          Expanded(
                            child: InkWell(
                              borderRadius: BorderRadius.circular(18),
                              onLongPress: () {},
                              onTap: () {
                                if (isVaccine) {
                                  _push(context, const VaccinePage());
                                } else {
                                  _openObservationSheet(context, top.foodRecord);
                                }
                              },
                              child: Padding(
                                padding: EdgeInsets.fromLTRB(
                                  12,
                                  10,
                                  4,
                                  items.length > 1 ? 14 : 11,
                                ),
                                child: Row(
                                  children: [
                                    SoftIcon(
                                      icon: isVaccine
                                          ? Icons.shield_rounded
                                          : Icons.restaurant_rounded,
                                      background:
                                          palette.card.withValues(alpha: .65),
                                      foreground: foreground,
                                      size: 36,
                                      iconSize: 19,
                                    ),
                                    const SizedBox(width: 10),
                                    Expanded(
                                      child: Column(
                                        crossAxisAlignment:
                                            CrossAxisAlignment.start,
                                        children: [
                                          Row(
                                            children: [
                                              Text(
                                                top.title,
                                                style: TextStyle(
                                                  fontSize: 12,
                                                  fontWeight: FontWeight.w700,
                                                  color: foreground,
                                                ),
                                              ),
                                              if (remaining > 0) ...[
                                                const SizedBox(width: 6),
                                                Container(
                                                  padding:
                                                      const EdgeInsets.symmetric(
                                                    horizontal: 6,
                                                    vertical: 1,
                                                  ),
                                                  decoration: BoxDecoration(
                                                    color: palette.card
                                                        .withValues(alpha: .72),
                                                    borderRadius:
                                                        BorderRadius.circular(
                                                            99),
                                                  ),
                                                  child: Text(
                                                    '还有 $remaining 条',
                                                    style: TextStyle(
                                                      fontSize: 9.5,
                                                      fontWeight:
                                                          FontWeight.w700,
                                                      color: foreground,
                                                    ),
                                                  ),
                                                ),
                                              ],
                                            ],
                                          ),
                                          const SizedBox(height: 1),
                                          Text(
                                            top.copy,
                                            maxLines: 2,
                                            overflow: TextOverflow.ellipsis,
                                            style: TextStyle(
                                              fontSize: 11.5,
                                              color: foreground,
                                              height: 1.4,
                                            ),
                                          ),
                                        ],
                                      ),
                                    ),
                                  ],
                                ),
                              ),
                            ),
                          ),
                          PopupMenuButton<bool>(
                            tooltip: '关闭提醒',
                            icon: Icon(Icons.close_rounded,
                                size: 18, color: foreground),
                            color: palette.card,
                            shape: RoundedRectangleBorder(
                              borderRadius: BorderRadius.circular(14),
                            ),
                            onOpened: () {
                              _reminderMenuOpen = true;
                              _syncReminderCarousel(store, items);
                            },
                            onCanceled: () {
                              _reminderMenuOpen = false;
                              _syncReminderCarousel(store, items);
                            },
                            onSelected: (forOneWeek) async {
                              _reminderMenuOpen = false;
                              _reminderCursor = safeIndex;
                              await store.dismissBanner(
                                forOneWeek: forOneWeek,
                                reminderId: top.id,
                              );
                              if (!context.mounted) return;
                              if (forOneWeek) {
                                showToast(context, '7 天内不再提醒');
                              } else {
                                showToast(
                                  context,
                                  remaining > 0
                                      ? '已关闭本条，自动显示下一条'
                                      : '本次提醒已全部关闭',
                                );
                              }
                            },
                            itemBuilder: (_) => const [
                              PopupMenuItem<bool>(
                                value: false,
                                child: Text('本次关闭'),
                              ),
                              PopupMenuItem<bool>(
                                value: true,
                                child: Text('7 天内不再提醒'),
                              ),
                            ],
                          ),
                        ],
                      ),
                      if (items.length > 1)
                        Positioned(
                          left: 12,
                          right: 12,
                          bottom: 4,
                          child: Row(
                            children: [
                              const Spacer(),
                              for (var i = 0; i < items.length; i++)
                                AnimatedContainer(
                                  duration: const Duration(milliseconds: 180),
                                  margin:
                                      const EdgeInsets.symmetric(horizontal: 2),
                                  width: i == safeIndex ? 10 : 4,
                                  height: 4,
                                  decoration: BoxDecoration(
                                    color: i == safeIndex
                                        ? foreground
                                        : foreground.withValues(alpha: .30),
                                    borderRadius: BorderRadius.circular(99),
                                  ),
                                ),
                              const SizedBox(width: 6),
                              Text(
                                '${safeIndex + 1} / ${items.length}',
                                style: TextStyle(
                                  fontSize: 9.5,
                                  fontWeight: FontWeight.w700,
                                  color: foreground.withValues(alpha: .78),
                                ),
                              ),
                            ],
                          ),
                        ),
                    ],
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }

  Future<void> _openObservationSheet(
      BuildContext context, CareRecord? observation) async {
    await showAppSheet(
      context,
      SheetFrame(
        title: '新辅食 72 小时观察',
        subtitle: observation?.foodName ?? '新食材',
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            _tipRow(Icons.schedule_rounded, '从现在起连续观察 72 小时。'),
            _tipRow(Icons.visibility_rounded, '留意口周与全身皮疹、呕吐、腹泻或便便异常。'),
            _tipRow(Icons.restaurant_menu_rounded, '观察期内尽量不叠加其他新食材。'),
            _tipRow(Icons.medical_services_rounded, '出现呼吸急促、面唇肿胀等情况请立即就医。'),
          ],
        ),
      ),
    );
  }

  Widget _tipRow(IconData icon, String text) {
    final palette = AppPalette.of(context);
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 7),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Icon(icon, size: 18, color: palette.coralInk),
          const SizedBox(width: 9),
          Expanded(
            child: Text(
              text,
              style: TextStyle(fontSize: 13, color: palette.inkSoft, height: 1.6),
            ),
          ),
        ],
      ),
    );
  }

  // ----------------------------------------------------------------- summary

  Widget _summary(BuildContext context, AppStore store, AppPalette palette) {
    final date = store.selectedDate;
    final stats = [
      _StatData(
        icon: Icons.local_drink_rounded,
        label: '奶量',
        value: formatVolume(store.milkMlOn(date).toDouble(), store.settings.volumeUnit),
        tone: palette.coral,
        kind: StatusKind.milk,
      ),
      _StatData(
        icon: Icons.water_drop_rounded,
        label: '嘘嘘',
        value: '${store.peeCountOn(date)}',
        tone: palette.blue,
        kind: StatusKind.pee,
      ),
      _StatData(
        icon: Icons.water_drop_rounded,
        label: '便便',
        value: '${store.poopCountOn(date)}',
        tone: palette.amber,
        kind: StatusKind.poop,
      ),
      _StatData(
        icon: Icons.bedtime_rounded,
        label: '睡眠',
        value: formatHours(store.sleepMinutesOn(date)),
        tone: palette.sage,
        kind: StatusKind.sleep,
      ),
    ];
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 0),
      child: AppCard(
        padding: const EdgeInsets.fromLTRB(6, 12, 6, 10),
        child: Column(
          children: [
            Row(
              children: [
                for (var index = 0; index < stats.length; index++) ...[
                  Expanded(
                    child: InkWell(
                      borderRadius: BorderRadius.circular(16),
                      onTap: () => _push(context, StatusPage(kind: stats[index].kind)),
                      child: Padding(
                        padding: const EdgeInsets.symmetric(vertical: 6),
                        child: Column(
                          children: [
                            Icon(stats[index].icon, size: 19, color: stats[index].tone),
                            const SizedBox(height: 5),
                            Text(
                              stats[index].value,
                              style: TextStyle(
                                fontSize: 21,
                                fontWeight: FontWeight.w800,
                                color: palette.ink,
                                height: 1.1,
                              ),
                            ),
                            const SizedBox(height: 3),
                            Text(
                              stats[index].label,
                              style: TextStyle(fontSize: 10.5, color: palette.muted),
                            ),
                          ],
                        ),
                      ),
                    ),
                  ),
                  if (index != stats.length - 1)
                    Container(width: 1, height: 38, color: palette.line),
                ],
              ],
            ),
            const SizedBox(height: 10),
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 6),
              child: Row(
                children: [
                  Expanded(
                    child: ValueListenableBuilder<DateTime>(
                      valueListenable: store.clockTick,
                      builder: (context, now, _) =>
                          _feedLiveCard(context, store, palette, now),
                    ),
                  ),
                  const SizedBox(width: 9),
                  Expanded(
                    child: ValueListenableBuilder<DateTime>(
                      valueListenable: store.clockTick,
                      builder: (context, now, _) =>
                          _sleepLiveCard(context, store, palette, now),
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

  Widget _feedLiveCard(
      BuildContext context, AppStore store, AppPalette palette, DateTime now) {
    final past = !store.selectedDateIsToday;
    final last = past ? store.lastFeedOn(store.selectedDate) : store.lastFeedOverall;
    final value = last == null
        ? '--'
        : past
            ? formatClock(last.at)
            : formatDurationHm(now.difference(last.at).inMinutes);
    final label = past ? '该日最后一次喂养' : '距上次喂养';
    final sub = last == null
        ? '还没有喂养记录'
        : past
            ? '${feedingMethodLabel(last.feedingMethod)}${last.amountMl == null ? '' : ' ${formatVolume(last.amountMl!, store.settings.volumeUnit)}'}'
            : '上次 ${formatClock(last.at)} · ${feedingMethodLabel(last.feedingMethod)}${last.amountMl == null ? '' : ' ${formatVolume(last.amountMl!, store.settings.volumeUnit)}'}';
    return GestureDetector(
      onTap: () => showLastFeedDrawer(context),
      child: Container(
        height: 96,
        padding: const EdgeInsets.fromLTRB(11, 9, 9, 9),
        decoration: BoxDecoration(
          color: palette.coralSoft,
          borderRadius: BorderRadius.circular(18),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Icon(Icons.local_drink_rounded, size: 16, color: palette.coralInk),
                const SizedBox(width: 5),
                Expanded(
                  child: Text(
                    label,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(fontSize: 10.5, color: palette.coralInk),
                  ),
                ),
                Icon(Icons.chevron_right_rounded, size: 15, color: palette.coralInk),
              ],
            ),
            const Spacer(),
            Text(
              value,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                fontSize: 21,
                fontWeight: FontWeight.w800,
                color: palette.ink,
                height: 1.1,
              ),
            ),
            const SizedBox(height: 2),
            Text(
              sub,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(fontSize: 9.8, color: palette.muted),
            ),
          ],
        ),
      ),
    );
  }

  Widget _sleepLiveCard(BuildContext context, AppStore store, AppPalette palette,
      DateTime now) {
    final past = !store.selectedDateIsToday;
    final active = store.activeSleepRecord;
    final last = past
        ? store.lastCompletedSleepEndingOn(store.selectedDate)
        : store.lastCompletedSleepOverall();

    if (past) {
      final minutes = store.sleepMinutesOn(store.selectedDate);
      return GestureDetector(
        onTap: () => showLastSleepDrawer(context),
        child: Container(
          height: 96,
          padding: const EdgeInsets.fromLTRB(11, 9, 9, 9),
          decoration: BoxDecoration(
            color: palette.sageSoft,
            borderRadius: BorderRadius.circular(18),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  Icon(Icons.wb_sunny_rounded, size: 16, color: palette.sageInk),
                  const SizedBox(width: 5),
                  Expanded(
                    child: Text(
                      '该日睡眠总时长',
                      style: TextStyle(fontSize: 10.5, color: palette.sageInk),
                    ),
                  ),
                  Icon(Icons.chevron_right_rounded, size: 15, color: palette.sageInk),
                ],
              ),
              const Spacer(),
              Text(
                formatHours(minutes),
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  fontSize: 21,
                  fontWeight: FontWeight.w800,
                  color: palette.ink,
                  height: 1.1,
                ),
              ),
              const SizedBox(height: 2),
              Text(
                last == null
                    ? '没有已完成睡眠'
                    : '最后一段 ${formatClock(last.at)}–${formatClock(last.endAt!)}',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(fontSize: 9.8, color: palette.muted),
              ),
            ],
          ),
        ),
      );
    }

    if (active != null) {
      final duration = now.difference(active.at);
      return GestureDetector(
        onTap: () => showLastSleepDrawer(context),
        child: Container(
          height: 96,
          padding: const EdgeInsets.fromLTRB(11, 8, 8, 8),
          decoration: BoxDecoration(
            color: palette.blueSoft,
            borderRadius: BorderRadius.circular(18),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  Icon(Icons.bedtime_rounded, size: 16, color: palette.blueInk),
                  const SizedBox(width: 5),
                  Expanded(
                    child: Text(
                      '正在睡觉',
                      style: TextStyle(fontSize: 10.5, color: palette.blueInk),
                    ),
                  ),
                  GestureDetector(
                    onTap: () => _stopSleepFlow(context, store),
                    child: Container(
                      padding:
                          const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
                      decoration: BoxDecoration(
                        color: palette.card.withValues(alpha: .8),
                        borderRadius: BorderRadius.circular(99),
                      ),
                      child: Text(
                        '醒了',
                        style: TextStyle(
                          fontSize: 10.5,
                          fontWeight: FontWeight.w700,
                          color: palette.blueInk,
                        ),
                      ),
                    ),
                  ),
                ],
              ),
              const Spacer(),
              Text(
                formatTimer(duration),
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  fontSize: 20,
                  fontWeight: FontWeight.w800,
                  color: palette.ink,
                  height: 1.1,
                  fontFeatures: const [FontFeature.tabularFigures()],
                ),
              ),
              const SizedBox(height: 2),
              Text(
                '${active.recorder} ${formatClock(active.at)} 开始',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(fontSize: 9.8, color: palette.muted),
              ),
            ],
          ),
        ),
      );
    }

    final wake = store.effectiveLastWakeAt;
    final awakeMinutes = wake == null ? null : now.difference(wake).inMinutes;
    return GestureDetector(
      onTap: () => showLastSleepDrawer(context),
      child: Container(
        height: 96,
        padding: const EdgeInsets.fromLTRB(11, 8, 8, 8),
        decoration: BoxDecoration(
          color: palette.amberSoft,
          borderRadius: BorderRadius.circular(18),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Icon(Icons.wb_sunny_rounded, size: 16, color: palette.amberInk),
                const SizedBox(width: 5),
                Expanded(
                  child: Text(
                    '已清醒',
                    style: TextStyle(fontSize: 10.5, color: palette.amberInk),
                  ),
                ),
                GestureDetector(
                  onTap: () => _startSleep(context, store),
                  child: Container(
                    padding:
                        const EdgeInsets.symmetric(horizontal: 9, vertical: 4),
                    decoration: BoxDecoration(
                      color: palette.card.withValues(alpha: .8),
                      borderRadius: BorderRadius.circular(99),
                    ),
                    child: Text(
                      '开始睡觉',
                      style: TextStyle(
                        fontSize: 10,
                        fontWeight: FontWeight.w700,
                        color: palette.amberInk,
                      ),
                    ),
                  ),
                ),
              ],
            ),
            const Spacer(),
            Text(
              awakeMinutes == null ? '--' : formatDurationHm(awakeMinutes),
              style: TextStyle(
                fontSize: 20,
                fontWeight: FontWeight.w800,
                color: palette.ink,
                height: 1.1,
              ),
            ),
            const SizedBox(height: 2),
            Text(
              last == null
                  ? '还没有已完成睡眠'
                  : '上次睡眠 ${formatClock(last.at)}–${formatClock(last.endAt!)}',
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(fontSize: 9.8, color: palette.muted),
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _startSleep(BuildContext context, AppStore store) async {
    if (!store.canRecord) {
      showToast(context, '当前身份为只读，无法新增记录');
      return;
    }
    if (!store.selectedDateIsToday) {
      await _openSleepSheet(context);
      return;
    }
    try {
      await store.startSleep();
      final started = store.activeSleepRecord;
      if (context.mounted) {
        showToast(
          context,
          started != null
              ? saveSuccessMessage(store, started.id, '宝宝开始睡觉啦')
              : '宝宝开始睡觉啦',
        );
      }
    } on ApiException catch (e) {
      if (context.mounted) showToast(context, e.message);
    }
  }

  Future<void> _stopSleepFlow(BuildContext context, AppStore store) async {
    if (!store.canRecord) {
      showToast(context, '当前身份为只读，无法结束睡眠');
      return;
    }
    final active = store.activeSleepRecord;
    if (active == null) return;
    final duration = DateTime.now().difference(active.at);
    final confirmed = await showConfirmDialog(
      context,
      title: '结束本次睡眠？',
      message: '本次已睡 ${formatDurationHm(duration.inMinutes, compact: false)}',
      confirmText: '结束睡眠',
    );
    if (!confirmed || !context.mounted) return;
    try {
      if (duration.inMinutes < 5) {
        final keep = await showConfirmDialog(
          context,
          title: '睡眠时间过短',
          message: formatShortSleepMessage(duration.inMinutes),
          confirmText: '仍然记录',
          cancelText: '不记录',
        );
        await store.stopSleep(keep: keep);
        if (!context.mounted) return;
        showToast(
          context,
          keep
              ? saveSuccessMessage(store, active.id, '已记录本次短睡眠')
              : '已丢弃本次短睡眠',
        );
        return;
      }
      await store.stopSleep(keep: true);
      if (!context.mounted) return;
      showToast(
        context,
        saveSuccessMessage(
          store,
          active.id,
          '已记录本次睡眠 · ${formatDurationHm(duration.inMinutes)}',
        ),
      );
    } on ApiException catch (e) {
      if (context.mounted) showToast(context, e.message);
    }
  }

  // ---------------------------------------------------------------- timeline

  Widget _timeline(BuildContext context, AppStore store, AppPalette palette) {
    final careRecords = store.recordsOn(store.selectedDate);
    final growthRecords = store.growthMeasurementsOn(store.selectedDate);
    final entries = <_TimelineEntry>[
      for (final r in careRecords)
        _TimelineEntry(
          at: r.type == CareType.sleep && r.endAt != null ? r.endAt! : r.at,
          care: r,
        ),
      for (final g in growthRecords)
        _TimelineEntry(at: g.measuredAt, growth: g),
    ]..sort((a, b) => b.at.compareTo(a.at));
    final today = store.selectedDateIsToday;
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 0, 16, 0),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SectionTitle(
            title: today
                ? '今日记录'
                : '${store.selectedDate.month}月${store.selectedDate.day}日的记录',
            trailing: Text(
              growthRecords.isNotEmpty
                  ? '共 ${entries.length} 条（含 ${growthRecords.length} 条测量）'
                  : '共 ${entries.length} 条',
              style: TextStyle(fontSize: 11.5, color: palette.muted2),
            ),
          ),
          if (entries.isEmpty)
            const AppCard(
              child: EmptyState(
                icon: Icons.receipt_long_rounded,
                title: '这一天还没有记录',
                message: '从下方快捷区开始记录，也可以拍照或语音快记。',
              ),
            )
          else
            for (final entry in entries)
              Padding(
                padding: const EdgeInsets.only(bottom: 8),
                child: entry.care != null
                    ? _timelineTile(context, store, palette, entry.care!)
                    : _growthTimelineTile(
                        context,
                        store,
                        palette,
                        entry.growth!,
                      ),
              ),
          if (entries.length > 3)
            Padding(
              padding: const EdgeInsets.only(top: 6, bottom: 8),
              child: Center(
                child: Text(
                  '向下滑动查看更早的记录',
                  style: TextStyle(fontSize: 10.5, color: palette.muted2),
                ),
              ),
            ),
        ],
      ),
    );
  }

  Widget _growthTimelineTile(
    BuildContext context,
    AppStore store,
    AppPalette palette,
    GrowthMeasurement measurement,
  ) {
    final parts = <String>[
      if (measurement.heightCm != null)
        '${measurement.heightCm!.toStringAsFixed(1)}cm',
      if (measurement.weightKg != null)
        formatGrowthWeight(measurement.weightKg!, store.settings.weightUnit),
    ];
    final headline =
        parts.isEmpty ? '成长测量' : '成长 · ${parts.join(' / ')}';
    final subline =
        '${measurement.recorder}记录 · 测量'
        '${measurement.headCm != null ? ' · 头围 ${measurement.headCm!.toStringAsFixed(1)}cm' : ''}';

    return AppCard(
      padding: const EdgeInsets.fromLTRB(12, 11, 12, 11),
      radius: 18,
      onTap: () => _showGrowthDetail(context, store, measurement),
      child: Row(
        children: [
          SoftIcon(
            icon: Icons.straighten_rounded,
            background: palette.sageSoft,
            foreground: palette.sageInk,
            size: 42,
            iconSize: 21,
          ),
          const SizedBox(width: 11),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  headline,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    fontSize: 14.5,
                    fontWeight: FontWeight.w700,
                    color: palette.ink,
                  ),
                ),
                const SizedBox(height: 2),
                Text(
                  subline,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(fontSize: 11.2, color: palette.muted),
                ),
              ],
            ),
          ),
          const SizedBox(width: 8),
          Column(
            crossAxisAlignment: CrossAxisAlignment.end,
            children: [
              Text(
                formatClock(measurement.measuredAt),
                style: TextStyle(
                  fontSize: 12,
                  fontWeight: FontWeight.w600,
                  color: palette.muted,
                ),
              ),
              if (store.isRecordPendingSync(measurement.id))
                Padding(
                  padding: const EdgeInsets.only(top: 3),
                  child: _pendingSyncBadge(palette),
                ),
            ],
          ),
        ],
      ),
    );
  }

  Future<void> _deleteGrowth(
    BuildContext context,
    AppStore store,
    GrowthMeasurement measurement,
  ) async {
    final confirmed = await showConfirmDialog(
      context,
      title: '删除这条成长测量？',
      message: '删除后生长曲线会同步更新，且无法恢复。',
      confirmText: '删除',
      danger: true,
    );
    if (!confirmed || !context.mounted) return;
    try {
      await store.deleteGrowthMeasurement(measurement.id);
      if (context.mounted) showToast(context, '测量记录已删除');
    } on ApiException catch (e) {
      if (context.mounted) showToast(context, e.message);
    }
  }

  Future<void> _showGrowthDetail(
    BuildContext context,
    AppStore store,
    GrowthMeasurement measurement,
  ) async {
    final palette = AppPalette.of(context);
    final canModify = store.canModifyGrowth(measurement);
    final rows = <(String, String)>[
      (
        '记录时间',
        '${measurement.measuredAt.month}月${measurement.measuredAt.day}日 ${formatClock(measurement.measuredAt)}'
      ),
      ('记录人', measurement.recorder),
      if (measurement.heightCm != null)
        ('身高', '${measurement.heightCm!.toStringAsFixed(1)} cm'),
      if (measurement.weightKg != null)
        (
          '体重',
          formatGrowthWeight(measurement.weightKg!, store.settings.weightUnit),
        ),
      if (measurement.headCm != null)
        ('头围', '${measurement.headCm!.toStringAsFixed(1)} cm'),
      ('版本', 'v${measurement.version}'),
    ];
    await showAppSheet(
      context,
      SheetFrame(
        title: '成长测量详情',
        subtitle: formatDateLabel(measurement.measuredAt),
        footer: canModify
            ? Row(
                children: [
                  Expanded(
                    child: OutlinedButton(
                      onPressed: () async {
                        Navigator.of(context).pop();
                        await _deleteGrowth(context, store, measurement);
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
                      onPressed: () {
                        Navigator.of(context).pop();
                        _openGrowthSheet(context, existing: measurement);
                      },
                      child: const Text('编辑测量'),
                    ),
                  ),
                ],
              )
            : null,
        child: Column(
          children: [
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
                      padding: const EdgeInsets.symmetric(vertical: 12),
                      child: Row(
                        children: [
                          SizedBox(
                            width: 82,
                            child: Text(
                              rows[i].$1,
                              style: TextStyle(
                                fontSize: 12.5,
                                color: palette.muted,
                              ),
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
                      Divider(color: palette.line, height: 1),
                  ],
                ],
              ),
            ),
            const SizedBox(height: 12),
            SizedBox(
              width: double.infinity,
              child: FilledButton.tonalIcon(
                onPressed: () {
                  Navigator.of(context).pop();
                  _push(context, const GrowthCurvePage());
                },
                style: FilledButton.styleFrom(
                  backgroundColor: palette.sageSoft,
                  foregroundColor: palette.sageInk,
                ),
                icon: const Icon(Icons.bar_chart_rounded, size: 18),
                label: const Text('查看完整生长曲线'),
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _timelineTile(
    BuildContext context,
    AppStore store,
    AppPalette palette,
    CareRecord record,
  ) {
    return AppCard(
      padding: const EdgeInsets.fromLTRB(12, 11, 12, 11),
      radius: 18,
      onTap: () => showRecordDetail(context, record),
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
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        fontSize: 14.5,
                        fontWeight: FontWeight.w700,
                        color: palette.ink,
                      ),
                    ),
                    const SizedBox(height: 2),
                    Row(
                      children: [
                        Flexible(
                          child: Text(
                            recordSubline(record, store, includeTags: false),
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style:
                                TextStyle(fontSize: 11.2, color: palette.muted),
                          ),
                        ),
                        if (record.photos.isNotEmpty)
                          Padding(
                            padding: const EdgeInsets.only(left: 4),
                            child: Icon(
                              Icons.photo_camera_outlined,
                              size: 13,
                              color: palette.muted,
                            ),
                          ),
                      ],
                    ),
                    if (record.tags.isNotEmpty) ...[
                      const SizedBox(height: 5),
                      Wrap(
                        spacing: 5,
                        runSpacing: 4,
                        children: [
                          for (final tag in record.tags)
                            Container(
                              padding: const EdgeInsets.symmetric(
                                  horizontal: 7, vertical: 2),
                              decoration: BoxDecoration(
                                color: palette.coralSoft,
                                borderRadius: BorderRadius.circular(99),
                              ),
                              child: Text(
                                '#$tag',
                                style: TextStyle(
                                  fontSize: 10,
                                  fontWeight: FontWeight.w600,
                                  color: palette.coralInk,
                                ),
                              ),
                            ),
                        ],
                      ),
                    ],
                  ],
                ),
              ),
              const SizedBox(width: 8),
              Column(
                crossAxisAlignment: CrossAxisAlignment.end,
                children: [
                  Text(
                    formatClock(record.at),
                    style: TextStyle(
                      fontSize: 12,
                      fontWeight: FontWeight.w600,
                      color: palette.muted,
                    ),
                  ),
                  if (store.isRecordPendingSync(record.id))
                    Padding(
                      padding: const EdgeInsets.only(top: 3),
                      child: _pendingSyncBadge(palette),
                    ),
                  if (record.type == CareType.diaper &&
                      (record.diaperKind == DiaperKind.poop ||
                          record.diaperKind == DiaperKind.both) &&
                      (record.stoolColor == '灰白' ||
                          record.stoolColor == '红色' ||
                          record.stoolColor == '黑色'))
                    Padding(
                      padding: const EdgeInsets.only(top: 3),
                      child: Icon(Icons.warning_amber_rounded,
                          size: 14, color: palette.danger),
                    ),
                ],
              ),
            ],
          ),
        );
  }

  Widget _pendingSyncBadge(AppPalette palette) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1.5),
      decoration: BoxDecoration(
        color: palette.amberSoft,
        borderRadius: BorderRadius.circular(99),
      ),
      child: Text(
        '待同步',
        style: TextStyle(
          fontSize: 9.5,
          fontWeight: FontWeight.w700,
          color: palette.amberInk,
        ),
      ),
    );
  }

  // ------------------------------------------------------------- bottom area

  Widget _bottomArea(
      BuildContext context, AppStore store, AppPalette palette) {
    final items = <QuickAction>[
      ...store.settings.quickMain.map(quickActionById),
      ...store.settings.quickExtras
          .where((id) => !store.settings.quickMain.contains(id))
          .map(quickActionById),
    ];
    final width = MediaQuery.sizeOf(context).width;
    final itemWidth = ((width - 32 - 16) / 3).clamp(96.0, 140.0);
    final isToday = store.selectedDateIsToday;
    final showHistoryControls = !isToday;
    final showRecorderArea = store.canRecord &&
        (isToday || _historyRecorderExpanded);

    return Container(
      padding: const EdgeInsets.fromLTRB(16, 8, 16, 8),
      decoration: BoxDecoration(
        color: palette.bg,
        boxShadow: [
          BoxShadow(
            color: palette.shadow,
            blurRadius: 16,
            offset: const Offset(0, -4),
          )
        ],
      ),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (showHistoryControls)
            Padding(
              padding: EdgeInsets.only(bottom: showRecorderArea ? 10 : 2),
              child: store.canRecord
                  ? Row(
                      children: [
                        Expanded(
                          child: SizedBox(
                            height: 50,
                            child: FilledButton.icon(
                              onPressed: () {
                                FocusManager.instance.primaryFocus?.unfocus();
                                setState(() => _historyRecorderExpanded = false);
                                store.goToToday();
                              },
                              style: FilledButton.styleFrom(
                                minimumSize: const Size(0, 50),
                                padding:
                                    const EdgeInsets.symmetric(horizontal: 10),
                                shape: RoundedRectangleBorder(
                                  borderRadius: BorderRadius.circular(18),
                                ),
                              ),
                              icon: const Icon(Icons.chevron_left_rounded,
                                  size: 19),
                              label: const Text('回到今天'),
                            ),
                          ),
                        ),
                        const SizedBox(width: 10),
                        Expanded(
                          child: SizedBox(
                            height: 50,
                            child: OutlinedButton.icon(
                              onPressed: () {
                                FocusManager.instance.primaryFocus?.unfocus();
                                setState(() {
                                  _historyRecorderExpanded =
                                      !_historyRecorderExpanded;
                                  if (!_historyRecorderExpanded) {
                                    _composerExpanded = false;
                                  }
                                });
                              },
                              style: OutlinedButton.styleFrom(
                                minimumSize: const Size(0, 50),
                                backgroundColor: _historyRecorderExpanded
                                    ? palette.coralSoft
                                    : palette.card,
                                foregroundColor: palette.coralInk,
                                side: BorderSide(
                                  color: palette.coral.withValues(alpha: .55),
                                ),
                                padding:
                                    const EdgeInsets.symmetric(horizontal: 10),
                                shape: RoundedRectangleBorder(
                                  borderRadius: BorderRadius.circular(18),
                                ),
                              ),
                              icon: Icon(
                                _historyRecorderExpanded
                                    ? Icons.close_rounded
                                    : Icons.add_rounded,
                                size: 19,
                              ),
                              label: Text(
                                _historyRecorderExpanded ? '收起记录' : '添加记录',
                              ),
                            ),
                          ),
                        ),
                      ],
                    )
                  : SizedBox(
                      width: itemWidth,
                      height: 50,
                      child: FilledButton.icon(
                        onPressed: () {
                          FocusManager.instance.primaryFocus?.unfocus();
                          setState(() => _historyRecorderExpanded = false);
                          store.goToToday();
                        },
                        style: FilledButton.styleFrom(
                          minimumSize: Size(itemWidth, 50),
                          padding: const EdgeInsets.symmetric(horizontal: 10),
                          shape: RoundedRectangleBorder(
                            borderRadius: BorderRadius.circular(18),
                          ),
                        ),
                        icon: const Icon(Icons.chevron_left_rounded, size: 19),
                        label: const Text('回到今天'),
                      ),
                    ),
            ),
          AnimatedSize(
            duration: const Duration(milliseconds: 180),
            curve: Curves.easeOutCubic,
            child: showRecorderArea
                ? Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      if (_stripHintVisible)
                        Padding(
                          padding: const EdgeInsets.only(bottom: 7),
                          child: Text(
                            '左滑查看更多记录方式',
                            style: TextStyle(
                                fontSize: 10.5, color: palette.muted2),
                          ),
                        ),
                      NotificationListener<ScrollNotification>(
                        onNotification: (notification) {
                          if (notification is ScrollStartNotification) {
                            _dismissStripHint();
                          }
                          return false;
                        },
                        child: SizedBox(
                          key: _quickBarKey,
                          height: 70,
                          child: ListView.separated(
                            scrollDirection: Axis.horizontal,
                            itemCount: items.length,
                            separatorBuilder: (_, __) =>
                                const SizedBox(width: 8),
                            itemBuilder: (context, index) {
                              final action = items[index];
                              return _quickButton(
                                context,
                                store,
                                palette,
                                action,
                                itemWidth,
                              );
                            },
                          ),
                        ),
                      ),
                      const SizedBox(height: 8),
                      _composer(context, store, palette),
                    ],
                  )
                : const SizedBox.shrink(),
          ),
        ],
      ),
    );
  }

  Widget _quickButton(
    BuildContext context,
    AppStore store,
    AppPalette palette,
    QuickAction action,
    double width,
  ) {
    final tone = quickToneColor(palette, action.tone);
    final soft = quickSoftColor(palette, action.tone);
    final sleeping = action.id == 'sleep' && store.isSleeping;
    return SizedBox(
      width: width,
      child: Material(
        color: palette.card,
        borderRadius: BorderRadius.circular(18),
        child: InkWell(
          borderRadius: BorderRadius.circular(18),
          onTap: () => _onQuickAction(context, store, action),
          child: Container(
            height: 68,
            decoration: BoxDecoration(
              borderRadius: BorderRadius.circular(18),
              border: Border.all(color: palette.line),
            ),
            child: Stack(
              children: [
                Center(
                  child: Column(
                    mainAxisAlignment: MainAxisAlignment.center,
                    children: [
                      Container(
                        width: 34,
                        height: 34,
                        decoration: BoxDecoration(
                          color: soft,
                          borderRadius: BorderRadius.circular(12),
                        ),
                        child: Icon(action.icon, size: 19, color: tone),
                      ),
                      const SizedBox(height: 5),
                      Text(
                        action.label,
                        style: TextStyle(
                          fontSize: 12.5,
                          fontWeight: FontWeight.w600,
                          color: palette.inkSoft,
                        ),
                      ),
                    ],
                  ),
                ),
                if (sleeping)
                  Positioned(
                    right: 9,
                    top: 9,
                    child: Container(
                      width: 7,
                      height: 7,
                      decoration: BoxDecoration(
                        color: palette.coral,
                        shape: BoxShape.circle,
                      ),
                    ),
                  ),
              ],
            ),
          ),
        ),
      ),
    );
  }

  void _onQuickAction(
      BuildContext context, AppStore store, QuickAction action) {
    if (action.id == 'health') {
      _openHealthPanel(context, store);
      return;
    }
    if (action.id == 'vaccine') {
      _push(context, const VaccinePage());
      return;
    }
    if (action.id == 'growth') {
      _openGrowthSheet(context);
      return;
    }
    if (!store.canRecord) {
      showToast(context, '当前身份为只读，无法新增记录');
      return;
    }
    switch (action.id) {
      case 'diaper':
      case 'feed':
      case 'sleep':
        _showQuickPanel(context, store, action);
        break;
      default:
        _openDaily(context, _typeForQuick(action.id));
    }
  }

  void _openHealthPanel(BuildContext context, AppStore store) {
    final palette = AppPalette.of(context);
    final entries = <({String id, String label, IconData icon, Color tone})>[
      (
        id: 'temp',
        label: '体温',
        icon: Icons.thermostat_rounded,
        tone: palette.coral
      ),
      (
        id: 'medicine',
        label: '吃药',
        icon: Icons.medication_rounded,
        tone: palette.amber
      ),
      (
        id: 'skin',
        label: '皮肤',
        icon: Icons.healing_rounded,
        tone: palette.blue
      ),
      (
        id: 'illness',
        label: '生病',
        icon: Icons.sick_rounded,
        tone: palette.coralInk
      ),
      (
        id: 'growth',
        label: '成长',
        icon: Icons.straighten_rounded,
        tone: palette.sage
      ),
      (
        id: 'vaccine',
        label: '疫苗',
        icon: Icons.vaccines_rounded,
        tone: palette.sage
      ),
    ];
    showModalBottomSheet<void>(
      context: context,
      backgroundColor: palette.card,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(24)),
      ),
      builder: (sheetContext) {
        return SafeArea(
          child: Padding(
            padding: const EdgeInsets.fromLTRB(18, 10, 18, 18),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Center(
                  child: Container(
                    width: 40,
                    height: 4,
                    decoration: BoxDecoration(
                      color: palette.muted.withValues(alpha: .35),
                      borderRadius: BorderRadius.circular(2),
                    ),
                  ),
                ),
                const SizedBox(height: 14),
                Text(
                  '健康',
                  style: TextStyle(
                    fontSize: 17,
                    fontWeight: FontWeight.w800,
                    color: palette.ink,
                  ),
                ),
                const SizedBox(height: 4),
                Text(
                  '选择要记录或查看的项目',
                  style: TextStyle(fontSize: 12, color: palette.muted),
                ),
                const SizedBox(height: 14),
                GridView.count(
                  crossAxisCount: 3,
                  shrinkWrap: true,
                  physics: const NeverScrollableScrollPhysics(),
                  mainAxisSpacing: 10,
                  crossAxisSpacing: 10,
                  childAspectRatio: 1.55,
                  children: [
                    for (final entry in entries)
                      InkWell(
                        borderRadius: BorderRadius.circular(16),
                        onTap: () {
                          Navigator.of(sheetContext).pop();
                          if (entry.id == 'vaccine') {
                            _push(context, const VaccinePage());
                            return;
                          }
                          if (!store.canRecord) {
                            showToast(context, '当前身份为只读，无法新增记录');
                            return;
                          }
                          switch (entry.id) {
                            case 'growth':
                              _openGrowthSheet(context);
                              break;
                            case 'illness':
                              _openDaily(context, CareType.illness);
                              break;
                            case 'temp':
                              _openDaily(context, CareType.temperature);
                              break;
                            case 'medicine':
                              _openDaily(context, CareType.medicine);
                              break;
                            case 'skin':
                              _openDaily(context, CareType.skin);
                              break;
                          }
                        },
                        child: Container(
                          decoration: BoxDecoration(
                            color: entry.tone.withValues(alpha: .10),
                            borderRadius: BorderRadius.circular(16),
                          ),
                          child: Column(
                            mainAxisAlignment: MainAxisAlignment.center,
                            children: [
                              Icon(entry.icon, color: entry.tone, size: 23),
                              const SizedBox(height: 5),
                              Text(
                                entry.label,
                                style: TextStyle(
                                  fontSize: 13,
                                  fontWeight: FontWeight.w700,
                                  color: palette.ink,
                                ),
                              ),
                            ],
                          ),
                        ),
                      ),
                  ],
                ),
              ],
            ),
          ),
        );
      },
    );
  }

  CareType _typeForQuick(String id) {
    switch (id) {
      case 'temp':
        return CareType.temperature;
      case 'medicine':
        return CareType.medicine;
      case 'spit':
        return CareType.spitUp;
      case 'mood':
        return CareType.mood;
      case 'skin':
        return CareType.skin;
      default:
        return CareType.note;
    }
  }

  void _showQuickPanel(
      BuildContext context, AppStore store, QuickAction action) {
    if (action.id == 'feed' &&
        store.settings.feedPreference == FeedPreference.last) {
      final method = store.settings.lastFeedingMethod;
      if (method != null) {
        final effective = (method == FeedingMethod.solids && !store.solidsVisible)
            ? FeedingMethod.formula
            : method;
        _openFeed(context, effective);
        return;
      }
    }
    final palette = AppPalette.of(context);
    final options = _quickOptions(context, store, palette, action);
    final box = _quickBarKey.currentContext?.findRenderObject() as RenderBox?;
    if (box == null) return;
    final top = box.localToGlobal(Offset.zero).dy;
    final overlay = Overlay.of(context);
    final viewportWidth = MediaQuery.sizeOf(context).width;
    final feedUnderSix = action.id == 'feed' && !store.solidsVisible;
    final feedCardWidth = ((viewportWidth - 32 - 20 - 16) / 3).clamp(84.0, 130.0);
    _quickPanelActionId = action.id;
    _quickEntry?.remove();
    _quickEntry = OverlayEntry(
      builder: (overlayContext) {
        return Stack(
          children: [
            Positioned.fill(
              child: GestureDetector(
                behavior: HitTestBehavior.opaque,
                onTap: _closeQuickPanel,
                child: const SizedBox.expand(),
              ),
            ),
            Positioned(
              left: 16,
              right: 16,
              top: (top - 108).clamp(72.0, double.infinity).toDouble(),
              child: Material(
                color: Colors.transparent,
                child: Container(
                  padding: const EdgeInsets.fromLTRB(10, 9, 10, 10),
                  decoration: BoxDecoration(
                    color: palette.card,
                    borderRadius: BorderRadius.circular(22),
                    boxShadow: [
                      BoxShadow(
                        color: Colors.black.withValues(alpha: .16),
                        blurRadius: 26,
                        offset: const Offset(0, 10),
                      )
                    ],
                  ),
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      if (!store.selectedDateIsToday)
                        Padding(
                          padding: const EdgeInsets.only(bottom: 6, left: 3),
                          child: Align(
                            alignment: Alignment.centerLeft,
                            child: Text(
                              '补录 ${formatMonthDay(store.selectedDate)} · 不计入今天',
                              style: TextStyle(
                                fontSize: 10.5,
                                fontWeight: FontWeight.w600,
                                color: palette.amberInk,
                              ),
                            ),
                          ),
                        ),
                      if (feedUnderSix && !store.settings.foodHintSeen)
                        Padding(
                          padding: const EdgeInsets.only(bottom: 6, left: 3),
                          child: Align(
                            alignment: Alignment.centerLeft,
                            child: Text(
                              '左滑还有「辅食」→',
                              style: TextStyle(
                                fontSize: 10.5,
                                color: palette.muted2,
                              ),
                            ),
                          ),
                        ),
                      SizedBox(
                        height: 78,
                        child: feedUnderSix
                            ? ListView.separated(
                                scrollDirection: Axis.horizontal,
                                itemCount: options.length,
                                separatorBuilder: (_, __) =>
                                    const SizedBox(width: 8),
                                itemBuilder: (context, index) => _bubbleTile(
                                  palette,
                                  options[index],
                                  width: feedCardWidth,
                                ),
                              )
                            : Row(
                                children: [
                                  for (var i = 0; i < options.length; i++) ...[
                                    Expanded(
                                      child: _bubbleTile(palette, options[i]),
                                    ),
                                    if (i != options.length - 1)
                                      const SizedBox(width: 8),
                                  ],
                                ],
                              ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ],
        );
      },
    );
    overlay.insert(_quickEntry!);
  }

  Widget _bubbleTile(
    AppPalette palette,
    _QuickOption option, {
    double? width,
  }) {
    final child = GestureDetector(
      onTap: () {
        _closeQuickPanel();
        option.onTap();
      },
      child: Container(
        width: width,
        decoration: BoxDecoration(
          color: option.soft,
          borderRadius: BorderRadius.circular(16),
        ),
        child: Column(
          mainAxisAlignment: MainAxisAlignment.center,
          children: [
            Icon(option.icon, size: 25, color: option.tone),
            const SizedBox(height: 6),
            Text(
              option.label,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                fontSize: 13,
                fontWeight: FontWeight.w600,
                color: palette.ink,
              ),
            ),
          ],
        ),
      ),
    );
    return child;
  }

  void _closeQuickPanel() {
    _quickEntry?.remove();
    _quickEntry = null;
    if (_quickPanelActionId == 'feed' && !_store.solidsVisible) {
      _store.markFoodHintSeen();
    }
    _quickPanelActionId = null;
  }

  List<_QuickOption> _quickOptions(
    BuildContext context,
    AppStore store,
    AppPalette palette,
    QuickAction action,
  ) {
    switch (action.id) {
      case 'diaper':
        return [
          _QuickOption('干爽', Icons.check_circle_outline_rounded, palette.blueSoft, palette.blueInk,
              () => _openDiaper(context, DiaperKind.dry)),
          _QuickOption('嘘嘘', Icons.water_drop_rounded, palette.blueSoft, palette.blueInk,
              () => _openDiaper(context, DiaperKind.pee)),
          _QuickOption('便便', Icons.circle_rounded, palette.amberSoft, palette.amberInk,
              () => _openDiaper(context, DiaperKind.poop)),
          _QuickOption('嘘嘘+便便', Icons.change_circle_rounded, palette.sageSoft, palette.sageInk,
              () => _openDiaper(context, DiaperKind.both)),
        ];
      case 'feed':
        return [
          _QuickOption('奶粉', Icons.local_drink_rounded, palette.coralSoft, palette.coralInk,
              () => _openFeed(context, FeedingMethod.formula)),
          _QuickOption('亲喂', Icons.child_friendly_rounded, palette.coralSoft, palette.coralInk,
              () => _openFeed(context, FeedingMethod.breast)),
          _QuickOption('母乳(瓶)', Icons.local_drink_outlined, palette.coralSoft, palette.coralInk,
              () => _openFeed(context, FeedingMethod.bottle)),
          _QuickOption('辅食/水', Icons.restaurant_rounded, palette.amberSoft, palette.amberInk,
              () => _openFeed(context, FeedingMethod.solids)),
        ];
      case 'sleep':
        if (!store.selectedDateIsToday) {
          return [
            _QuickOption('补录睡眠', Icons.history_rounded, palette.blueSoft, palette.blueInk,
                () => _openSleepSheet(context)),
          ];
        }
        if (store.isSleeping) {
          return [
            _QuickOption('醒了', Icons.wb_sunny_rounded, palette.coralSoft, palette.coralInk,
                () => _stopSleepFlow(context, store)),
            _QuickOption('补录睡眠', Icons.history_rounded, palette.blueSoft, palette.blueInk,
                () => _openSleepSheet(context)),
          ];
        }
        return [
          _QuickOption('开始睡觉', Icons.bedtime_rounded, palette.sageSoft, palette.sageInk,
              () => _startSleep(context, store)),
          _QuickOption('补录睡眠', Icons.history_rounded, palette.blueSoft, palette.blueInk,
              () => _openSleepSheet(context)),
        ];
      default:
        return const [];
    }
  }

  Future<void> _openDiaper(BuildContext context, DiaperKind kind) async {
    await showAppSheet(context, DiaperSheet(initialKind: kind));
  }

  Future<void> _openFeed(BuildContext context, FeedingMethod? method) async {
    await showAppSheet(context, FeedingSheet(initialMethod: method));
  }

  Future<void> _openSleepSheet(BuildContext context) async {
    await showAppSheet(context, const SleepSheet());
  }

  Future<void> _openDaily(BuildContext context, CareType type) async {
    await showAppSheet(context, DailySheet(initialType: type));
  }

  Future<void> _openGrowthSheet(
    BuildContext context, {
    GrowthMeasurement? existing,
  }) async {
    await showAppSheet(context, GrowthSheet(existing: existing));
  }

  // ----------------------------------------------------------------- composer

  Widget _composer(BuildContext context, AppStore store, AppPalette palette) {
    return Container(
      decoration: BoxDecoration(
        color: palette.card,
        borderRadius: BorderRadius.circular(22),
        boxShadow: [
          BoxShadow(
            color: palette.shadow,
            blurRadius: 16,
            offset: const Offset(0, 5),
          )
        ],
      ),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (_composerExpanded) ...[
            Padding(
              padding: const EdgeInsets.fromLTRB(10, 10, 10, 0),
              child: SizedBox(
                height: 34,
                child: ListView(
                  scrollDirection: Axis.horizontal,
                  children: [
                    for (final tag in [
                      ...defaultCareTags,
                      ...store.settings.customTags,
                    ])
                      Padding(
                        padding: const EdgeInsets.only(right: 6),
                        child: TagPill(
                          label: tag,
                          dense: true,
                          isActive: _composerTag == tag,
                          onTap: () => setState(() => _composerTag = tag),
                        ),
                      ),
                    TagPill(
                      label: '＋ 标签',
                      dense: true,
                      onTap: () => _addComposerTag(context, store),
                    ),
                  ],
                ),
              ),
            ),
            _composerQuickValues(palette),
          ],
          Padding(
            padding: const EdgeInsets.fromLTRB(8, 8, 8, 8),
            child: Row(
              children: [
                if (store.canRecord)
                  IconButton(
                    onPressed: () => _pickHomePhoto(store),
                    icon: Icon(Icons.photo_camera_outlined,
                        size: 21, color: palette.coralInk),
                    tooltip: '拍照记录',
                  ),
                const SizedBox(width: 8),
                Expanded(
                  child: TextField(
                    controller: _noteController,
                    focusNode: _noteFocus,
                    maxLength: 60,
                    textInputAction: TextInputAction.send,
                    onSubmitted: (_) => _sendComposer(context, store),
                    decoration: InputDecoration(
                      hintText: _composerTag == '随手记'
                          ? '说点什么…'
                          : '$_composerTag · 说点什么…',
                      counterText: '',
                      isDense: true,
                      filled: true,
                      fillColor: palette.cardSoft,
                      contentPadding: const EdgeInsets.symmetric(
                          horizontal: 13, vertical: 12),
                      border: OutlineInputBorder(
                        borderRadius: BorderRadius.circular(14),
                        borderSide: BorderSide.none,
                      ),
                      enabledBorder: OutlineInputBorder(
                        borderRadius: BorderRadius.circular(14),
                        borderSide: BorderSide.none,
                      ),
                    ),
                    style: TextStyle(fontSize: 13.5, color: palette.ink),
                  ),
                ),
                IconButton(
                  onPressed: () =>
                      showAppSheet(context, const VoiceRecordSheet()),
                  icon: Icon(Icons.mic_none_rounded,
                      size: 21, color: palette.muted),
                  tooltip: '语音快记',
                ),
                SizedBox(
                  width: 42,
                  height: 42,
                  child: FilledButton(
                    onPressed: () => _sendComposer(context, store),
                    style: FilledButton.styleFrom(
                      padding: EdgeInsets.zero,
                      minimumSize: const Size(42, 42),
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(14),
                      ),
                    ),
                    child: const Icon(Icons.arrow_upward_rounded, size: 20),
                  ),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }

  Widget _composerQuickValues(AppPalette palette) {
    final values = _quickValuesFor(_composerTag);
    if (values.isEmpty) return const SizedBox.shrink();
    return Padding(
      padding: const EdgeInsets.fromLTRB(10, 8, 10, 0),
      child: SizedBox(
        height: 32,
        child: ListView(
          scrollDirection: Axis.horizontal,
          children: [
            for (final value in values)
              Padding(
                padding: const EdgeInsets.only(right: 6),
                child: TagPill(
                  label: value,
                  dense: true,
                  onTap: () => setState(() => _noteController.text = value),
                ),
              ),
          ],
        ),
      ),
    );
  }

  List<String> _quickValuesFor(String tag) {
    final unit = _store.settings.temperatureUnit;
    switch (tag) {
      case '体温':
        return unit == TemperatureUnit.fahrenheit
            ? ['97.7', '98.6', '99.5', '100.4']
            : ['36.5', '37.0', '37.5', '38.0'];
      case '吐奶':
        return ['少量', '较多', '喷射性'];
      case '吃药':
        return ['维生素 D', '退烧药', '益生菌'];
      case '情绪':
        return ['开心', '烦躁', '哭闹', '困倦'];
      case '皮肤':
        return ['正常', '红疹', '干燥', '红屁屁'];
      default:
        return const [];
    }
  }

  Future<void> _addComposerTag(BuildContext context, AppStore store) async {
    final name = await showTextInputDialog(
      context,
      title: '新增全家共用标签',
      hintText: '标签名，最多 8 字',
      maxLength: 8,
    );
    if (name == null || name.isEmpty) return;
    try {
      await store.addCustomTag(name);
      if (mounted) setState(() => _composerTag = name);
    } on ArgumentError catch (error) {
      if (context.mounted) showToast(context, error.message.toString());
    } on ApiException catch (error) {
      if (context.mounted) showToast(context, error.message);
    }
  }

  Future<void> _sendComposer(BuildContext context, AppStore store) async {
    final text = _noteController.text.trim();
    if (text.isEmpty) {
      showToast(context, '说点什么再发送');
      return;
    }
    if (!store.canRecord) {
      showToast(context, '当前身份为只读，无法新增记录');
      return;
    }
    final tag = _composerTag;
    final now = DateTime.now();
    final at = DateTime(
      store.selectedDate.year,
      store.selectedDate.month,
      store.selectedDate.day,
      now.hour,
      now.minute,
    );
    final isBackfill = !store.selectedDateIsToday;
    final tags = tag == '其他' ? <String>[] : <String>[tag];
    CareRecord record;

    switch (tag) {
      case '体温':
        final cleaned = text.replaceAll('℃', '').replaceAll('℉', '').trim();
        final value = double.tryParse(cleaned);
        if (value == null) {
          showToast(context, '请输入有效体温');
          return;
        }
        final celsius = inputToCelsius(value, store.settings.temperatureUnit);
        if (celsius < 34.0 || celsius > 43.0) {
          showToast(context, '体温范围需在 34.0–43.0℃ 之间');
          return;
        }
        record = CareRecord(
          id: _newId(),
          type: CareType.temperature,
          at: at,
          recorder: store.currentMemberName,
          temperatureC: celsius,
          tags: tags,
          isBackfill: isBackfill,
        );
        break;
      case '吐奶':
        if (const ['少量', '较多', '喷射性'].contains(text)) {
          record = CareRecord(
            id: _newId(),
            type: CareType.spitUp,
            at: at,
            recorder: store.currentMemberName,
            spitAmount: text,
            tags: tags,
            isBackfill: isBackfill,
          );
        } else {
          if (text.runes.length > 100) {
            showToast(context, '随手记内容最多 100 个字');
            return;
          }
          record = CareRecord(
            id: _newId(),
            type: CareType.note,
            at: at,
            recorder: store.currentMemberName,
            note: text,
            tags: tags,
            isBackfill: isBackfill,
          );
        }
        break;
      case '吃药':
        if (text.runes.length > 30) {
          showToast(context, '药名最多 30 个字');
          return;
        }
        record = CareRecord(
          id: _newId(),
          type: CareType.medicine,
          at: at,
          recorder: store.currentMemberName,
          medicineName: text,
          tags: tags,
          isBackfill: isBackfill,
        );
        break;
      case '情绪':
        if (const ['开心', '烦躁', '哭闹', '困倦'].contains(text)) {
          record = CareRecord(
            id: _newId(),
            type: CareType.mood,
            at: at,
            recorder: store.currentMemberName,
            mood: text,
            tags: tags,
            isBackfill: isBackfill,
          );
        } else {
          if (text.runes.length > 100) {
            showToast(context, '随手记内容最多 100 个字');
            return;
          }
          record = CareRecord(
            id: _newId(),
            type: CareType.note,
            at: at,
            recorder: store.currentMemberName,
            note: text,
            tags: tags,
            isBackfill: isBackfill,
          );
        }
        break;
      case '皮肤':
        if (text.runes.length > 20) {
          showToast(context, '皮肤状态最多 20 个字');
          return;
        }
        record = CareRecord(
          id: _newId(),
          type: CareType.skin,
          at: at,
          recorder: store.currentMemberName,
          skinStatus: text,
          tags: tags,
          isBackfill: isBackfill,
        );
        break;
      default:
        if (text.runes.length > 100) {
          showToast(context, '随手记内容最多 100 个字');
          return;
        }
        record = CareRecord(
          id: _newId(),
          type: CareType.note,
          at: at,
          recorder: store.currentMemberName,
          note: text,
          tags: tags,
          isBackfill: isBackfill,
        );
    }

    if (isBackfill) {
      final confirmed = await showConfirmDialog(
        context,
        title: '这是补录，不是今天',
        message: '将保存到 ${formatMonthDay(store.selectedDate)}，不会计入今天的汇总。确认保存？',
        confirmText: '确认保存',
      );
      if (!confirmed || !context.mounted) return;
    }

    final ok = await saveCareRecordWithGuards(
      context,
      store,
      record,
      isEdit: false,
    );
    if (!ok) return;
    _noteController.clear();
    _noteFocus.unfocus();
    FocusManager.instance.primaryFocus?.unfocus();
    if (!mounted || !context.mounted) return;
    setState(() {
      _composerExpanded = false;
      if (isBackfill) _historyRecorderExpanded = false;
    });
    showToast(
      context,
      saveSuccessMessage(
        store,
        record.id,
        isBackfill
            ? '已补录到 ${formatMonthDay(store.selectedDate)}'
            : '已记下 · $tag',
      ),
    );
  }

  String _newId() => const Uuid().v4();

  static String _guessImageMime(String name) {
    final lower = name.toLowerCase();
    if (lower.endsWith('.png')) return 'image/png';
    if (lower.endsWith('.webp')) return 'image/webp';
    return 'image/jpeg';
  }

  Future<void> _pickHomePhoto(AppStore store) async {
    if (!store.canRecord) {
      showToast(context, '当前身份为只读，无法拍照记录');
      return;
    }
    final picker = ImagePicker();
    XFile? picked;
    try {
      await store.setPendingCameraAction('home_photo');
      picked = await picker.pickImage(source: ImageSource.camera);
      if (picked == null &&
          !kIsWeb &&
          defaultTargetPlatform == TargetPlatform.android) {
        try {
          final lost = await picker.retrieveLostData();
          if (!lost.isEmpty) {
            picked = lost.file;
          }
        } catch (_) {}
      }
    } catch (_) {
      await store.clearPendingCameraAction();
      if (mounted) showToast(context, '无法打开相机，请检查系统权限');
      return;
    }
    await store.clearPendingCameraAction();
    if (picked == null || !mounted) return;
    try {
      final length = await picked.length();
      if (length > 50 * 1024 * 1024) {
        if (mounted) showToast(context, '这张照片过大，请换一张');
        return;
      }
      final bytes = await picked.readAsBytes();
      if (bytes.isEmpty) {
        if (mounted) showToast(context, '未能读取到拍摄的照片，请重试');
        return;
      }
      if (!mounted) return;
      await showModalBottomSheet<void>(
        context: context,
        useRootNavigator: true,
        isScrollControlled: true,
        backgroundColor: Colors.transparent,
        builder: (_) => HomePhotoPreviewSheet(
          bytes: bytes,
          contentType: picked!.mimeType ?? _guessImageMime(picked.name),
        ),
      );
    } catch (_) {
      if (mounted) showToast(context, '未能读取拍摄的照片，请重试');
    }
  }

  // ------------------------------------------------------------------- menus

  Future<void> _openMoreSheet(BuildContext context, AppStore store) async {
    await showAppSheet(
      context,
      SheetFrame(
        title: '更多',
        subtitle: '疫苗、日常状况与家庭设置',
        child: Column(
          children: [
            _sheetRow(
              context,
              icon: Icons.vaccines_rounded,
              title: '疫苗接种',
              subtitle: '0–6 岁接种计划、详情与登记',
              onTap: () {
                Navigator.of(context).pop();
                _push(context, const VaccinePage());
              },
            ),
            const SizedBox(height: 8),
            _sheetRow(
              context,
              icon: Icons.bar_chart_rounded,
              title: '生长曲线',
              subtitle: '身高、体重与头围变化趋势',
              onTap: () {
                Navigator.of(context).pop();
                _push(context, const GrowthCurvePage());
              },
            ),
            const SizedBox(height: 8),
            _sheetRow(
              context,
              icon: Icons.edit_note_rounded,
              title: '日常状况',
              subtitle: '体温、吃药、皮肤与生病',
              onTap: () {
                Navigator.of(context).pop();
                _openHealthPanel(context, store);
              },
            ),
            const SizedBox(height: 8),
            _sheetRow(
              context,
              icon: Icons.download_rounded,
              title: '健康数据导出',
              subtitle: '生成儿科医生看得懂的长图',
              onTap: () {
                Navigator.of(context).pop();
                _push(context, const ExportPage());
              },
            ),
            const SizedBox(height: 8),
            _sheetRow(
              context,
              icon: Icons.folder_shared_outlined,
              title: '健康档案',
              subtitle: '疫苗本、化验单与就诊记录',
              onTap: () {
                Navigator.of(context).pop();
                _push(context, const HealthArchivePage());
              },
            ),
            const SizedBox(height: 8),
            _sheetRow(
              context,
              icon: Icons.family_restroom_rounded,
              title: '我的家',
              subtitle: '家庭 ID、宝宝档案、成员与本地设置',
              onTap: () {
                Navigator.of(context).pop();
                _push(context, const FamilyPage());
              },
            ),
            const SizedBox(height: 8),
            _sheetRow(
              context,
              icon: Icons.tune_rounded,
              title: '个性化与账号',
              subtitle: '大字模式、夜间护眼、单位与快捷区',
              onTap: () {
                Navigator.of(context).pop();
                _push(context, const SettingsPage());
              },
            ),
          ],
        ),
      ),
    );
  }

  Widget _sheetRow(
    BuildContext context, {
    required IconData icon,
    required String title,
    required String subtitle,
    required VoidCallback onTap,
  }) {
    final palette = AppPalette.of(context);
    return Material(
      color: palette.cardSoft,
      borderRadius: BorderRadius.circular(16),
      child: InkWell(
        borderRadius: BorderRadius.circular(16),
        onTap: onTap,
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 11),
          child: Row(
            children: [
              SoftIcon(
                icon: icon,
                background: palette.coralSoft,
                foreground: palette.coralInk,
                size: 40,
                iconSize: 20,
              ),
              const SizedBox(width: 11),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      title,
                      style: TextStyle(
                        fontSize: 14,
                        fontWeight: FontWeight.w600,
                        color: palette.ink,
                      ),
                    ),
                    const SizedBox(height: 1),
                    Text(
                      subtitle,
                      style: TextStyle(fontSize: 11, color: palette.muted),
                    ),
                  ],
                ),
              ),
              Icon(Icons.chevron_right_rounded,
                  size: 18, color: palette.muted2),
            ],
          ),
        ),
      ),
    );
  }

  void _push(BuildContext context, Widget page) {
    Navigator.of(context).push(MaterialPageRoute(builder: (_) => page));
  }
}

class _TimelineEntry {
  const _TimelineEntry({required this.at, this.care, this.growth});

  final DateTime at;
  final CareRecord? care;
  final GrowthMeasurement? growth;
}

class _StatData {
  const _StatData({
    required this.icon,
    required this.label,
    required this.value,
    required this.tone,
    required this.kind,
  });

  final IconData icon;
  final String label;
  final String value;
  final Color tone;
  final StatusKind kind;
}

class _QuickOption {
  const _QuickOption(
    this.label,
    this.icon,
    this.soft,
    this.tone,
    this.onTap,
  );

  final String label;
  final IconData icon;
  final Color soft;
  final Color tone;
  final VoidCallback onTap;
}

class _MonthCalendarSheet extends StatefulWidget {
  const _MonthCalendarSheet({
    required this.initialDate,
    required this.firstDate,
    required this.lastDate,
    required this.recordCountForDate,
  });

  final DateTime initialDate;
  final DateTime firstDate;
  final DateTime lastDate;
  final int Function(DateTime date) recordCountForDate;

  @override
  State<_MonthCalendarSheet> createState() => _MonthCalendarSheetState();
}

class _MonthCalendarSheetState extends State<_MonthCalendarSheet> {
  late DateTime _pendingDate;
  late DateTime _displayMonth;

  @override
  void initState() {
    super.initState();
    _pendingDate = dateOnly(widget.initialDate);
    _displayMonth = DateTime(_pendingDate.year, _pendingDate.month, 1);
  }

  bool get _canGoPrevMonth {
    final prevMonthEnd = DateTime(_displayMonth.year, _displayMonth.month, 0);
    return !prevMonthEnd.isBefore(widget.firstDate);
  }

  bool get _canGoNextMonth {
    final nextMonthStart =
        DateTime(_displayMonth.year, _displayMonth.month + 1, 1);
    return !nextMonthStart.isAfter(widget.lastDate);
  }

  void _shiftMonth(int delta) {
    setState(() {
      _displayMonth =
          DateTime(_displayMonth.year, _displayMonth.month + delta, 1);
    });
  }

  void _jumpToToday() {
    final today = dateOnly(widget.lastDate);
    setState(() {
      _pendingDate = today;
      _displayMonth = DateTime(today.year, today.month, 1);
    });
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final today = dateOnly(DateTime.now());
    final weekNames = ['日', '一', '二', '三', '四', '五', '六'];
    final firstOfMonth = DateTime(_displayMonth.year, _displayMonth.month, 1);
    final offset = (firstOfMonth.weekday + 6) % 7;
    final gridStart = firstOfMonth.subtract(Duration(days: offset));
    final pickedCount = widget.recordCountForDate(_pendingDate);
    final todayCount = widget.recordCountForDate(today);
    final pendingIsToday = isSameDate(_pendingDate, today);

    return SheetFrame(
      title: '选择日期',
      subtitle:
          '今天 ${today.month}月${today.day}日 · 周${weekNames[today.weekday % 7]}',
      footer: Row(
        children: [
          Expanded(
            child: SizedBox(
              height: 46,
              child: TextButton(
                onPressed: () => Navigator.of(context).pop(),
                style: TextButton.styleFrom(
                  foregroundColor: palette.muted,
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(14),
                  ),
                ),
                child: const Text('取消'),
              ),
            ),
          ),
          const SizedBox(width: 8),
          Expanded(
            child: SizedBox(
              height: 46,
              child: FilledButton.tonal(
                onPressed: _jumpToToday,
                style: FilledButton.styleFrom(
                  backgroundColor: palette.coralSoft,
                  foregroundColor: palette.coralInk,
                  minimumSize: const Size(0, 46),
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(14),
                  ),
                ),
                child: const Text('今天'),
              ),
            ),
          ),
          const SizedBox(width: 8),
          Expanded(
            child: SizedBox(
              height: 46,
              child: FilledButton(
                onPressed: () => Navigator.of(context).pop(_pendingDate),
                style: FilledButton.styleFrom(
                  minimumSize: const Size(0, 46),
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(14),
                  ),
                ),
                child: const Text('查看'),
              ),
            ),
          ),
        ],
      ),
      child: Column(
        children: [
          Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              IconButton(
                onPressed: _canGoPrevMonth ? () => _shiftMonth(-1) : null,
                style: IconButton.styleFrom(
                  backgroundColor: palette.bgDeep,
                  minimumSize: const Size(40, 40),
                ),
                icon: const Icon(Icons.chevron_left_rounded),
              ),
              Text(
                '${_displayMonth.year} 年 ${_displayMonth.month} 月',
                style: TextStyle(
                  fontSize: 15.5,
                  fontWeight: FontWeight.w800,
                  color: palette.ink,
                ),
              ),
              IconButton(
                onPressed: _canGoNextMonth ? () => _shiftMonth(1) : null,
                style: IconButton.styleFrom(
                  backgroundColor: palette.bgDeep,
                  minimumSize: const Size(40, 40),
                ),
                icon: const Icon(Icons.chevron_right_rounded),
              ),
            ],
          ),
          const SizedBox(height: 8),
          Row(
            children: [
              for (final w in ['一', '二', '三', '四', '五', '六', '日'])
                Expanded(
                  child: Center(
                    child: Text(
                      w,
                      style: TextStyle(
                        fontSize: 11,
                        fontWeight: FontWeight.w600,
                        color: palette.muted,
                      ),
                    ),
                  ),
                ),
            ],
          ),
          const SizedBox(height: 6),
          GridView.builder(
            shrinkWrap: true,
            physics: const NeverScrollableScrollPhysics(),
            gridDelegate: const SliverGridDelegateWithFixedCrossAxisCount(
              crossAxisCount: 7,
              mainAxisSpacing: 4,
              crossAxisSpacing: 4,
              childAspectRatio: 1.05,
            ),
            itemCount: 42,
            itemBuilder: (context, index) {
              final day = dateOnly(gridStart.add(Duration(days: index)));
              final inMonth = day.month == _displayMonth.month;
              final disabled = day.isBefore(widget.firstDate) ||
                  day.isAfter(widget.lastDate);
              final isTodayCell = isSameDate(day, today);
              final isPicked = isSameDate(day, _pendingDate);
              final count = widget.recordCountForDate(day);

              Color bg = Colors.transparent;
              Color fg = !inMonth || disabled ? palette.muted2 : palette.ink;
              Border? border;
              if (isTodayCell) {
                bg = palette.coral;
                fg = Colors.white;
              } else if (isPicked) {
                bg = palette.coralSoft;
                fg = palette.coralInk;
              }
              if (isPicked) {
                border = Border.all(
                  color: isTodayCell ? palette.ink : palette.coral,
                  width: 2,
                );
              }

              return Material(
                color: bg,
                borderRadius: BorderRadius.circular(12),
                child: InkWell(
                  borderRadius: BorderRadius.circular(12),
                  onTap: disabled
                      ? null
                      : () => setState(() {
                            _pendingDate = day;
                            if (day.month != _displayMonth.month ||
                                day.year != _displayMonth.year) {
                              _displayMonth = DateTime(day.year, day.month, 1);
                            }
                          }),
                  child: Container(
                    decoration: BoxDecoration(
                      borderRadius: BorderRadius.circular(12),
                      border: border,
                    ),
                    child: Column(
                      mainAxisAlignment: MainAxisAlignment.center,
                      children: [
                        Text(
                          '${day.day}',
                          style: TextStyle(
                            fontSize: 13,
                            fontWeight: isTodayCell || isPicked
                                ? FontWeight.w800
                                : FontWeight.w600,
                            color: fg,
                          ),
                        ),
                        if (count > 0 && !disabled)
                          Container(
                            margin: const EdgeInsets.only(top: 2),
                            width: 4,
                            height: 4,
                            decoration: BoxDecoration(
                              color: isTodayCell
                                  ? Colors.white.withValues(alpha: .9)
                                  : palette.coral,
                              shape: BoxShape.circle,
                            ),
                          ),
                      ],
                    ),
                  ),
                ),
              );
            },
          ),
          const SizedBox(height: 10),
          Container(
            width: double.infinity,
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
            decoration: BoxDecoration(
              color: palette.bgDeep,
              borderRadius: BorderRadius.circular(12),
            ),
            child: Text(
              pendingIsToday
                  ? '今天有 $todayCount 条记录。点击「查看」回到今天，或先选择其他日期。'
                  : '已选中 ${formatMonthDay(_pendingDate)} · 周${weekNames[_pendingDate.weekday % 7]}，共 $pickedCount 条记录。${pickedCount > 0 ? '点击「查看」切换。' : '点击「查看」后可补录这一天的数据。'}',
              style: TextStyle(
                fontSize: 11.5,
                color: palette.muted,
                height: 1.5,
              ),
            ),
          ),
        ],
      ),
    );
  }
}
