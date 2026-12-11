import 'package:flutter/material.dart';
import 'package:image_picker/image_picker.dart';
import 'package:url_launcher/url_launcher.dart';
import 'package:uuid/uuid.dart';

import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/widgets/common.dart';

/// Baby album grid: month groups, multi-select batch delete, detail lightbox
/// and the unified photo edit sheet.
class AlbumSegment extends StatefulWidget {
  const AlbumSegment({
    super.key,
    required this.canEdit,
    this.onChanged,
  });

  final bool canEdit;
  final VoidCallback? onChanged;

  @override
  State<AlbumSegment> createState() => AlbumSegmentState();
}

class AlbumSegmentState extends State<AlbumSegment> {
  final Set<String> _selected = {};
  bool _loading = true;
  bool _busy = false;
  String? _error;
  bool _selecting = false;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => load());
  }

  Future<void> load() async {
    if (!mounted) return;
    final store = StoreProvider.read(context);
    setState(() {
      _loading = !store.hasAlbumCache;
      _error = null;
    });
    try {
      // Render the local cache first, then refresh the same store in place.
      await store.refreshFromServer();
      await store.refreshMilestoneCatalogNow();
      if (!mounted) return;
      final empty = !store.hasAlbumCache;
      setState(() {
        _loading = false;
        _error = empty ? _error : null;
      });
    } on ApiException catch (e) {
      if (mounted) {
        setState(() {
          _error = store.hasAlbumCache ? null : e.message;
          _loading = false;
        });
      }
    } catch (_) {
      if (mounted) {
        setState(() {
          _error = store.hasAlbumCache ? null : '相册加载失败，请稍后重试';
          _loading = false;
        });
      }
    }
  }

  Future<void> pickAndUpload({required String source}) async {
    if (!widget.canEdit) {
      showToast(context, '当前身份为只读，无法上传照片');
      return;
    }
    final picker = ImagePicker();
    final files = <XFile>[];
    try {
      if (source == 'video') {
        final video = await picker.pickVideo(source: ImageSource.camera);
        if (video != null) files.add(video);
      } else if (source == 'camera') {
        final one = await picker.pickImage(
          source: ImageSource.camera,
          imageQuality: 82,
          maxWidth: 1600,
        );
        if (one != null) files.add(one);
      } else {
        files.addAll(await picker.pickMultiImage(
          limit: 9,
          imageQuality: 82,
          maxWidth: 1600,
        ));
      }
    } catch (_) {
      if (mounted) showToast(context, '无法打开相机或相册，请检查系统权限');
      return;
    }
    if (files.isEmpty || !mounted) return;

    final store = StoreProvider.of(context);
    setState(() => _busy = true);
    var uploaded = 0;
    String? failure;
    for (final file in files.take(9)) {
      try {
        // Check the size from metadata before reading the whole file into RAM.
        if (await file.length() > 50 * 1024 * 1024) {
          failure = '文件超过 50MB，请换一个';
          break;
        }
        final bytes = await file.readAsBytes();
        final contentType = file.mimeType ?? _guessContentType(file.name, source);
        final isVideo = contentType.startsWith('video/');
        await store.api.uploadAlbumItem(
          babyId: store.baby.id,
          bytes: bytes,
          contentType: contentType,
          mediaType: isVideo ? 'video' : 'image',
          takenAt: DateTime.now(),
        );
        uploaded++;
      } on ApiException catch (e) {
        failure = e.code == 'FILE_TOO_LARGE'
            ? '这张照片过大，请换一张'
            : e.message;
        break;
      } catch (_) {
        failure = '上传失败，请重试';
        break;
      }
    }
    if (!mounted) return;
    setState(() => _busy = false);
    if (uploaded > 0) {
      await load();
      widget.onChanged?.call();
    }
    if (mounted) {
      showToast(
        context,
        failure ?? (uploaded > 1 ? '已保存 $uploaded 张到相册' : '已保存到相册'),
      );
    }
  }

  static String _guessContentType(String name, String source) {
    final lower = name.toLowerCase();
    if (lower.endsWith('.png')) return 'image/png';
    if (lower.endsWith('.webp')) return 'image/webp';
    if (lower.endsWith('.mp4')) return 'video/mp4';
    if (lower.endsWith('.mov')) return 'video/quicktime';
    if (source == 'video') return 'video/mp4';
    return 'image/jpeg';
  }

  void _exitSelection() {
    setState(() {
      _selecting = false;
      _selected.clear();
    });
  }

  Future<void> _deleteSelected() async {
    if (_selected.isEmpty) return;
    final confirmed = await showConfirmDialog(
      context,
      title: '删除 ${_selected.length} 张照片？',
      message: '家人也将看不到，且无法恢复。已关联的里程碑文字会保留。',
      confirmText: '删除',
      danger: true,
    );
    if (!confirmed || !mounted) return;
    final store = StoreProvider.of(context);
    setState(() => _busy = true);
    try {
      final count = await store.api.batchDeleteAlbumItems(
        store.baby.id,
        _selected.toList(),
      );
      if (!mounted) return;
      _exitSelection();
      await load();
      widget.onChanged?.call();
      if (mounted) showToast(context, '已删除 $count 张');
    } on ApiException catch (e) {
      if (mounted) showToast(context, e.message);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _openDetail(AlbumItem item) async {
    final action = await showDialog<String>(
      context: context,
      builder: (ctx) => _AlbumDetailDialog(item: item, canEdit: widget.canEdit),
    );
    if (!mounted || action == null) return;
    if (action == 'edit') {
      await _edit(item);
    } else if (action == 'delete') {
      await _deleteOne(item);
    }
  }

  Future<void> _deleteOne(AlbumItem item) async {
    final confirmed = await showConfirmDialog(
      context,
      title: '删除这张照片？',
      message: '家人也将看不到，且无法恢复。已关联的里程碑文字会保留。',
      confirmText: '删除',
      danger: true,
    );
    if (!confirmed || !mounted) return;
    final store = StoreProvider.of(context);
    try {
      await store.api.deleteAlbumItem(store.baby.id, item.id);
      await load();
      widget.onChanged?.call();
      if (mounted) showToast(context, '照片已删除');
    } on ApiException catch (e) {
      if (mounted) showToast(context, e.message);
    }
  }

  Future<void> _edit(AlbumItem item) async {
    final saved = await showModalBottomSheet<bool>(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.transparent,
      builder: (_) => AlbumEditSheet(
        item: item,
        milestones: StoreProvider.read(context)
            .milestoneCatalog
            .where((m) => !m.achieved)
            .toList(),
      ),
    );
    if (saved == true) {
      await load();
      widget.onChanged?.call();
    }
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final items = StoreProvider.of(context).albumItems;
    if (_loading && items.isEmpty) {
      return const Center(child: CircularProgressIndicator());
    }
    if (_error != null) {
      return Center(
        child: Padding(
          padding: const EdgeInsets.all(24),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(_error!,
                  textAlign: TextAlign.center,
                  style: TextStyle(color: palette.muted)),
              const SizedBox(height: 12),
              OutlinedButton(onPressed: load, child: const Text('重试')),
            ],
          ),
        ),
      );
    }
    return Stack(
      children: [
        RefreshIndicator(
          onRefresh: load,
          child: items.isEmpty
              ? ListView(
                  children: [
                    SizedBox(
                      height: MediaQuery.sizeOf(context).height * 0.35,
                      child: Center(
                        child: Column(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            Icon(Icons.photo_library_outlined,
                                size: 40, color: palette.muted),
                            const SizedBox(height: 10),
                            Text(
                              '还没有照片，点右下角加号记录第一张',
                              style: TextStyle(color: palette.muted),
                            ),
                          ],
                        ),
                      ),
                    ),
                  ],
                )
              : _buildGroupedGrid(palette, items),
        ),
        if (_selecting)
          Positioned(
            left: 16,
            right: 16,
            bottom: 12,
            child: SafeArea(
              child: Row(
                children: [
                  TextButton(
                    onPressed: () {
                      setState(() {
                        if (_selected.length == items.length) {
                          _selected.clear();
                        } else {
                          _selected
                            ..clear()
                            ..addAll(items.map((i) => i.id));
                        }
                      });
                    },
                    child: Text(_selected.length == items.length ? '取消全选' : '全选'),
                  ),
                  const Spacer(),
                  FilledButton.icon(
                    onPressed:
                        _selected.isEmpty || _busy ? null : _deleteSelected,
                    icon: const Icon(Icons.delete_outline_rounded, size: 18),
                    label: Text('删除 (${_selected.length})'),
                    style: FilledButton.styleFrom(
                      backgroundColor: palette.danger,
                    ),
                  ),
                ],
              ),
            ),
          ),
      ],
    );
  }

  Widget _buildGroupedGrid(AppPalette palette, List<AlbumItem> items) {
    final groups = <String, List<AlbumItem>>{};
    for (final item in items) {
      final key = '${item.takenAt.year}年${item.takenAt.month}月';
      groups.putIfAbsent(key, () => []).add(item);
    }
    final keys = groups.keys.toList()
      ..sort((a, b) => _monthKey(b).compareTo(_monthKey(a)));
    return CustomScrollView(
      slivers: [
        SliverToBoxAdapter(
          child: Padding(
            padding: const EdgeInsets.fromLTRB(16, 6, 10, 2),
            child: Row(
              children: [
                Text(
                  '共 ${items.length} 张',
                  style: TextStyle(fontSize: 12, color: palette.muted),
                ),
                const Spacer(),
                if (widget.canEdit && items.isNotEmpty)
                  TextButton(
                    onPressed: () {
                      if (_selecting) {
                        _exitSelection();
                      } else {
                        setState(() => _selecting = true);
                      }
                    },
                    child: Text(_selecting ? '完成' : '选择'),
                  ),
              ],
            ),
          ),
        ),
        for (final key in keys) ...[
          SliverToBoxAdapter(
            child: Padding(
              padding: const EdgeInsets.fromLTRB(16, 12, 16, 6),
              child: Text(
                key,
                style: TextStyle(
                  fontSize: 13,
                  fontWeight: FontWeight.w800,
                  color: palette.ink,
                ),
              ),
            ),
          ),
          SliverPadding(
            padding: const EdgeInsets.symmetric(horizontal: 12),
            sliver: SliverGrid(
              gridDelegate: const SliverGridDelegateWithFixedCrossAxisCount(
                crossAxisCount: 3,
                mainAxisSpacing: 6,
                crossAxisSpacing: 6,
              ),
              delegate: SliverChildBuilderDelegate(
                (context, index) {
                  final item = groups[key]![index];
                  return _tile(palette, item);
                },
                childCount: groups[key]!.length,
              ),
            ),
          ),
        ],
        const SliverToBoxAdapter(child: SizedBox(height: 90)),
      ],
    );
  }

  static int _monthKey(String key) {
    final match = RegExp(r'(\d+)年(\d+)月').firstMatch(key);
    if (match == null) return 0;
    return int.parse(match.group(1)!) * 100 + int.parse(match.group(2)!);
  }

  Widget _tile(AppPalette palette, AlbumItem item) {
    final selected = _selected.contains(item.id);
    return GestureDetector(
      onTap: () {
        if (_selecting) {
          setState(() {
            if (!_selected.remove(item.id)) _selected.add(item.id);
          });
        } else {
          _openDetail(item);
        }
      },
      onLongPress: widget.canEdit && !_selecting
          ? () => setState(() {
                _selecting = true;
                _selected.add(item.id);
              })
          : null,
      child: ClipRRect(
        borderRadius: BorderRadius.circular(12),
        child: Stack(
          fit: StackFit.expand,
          children: [
            if (item.isVideo)
              Container(
                color: palette.bgDeep,
                child: Icon(Icons.play_circle_fill_rounded,
                    size: 34, color: palette.muted),
              )
            else
              Image.network(
                item.url,
                fit: BoxFit.cover,
                cacheWidth: (MediaQuery.sizeOf(context).width /
                        3 *
                        MediaQuery.devicePixelRatioOf(context))
                    .round(),
                errorBuilder: (_, __, ___) => Container(
                  color: palette.bgDeep,
                  child: Icon(Icons.broken_image_outlined,
                      color: palette.muted),
                ),
              ),
            Positioned(
              left: 0,
              right: 0,
              bottom: 0,
              child: Container(
                padding: const EdgeInsets.fromLTRB(5, 10, 5, 4),
                decoration: BoxDecoration(
                  gradient: LinearGradient(
                    begin: Alignment.topCenter,
                    end: Alignment.bottomCenter,
                    colors: [
                      Colors.transparent,
                      Colors.black.withValues(alpha: .45),
                    ],
                  ),
                ),
                child: Text(
                  item.displayTitle,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(
                    color: Colors.white,
                    fontSize: 10.5,
                    fontWeight: FontWeight.w700,
                  ),
                ),
              ),
            ),
            if (item.milestoneLinked)
              Positioned(
                top: 5,
                right: 5,
                child: Icon(Icons.auto_awesome_rounded,
                    size: 16, color: palette.amber),
              ),
            if (_selecting)
              Positioned(
                top: 5,
                left: 5,
                child: Container(
                  width: 20,
                  height: 20,
                  decoration: BoxDecoration(
                    shape: BoxShape.circle,
                    color: selected ? palette.coral : Colors.white70,
                    border: Border.all(color: Colors.white, width: 1.4),
                  ),
                  child: selected
                      ? const Icon(Icons.check_rounded,
                          size: 14, color: Colors.white)
                      : null,
                ),
              ),
          ],
        ),
      ),
    );
  }
}

class _AlbumDetailDialog extends StatefulWidget {
  const _AlbumDetailDialog({required this.item, required this.canEdit});

  final AlbumItem item;
  final bool canEdit;

  @override
  State<_AlbumDetailDialog> createState() => _AlbumDetailDialogState();
}

class _AlbumDetailDialogState extends State<_AlbumDetailDialog> {
  bool _busy = false;
  String? _cachedPath;

  @override
  void initState() {
    super.initState();
    _cachedPath =
        StoreProvider.read(context).resolveCachedMediaPath(widget.item.url);
  }

  Future<void> _play() async {
    // Prefer the cached file when present; fall back to the signed URL when
    // the platform cannot open local files directly.
    final cached = _cachedPath;
    if (cached != null) {
      try {
        if (await launchUrl(
          Uri.file(cached),
          mode: LaunchMode.externalApplication,
        )) {
          return;
        }
      } catch (_) {}
    }
    final uri = Uri.tryParse(widget.item.url);
    if (uri == null) return;
    try {
      await launchUrl(uri, mode: LaunchMode.externalApplication);
    } catch (_) {
      if (mounted) showToast(context, '无法打开视频链接');
    }
  }

  Future<void> _cacheVideo() async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      final path =
          await StoreProvider.read(context).cacheVideo(widget.item);
      if (!mounted) return;
      setState(() => _cachedPath = path);
      showToast(context, path == null ? '缓存失败，请稍后重试' : '视频已缓存到本机');
    } catch (_) {
      if (mounted) showToast(context, '缓存失败，请稍后重试');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _removeCache() async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      await StoreProvider.read(context).removeCachedVideo(widget.item);
      if (!mounted) return;
      setState(() => _cachedPath = null);
      showToast(context, '已移除本机缓存');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final item = widget.item;
    final canEdit = widget.canEdit;
    final palette = AppPalette.of(context);
    return Dialog(
      backgroundColor: palette.card,
      insetPadding: const EdgeInsets.all(16),
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(22)),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          ClipRRect(
            borderRadius:
                const BorderRadius.vertical(top: Radius.circular(22)),
            child: AspectRatio(
              aspectRatio: 1,
              child: item.isVideo
                  ? Container(
                      color: palette.bgDeep,
                      child: Icon(Icons.play_circle_fill_rounded,
                          size: 56, color: palette.muted),
                    )
                  : InteractiveViewer(
                      child: Image.network(
                        item.url,
                        fit: BoxFit.cover,
                        cacheWidth:
                            (MediaQuery.sizeOf(context).width *
                                    MediaQuery.devicePixelRatioOf(context))
                                .round(),
                      ),
                    ),
            ),
          ),
          Flexible(
            child: SingleChildScrollView(
              padding: const EdgeInsets.fromLTRB(16, 14, 16, 10),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    item.displayTitle,
                    style: TextStyle(
                      fontSize: 16,
                      fontWeight: FontWeight.w800,
                      color: palette.ink,
                    ),
                  ),
                  const SizedBox(height: 4),
                  Text(
                    '${formatDateLabel(item.takenAt)} · ${item.ageLabel} · ${item.uploaderName}',
                    style: TextStyle(fontSize: 11.5, color: palette.muted),
                  ),
                  if ((item.description ?? '').trim().isNotEmpty) ...[
                    const SizedBox(height: 10),
                    Text(
                      item.description!.trim(),
                      style: TextStyle(
                          fontSize: 13, height: 1.55, color: palette.ink),
                    ),
                  ],
                  if ((item.message ?? '').trim().isNotEmpty) ...[
                    const SizedBox(height: 12),
                    Container(
                      width: double.infinity,
                      padding: const EdgeInsets.all(12),
                      decoration: BoxDecoration(
                        color: palette.amberSoft,
                        borderRadius: BorderRadius.circular(12),
                        border: Border(
                          left: BorderSide(color: palette.amber, width: 3),
                        ),
                      ),
                      child: Text(
                        item.message!.trim(),
                        style: TextStyle(
                          fontSize: 12.5,
                          height: 1.55,
                          fontStyle: FontStyle.italic,
                          color: palette.ink,
                        ),
                      ),
                    ),
                  ],
                ],
              ),
            ),
          ),
          if (item.isVideo)
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 0, 16, 4),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  OutlinedButton.icon(
                    onPressed: _busy ? null : _play,
                    icon: const Icon(Icons.open_in_new_rounded, size: 18),
                    label: Text(_cachedPath == null ? '在线播放' : '播放视频'),
                  ),
                  const SizedBox(height: 8),
                  if (_cachedPath == null)
                    FilledButton.icon(
                      onPressed: _busy ? null : _cacheVideo,
                      icon: _busy
                          ? const SizedBox(
                              width: 16,
                              height: 16,
                              child: CircularProgressIndicator(strokeWidth: 2),
                            )
                          : const Icon(Icons.download_rounded, size: 18),
                      label: const Text('缓存到本机'),
                    )
                  else
                    Row(
                      children: [
                        Icon(Icons.check_circle_rounded,
                            size: 18, color: palette.sage),
                        const SizedBox(width: 6),
                        const Expanded(child: Text('已缓存到本机')),
                        TextButton(
                          onPressed: _busy ? null : _removeCache,
                          child: const Text('移除缓存'),
                        ),
                      ],
                    ),
                ],
              ),
            ),
          Padding(
            padding: const EdgeInsets.fromLTRB(12, 0, 12, 10),
            child: Row(
              children: [
                TextButton(
                  onPressed: () => Navigator.pop(context),
                  child: const Text('关闭'),
                ),
                const Spacer(),
                if (canEdit) ...[
                  TextButton.icon(
                    onPressed: () => Navigator.pop(context, 'edit'),
                    icon: const Icon(Icons.edit_outlined, size: 17),
                    label: const Text('编辑照片'),
                  ),
                  TextButton.icon(
                    onPressed: () => Navigator.pop(context, 'delete'),
                    icon: Icon(Icons.delete_outline_rounded,
                        size: 17, color: palette.danger),
                    label: Text('删除照片',
                        style: TextStyle(color: palette.danger)),
                  ),
                ],
              ],
            ),
          ),
        ],
      ),
    );
  }
}

/// Unified album edit sheet. Order: preview, milestone, title, description,
/// message. Saving a milestone creates a diary entry referencing this photo.
class AlbumEditSheet extends StatefulWidget {
  const AlbumEditSheet({
    super.key,
    required this.item,
    required this.milestones,
  });

  final AlbumItem item;
  final List<MilestoneItem> milestones;

  @override
  State<AlbumEditSheet> createState() => _AlbumEditSheetState();
}

class _AlbumEditSheetState extends State<AlbumEditSheet> {
  late final TextEditingController _title;
  late final TextEditingController _description;
  late final TextEditingController _message;
  late final TextEditingController _customMilestone;
  late DateTime _takenAt;
  late bool _favorite;
  bool _milestoneOn = false;
  String? _milestoneCode;
  bool _showAllMilestones = false;
  bool _busy = false;

  @override
  void initState() {
    super.initState();
    final item = widget.item;
    _title = TextEditingController(text: item.title ?? '');
    _description = TextEditingController(text: item.description ?? '');
    _message = TextEditingController(text: item.message ?? '');
    _customMilestone = TextEditingController();
    _takenAt = item.takenAt;
    _favorite = item.isFavorite;
    _milestoneOn = item.milestoneLinked;
  }

  @override
  void dispose() {
    _title.dispose();
    _description.dispose();
    _message.dispose();
    _customMilestone.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    final title = _title.text.trim();
    if (title.length > 40) {
      showToast(context, '标题最多 40 字');
      return;
    }
    if (_description.text.trim().length > 500) {
      showToast(context, '说明最多 500 字');
      return;
    }
    if (_message.text.trim().length > 200) {
      showToast(context, '写给宝宝的话最多 200 字');
      return;
    }
    final custom = _customMilestone.text.trim();
    if (_milestoneOn &&
        !widget.item.milestoneLinked &&
        _milestoneCode == null &&
        custom.isEmpty) {
      showToast(context, '请选择一个里程碑或填写自定义里程碑');
      return;
    }
    if (custom.length > 20) {
      showToast(context, '自定义里程碑最多 20 字');
      return;
    }

    final store = StoreProvider.of(context);
    setState(() => _busy = true);
    try {
      await store.api.updateAlbumItem(
        store.baby.id,
        widget.item,
        takenAt: _takenAt,
        title: title,
        description: _description.text,
        message: _message.text,
        isFavorite: _favorite,
      );
      if (_milestoneOn && !widget.item.milestoneLinked) {
        MilestoneItem? milestone;
        for (final m in widget.milestones) {
          if (m.code == _milestoneCode) {
            milestone = m;
            break;
          }
        }
        await store.api.createDiaryEntry(
          store.baby.id,
          id: const Uuid().v4(),
          entryType: DiaryEntryType.milestone,
          catalogCode: milestone?.code,
          entryDate: _takenAt,
          title: milestone?.title ?? custom,
          albumRefs: [widget.item.id],
        );
      }
      if (!mounted) return;
      Navigator.pop(context, true);
      showToast(context, '照片已更新');
    } on ApiException catch (e) {
      if (mounted) showToast(context, e.message);
    } catch (_) {
      if (mounted) showToast(context, '保存失败，请重试');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final visible = _showAllMilestones
        ? widget.milestones
        : widget.milestones.take(5).toList();
    return Container(
      constraints:
          BoxConstraints(maxHeight: MediaQuery.sizeOf(context).height * 0.9),
      decoration: BoxDecoration(
        color: palette.bg,
        borderRadius: const BorderRadius.vertical(top: Radius.circular(24)),
      ),
      child: SafeArea(
        top: false,
        child: SingleChildScrollView(
          padding: EdgeInsets.fromLTRB(
              18, 16, 18, 16 + MediaQuery.viewInsetsOf(context).bottom),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Center(
                child: Container(
                  width: 40,
                  height: 4,
                  decoration: BoxDecoration(
                    color: palette.muted.withValues(alpha: .3),
                    borderRadius: BorderRadius.circular(2),
                  ),
                ),
              ),
              const SizedBox(height: 12),
              Text('编辑照片',
                  style: TextStyle(
                      fontSize: 18,
                      fontWeight: FontWeight.w800,
                      color: palette.ink)),
              const SizedBox(height: 12),
              ClipRRect(
                borderRadius: BorderRadius.circular(14),
                child: AspectRatio(
                  aspectRatio: 16 / 10,
                  child: widget.item.isVideo
                      ? Container(
                          color: palette.bgDeep,
                          child: Icon(Icons.play_circle_fill_rounded,
                              size: 44, color: palette.muted),
                        )
                      : Image.network(
                          widget.item.url,
                          fit: BoxFit.cover,
                          cacheWidth: (MediaQuery.sizeOf(context).width *
                                  MediaQuery.devicePixelRatioOf(context))
                              .round(),
                        ),
                ),
              ),
              const SizedBox(height: 6),
              TextButton.icon(
                onPressed: _pickDate,
                icon: const Icon(Icons.event_rounded, size: 18),
                label: Text('拍摄时间 ${formatDateLabel(_takenAt)}'),
              ),
              SwitchListTile(
                contentPadding: EdgeInsets.zero,
                title: const Text('设为里程碑'),
                subtitle: const Text('勾选后关联成长日记，照片仍保留在相册'),
                value: _milestoneOn,
                onChanged: (value) => setState(() => _milestoneOn = value),
              ),
              if (_milestoneOn) ...[
                Wrap(
                  spacing: 7,
                  runSpacing: 7,
                  children: [
                    for (final m in visible)
                      TagPill(
                        label: m.title,
                        dense: true,
                        isActive: _milestoneCode == m.code,
                        onTap: () => setState(() {
                          _milestoneCode = m.code;
                          _customMilestone.clear();
                        }),
                      ),
                  ],
                ),
                if (widget.milestones.length > 5)
                  Align(
                    alignment: Alignment.centerLeft,
                    child: TextButton(
                      onPressed: () => setState(
                          () => _showAllMilestones = !_showAllMilestones),
                      child: Text(_showAllMilestones ? '收起' : '展开更多'),
                    ),
                  ),
                const SizedBox(height: 6),
                TextField(
                  controller: _customMilestone,
                  maxLength: 20,
                  decoration: const InputDecoration(
                    labelText: '自定义里程碑（可选）',
                    hintText: '例如：第一次叫妈妈',
                  ),
                  onChanged: (_) => setState(() => _milestoneCode = null),
                ),
              ],
              TextField(
                controller: _title,
                maxLength: 40,
                decoration: const InputDecoration(
                  labelText: '标题',
                  hintText: '记录地点，或宝宝正在做什么',
                ),
              ),
              TextField(
                controller: _description,
                maxLines: 3,
                maxLength: 500,
                decoration: const InputDecoration(
                  labelText: '说明',
                  hintText: '这张照片背后的经过',
                ),
              ),
              TextField(
                controller: _message,
                maxLines: 2,
                maxLength: 200,
                decoration: const InputDecoration(
                  labelText: '写给宝宝的话（可选）',
                  hintText: '多年以后想对宝宝说的话',
                ),
              ),
              SwitchListTile(
                contentPadding: EdgeInsets.zero,
                title: const Text('收藏'),
                value: _favorite,
                onChanged: (value) => setState(() => _favorite = value),
              ),
              const SizedBox(height: 8),
              SizedBox(
                width: double.infinity,
                height: 50,
                child: FilledButton(
                  onPressed: _busy ? null : _save,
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
      ),
    );
  }

  Future<void> _pickDate() async {
    final picked = await showDatePicker(
      context: context,
      initialDate: _takenAt,
      firstDate: DateTime(2000),
      lastDate: DateTime.now().add(const Duration(days: 1)),
    );
    if (picked != null) {
      setState(() => _takenAt = DateTime(
            picked.year,
            picked.month,
            picked.day,
            _takenAt.hour,
            _takenAt.minute,
          ));
    }
  }
}
