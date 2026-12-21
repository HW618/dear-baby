import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:image_picker/image_picker.dart';
import 'package:uuid/uuid.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/navigation/home_nav.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/cdn_image.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/utils/units.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/features/care/growth_chart.dart';
import 'package:dear_baby/features/care/growth_curve_page.dart';
import 'package:dear_baby/features/care/growth_sheet.dart';
import 'package:dear_baby/features/growth/album_view.dart';
import 'package:dear_baby/features/growth/video_playback_guard.dart';

String _diaryDateLabel(DateTime value) {
  final weekday = weekdayLabels[(value.weekday - 1).clamp(0, 6)];
  return '${value.month}月${value.day}日 $weekday ${formatClock(value)}';
}

String _diaryMediaSummary(List<DiaryPhoto> photos) {
  final videos = photos.where((p) => p.isVideo).length;
  final images = photos.length - videos;
  final parts = <String>[
    if (images > 0) '$images 图',
    if (videos > 0) '$videos 视频',
  ];
  return parts.isEmpty ? '文字记录' : parts.join(' · ');
}

class GrowthCenterPage extends StatefulWidget {
  const GrowthCenterPage({super.key});

  @override
  State<GrowthCenterPage> createState() => _GrowthCenterPageState();
}

class _GrowthCenterPageState extends State<GrowthCenterPage> {
  int _segment = 0;
  bool _refreshing = false;
  bool _radialOpen = false;
  final _albumKey = GlobalKey<AlbumSegmentState>();
  final _milestoneKey = GlobalKey<MilestoneSegmentState>();
  final _fabKey = GlobalKey();

  @override
  void initState() {
    super.initState();
    if (growthCenterSegmentRequest.value >= 0) {
      _segment = growthCenterSegmentRequest.value.clamp(0, 2);
      growthCenterSegmentRequest.value = -1;
    }
    growthCenterSegmentRequest.addListener(_onSegmentRequest);
  }

  @override
  void dispose() {
    growthCenterSegmentRequest.removeListener(_onSegmentRequest);
    super.dispose();
  }

  void _onSegmentRequest() {
    final requested = growthCenterSegmentRequest.value;
    if (requested < 0) return;
    growthCenterSegmentRequest.value = -1;
    if (!mounted) return;
    _selectSegment(requested.clamp(0, 2));
  }

  void _selectSegment(int index) {
    if (_segment == index) return;
    setState(() => _segment = index);
  }

  Future<void> _syncFromServer(AppStore store) async {
    if (_refreshing) return;
    setState(() => _refreshing = true);
    try {
      await store.refreshGrowthCenter();
      if (mounted) showToast(context, '已与服务器同步');
    } on ApiException catch (e) {
      if (mounted) showToast(context, e.message);
    } catch (_) {
      if (mounted) showToast(context, '同步失败，请检查网络后重试');
    } finally {
      if (mounted) setState(() => _refreshing = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final store = StoreProvider.of(context);
    final palette = AppPalette.of(context);
    return Scaffold(
      backgroundColor: palette.bg,
      floatingActionButton: store.canRecord && !_radialOpen
          ? FloatingActionButton(
              key: _fabKey,
              backgroundColor: palette.coral,
              foregroundColor: palette.onCoral,
              elevation: 8,
              shape: const CircleBorder(),
              onPressed: _onAdd,
              child: const Icon(Icons.add_rounded, size: 26),
            )
          : null,
      body: SafeArea(
        child: Column(
          children: [
            _header(context, store, palette),
            _segmentBar(palette),
            _cacheNote(store, palette),
            Expanded(
              child: IndexedStack(
                index: _segment,
                children: [
                  MilestoneSegment(
                    key: _milestoneKey,
                    canEdit: store.canRecord,
                  ),
                  const GrowthCenterMeasureSegment(),
                  AlbumSegment(
                    key: _albumKey,
                    canEdit: store.canRecord,
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }

  void _onAdd() {
    switch (_segment) {
      case 0:
        _milestoneKey.currentState?.openCreate();
        break;
      case 1:
        showAppSheet(context, const GrowthSheet(fromCurvePage: true));
        break;
      case 2:
        _openAlbumAddMenu();
        break;
    }
  }

  Future<void> _openAlbumAddMenu() async {
    final fabBox = _fabKey.currentContext?.findRenderObject() as RenderBox?;
    final overlayBox =
        Overlay.of(context).context.findRenderObject() as RenderBox?;
    if (fabBox == null || overlayBox == null) return;
    final fabCenter = fabBox.localToGlobal(
      fabBox.size.center(Offset.zero),
      ancestor: overlayBox,
    );
    final palette = AppPalette.of(context);
    setState(() => _radialOpen = true);
    final choice = await showGeneralDialog<String>(
      context: context,
      barrierDismissible: true,
      barrierLabel: '关闭',
      barrierColor: const Color(0x332A1C14),
      transitionDuration: const Duration(milliseconds: 240),
      pageBuilder: (dialogCtx, _, __) => const SizedBox.shrink(),
      transitionBuilder: (dialogCtx, anim, _, __) {
        return _RadialAlbumMenu(
          animation: anim,
          fabCenter: fabCenter,
          palette: palette,
        );
      },
    );
    if (mounted) setState(() => _radialOpen = false);
    if (choice == null || !mounted) return;
    await _albumKey.currentState?.pickLocal(source: choice);
  }

  Widget _header(BuildContext context, AppStore store, AppPalette palette) {
    final syncing = _refreshing || store.syncing;
    return Padding(
      padding: const EdgeInsets.fromLTRB(18, 10, 14, 2),
      child: Row(
        children: [
          BabyAvatar(
            size: 44,
            avatarPath: store.resolvedBabyAvatarPath,
            showRing: false,
          ),
          const SizedBox(width: 10),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  store.baby.name,
                  style: TextStyle(
                    fontSize: 19,
                    fontWeight: FontWeight.w800,
                    color: palette.ink,
                  ),
                ),
                Text(
                  '${formatAge(store.baby.birthday)} · ${store.baby.sex}',
                  style: TextStyle(fontSize: 11.5, color: palette.muted),
                ),
              ],
            ),
          ),
          _RefreshButton(
            syncing: syncing,
            onTap: syncing ? null : () => _syncFromServer(store),
          ),
        ],
      ),
    );
  }

  Widget _segmentBar(AppPalette palette) {
    const labels = ['里程碑', '测量曲线', '相册'];
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 9, 16, 0),
      child: Container(
        padding: const EdgeInsets.all(4),
        decoration: BoxDecoration(
          color: palette.bgDeep,
          borderRadius: BorderRadius.circular(16),
        ),
        child: Row(
          children: [
            for (var i = 0; i < labels.length; i++)
              Expanded(
                child: GestureDetector(
                  behavior: HitTestBehavior.opaque,
                  onTap: () => _selectSegment(i),
                  child: AnimatedContainer(
                    duration: const Duration(milliseconds: 160),
                    constraints: const BoxConstraints(minHeight: 48),
                    alignment: Alignment.center,
                    decoration: BoxDecoration(
                      color: _segment == i
                          ? palette.card
                          : palette.card.withValues(alpha: 0),
                      borderRadius: BorderRadius.circular(12),
                      boxShadow: _segment == i
                          ? [
                              BoxShadow(
                                color: palette.shadow,
                                blurRadius: 10,
                                offset: const Offset(0, 2),
                              ),
                            ]
                          : null,
                    ),
                    child: Text(
                      labels[i],
                      textAlign: TextAlign.center,
                      style: TextStyle(
                        fontSize: 12,
                        fontWeight: FontWeight.w700,
                        color: _segment == i ? palette.ink : palette.muted,
                      ),
                    ),
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }

  Widget _cacheNote(AppStore store, AppPalette palette) {
    final at = store.growthCenterSyncedAt;
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 5, 18, 0),
      child: Align(
        alignment: Alignment.centerRight,
        child: at == null
            ? const SizedBox(height: 16)
            : Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Icon(Icons.check_rounded, size: 11, color: palette.muted2),
                  const SizedBox(width: 3),
                  Text(
                    '已缓存 · 更新于 ${formatClock(at)}',
                    style: TextStyle(
                      fontSize: 9.5,
                      fontWeight: FontWeight.w600,
                      color: palette.muted2,
                    ),
                  ),
                ],
              ),
      ),
    );
  }
}

class _RefreshButton extends StatefulWidget {
  const _RefreshButton({required this.syncing, this.onTap});

  final bool syncing;
  final VoidCallback? onTap;

  @override
  State<_RefreshButton> createState() => _RefreshButtonState();
}

class _RefreshButtonState extends State<_RefreshButton>
    with SingleTickerProviderStateMixin {
  late final AnimationController _controller = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 900),
  );

  @override
  void initState() {
    super.initState();
    if (widget.syncing) _controller.repeat();
  }

  @override
  void didUpdateWidget(covariant _RefreshButton oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.syncing && !_controller.isAnimating) {
      _controller.repeat();
    } else if (!widget.syncing && _controller.isAnimating) {
      _controller.stop();
      _controller.value = 0;
    }
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return IconButton(
      onPressed: widget.onTap,
      tooltip: '刷新',
      style: IconButton.styleFrom(
        foregroundColor: palette.ink,
        minimumSize: const Size(44, 44),
      ),
      icon: RotationTransition(
        turns: _controller,
        child: const Icon(Icons.refresh_rounded, size: 24),
      ),
    );
  }
}

class MilestoneSegment extends StatefulWidget {
  const MilestoneSegment({super.key, required this.canEdit});

  final bool canEdit;

  @override
  State<MilestoneSegment> createState() => MilestoneSegmentState();
}

class MilestoneSegmentState extends State<MilestoneSegment> {
  String _filter = 'all';
  bool _loading = false;
  String? _error;

  Future<void> load() async {
    if (!mounted) return;
    final store = StoreProvider.read(context);
    setState(() {
      _loading = !store.hasDiaryCache;
      _error = null;
    });
    try {
      await store.refreshGrowthCenter();
      if (!mounted) return;
      setState(() => _loading = false);
    } on ApiException catch (e) {
      if (mounted) {
        setState(() {
          _error = store.hasDiaryCache ? null : e.message;
          _loading = false;
        });
      }
    } catch (_) {
      if (mounted) {
        setState(() {
          _error = store.hasDiaryCache ? null : '日记加载失败，请稍后重试';
          _loading = false;
        });
      }
    }
  }

  Future<void> openCreate() async {
    final store = StoreProvider.read(context);
    await store.ensureMilestoneCatalogLoaded();
    if (!mounted) return;
    await showModalBottomSheet<bool>(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      backgroundColor: Colors.transparent,
      builder: (_) => DiaryEditorSheet(
        milestones: StoreProvider.read(context).milestoneCatalog,
      ),
    );
  }

  Future<void> _openEdit(DiaryEntry entry) async {
    final store = StoreProvider.read(context);
    await store.ensureMilestoneCatalogLoaded();
    if (!mounted) return;
    await showModalBottomSheet<bool>(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      backgroundColor: Colors.transparent,
      builder: (_) => DiaryEditorSheet(
        milestones: StoreProvider.read(context).milestoneCatalog,
        existing: entry,
      ),
    );
  }

  Future<void> _manage(DiaryEntry entry) async {
    if (!widget.canEdit) return;
    final palette = AppPalette.of(context);
    final action = await showModalBottomSheet<String>(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      backgroundColor: Colors.transparent,
      builder: (ctx) => Container(
        decoration: BoxDecoration(
          color: palette.bg,
          borderRadius: const BorderRadius.vertical(top: Radius.circular(28)),
        ),
        child: SafeArea(
          top: false,
          child: Padding(
            padding: const EdgeInsets.fromLTRB(16, 10, 16, 12),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Center(
                  child: Container(
                    width: 42,
                    height: 5,
                    decoration: BoxDecoration(
                      color: palette.lineStrong,
                      borderRadius: BorderRadius.circular(99),
                    ),
                  ),
                ),
                const SizedBox(height: 10),
                Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            entry.isMilestone ? '管理里程碑' : '管理寄语',
                            style: TextStyle(
                              fontSize: 21,
                              fontWeight: FontWeight.w700,
                              color: palette.ink,
                            ),
                          ),
                          const SizedBox(height: 2),
                          Text(
                            entry.title,
                            style:
                                TextStyle(fontSize: 12.5, color: palette.muted),
                          ),
                        ],
                      ),
                    ),
                    IconButton(
                      onPressed: () => Navigator.pop(ctx),
                      style: IconButton.styleFrom(
                        backgroundColor: palette.coralSoft,
                        foregroundColor: palette.coralInk,
                        minimumSize: const Size(44, 44),
                      ),
                      icon: const Icon(Icons.close_rounded, size: 22),
                    ),
                  ],
                ),
                const SizedBox(height: 10),
                _ManageRow(
                  icon: Icons.edit_outlined,
                  title: '编辑',
                  subtitle: '修改标题、日期与内容',
                  onTap: () => Navigator.pop(ctx, 'edit'),
                ),
                const SizedBox(height: 8),
                _ManageRow(
                  icon: Icons.close_rounded,
                  title: '删除',
                  subtitle: '删除后不可恢复',
                  danger: true,
                  onTap: () => Navigator.pop(ctx, 'delete'),
                ),
                const SizedBox(height: 10),
                Text(
                  '长按卡片可以再次打开这个管理面板；单击仍然直接编辑。',
                  style: TextStyle(fontSize: 11, color: palette.muted),
                ),
              ],
            ),
          ),
        ),
      ),
    );
    if (!mounted || action == null) return;
    if (action == 'edit') {
      await _openEdit(entry);
      return;
    }
    await _deleteEntry(entry);
  }

  Future<void> _deleteEntry(DiaryEntry entry) async {
    final confirmed = await showConfirmDialog(
      context,
      title: '删除这条成长记录？',
      message: '删除后无法恢复。',
      confirmText: '删除',
      danger: true,
    );
    if (!confirmed || !mounted) return;
    var deletePhotos = false;
    if (entry.albumRefs.isNotEmpty) {
      final choice = await showDialog<String>(
        context: context,
        builder: (ctx) {
          final palette = AppPalette.of(ctx);
          return AlertDialog(
            backgroundColor: palette.card,
            shape:
                RoundedRectangleBorder(borderRadius: BorderRadius.circular(24)),
            title: Text(
              '关联的相册照片怎么处理？',
              style: TextStyle(
                fontSize: 18,
                fontWeight: FontWeight.w700,
                color: palette.ink,
              ),
            ),
            content: Text(
              '这条记录关联了 ${entry.albumRefs.length} 张相册照片。可以保留照片，只删除文字记录。',
              style: TextStyle(fontSize: 14, color: palette.muted, height: 1.6),
            ),
            actionsPadding: const EdgeInsets.fromLTRB(16, 0, 16, 14),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(ctx, 'cancel'),
                child: const Text('取消'),
              ),
              TextButton(
                onPressed: () => Navigator.pop(ctx, 'keep'),
                child: const Text('保留照片'),
              ),
              FilledButton(
                onPressed: () => Navigator.pop(ctx, 'delete'),
                style: FilledButton.styleFrom(backgroundColor: palette.danger),
                child: const Text('同时删除照片'),
              ),
            ],
          );
        },
      );
      if (!mounted || choice == null || choice == 'cancel') return;
      if (choice == 'delete') {
        deletePhotos = true;
        final store = StoreProvider.read(context);
        try {
          await store.api.batchDeleteAlbumItems(
            store.baby.id,
            entry.albumRefs,
          );
          store.removeAlbumItemsFromCache(entry.albumRefs);
        } on ApiException catch (e) {
          if (mounted) showToast(context, e.message);
        }
      }
    }
    if (!mounted) return;
    try {
      final store = StoreProvider.read(context);
      await store.api.deleteDiaryEntry(store.baby.id, entry.id);
      store.removeDiaryEntryFromCache(entry.id);
      if (mounted) {
        showToast(
          context,
          deletePhotos ? '成长记录与关联照片已删除' : '成长记录已删除',
        );
      }
    } on ApiException catch (e) {
      if (mounted) showToast(context, e.message);
    }
  }

  List<DiaryEntry> _visible(List<DiaryEntry> entries) {
    switch (_filter) {
      case 'milestone':
        return entries.where((e) => e.isMilestone).toList();
      case 'wish':
        return entries.where((e) => !e.isMilestone).toList();
      default:
        return entries;
    }
  }

  @override
  Widget build(BuildContext context) {
    final store = StoreProvider.of(context);
    final palette = AppPalette.of(context);
    final entries = _visible(store.diaryEntries);
    if (_loading && entries.isEmpty) {
      return const _DiarySkeleton();
    }
    if (_error != null && entries.isEmpty) {
      return ListView(
        padding: const EdgeInsets.fromLTRB(16, 14, 16, 24),
        children: [
          _GcState(
            icon: Icons.wifi_off_rounded,
            title: '网络不太稳定',
            body: '里程碑日记没能加载出来，检查网络后再试一次。',
            actionLabel: '重新加载',
            onAction: load,
          ),
        ],
      );
    }
    return RefreshIndicator(
      onRefresh: load,
      color: palette.coral,
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 90),
        children: [
          Row(
            children: [
              for (final item in const [
                ('all', '全部'),
                ('milestone', '里程碑'),
                ('wish', '家人寄语'),
              ])
                Padding(
                  padding: const EdgeInsets.only(right: 5),
                  child: TagPill(
                    label: item.$2,
                    dense: true,
                    softActive: true,
                    isActive: _filter == item.$1,
                    onTap: () => setState(() => _filter = item.$1),
                  ),
                ),
              const Spacer(),
              if (widget.canEdit)
                Text(
                  '长按卡片可编辑或删除',
                  style: TextStyle(fontSize: 9.5, color: palette.muted),
                ),
            ],
          ),
          const SizedBox(height: 10),
          if (entries.isEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 6),
              child: _GcState(
                icon: Icons.favorite_border_rounded,
                title: _filter == 'all' ? '还没有成长日记' : '这个筛选下还没有内容',
                body: _filter == 'wish'
                    ? '还没有家人寄语，选中「全部」看看里程碑。'
                    : (_filter == 'milestone'
                        ? '还没有记录里程碑，选中「全部」看看家人的寄语。'
                        : '记下第一个里程碑，或者给未来的宝宝留一句寄语。'),
                actionLabel: widget.canEdit
                    ? (_filter == 'milestone' ? '写第一条日记' : '写第一条日记')
                    : null,
                onAction: widget.canEdit ? openCreate : null,
              ),
            )
          else
            for (final group in _groupByMonth(entries)) ...[
              Padding(
                padding: const EdgeInsets.fromLTRB(2, 8, 2, 7),
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.baseline,
                  textBaseline: TextBaseline.alphabetic,
                  children: [
                    Text(
                      group.$1,
                      style: TextStyle(
                        fontSize: 13,
                        fontWeight: FontWeight.w800,
                        color: palette.ink,
                      ),
                    ),
                    const SizedBox(width: 7),
                    Text(
                      '${group.$2.length} 条',
                      style: TextStyle(fontSize: 10, color: palette.muted),
                    ),
                  ],
                ),
              ),
              _Timeline(
                entries: group.$2,
                palette: palette,
                canEdit: widget.canEdit,
                stageOf: (entry) => _stageLabel(store, entry),
                onTap: _openEdit,
                onLongPress: _manage,
              ),
            ],
        ],
      ),
    );
  }

  String _stageLabel(AppStore store, DiaryEntry entry) {
    if (!entry.isMilestone) return '';
    final code = entry.catalogCode;
    if (code != null) {
      for (final m in store.milestoneCatalog) {
        if (m.code == code && m.stageLabel.trim().isNotEmpty) {
          return m.stageLabel;
        }
      }
    }
    return '成长';
  }

  List<(String, List<DiaryEntry>)> _groupByMonth(List<DiaryEntry> entries) {
    final groups = <String, List<DiaryEntry>>{};
    final order = <String>[];
    for (final entry in entries) {
      final key = '${entry.entryDate.year}年${entry.entryDate.month}月';
      if (!groups.containsKey(key)) order.add(key);
      groups.putIfAbsent(key, () => []).add(entry);
    }
    return [for (final key in order) (key, groups[key]!)];
  }
}

class _Timeline extends StatelessWidget {
  const _Timeline({
    required this.entries,
    required this.palette,
    required this.canEdit,
    required this.stageOf,
    required this.onTap,
    required this.onLongPress,
  });

  final List<DiaryEntry> entries;
  final AppPalette palette;
  final bool canEdit;
  final String Function(DiaryEntry) stageOf;
  final void Function(DiaryEntry) onTap;
  final void Function(DiaryEntry) onLongPress;

  @override
  Widget build(BuildContext context) {
    return Stack(
      children: [
        Positioned(
          left: 4,
          top: 8,
          bottom: 10,
          child: Container(
            width: 2,
            decoration: BoxDecoration(
              color: palette.lineStrong,
              borderRadius: BorderRadius.circular(2),
            ),
          ),
        ),
        Column(
          children: [
            for (final entry in entries)
              Padding(
                padding: const EdgeInsets.only(bottom: 9),
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    SizedBox(
                      width: 17,
                      child: Padding(
                        padding: const EdgeInsets.only(top: 18),
                        child: Align(
                          alignment: Alignment.topLeft,
                          child: Container(
                            width: 8,
                            height: 8,
                            decoration: BoxDecoration(
                              shape: BoxShape.circle,
                              color: entry.isMilestone
                                  ? palette.coral
                                  : palette.blue,
                              border: Border.all(color: palette.bg, width: 3),
                            ),
                          ),
                        ),
                      ),
                    ),
                    Expanded(
                      child: _DiaryCard(
                        entry: entry,
                        palette: palette,
                        stage: stageOf(entry),
                        canEdit: canEdit,
                        onTap: () => onTap(entry),
                        onLongPress: () => onLongPress(entry),
                      ),
                    ),
                  ],
                ),
              ),
          ],
        ),
      ],
    );
  }
}

class _DiaryCard extends StatelessWidget {
  const _DiaryCard({
    required this.entry,
    required this.palette,
    required this.stage,
    required this.canEdit,
    required this.onTap,
    required this.onLongPress,
  });

  final DiaryEntry entry;
  final AppPalette palette;
  final String stage;
  final bool canEdit;
  final VoidCallback onTap;
  final VoidCallback onLongPress;

  @override
  Widget build(BuildContext context) {
    final photos = entry.photos.take(4).toList();
    final content = (entry.content ?? '').trim();
    final card = Container(
      width: double.infinity,
      padding: const EdgeInsets.all(13),
      decoration: BoxDecoration(
        color: palette.card,
        borderRadius: BorderRadius.circular(20),
        border: Border.all(color: palette.line),
        boxShadow: [
          BoxShadow(
            color: palette.shadow,
            blurRadius: 12,
            offset: const Offset(0, 3),
          ),
        ],
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Wrap(
            spacing: 6,
            runSpacing: 4,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              Text(
                _diaryDateLabel(entry.entryDate),
                style: TextStyle(fontSize: 10, color: palette.muted),
              ),
              _Badge(
                text: entry.isMilestone ? '里程碑' : '家人寄语',
                background:
                    entry.isMilestone ? palette.coralSoft : palette.blueSoft,
                foreground:
                    entry.isMilestone ? palette.coralInk : palette.blueInk,
              ),
              if (entry.isMilestone)
                _Badge(
                  text: '已完成',
                  background: palette.sageSoft,
                  foreground: palette.sageInk,
                ),
            ],
          ),
          const SizedBox(height: 3),
          Text(
            entry.title,
            style: TextStyle(
              fontSize: 14,
              fontWeight: FontWeight.w800,
              height: 1.42,
              color: palette.ink,
            ),
          ),
          if (content.isNotEmpty) ...[
            const SizedBox(height: 3),
            Text(
              content,
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                fontSize: 11.5,
                height: 1.55,
                color: palette.muted,
              ),
            ),
          ],
          if (photos.isNotEmpty) ...[
            const SizedBox(height: 8),
            Row(
              children: [
                for (final photo in photos)
                  Padding(
                    padding: const EdgeInsets.only(right: 5),
                    child: GestureDetector(
                      onTap: photo.isVideo
                          ? () => _playDiaryVideo(context, photo, entry)
                          : () => _showOriginalPhoto(context, photo, entry),
                      child: ClipRRect(
                        borderRadius: BorderRadius.circular(12),
                        child: photo.isVideo
                            ? (photo.hasThumb
                                ? SizedBox(
                                    width: 54,
                                    height: 54,
                                    child: Stack(
                                      fit: StackFit.expand,
                                      children: [
                                        ManagedCachedImage(
                                          url: photo.thumbUrl!,
                                          babyId: entry.babyId,
                                          partition:
                                              AppStore.cachePartitionThumb,
                                          logicalWidth: 54,
                                          maxWidth: 320,
                                          fit: BoxFit.cover,
                                          cacheWidth: (54 *
                                                  MediaQuery.devicePixelRatioOf(
                                                      context))
                                              .round(),
                                          errorBuilder: (_, __, ___) =>
                                              const _DiaryVideoTile(size: 54),
                                        ),
                                        const Center(
                                          child: Icon(
                                            Icons.play_circle_fill_rounded,
                                            color: Color(0xE6FFFFFF),
                                            size: 20,
                                          ),
                                        ),
                                      ],
                                    ),
                                  )
                                : const _DiaryVideoTile(size: 54))
                            : ManagedCachedImage(
                                url: photo.previewUrl,
                                babyId: entry.babyId,
                                partition: photo.hasThumb
                                    ? AppStore.cachePartitionThumb
                                    : AppStore.cachePartitionOriginal,
                                logicalWidth: 54,
                                maxWidth: 320,
                                width: 54,
                                height: 54,
                                fit: BoxFit.cover,
                                cacheWidth: (54 *
                                        MediaQuery.devicePixelRatioOf(context))
                                    .round(),
                                errorBuilder: (_, __, ___) => Container(
                                  width: 54,
                                  height: 54,
                                  color: palette.bgDeep,
                                  child: Icon(Icons.image_outlined,
                                      size: 18, color: palette.muted),
                                ),
                              ),
                      ),
                    ),
                  ),
              ],
            ),
          ],
          const SizedBox(height: 9),
          Row(
            children: [
              Expanded(
                child: Text(
                  [
                    if (entry.isMilestone && stage.isNotEmpty) stage,
                    '${entry.creatorName}记录',
                  ].join(' · '),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(fontSize: 10, color: palette.muted),
                ),
              ),
              Text(
                _diaryMediaSummary(entry.photos),
                style: TextStyle(fontSize: 10, color: palette.muted),
              ),
            ],
          ),
        ],
      ),
    );
    return GestureDetector(
      behavior: HitTestBehavior.opaque,
      onTap: canEdit ? onTap : null,
      onLongPress: canEdit ? onLongPress : null,
      child: card,
    );
  }
}

Future<void> _playDiaryVideo(
  BuildContext context,
  DiaryPhoto photo,
  DiaryEntry entry,
) {
  final fresh =
      StoreProvider.read(context).diaryPhotoByObjectId(photo.storageObjectId) ??
          photo;
  return openGuardedVideoPlayback(
    context,
    url: fresh.url,
    sizeBytes: fresh.sizeBytes ?? 0,
    title: entry.title,
  );
}

void _showOriginalPhoto(
  BuildContext context,
  DiaryPhoto photo,
  DiaryEntry entry,
) {
  showDialog<void>(
    context: context,
    builder: (_) => _DiaryPhotoDialog(photo: photo, entry: entry),
  );
}

/// Thumbnail-first photo dialog (V1.4 §6.1/§6.2): shows the server
/// thumbnail immediately and loads the original only after a tap.
class _DiaryPhotoDialog extends StatefulWidget {
  const _DiaryPhotoDialog({required this.photo, required this.entry});

  final DiaryPhoto photo;
  final DiaryEntry entry;

  @override
  State<_DiaryPhotoDialog> createState() => _DiaryPhotoDialogState();
}

class _DiaryPhotoDialogState extends State<_DiaryPhotoDialog> {
  bool _showOriginal = false;
  bool _urlRefreshAttempted = false;

  /// V1.4 §6.2: re-sign an expired original URL once, then rebuild.
  Future<void> _refreshExpiredUrl() async {
    if (_urlRefreshAttempted) return;
    _urlRefreshAttempted = true;
    final refreshed =
        await StoreProvider.read(context).forceRefreshMediaURLs();
    if (mounted && refreshed) setState(() {});
  }

  @override
  Widget build(BuildContext context) {
    final photo = StoreProvider.read(context)
            .diaryPhotoByObjectId(widget.photo.storageObjectId) ??
        widget.photo;
    final showOriginal = _showOriginal || !photo.hasThumb;
    return Dialog(
      backgroundColor: Colors.black,
      insetPadding: const EdgeInsets.all(10),
      child: GestureDetector(
        onTap: () {
          if (!showOriginal) setState(() => _showOriginal = true);
        },
        child: InteractiveViewer(
          child: ManagedCachedImage(
            url: showOriginal ? photo.url : photo.thumbUrl!,
            babyId: widget.entry.babyId,
            partition: showOriginal
                ? AppStore.cachePartitionOriginal
                : AppStore.cachePartitionThumb,
            logicalWidth: MediaQuery.sizeOf(context).width,
            maxWidth: showOriginal ? 2048 : 960,
            fit: BoxFit.contain,
            onDownloadFailed: showOriginal ? _refreshExpiredUrl : null,
            errorBuilder: (_, __, ___) => const Icon(
              Icons.broken_image_outlined,
              color: Colors.white54,
              size: 44,
            ),
          ),
        ),
      ),
    );
  }
}

class _Badge extends StatelessWidget {
  const _Badge({
    required this.text,
    required this.background,
    required this.foreground,
  });

  final String text;
  final Color background;
  final Color foreground;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
      decoration: BoxDecoration(
        color: background,
        borderRadius: BorderRadius.circular(99),
      ),
      child: Text(
        text,
        style: TextStyle(
          fontSize: 9.5,
          fontWeight: FontWeight.w700,
          color: foreground,
        ),
      ),
    );
  }
}

class _DiaryVideoTile extends StatelessWidget {
  const _DiaryVideoTile({required this.size});

  final double size;

  @override
  Widget build(BuildContext context) {
    return Container(
      width: size,
      height: size,
      color: const Color(0xFF2B1A12),
      alignment: Alignment.center,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(Icons.play_circle_fill_rounded,
              color: Colors.white, size: size * 0.34),
          const SizedBox(height: 2),
          Text(
            '视频',
            style: TextStyle(
              fontSize: size * 0.14,
              fontWeight: FontWeight.w700,
              color: Colors.white,
            ),
          ),
        ],
      ),
    );
  }
}

class _ManageRow extends StatelessWidget {
  const _ManageRow({
    required this.icon,
    required this.title,
    required this.subtitle,
    required this.onTap,
    this.danger = false,
  });

  final IconData icon;
  final String title;
  final String subtitle;
  final VoidCallback onTap;
  final bool danger;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return Material(
      color: palette.card,
      borderRadius: BorderRadius.circular(16),
      child: InkWell(
        borderRadius: BorderRadius.circular(16),
        onTap: onTap,
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 12),
          child: Row(
            children: [
              Container(
                width: 40,
                height: 40,
                decoration: BoxDecoration(
                  color: danger ? palette.dangerSoft : palette.coralSoft,
                  shape: BoxShape.circle,
                ),
                child: Icon(
                  icon,
                  size: 20,
                  color: danger ? palette.danger : palette.coralInk,
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      title,
                      style: TextStyle(
                        fontSize: 14,
                        fontWeight: FontWeight.w800,
                        color: danger ? palette.danger : palette.ink,
                      ),
                    ),
                    Text(
                      subtitle,
                      style: TextStyle(fontSize: 11, color: palette.muted),
                    ),
                  ],
                ),
              ),
              Icon(Icons.chevron_right_rounded,
                  size: 20, color: palette.muted2),
            ],
          ),
        ),
      ),
    );
  }
}

class DiaryEditorSheet extends StatefulWidget {
  const DiaryEditorSheet({
    super.key,
    required this.milestones,
    this.existing,
  });

  final List<MilestoneItem> milestones;
  final DiaryEntry? existing;

  @override
  State<DiaryEditorSheet> createState() => _DiaryEditorSheetState();
}

class _DiaryEditorSheetState extends State<DiaryEditorSheet> {
  late final TextEditingController _title;
  late final TextEditingController _content;
  late final TextEditingController _customMilestone;
  late DateTime _date;
  late DiaryEntryType _type;
  String? _code;
  late List<MediaAttachment> _photos;
  bool _showAll = false;
  bool _busy = false;

  @override
  void initState() {
    super.initState();
    final existing = widget.existing;
    _type = existing?.entryType ?? DiaryEntryType.milestone;
    _date = existing?.entryDate ?? DateTime.now();
    _title = TextEditingController(text: existing?.title ?? '');
    _content = TextEditingController(text: existing?.content ?? '');
    _customMilestone = TextEditingController();
    _code = existing?.catalogCode;
    _photos = (existing?.photos ?? const [])
        .map((p) => MediaAttachment(
              storageObjectId: p.storageObjectId,
              contentType: p.contentType,
              sizeBytes: p.sizeBytes,
              url: p.url,
              mediaType: p.mediaType,
            ))
        .toList();
  }

  @override
  void dispose() {
    _title.dispose();
    _content.dispose();
    _customMilestone.dispose();
    super.dispose();
  }

  int get _imageCount => _photos.where((p) => !p.isVideo).length;
  int get _videoCount => _photos.where((p) => p.isVideo).length;
  bool get _imageFull => _imageCount >= 3;
  bool get _videoFull => _videoCount >= 1;
  bool get _mediaFull => _photos.length >= 4;

  String _guessImageContentType(String name) {
    final lower = name.toLowerCase();
    if (lower.endsWith('.png')) return 'image/png';
    if (lower.endsWith('.webp')) return 'image/webp';
    return 'image/jpeg';
  }

  /// Keeps the pick on the device. The upload starts only when the user taps
  /// 保存.
  Future<MediaAttachment?> _localMedia(XFile file, String contentType) async {
    final isVideo = contentType.startsWith('video/');
    if (await file.length() > 50 * 1024 * 1024) {
      if (mounted) {
        showToast(context, isVideo ? '视频超过 50MB，请换一个' : '文件超过 50MB，请换一个');
      }
      return null;
    }
    final bytes = await file.readAsBytes();
    if (bytes.isEmpty) return null;
    return MediaAttachment(
      storageObjectId: '',
      contentType: contentType,
      sizeBytes: bytes.length,
      localBytes: isVideo ? null : bytes,
      localPath: file.path,
      mediaType: isVideo ? 'video' : 'image',
    );
  }

  Future<void> _pickCamera() async {
    if (_imageFull || _mediaFull) return;
    try {
      final file = await ImagePicker().pickImage(source: ImageSource.camera);
      if (file == null) return;
      final att = await _localMedia(
        file,
        file.mimeType ?? _guessImageContentType(file.name),
      );
      if (att != null && mounted) setState(() => _photos = [..._photos, att]);
    } catch (_) {
      if (mounted) showToast(context, '无法打开相机，请检查系统权限');
    }
  }

  Future<void> _pickVideo() async {
    if (_videoFull || _mediaFull) return;
    try {
      final file = await ImagePicker().pickVideo(source: ImageSource.camera);
      if (file == null) return;
      final contentType = file.mimeType ??
          (file.name.toLowerCase().endsWith('.mov')
              ? 'video/quicktime'
              : 'video/mp4');
      final att = await _localMedia(file, contentType);
      if (att != null && mounted) setState(() => _photos = [..._photos, att]);
    } catch (_) {
      if (mounted) showToast(context, '无法打开相机，请检查系统权限');
    }
  }

  Future<void> _pickFromAlbum() async {
    final remaining = 3 - _imageCount;
    if (remaining <= 0 || _mediaFull) return;
    try {
      final files = await ImagePicker().pickMultiImage(limit: remaining);
      if (files.isEmpty || !mounted) return;
      final added = <MediaAttachment>[];
      for (final file in files.take(remaining)) {
        final att = await _localMedia(
          file,
          file.mimeType ?? _guessImageContentType(file.name),
        );
        if (att != null) added.add(att);
      }
      if (added.isNotEmpty && mounted) {
        setState(() => _photos = [..._photos, ...added]);
      }
    } catch (_) {
      if (mounted) showToast(context, '无法打开相册，请检查系统权限');
    }
  }

  Future<List<MediaAttachment>> _uploadPending(AppStore store) async {
    final result = <MediaAttachment>[];
    for (final photo in _photos) {
      if (photo.storageObjectId.isNotEmpty) {
        result.add(photo);
        continue;
      }
      final bytes =
          photo.localBytes ?? await XFile(photo.localPath ?? '').readAsBytes();
      if (bytes.isEmpty) {
        throw ApiException(
            statusCode: 0, code: 'EMPTY_MEDIA', message: '照片读取失败，请重试');
      }
      final objectId = await store.api.uploadDiaryPhoto(
        babyId: store.baby.id,
        bytes: bytes,
        contentType: photo.contentType ?? 'image/jpeg',
      );
      result.add(MediaAttachment(
        storageObjectId: objectId,
        contentType: photo.contentType,
        sizeBytes: bytes.length,
        mediaType: photo.mediaType,
      ));
    }
    return result;
  }

  Future<void> _save() async {
    final store = StoreProvider.of(context);
    final existing = widget.existing;
    String title = _title.text.trim();
    MilestoneItem? milestone;
    for (final m in widget.milestones) {
      if (m.code == _code) {
        milestone = m;
        break;
      }
    }
    final custom = _customMilestone.text.trim();
    if (_type == DiaryEntryType.milestone) {
      if (milestone == null && custom.isEmpty) {
        showToast(context, '请选择一个里程碑或填写自定义里程碑');
        return;
      }
      if (custom.length > 20) {
        showToast(context, '自定义里程碑最多 20 字');
        return;
      }
      if (title.isEmpty) title = milestone?.title ?? custom;
    } else {
      if (title.isEmpty) {
        showToast(context, '请填写标题');
        return;
      }
    }
    if (title.length > 40) {
      showToast(context, '标题最多 40 字');
      return;
    }
    if (_content.text.trim().length > 500) {
      showToast(context, '正文最多 500 字');
      return;
    }

    setState(() => _busy = true);
    try {
      final uploaded = await _uploadPending(store);
      final photoIds =
          uploaded.map((p) => p.storageObjectId).toList(growable: false);
      final DiaryEntry saved;
      if (existing == null) {
        saved = await store.api.createDiaryEntry(
          store.baby.id,
          id: const Uuid().v4(),
          entryType: _type,
          catalogCode: _type == DiaryEntryType.milestone ? _code : null,
          entryDate: _date,
          title: title,
          content: _content.text,
          photoObjectIds: photoIds,
        );
      } else {
        saved = await store.api.updateDiaryEntry(
          store.baby.id,
          DiaryEntry(
            id: existing.id,
            babyId: existing.babyId,
            creatorId: existing.creatorId,
            creatorName: existing.creatorName,
            entryType: _type,
            catalogCode: _code,
            entryDate: _date,
            title: title,
            content: _content.text,
            photos: existing.photos,
            albumRefs: existing.albumRefs,
            version: existing.version,
          ),
          photoObjectIds: photoIds,
        );
      }
      store.mergeDiaryEntries([saved]);
      if (!mounted) return;
      showToast(context, existing == null ? '成长记录已保存' : '成长记录已更新');
      Navigator.pop(context, true);
    } on ApiException catch (e) {
      if (mounted) showToast(context, e.message);
    } catch (_) {
      if (mounted) showToast(context, '保存失败，请重试');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _delete() async {
    final existing = widget.existing;
    if (existing == null) return;
    final confirmed = await showConfirmDialog(
      context,
      title: '删除这条成长记录？',
      message: existing.albumRefs.isNotEmpty
          ? '删除后无法恢复，之后会再询问关联照片的处理方式。'
          : '删除后无法恢复。',
      confirmText: '删除',
      danger: true,
    );
    if (!confirmed || !mounted) return;
    setState(() => _busy = true);
    try {
      final store = StoreProvider.read(context);
      await store.api.deleteDiaryEntry(store.baby.id, existing.id);
      store.removeDiaryEntryFromCache(existing.id);
      if (!mounted) return;
      showToast(context, '成长记录已删除');
      Navigator.pop(context, true);
    } on ApiException catch (e) {
      if (mounted) showToast(context, e.message);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final existing = widget.existing;
    final catalog = <MilestoneItem>[
      ...widget.milestones.where((m) =>
          !m.achieved ||
          (existing?.catalogCode != null && m.code == existing!.catalogCode)),
    ];
    final visible = _showAll ? catalog : catalog.take(5).toList();
    return Container(
      constraints:
          BoxConstraints(maxHeight: MediaQuery.sizeOf(context).height * .92),
      decoration: BoxDecoration(
        color: palette.bg,
        borderRadius: const BorderRadius.vertical(top: Radius.circular(28)),
      ),
      child: SafeArea(
        top: false,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 10, 8, 4),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          existing == null ? '新增成长日记' : '编辑成长日记',
                          style: TextStyle(
                            fontSize: 21,
                            fontWeight: FontWeight.w700,
                            color: palette.ink,
                          ),
                        ),
                        const SizedBox(height: 3),
                        Text(
                          '里程碑与家人寄语都会进入成长中心时间线',
                          style: TextStyle(
                            fontSize: 12.5,
                            height: 1.5,
                            color: palette.muted,
                          ),
                        ),
                      ],
                    ),
                  ),
                  IconButton(
                    onPressed: () => Navigator.pop(context, false),
                    style: IconButton.styleFrom(
                      backgroundColor: palette.coralSoft,
                      foregroundColor: palette.coralInk,
                      minimumSize: const Size(44, 44),
                    ),
                    icon: const Icon(Icons.close_rounded, size: 22),
                  ),
                ],
              ),
            ),
            Flexible(
              child: SingleChildScrollView(
                padding: EdgeInsets.fromLTRB(
                  16,
                  8,
                  16,
                  12 + MediaQuery.viewInsetsOf(context).bottom,
                ),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    if (existing == null) ...[
                      Container(
                        padding: const EdgeInsets.all(4),
                        decoration: BoxDecoration(
                          color: palette.bgDeep,
                          borderRadius: BorderRadius.circular(16),
                        ),
                        child: Row(
                          children: [
                            for (final type in const [
                              (DiaryEntryType.milestone, '里程碑'),
                              (DiaryEntryType.wish, '家人寄语'),
                            ])
                              Expanded(
                                child: GestureDetector(
                                  onTap: () => setState(() {
                                    _type = type.$1;
                                    _code = null;
                                    _customMilestone.clear();
                                  }),
                                  child: AnimatedContainer(
                                    duration: const Duration(milliseconds: 160),
                                    constraints:
                                        const BoxConstraints(minHeight: 48),
                                    alignment: Alignment.center,
                                    decoration: BoxDecoration(
                                      color: _type == type.$1
                                          ? palette.card
                                          : palette.card.withValues(alpha: 0),
                                      borderRadius: BorderRadius.circular(12),
                                      boxShadow: _type == type.$1
                                          ? [
                                              BoxShadow(
                                                color: palette.shadow,
                                                blurRadius: 8,
                                                offset: const Offset(0, 2),
                                              ),
                                            ]
                                          : null,
                                    ),
                                    child: Text(
                                      type.$2,
                                      style: TextStyle(
                                        fontSize: 12.5,
                                        fontWeight: FontWeight.w700,
                                        color: _type == type.$1
                                            ? palette.ink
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
                    ],
                    if (_type == DiaryEntryType.milestone) ...[
                      Text(
                        '选择里程碑',
                        style: TextStyle(
                          fontSize: 11.5,
                          fontWeight: FontWeight.w700,
                          color: palette.muted,
                        ),
                      ),
                      const SizedBox(height: 6),
                      Wrap(
                        spacing: 6,
                        runSpacing: 6,
                        children: [
                          for (final m in visible)
                            TagPill(
                              label: m.title,
                              dense: true,
                              softActive: true,
                              isActive: _code == m.code,
                              onTap: () => setState(() {
                                _code = m.code;
                                _customMilestone.clear();
                                if (_title.text.trim().isEmpty) {
                                  // Keep the title empty; the milestone title
                                  // is used as the saved title.
                                }
                              }),
                            ),
                        ],
                      ),
                      if (catalog.length > 5) ...[
                        const SizedBox(height: 8),
                        TextButton(
                          onPressed: () => setState(() => _showAll = !_showAll),
                          style: TextButton.styleFrom(
                            backgroundColor: palette.bgDeep,
                            foregroundColor: palette.coralInk,
                            minimumSize: const Size(0, 36),
                            padding: const EdgeInsets.symmetric(horizontal: 12),
                          ),
                          child: Text(
                            _showAll ? '收起' : '展开更多（${catalog.length - 5}）',
                            style: const TextStyle(
                                fontSize: 11, fontWeight: FontWeight.w700),
                          ),
                        ),
                      ],
                      const SizedBox(height: 8),
                      _EditorField(
                        label: '自定义里程碑（可选）',
                        child: TextField(
                          controller: _customMilestone,
                          maxLength: 20,
                          decoration: const InputDecoration(
                            hintText: '例如：第一次去海边',
                            counterText: '',
                          ),
                          onChanged: (_) => setState(() => _code = null),
                        ),
                      ),
                      const SizedBox(height: 10),
                    ],
                    _EditorField(
                      label: '标题',
                      child: TextField(
                        controller: _title,
                        maxLength: 40,
                        decoration: const InputDecoration(
                          hintText: '例如：第一次翻身',
                          counterText: '',
                        ),
                      ),
                    ),
                    const SizedBox(height: 10),
                    _EditorField(
                      label: '记录日期',
                      child: InkWell(
                        borderRadius: BorderRadius.circular(12),
                        onTap: _pickDate,
                        child: InputDecorator(
                          decoration: const InputDecoration(
                            suffixIcon:
                                Icon(Icons.calendar_today_outlined, size: 18),
                          ),
                          child: Text(
                            '${_date.year}/${twoDigits(_date.month)}/${twoDigits(_date.day)}',
                            style: TextStyle(fontSize: 14, color: palette.ink),
                          ),
                        ),
                      ),
                    ),
                    const SizedBox(height: 10),
                    _EditorField(
                      label: '记录内容',
                      child: TextField(
                        controller: _content,
                        maxLines: 5,
                        maxLength: 500,
                        decoration: const InputDecoration(
                          hintText: '当时发生了什么？谁在场？',
                          counterText: '',
                        ),
                      ),
                    ),
                    const SizedBox(height: 12),
                    Container(
                      padding: const EdgeInsets.all(12),
                      decoration: BoxDecoration(
                        color: palette.card,
                        borderRadius: BorderRadius.circular(18),
                        border: Border.all(color: palette.line),
                      ),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Row(
                            children: [
                              Text(
                                '照片附件',
                                style: TextStyle(
                                  fontSize: 12.5,
                                  fontWeight: FontWeight.w800,
                                  color: palette.ink,
                                ),
                              ),
                              const Spacer(),
                              Text(
                                '图片 $_imageCount/3 · 视频 $_videoCount/1',
                                style: TextStyle(
                                    fontSize: 10.5, color: palette.muted),
                              ),
                            ],
                          ),
                          const SizedBox(height: 8),
                          Wrap(
                            spacing: 8,
                            runSpacing: 8,
                            children: [
                              if (!_imageFull && !_mediaFull)
                                _MediaAddTile(
                                  icon: Icons.photo_camera_outlined,
                                  label: '拍照',
                                  onTap: _pickCamera,
                                ),
                              if (!_imageFull && !_mediaFull)
                                _MediaAddTile(
                                  icon: Icons.photo_library_outlined,
                                  label: '从相册上传',
                                  onTap: _pickFromAlbum,
                                ),
                              if (!_videoFull && !_mediaFull)
                                _MediaAddTile(
                                  icon: Icons.videocam_outlined,
                                  label: '拍视频',
                                  onTap: _pickVideo,
                                ),
                              for (var i = 0; i < _photos.length; i++)
                                Stack(
                                  children: [
                                    ClipRRect(
                                      borderRadius: BorderRadius.circular(12),
                                      child: _photoThumb(_photos[i], palette),
                                    ),
                                    Positioned(
                                      top: 2,
                                      right: 2,
                                      child: GestureDetector(
                                        onTap: () => setState(() {
                                          _photos = [..._photos]..removeAt(i);
                                        }),
                                        child: Container(
                                          padding: const EdgeInsets.all(2),
                                          decoration: const BoxDecoration(
                                            color: Colors.black54,
                                            shape: BoxShape.circle,
                                          ),
                                          child: const Icon(Icons.close_rounded,
                                              size: 13, color: Colors.white),
                                        ),
                                      ),
                                    ),
                                  ],
                                ),
                            ],
                          ),
                        ],
                      ),
                    ),
                  ],
                ),
              ),
            ),
            Container(
              padding: const EdgeInsets.fromLTRB(16, 10, 16, 12),
              decoration: BoxDecoration(
                color: palette.bg,
                border: Border(top: BorderSide(color: palette.line)),
              ),
              child: Row(
                children: [
                  if (existing != null)
                    TextButton(
                      onPressed: _busy ? null : _delete,
                      style: TextButton.styleFrom(
                        foregroundColor: palette.danger,
                        minimumSize: const Size(0, 48),
                      ),
                      child: const Text('删除'),
                    ),
                  const Spacer(),
                  SizedBox(
                    width: 96,
                    child: OutlinedButton(
                      onPressed:
                          _busy ? null : () => Navigator.pop(context, false),
                      style: OutlinedButton.styleFrom(
                        minimumSize: const Size(0, 48),
                        foregroundColor: palette.muted,
                        side: BorderSide(color: palette.line),
                        shape: RoundedRectangleBorder(
                            borderRadius: BorderRadius.circular(14)),
                      ),
                      child: const Text('取消'),
                    ),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: FilledButton(
                      onPressed: _busy ? null : _save,
                      style: FilledButton.styleFrom(
                        backgroundColor: palette.coral,
                        foregroundColor: palette.onCoral,
                        minimumSize: const Size(0, 48),
                        shape: RoundedRectangleBorder(
                            borderRadius: BorderRadius.circular(14)),
                      ),
                      child: _busy
                          ? const SizedBox(
                              width: 20,
                              height: 20,
                              child: CircularProgressIndicator(strokeWidth: 2),
                            )
                          : const Text('保存'),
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

  Widget _photoThumb(MediaAttachment photo, AppPalette palette) {
    if (photo.isVideo) {
      if (photo.hasThumb) {
        return SizedBox(
          width: 68,
          height: 68,
          child: Stack(
            fit: StackFit.expand,
            children: [
              CdnThumbnail(
                url: photo.thumbUrl!,
                logicalWidth: 68,
                maxWidth: 320,
                fit: BoxFit.cover,
                cacheWidth:
                    (68 * MediaQuery.devicePixelRatioOf(context)).round(),
                errorBuilder: (_, __, ___) =>
                    const _DiaryVideoTile(size: 68),
              ),
              const Center(
                child: Icon(
                  Icons.play_circle_fill_rounded,
                  color: Color(0xE6FFFFFF),
                  size: 24,
                ),
              ),
            ],
          ),
        );
      }
      return const _DiaryVideoTile(size: 68);
    }
    final bytes = photo.localBytes;
    if (bytes != null) {
      return Image.memory(
        bytes,
        width: 68,
        height: 68,
        fit: BoxFit.cover,
        cacheWidth: (68 * MediaQuery.devicePixelRatioOf(context)).round(),
      );
    }
    final url = photo.previewUrl;
    final cacheWidth = (68 * MediaQuery.devicePixelRatioOf(context)).round();
    if (url.isNotEmpty) {
      return CdnThumbnail(
        url: url,
        logicalWidth: 68,
        maxWidth: 320,
        width: 68,
        height: 68,
        fit: BoxFit.cover,
        cacheWidth: cacheWidth,
        errorBuilder: (_, __, ___) => _emptyThumb(palette),
      );
    }
    return _emptyThumb(palette);
  }

  Widget _emptyThumb(AppPalette palette) {
    return Container(
      width: 68,
      height: 68,
      color: palette.bgDeep,
      child: Icon(Icons.image_outlined, color: palette.muted),
    );
  }

  Future<void> _pickDate() async {
    final picked = await showDatePicker(
      context: context,
      initialDate: _date,
      firstDate: DateTime(2000),
      lastDate: DateTime.now(),
    );
    if (picked != null) setState(() => _date = picked);
  }
}

class _EditorField extends StatelessWidget {
  const _EditorField({required this.label, required this.child});

  final String label;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          label,
          style: TextStyle(
            fontSize: 11.5,
            fontWeight: FontWeight.w700,
            color: palette.muted,
          ),
        ),
        const SizedBox(height: 6),
        child,
      ],
    );
  }
}

class GrowthCenterMeasureSegment extends StatefulWidget {
  const GrowthCenterMeasureSegment({super.key});

  @override
  State<GrowthCenterMeasureSegment> createState() =>
      _GrowthCenterMeasureSegmentState();
}

class _GrowthCenterMeasureSegmentState
    extends State<GrowthCenterMeasureSegment> {
  GrowthTrendMetric _metric = GrowthTrendMetric.weight;
  GrowthTrendRange _range = GrowthTrendRange.all;

  @override
  Widget build(BuildContext context) {
    final store = StoreProvider.of(context);
    final palette = AppPalette.of(context);
    final measurements = store.activeGrowthMeasurements;
    if (store.canRecord && measurements.isEmpty) {
      // Keep the empty state actionable; the chart card below still shows the
      // guidance once the first measurement exists.
    }
    final points = GrowthTrendHelper.buildPoints(
      baby: store.baby,
      measurements: measurements,
      metric: _metric,
      range: _range,
    );
    final latestWeight = store.latestGrowth(metric: 'weight');
    final latestHeight = store.latestGrowth(metric: 'height');
    final latestHead = store.latestGrowth(metric: 'head');
    final weightUnit = store.settings.weightUnit;
    final metricLabel = growthMetricLabel(_metric);

    return RefreshIndicator(
      onRefresh: store.refreshGrowthCenter,
      color: palette.coral,
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 90),
        children: [
          Container(
            padding: const EdgeInsets.all(15),
            decoration: BoxDecoration(
              color: palette.card,
              borderRadius: BorderRadius.circular(24),
              border: Border.all(color: palette.line),
              boxShadow: [
                BoxShadow(
                  color: palette.shadow,
                  blurRadius: 14,
                  offset: const Offset(0, 4),
                ),
              ],
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            '生长趋势',
                            style: TextStyle(
                              fontSize: 15.5,
                              fontWeight: FontWeight.w800,
                              color: palette.ink,
                            ),
                          ),
                          const SizedBox(height: 2),
                          Text(
                            '身高、体重与头围 · 不含百分位参考带',
                            style:
                                TextStyle(fontSize: 10.5, color: palette.muted),
                          ),
                        ],
                      ),
                    ),
                    Container(
                      padding: const EdgeInsets.symmetric(
                          horizontal: 9, vertical: 3),
                      decoration: BoxDecoration(
                        color: palette.sageSoft,
                        borderRadius: BorderRadius.circular(99),
                      ),
                      child: Text(
                        formatAge(store.baby.birthday),
                        style: TextStyle(
                          fontSize: 10,
                          fontWeight: FontWeight.w700,
                          color: palette.sageInk,
                        ),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 11),
                Container(
                  padding: const EdgeInsets.all(4),
                  decoration: BoxDecoration(
                    color: palette.bgDeep,
                    borderRadius: BorderRadius.circular(14),
                  ),
                  child: Row(
                    children: [
                      for (final metric in GrowthTrendMetric.values)
                        Expanded(
                          child: GestureDetector(
                            onTap: () => setState(() => _metric = metric),
                            child: AnimatedContainer(
                              duration: const Duration(milliseconds: 150),
                              constraints: const BoxConstraints(minHeight: 40),
                              alignment: Alignment.center,
                              decoration: BoxDecoration(
                                color: _metric == metric
                                    ? palette.card
                                    : palette.card.withValues(alpha: 0),
                                borderRadius: BorderRadius.circular(10),
                                boxShadow: _metric == metric
                                    ? [
                                        BoxShadow(
                                          color: palette.shadow,
                                          blurRadius: 8,
                                          offset: const Offset(0, 2),
                                        ),
                                      ]
                                    : null,
                              ),
                              child: Text(
                                growthMetricLabel(metric),
                                style: TextStyle(
                                  fontSize: 11.5,
                                  fontWeight: FontWeight.w700,
                                  color: _metric == metric
                                      ? palette.ink
                                      : palette.muted,
                                ),
                              ),
                            ),
                          ),
                        ),
                    ],
                  ),
                ),
                const SizedBox(height: 8),
                if (points.length >= 2)
                  SizedBox(
                    height: 164,
                    width: double.infinity,
                    child: CustomPaint(
                      painter: GrowthTrendChartPainter(
                        points: points,
                        metric: _metric,
                        weightUnit: weightUnit,
                        lineColor: _metric == GrowthTrendMetric.weight
                            ? palette.coral
                            : palette.sage,
                        gridColor: palette.line,
                        labelColor: palette.muted2,
                        valueColor: palette.inkSoft,
                        dotStrokeColor: palette.card,
                      ),
                    ),
                  )
                else
                  _ChartEmpty(
                    label: metricLabel,
                    count: points.length,
                    canRecord: store.canRecord,
                    onRecord: () => showAppSheet(
                        context, const GrowthSheet(fromCurvePage: true)),
                  ),
                if (points.length >= 2)
                  Align(
                    alignment: Alignment.centerRight,
                    child: Wrap(
                      spacing: 5,
                      children: [
                        for (final range in GrowthTrendRange.values)
                          GestureDetector(
                            onTap: () => setState(() => _range = range),
                            child: Container(
                              constraints: const BoxConstraints(minHeight: 34),
                              padding:
                                  const EdgeInsets.symmetric(horizontal: 11),
                              alignment: Alignment.center,
                              decoration: BoxDecoration(
                                color: _range == range
                                    ? palette.coralSoft
                                    : palette.bgDeep,
                                borderRadius: BorderRadius.circular(99),
                              ),
                              child: Text(
                                GrowthTrendHelper.rangeLabel(range),
                                style: TextStyle(
                                  fontSize: 10.5,
                                  fontWeight: FontWeight.w700,
                                  color: _range == range
                                      ? palette.coralInk
                                      : palette.muted,
                                ),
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
                      child: _MetricBox(
                        label: '体重',
                        value: latestWeight?.weightKg == null
                            ? '—'
                            : kgToWeightInput(
                                    latestWeight!.weightKg!, weightUnit)
                                .toStringAsFixed(2),
                        unit: latestWeight?.weightKg == null
                            ? ''
                            : (weightUnit == GrowthWeightUnit.jin ? '斤' : 'kg'),
                        percentile: _percentile(latestWeight?.weightPercentile),
                      ),
                    ),
                    const SizedBox(width: 7),
                    Expanded(
                      child: _MetricBox(
                        label: '身高',
                        value: latestHeight?.heightCm == null
                            ? '—'
                            : latestHeight!.heightCm!.toStringAsFixed(1),
                        unit: latestHeight?.heightCm == null ? '' : 'cm',
                        percentile: _percentile(latestHeight?.heightPercentile),
                      ),
                    ),
                    const SizedBox(width: 7),
                    Expanded(
                      child: _MetricBox(
                        label: '头围',
                        value: latestHead?.headCm == null
                            ? '—'
                            : latestHead!.headCm!.toStringAsFixed(1),
                        unit: latestHead?.headCm == null ? '' : 'cm',
                        percentile: _percentile(latestHead?.headPercentile),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 10),
                Text(
                  'WHO 百分位为服务端按性别与矫正月龄计算的趋势参考，不替代儿科评估。',
                  style: TextStyle(
                      fontSize: 9.5, height: 1.55, color: palette.muted),
                ),
                const SizedBox(height: 12),
                Row(
                  children: [
                    Expanded(
                      flex: 3,
                      child: FilledButton.icon(
                        onPressed: () => Navigator.of(context).push(
                          MaterialPageRoute<void>(
                            builder: (_) => const GrowthCurvePage(),
                          ),
                        ),
                        style: FilledButton.styleFrom(
                          backgroundColor: palette.coral,
                          foregroundColor: palette.onCoral,
                          minimumSize: const Size(0, 48),
                          shape: RoundedRectangleBorder(
                              borderRadius: BorderRadius.circular(14)),
                        ),
                        icon: const Icon(Icons.bar_chart_rounded, size: 18),
                        label: const Text('查看完整生长曲线',
                            style: TextStyle(fontSize: 12.5)),
                      ),
                    ),
                    const SizedBox(width: 8),
                    if (store.canRecord)
                      Expanded(
                        flex: 2,
                        child: OutlinedButton.icon(
                          onPressed: () => showAppSheet(
                            context,
                            const GrowthSheet(fromCurvePage: true),
                          ),
                          style: OutlinedButton.styleFrom(
                            minimumSize: const Size(0, 48),
                            foregroundColor: palette.ink,
                            side: BorderSide(color: palette.lineStrong),
                            shape: RoundedRectangleBorder(
                                borderRadius: BorderRadius.circular(14)),
                          ),
                          icon: const Icon(Icons.add_rounded, size: 18),
                          label: const Text('记录测量',
                              style: TextStyle(fontSize: 12.5)),
                        ),
                      ),
                  ],
                ),
              ],
            ),
          ),
          const SizedBox(height: 16),
          Row(
            children: [
              Text(
                '最近测量',
                style: TextStyle(
                  fontSize: 13.5,
                  fontWeight: FontWeight.w800,
                  color: palette.ink,
                ),
              ),
              const Spacer(),
              Text(
                '共 ${measurements.length} 次',
                style: TextStyle(fontSize: 10, color: palette.muted),
              ),
            ],
          ),
          const SizedBox(height: 8),
          if (measurements.isEmpty)
            _GcState(
              icon: Icons.straighten_rounded,
              title: '还没有测量记录',
              body: '记录第一次身高、体重与头围，这里会长出宝宝自己的生长曲线。',
              actionLabel: store.canRecord ? '记录这次测量' : null,
              onAction: store.canRecord
                  ? () => showAppSheet(
                      context, const GrowthSheet(fromCurvePage: true))
                  : null,
            )
          else
            for (final m in measurements.reversed.take(3)) ...[
              _MeasureRow(
                measurement: m,
                weightUnit: weightUnit,
                canEdit: store.canModifyGrowth(m),
                onTap: () => showAppSheet(
                  context,
                  GrowthSheet(existing: m, fromCurvePage: true),
                ),
              ),
              const SizedBox(height: 7),
            ],
        ],
      ),
    );
  }

  static String _percentile(double? value) =>
      value == null ? '暂无数据' : 'WHO P${value.round()}';
}

class _MetricBox extends StatelessWidget {
  const _MetricBox({
    required this.label,
    required this.value,
    required this.unit,
    required this.percentile,
  });

  final String label;
  final String value;
  final String unit;
  final String percentile;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 9),
      decoration: BoxDecoration(
        color: palette.bgDeep,
        borderRadius: BorderRadius.circular(16),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(label, style: TextStyle(fontSize: 10, color: palette.muted)),
          const SizedBox(height: 2),
          Row(
            crossAxisAlignment: CrossAxisAlignment.baseline,
            textBaseline: TextBaseline.alphabetic,
            children: [
              Flexible(
                child: Text(
                  value,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    fontSize: 19,
                    fontWeight: FontWeight.w800,
                    color: palette.ink,
                    fontFeatures: const [FontFeature.tabularFigures()],
                  ),
                ),
              ),
              if (unit.isNotEmpty)
                Text(
                  unit,
                  style: TextStyle(
                    fontSize: 10,
                    fontWeight: FontWeight.w700,
                    color: palette.muted,
                  ),
                ),
            ],
          ),
          const SizedBox(height: 3),
          Text(
            percentile,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(
              fontSize: 9.5,
              fontWeight: FontWeight.w700,
              color: palette.sageInk,
            ),
          ),
        ],
      ),
    );
  }
}

class _ChartEmpty extends StatelessWidget {
  const _ChartEmpty({
    required this.label,
    required this.count,
    required this.canRecord,
    required this.onRecord,
  });

  final String label;
  final int count;
  final bool canRecord;
  final VoidCallback onRecord;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 24),
      decoration: BoxDecoration(
        color: palette.bgDeep,
        borderRadius: BorderRadius.circular(18),
      ),
      child: Column(
        children: [
          Icon(Icons.show_chart_rounded, size: 24, color: palette.muted2),
          const SizedBox(height: 6),
          Text(
            '再记录一次$label就能看到趋势',
            style: TextStyle(
              fontSize: 12.5,
              fontWeight: FontWeight.w800,
              color: palette.ink,
            ),
          ),
          const SizedBox(height: 3),
          Text(
            '目前只有 $count 个数据点，至少 2 次测量才能连成曲线。',
            textAlign: TextAlign.center,
            style: TextStyle(fontSize: 10.5, color: palette.muted),
          ),
          if (canRecord) ...[
            const SizedBox(height: 8),
            FilledButton(
              onPressed: onRecord,
              style: FilledButton.styleFrom(
                backgroundColor: palette.coral,
                foregroundColor: palette.onCoral,
                minimumSize: const Size(0, 40),
              ),
              child: const Text('记录测量', style: TextStyle(fontSize: 11.5)),
            ),
          ],
        ],
      ),
    );
  }
}

class _MeasureRow extends StatelessWidget {
  const _MeasureRow({
    required this.measurement,
    required this.weightUnit,
    required this.canEdit,
    required this.onTap,
  });

  final GrowthMeasurement measurement;
  final GrowthWeightUnit weightUnit;
  final bool canEdit;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final parts = <String>[
      if (measurement.heightCm != null)
        '${measurement.heightCm!.toStringAsFixed(1)}cm',
      if (measurement.weightKg != null)
        formatGrowthWeight(measurement.weightKg!, weightUnit),
      if (measurement.headCm != null)
        '头围 ${measurement.headCm!.toStringAsFixed(1)}cm',
    ];
    final row = Container(
      padding: const EdgeInsets.symmetric(horizontal: 13, vertical: 11),
      decoration: BoxDecoration(
        color: palette.card,
        borderRadius: BorderRadius.circular(16),
        border: Border.all(color: palette.line),
      ),
      child: Row(
        children: [
          SizedBox(
            width: 58,
            child: Text(
              formatMonthDay(measurement.measuredAt),
              style: TextStyle(
                fontSize: 11,
                fontWeight: FontWeight.w700,
                color: palette.muted,
                fontFeatures: const [FontFeature.tabularFigures()],
              ),
            ),
          ),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  parts.isEmpty ? '测量' : parts.join(' / '),
                  style: TextStyle(
                    fontSize: 12,
                    fontWeight: FontWeight.w700,
                    color: palette.ink,
                  ),
                ),
                const SizedBox(height: 1),
                Text(
                  '${measurement.recorder}记录'
                  '${measurement.headCm == null ? ' · 未记录头围' : ''}',
                  style: TextStyle(fontSize: 9.5, color: palette.muted),
                ),
              ],
            ),
          ),
          if (canEdit)
            Icon(Icons.chevron_right_rounded, size: 18, color: palette.muted2),
        ],
      ),
    );
    return canEdit
        ? GestureDetector(
            behavior: HitTestBehavior.opaque, onTap: onTap, child: row)
        : row;
  }
}

class _GcState extends StatelessWidget {
  const _GcState({
    required this.icon,
    required this.title,
    required this.body,
    this.actionLabel,
    this.onAction,
  });

  final IconData icon;
  final String title;
  final String body;
  final String? actionLabel;
  final VoidCallback? onAction;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 30),
      decoration: BoxDecoration(
        color: palette.cardSoft,
        borderRadius: BorderRadius.circular(20),
        border: Border.all(color: palette.lineStrong),
      ),
      child: Column(
        children: [
          Container(
            width: 54,
            height: 54,
            decoration: BoxDecoration(
              color: palette.bgDeep,
              borderRadius: BorderRadius.circular(18),
            ),
            child: Icon(icon, size: 26, color: palette.muted),
          ),
          const SizedBox(height: 10),
          Text(
            title,
            style: TextStyle(
              fontSize: 14,
              fontWeight: FontWeight.w800,
              color: palette.ink,
            ),
          ),
          const SizedBox(height: 4),
          Text(
            body,
            textAlign: TextAlign.center,
            style:
                TextStyle(fontSize: 11.5, height: 1.55, color: palette.muted),
          ),
          if (actionLabel != null && onAction != null) ...[
            const SizedBox(height: 12),
            FilledButton(
              onPressed: onAction,
              style: FilledButton.styleFrom(
                backgroundColor: palette.coral,
                foregroundColor: palette.onCoral,
                minimumSize: const Size(0, 48),
              ),
              child: Text(actionLabel!),
            ),
          ],
        ],
      ),
    );
  }
}

class _DiarySkeleton extends StatelessWidget {
  const _DiarySkeleton();

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    Widget line(double widthFactor) => FractionallySizedBox(
          alignment: Alignment.centerLeft,
          widthFactor: widthFactor,
          child: Container(
            height: 12,
            decoration: BoxDecoration(
              color: palette.bgDeep,
              borderRadius: BorderRadius.circular(99),
            ),
          ),
        );
    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 14, 16, 24),
      children: [
        for (var i = 0; i < 3; i++)
          Container(
            margin: const EdgeInsets.only(bottom: 9),
            padding: const EdgeInsets.all(14),
            decoration: BoxDecoration(
              color: palette.card,
              borderRadius: BorderRadius.circular(20),
              border: Border.all(color: palette.line),
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                line(i == 1 ? .7 : .4),
                const SizedBox(height: 8),
                line(.9),
                const SizedBox(height: 8),
                line(i == 2 ? .4 : .7),
              ],
            ),
          ),
      ],
    );
  }
}

class _RadialOption {
  const _RadialOption({
    required this.value,
    required this.label,
    required this.icon,
    required this.offset,
    required this.gradient,
    required this.iconColor,
  });

  final String value;
  final String label;
  final IconData icon;
  final Offset offset;
  final List<Color> gradient;
  final Color iconColor;
}

class _RadialAlbumMenu extends StatelessWidget {
  const _RadialAlbumMenu({
    required this.animation,
    required this.fabCenter,
    required this.palette,
  });

  final Animation<double> animation;
  final Offset fabCenter;
  final AppPalette palette;

  @override
  Widget build(BuildContext context) {
    final options = <_RadialOption>[
      _RadialOption(
        value: 'camera',
        label: '拍照',
        icon: Icons.photo_camera_rounded,
        offset: const Offset(0, -96),
        gradient: [palette.coral, const Color(0xFFF4A883)],
        iconColor: Colors.white,
      ),
      const _RadialOption(
        value: 'video',
        label: '拍视频',
        icon: Icons.videocam_rounded,
        offset: Offset(-68, -68),
        gradient: [Color(0xFF9FC3A8), Color(0xFFBFD9C4)],
        iconColor: Color(0xFF2F4A36),
      ),
      _RadialOption(
        value: 'gallery',
        label: '从相册上传',
        icon: Icons.photo_library_rounded,
        offset: const Offset(-96, 0),
        gradient: [palette.amber, const Color(0xFFFBE1AC)],
        iconColor: const Color(0xFF5C3E1E),
      ),
    ];

    final progress = CurvedAnimation(
      parent: animation,
      curve: Curves.easeOutCubic,
    );

    return Material(
      type: MaterialType.transparency,
      child: Stack(
        children: [
          Positioned.fill(
            child: GestureDetector(
              behavior: HitTestBehavior.translucent,
              onTap: () => Navigator.of(context).pop(),
              child: const SizedBox.expand(),
            ),
          ),
          Positioned.fill(
            child: IgnorePointer(
              child: AnimatedBuilder(
                animation: progress,
                builder: (context, _) => CustomPaint(
                  painter: _RadialArcPainter(
                    center: fabCenter,
                    radius: 98,
                    progress: progress.value,
                    color: palette.coral.withValues(alpha: .34),
                  ),
                ),
              ),
            ),
          ),
          for (var i = 0; i < options.length; i++)
            _buildRadialButton(context, options[i], i),
          Positioned(
            left: fabCenter.dx - 28,
            top: fabCenter.dy - 28,
            child: FadeTransition(
              opacity: progress,
              child: Material(
                color: palette.coral,
                shape: const CircleBorder(),
                elevation: 8,
                shadowColor: palette.shadow,
                child: InkWell(
                  customBorder: const CircleBorder(),
                  onTap: () => Navigator.of(context).pop(),
                  child: SizedBox(
                    width: 56,
                    height: 56,
                    child: Transform.rotate(
                      angle: math.pi / 4,
                      child: Icon(Icons.add_rounded,
                          size: 26, color: palette.onCoral),
                    ),
                  ),
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildRadialButton(
    BuildContext context,
    _RadialOption option,
    int index,
  ) {
    final start = index * 0.06;
    final itemCurve = CurvedAnimation(
      parent: animation,
      curve: Interval(start, math.min(1.0, start + 0.82),
          curve: Curves.easeOutBack),
    );
    final fadeCurve = CurvedAnimation(
      parent: animation,
      curve:
          Interval(start, math.min(1.0, start + 0.55), curve: Curves.easeOut),
    );
    const boxWidth = 110.0;
    const circleSize = 52.0;
    const labelGap = 5.0;

    final targetCenter = fabCenter + option.offset;

    return AnimatedBuilder(
      animation: animation,
      builder: (context, child) {
        final t = itemCurve.value;
        final pos = Offset.lerp(fabCenter, targetCenter, t)!;
        return Positioned(
          left: pos.dx - boxWidth / 2,
          top: pos.dy - circleSize / 2,
          width: boxWidth,
          child: Opacity(
            opacity: fadeCurve.value.clamp(0.0, 1.0),
            child: Transform.scale(
              scale: t.clamp(0.4, 1.0),
              alignment: Alignment.topCenter,
              child: child,
            ),
          ),
        );
      },
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: () => Navigator.of(context).pop(option.value),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Container(
              width: circleSize,
              height: circleSize,
              decoration: BoxDecoration(
                shape: BoxShape.circle,
                gradient: LinearGradient(
                  begin: Alignment.topLeft,
                  end: Alignment.bottomRight,
                  colors: option.gradient,
                ),
                boxShadow: const [
                  BoxShadow(
                    color: Color(0x384A2C1C),
                    blurRadius: 12,
                    offset: Offset(0, 5),
                  ),
                ],
              ),
              child: Icon(option.icon, size: 22, color: option.iconColor),
            ),
            const SizedBox(height: labelGap),
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 1),
              decoration: BoxDecoration(
                color: const Color(0xC22B1A12),
                borderRadius: BorderRadius.circular(99),
              ),
              child: Text(
                option.label,
                maxLines: 1,
                softWrap: false,
                style: const TextStyle(
                  fontSize: 9.5,
                  fontWeight: FontWeight.w700,
                  color: Color(0xFFFFF9F2),
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _RadialArcPainter extends CustomPainter {
  const _RadialArcPainter({
    required this.center,
    required this.radius,
    required this.progress,
    required this.color,
  });

  final Offset center;
  final double radius;
  final double progress;
  final Color color;

  @override
  void paint(Canvas canvas, Size size) {
    if (progress <= 0.02) return;
    final r = radius * progress;
    final rect = Rect.fromCircle(center: center, radius: r);
    final paint = Paint()
      ..color = color.withValues(alpha: color.a * progress)
      ..style = PaintingStyle.stroke
      ..strokeWidth = 1.5
      ..strokeCap = StrokeCap.round;
    // Dashed quarter arc from the left edge to the top edge.
    const start = math.pi;
    const sweep = math.pi / 2;
    const segments = 14;
    for (var i = 0; i < segments; i++) {
      final a0 = start + sweep * (i / segments);
      final a1 = start + sweep * ((i + 0.55) / segments);
      canvas.drawArc(rect, a0, a1 - a0, false, paint);
    }
  }

  @override
  bool shouldRepaint(covariant _RadialArcPainter oldDelegate) =>
      oldDelegate.progress != progress ||
      oldDelegate.center != center ||
      oldDelegate.radius != radius;
}

class _MediaAddTile extends StatelessWidget {
  const _MediaAddTile({
    required this.icon,
    required this.label,
    required this.onTap,
  });

  final IconData icon;
  final String label;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return GestureDetector(
      onTap: onTap,
      child: CustomPaint(
        painter: _DashedBorderPainter(color: palette.lineStrong),
        child: Container(
          width: 88,
          height: 88,
          alignment: Alignment.center,
          decoration: BoxDecoration(
            color: palette.coralSoft.withValues(alpha: .35),
            borderRadius: BorderRadius.circular(14),
          ),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Icon(icon, size: 22, color: palette.coralInk),
              const SizedBox(height: 4),
              Text(
                label,
                textAlign: TextAlign.center,
                style: TextStyle(
                  fontSize: 10.5,
                  fontWeight: FontWeight.w700,
                  color: palette.muted,
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _DashedBorderPainter extends CustomPainter {
  const _DashedBorderPainter({required this.color});

  final Color color;

  @override
  void paint(Canvas canvas, Size size) {
    final paint = Paint()
      ..color = color
      ..style = PaintingStyle.stroke
      ..strokeWidth = 1.2
      ..strokeCap = StrokeCap.round;
    final path = Path()
      ..addRRect(
        RRect.fromRectAndRadius(
          Offset.zero & size,
          const Radius.circular(14),
        ),
      );
    for (final metric in path.computeMetrics()) {
      var distance = 0.0;
      while (distance < metric.length) {
        final next = math.min(distance + 4, metric.length);
        canvas.drawPath(metric.extractPath(distance, next), paint);
        distance = next + 3;
      }
    }
  }

  @override
  bool shouldRepaint(covariant _DashedBorderPainter oldDelegate) =>
      oldDelegate.color != color;
}
