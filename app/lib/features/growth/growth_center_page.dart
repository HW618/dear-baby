import 'package:flutter/material.dart';
import 'package:uuid/uuid.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/navigation/home_nav.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/core/widgets/photo_attachment_picker.dart';
import 'package:dear_baby/features/care/growth_curve_page.dart';
import 'package:dear_baby/features/care/growth_sheet.dart';
import 'package:dear_baby/features/growth/album_view.dart';

class GrowthCenterPage extends StatefulWidget {
  const GrowthCenterPage({super.key});

  @override
  State<GrowthCenterPage> createState() => _GrowthCenterPageState();
}

class _GrowthCenterPageState extends State<GrowthCenterPage> {
  int _segment = 0;
  final _albumKey = GlobalKey<AlbumSegmentState>();
  final _milestoneKey = GlobalKey<MilestoneSegmentState>();

  @override
  void initState() {
    super.initState();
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
    _selectSegment(requested);
  }

  void _selectSegment(int index) {
    setState(() => _segment = index);
    // Album edits create diary entries and vice versa; refresh on entry so a
    // segment never shows stale cross-linked data.
    if (index == 0) {
      _milestoneKey.currentState?.load();
    } else if (index == 2) {
      _albumKey.currentState?.load();
    }
  }

  @override
  Widget build(BuildContext context) {
    final store = StoreProvider.of(context);
    final palette = AppPalette.of(context);
    return Scaffold(
      backgroundColor: palette.bg,
      floatingActionButton: store.canRecord
          ? FloatingActionButton(
              backgroundColor: palette.coral,
              foregroundColor: Colors.white,
              onPressed: _onAdd,
              child: const Icon(Icons.add_rounded),
            )
          : null,
      body: SafeArea(
        child: Column(
          children: [
            _header(context, store, palette),
            _segmentBar(palette),
            const SizedBox(height: 6),
            Expanded(
              child: IndexedStack(
                index: _segment,
                children: [
                  MilestoneSegment(
                    key: _milestoneKey,
                    canEdit: store.canRecord,
                  ),
                  const GrowthCurvePage(embedded: true),
                  AlbumSegment(
                    key: _albumKey,
                    canEdit: store.canRecord,
                    onChanged: () => _milestoneKey.currentState?.load(),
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
        showModalBottomSheet<void>(
          context: context,
          isScrollControlled: true,
          backgroundColor: Colors.transparent,
          builder: (_) => const GrowthSheet(),
        );
        break;
      case 2:
        _albumKey.currentState?.pickAndUpload();
        break;
    }
  }

  Widget _header(BuildContext context, AppStore store, AppPalette palette) {
    return Padding(
      padding: const EdgeInsets.fromLTRB(18, 10, 8, 2),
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
                  '${store.baby.name}的成长中心',
                  style: TextStyle(
                    fontSize: 17,
                    fontWeight: FontWeight.w800,
                    color: palette.ink,
                  ),
                ),
                Text(
                  '${formatAge(store.baby.birthday)} · 记录每一个第一次',
                  style: TextStyle(fontSize: 11.5, color: palette.muted),
                ),
              ],
            ),
          ),
          SquareIconButton(
            icon: Icons.refresh_rounded,
            onTap: () async {
              await store.refreshFromServer();
              await _milestoneKey.currentState?.load();
              await _albumKey.currentState?.load();
            },
          ),
        ],
      ),
    );
  }

  Widget _segmentBar(AppPalette palette) {
    const labels = ['里程碑', '测量曲线', '相册'];
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 10, 16, 0),
      child: Container(
        padding: const EdgeInsets.all(4),
        decoration: BoxDecoration(
          color: palette.card,
          borderRadius: BorderRadius.circular(16),
        ),
        child: Row(
          children: [
            for (var i = 0; i < labels.length; i++)
              Expanded(
                child: GestureDetector(
                  onTap: () => _selectSegment(i),
                  child: AnimatedContainer(
                    duration: const Duration(milliseconds: 180),
                    padding: const EdgeInsets.symmetric(vertical: 9),
                    decoration: BoxDecoration(
                      color: _segment == i ? palette.coral : Colors.transparent,
                      borderRadius: BorderRadius.circular(12),
                    ),
                    child: Text(
                      labels[i],
                      textAlign: TextAlign.center,
                      style: TextStyle(
                        fontSize: 13,
                        fontWeight: FontWeight.w700,
                        color: _segment == i ? Colors.white : palette.muted,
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
}

class MilestoneSegment extends StatefulWidget {
  const MilestoneSegment({super.key, required this.canEdit});

  final bool canEdit;

  @override
  State<MilestoneSegment> createState() => MilestoneSegmentState();
}

class MilestoneSegmentState extends State<MilestoneSegment> {
  DiaryList _data = const DiaryList();
  String _filter = 'all';
  bool _loading = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => load());
  }

  Future<void> load() async {
    if (!mounted) return;
    setState(() {
      _loading = _data.entries.isEmpty;
      _error = null;
    });
    try {
      final data = await StoreProvider.of(context)
          .api
          .listDiary(StoreProvider.of(context).baby.id);
      if (!mounted) return;
      setState(() {
        _data = data;
        _loading = false;
      });
    } on ApiException catch (e) {
      if (mounted) {
        setState(() {
          _error = e.message;
          _loading = false;
        });
      }
    } catch (_) {
      if (mounted) {
        setState(() {
          _error = '日记加载失败，请稍后重试';
          _loading = false;
        });
      }
    }
  }

  Future<void> openCreate() async {
    final saved = await showModalBottomSheet<bool>(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.transparent,
      builder: (_) => DiaryEditorSheet(milestones: _data.milestones),
    );
    if (saved == true) await load();
  }

  Future<void> _openEdit(DiaryEntry entry) async {
    final saved = await showModalBottomSheet<bool>(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.transparent,
      builder: (_) => DiaryEditorSheet(
        milestones: _data.milestones,
        existing: entry,
      ),
    );
    if (saved == true) await load();
  }

  Future<void> _manage(DiaryEntry entry) async {
    if (!widget.canEdit) return;
    final action = await showModalBottomSheet<String>(
      context: context,
      builder: (ctx) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            ListTile(
              leading: const Icon(Icons.edit_outlined),
              title: const Text('编辑'),
              onTap: () => Navigator.pop(ctx, 'edit'),
            ),
            ListTile(
              leading: Icon(Icons.delete_outline_rounded,
                  color: AppPalette.of(context).danger),
              title: Text('删除',
                  style: TextStyle(color: AppPalette.of(context).danger)),
              onTap: () => Navigator.pop(ctx, 'delete'),
            ),
          ],
        ),
      ),
    );
    if (!mounted || action == null) return;
    if (action == 'edit') {
      await _openEdit(entry);
      return;
    }
    final confirmed = await showConfirmDialog(
      context,
      title: '删除这条成长记录？',
      message: '删除后无法恢复，已关联的相册照片会保留。',
      confirmText: '删除',
      danger: true,
    );
    if (!confirmed || !mounted) return;
    try {
      await StoreProvider.of(context)
          .api
          .deleteDiaryEntry(StoreProvider.of(context).baby.id, entry.id);
      await load();
      if (mounted) showToast(context, '成长记录已删除');
    } on ApiException catch (e) {
      if (mounted) showToast(context, e.message);
    }
  }

  List<DiaryEntry> get _visible {
    switch (_filter) {
      case 'milestone':
        return _data.entries.where((e) => e.isMilestone).toList();
      case 'wish':
        return _data.entries.where((e) => !e.isMilestone).toList();
      default:
        return _data.entries;
    }
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    if (_loading) {
      return const Center(child: CircularProgressIndicator());
    }
    if (_error != null) {
      return Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(_error!, style: TextStyle(color: palette.muted)),
            const SizedBox(height: 12),
            OutlinedButton(onPressed: load, child: const Text('重试')),
          ],
        ),
      );
    }
    final entries = _visible;
    return RefreshIndicator(
      onRefresh: load,
      child: ListView(
        padding: const EdgeInsets.fromLTRB(16, 4, 16, 90),
        children: [
          Wrap(
            spacing: 7,
            children: [
              for (final item in const [
                ('all', '全部'),
                ('milestone', '里程碑'),
                ('wish', '家人寄语'),
              ])
                TagPill(
                  label: item.$2,
                  dense: true,
                  isActive: _filter == item.$1,
                  onTap: () => setState(() => _filter = item.$1),
                ),
            ],
          ),
          const SizedBox(height: 12),
          if (entries.isEmpty)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 48),
              child: Column(
                children: [
                  Icon(Icons.auto_awesome_outlined,
                      size: 40, color: palette.muted),
                  const SizedBox(height: 10),
                  Text(
                    _filter == 'wish' ? '还没有家人寄语' : '还没有成长记录',
                    style: TextStyle(color: palette.muted),
                  ),
                  const SizedBox(height: 6),
                  if (widget.canEdit)
                    TextButton(
                      onPressed: openCreate,
                      child: const Text('写下第一条'),
                    ),
                ],
              ),
            )
          else
            for (final entry in entries) ...[
              _card(palette, entry),
              const SizedBox(height: 10),
            ],
        ],
      ),
    );
  }

  Widget _card(AppPalette palette, DiaryEntry entry) {
    final photos = entry.photos.take(3).toList();
    return GestureDetector(
      onTap: () => _openEdit(entry),
      onLongPress: () => _manage(entry),
      child: Container(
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
                Container(
                  padding:
                      const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
                  decoration: BoxDecoration(
                    color: entry.isMilestone
                        ? palette.amberSoft
                        : palette.blueSoft,
                    borderRadius: BorderRadius.circular(99),
                  ),
                  child: Text(
                    entry.isMilestone ? '里程碑' : '家人寄语',
                    style: TextStyle(
                      fontSize: 10.5,
                      fontWeight: FontWeight.w700,
                      color:
                          entry.isMilestone ? palette.amberInk : palette.blueInk,
                    ),
                  ),
                ),
                const SizedBox(width: 8),
                Text(
                  formatDateLabel(entry.entryDate),
                  style: TextStyle(fontSize: 11, color: palette.muted),
                ),
                const Spacer(),
                Text(
                  entry.creatorName,
                  style: TextStyle(fontSize: 11, color: palette.muted),
                ),
              ],
            ),
            const SizedBox(height: 8),
            Text(
              entry.title,
              style: TextStyle(
                fontSize: 15,
                fontWeight: FontWeight.w800,
                color: palette.ink,
              ),
            ),
            if ((entry.content ?? '').trim().isNotEmpty) ...[
              const SizedBox(height: 4),
              Text(
                entry.content!.trim(),
                maxLines: 3,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                    fontSize: 12.5, height: 1.5, color: palette.ink),
              ),
            ],
            if (photos.isNotEmpty) ...[
              const SizedBox(height: 10),
              Row(
                children: [
                  for (final photo in photos)
                    Padding(
                      padding: const EdgeInsets.only(right: 6),
                      child: ClipRRect(
                        borderRadius: BorderRadius.circular(8),
                        child: Image.network(
                          photo.url,
                          width: 64,
                          height: 64,
                          fit: BoxFit.cover,
                          cacheWidth:
                              (64 * MediaQuery.devicePixelRatioOf(context))
                                  .round(),
                          errorBuilder: (_, __, ___) => Container(
                            width: 64,
                            height: 64,
                            color: palette.bgDeep,
                            child: Icon(Icons.image_outlined,
                                color: palette.muted),
                          ),
                        ),
                      ),
                    ),
                ],
              ),
            ],
          ],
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

  Future<void> _addPhotos() async {
    final store = StoreProvider.of(context);
    try {
      final uploaded = await pickAndUploadCarePhotos(
        context: context,
        babyId: store.baby.id,
        category: 'diary',
        remaining: 3 - _photos.length,
        upload: ({
          required babyId,
          required category,
          required bytes,
          required contentType,
        }) async {
          final objectId = await store.api.uploadDiaryPhoto(
            babyId: babyId,
            bytes: bytes,
            contentType: contentType,
          );
          return MediaAttachment(
            storageObjectId: objectId,
            contentType: contentType,
            sizeBytes: bytes.length,
          );
        },
      );
      if (!mounted) return;
      setState(() => _photos = [..._photos, ...uploaded]);
    } on CarePhotoException catch (e) {
      if (mounted) showToast(context, e.message);
    }
  }

  Future<void> _save() async {
    final store = StoreProvider.of(context);
    final existing = widget.existing;
    String title = _title.text.trim();
    if (_type == DiaryEntryType.milestone) {
      final custom = _customMilestone.text.trim();
      MilestoneItem? milestone;
      for (final m in widget.milestones) {
        if (m.code == _code) {
          milestone = m;
          break;
        }
      }
      if (milestone == null && custom.isEmpty) {
        showToast(context, '请选择一个里程碑或填写自定义里程碑');
        return;
      }
      if (custom.length > 20) {
        showToast(context, '自定义里程碑最多 20 字');
        return;
      }
      title = milestone?.title ?? custom;
    } else {
      if (title.isEmpty) {
        showToast(context, '请填写标题');
        return;
      }
      if (title.length > 40) {
        showToast(context, '标题最多 40 字');
        return;
      }
    }
    if (_content.text.trim().length > 500) {
      showToast(context, '正文最多 500 字');
      return;
    }

    setState(() => _busy = true);
    try {
      final photoIds =
          _photos.map((p) => p.storageObjectId).toList(growable: false);
      if (existing == null) {
        await store.api.createDiaryEntry(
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
        await store.api.updateDiaryEntry(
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
      if (!mounted) return;
      Navigator.pop(context, true);
      showToast(context, existing == null ? '成长记录已保存' : '成长记录已更新');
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
    final unachieved =
        widget.milestones.where((m) => !m.achieved).toList(growable: false);
    final visible = _showAll ? unachieved : unachieved.take(5).toList();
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
              Text(
                widget.existing == null ? '写成长记录' : '编辑成长记录',
                style: TextStyle(
                    fontSize: 18,
                    fontWeight: FontWeight.w800,
                    color: palette.ink),
              ),
              const SizedBox(height: 12),
              Wrap(
                spacing: 7,
                children: [
                  for (final type in const [
                    (DiaryEntryType.milestone, '里程碑'),
                    (DiaryEntryType.wish, '家人寄语'),
                  ])
                    TagPill(
                      label: type.$2,
                      dense: true,
                      isActive: _type == type.$1,
                      onTap: () =>
                          setState(() => _type = type.$1),
                    ),
                ],
              ),
              const SizedBox(height: 12),
              if (_type == DiaryEntryType.milestone) ...[
                Wrap(
                  spacing: 7,
                  runSpacing: 7,
                  children: [
                    for (final m in visible)
                      TagPill(
                        label: m.title,
                        dense: true,
                        isActive: _code == m.code,
                        onTap: () => setState(() {
                          _code = m.code;
                          _customMilestone.clear();
                        }),
                      ),
                  ],
                ),
                if (unachieved.length > 5)
                  TextButton(
                    onPressed: () => setState(() => _showAll = !_showAll),
                    child: Text(_showAll ? '收起' : '展开更多'),
                  ),
                TextField(
                  controller: _customMilestone,
                  maxLength: 20,
                  decoration: const InputDecoration(
                    labelText: '自定义里程碑（可选）',
                    hintText: '例如：第一次叫妈妈',
                  ),
                  onChanged: (_) => setState(() => _code = null),
                ),
              ] else
                TextField(
                  controller: _title,
                  maxLength: 40,
                  decoration: const InputDecoration(
                    labelText: '标题',
                    hintText: '想对宝宝说的话',
                  ),
                ),
              TextField(
                controller: _content,
                maxLines: 4,
                maxLength: 500,
                decoration: const InputDecoration(
                  labelText: '正文（可选）',
                  hintText: '记录当时的经过和心情',
                ),
              ),
              const SizedBox(height: 4),
              Row(
                children: [
                  TextButton.icon(
                    onPressed: _pickDate,
                    icon: const Icon(Icons.event_rounded, size: 18),
                    label: Text(formatDateLabel(_date)),
                  ),
                  const Spacer(),
                  TextButton.icon(
                    onPressed: _photos.length >= 3 ? null : _addPhotos,
                    icon: const Icon(Icons.add_photo_alternate_outlined,
                        size: 18),
                    label: Text('配图 ${_photos.length}/3'),
                  ),
                ],
              ),
              if (_photos.isNotEmpty)
                Wrap(
                  spacing: 6,
                  runSpacing: 6,
                  children: [
                    for (final photo in _photos)
                      Stack(
                        children: [
                          ClipRRect(
                            borderRadius: BorderRadius.circular(10),
                            child: _photoThumb(photo, palette),
                          ),
                          Positioned(
                            top: 2,
                            right: 2,
                            child: GestureDetector(
                              onTap: () => setState(() => _photos = _photos
                                  .where((p) =>
                                      p.storageObjectId !=
                                      photo.storageObjectId)
                                  .toList()),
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
              const SizedBox(height: 12),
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

  Widget _photoThumb(MediaAttachment photo, AppPalette palette) {
    final url = photo.url ?? '';
    final cacheWidth = (68 * MediaQuery.devicePixelRatioOf(context)).round();
    if (url.isNotEmpty) {
      return Image.network(
        url,
        width: 68,
        height: 68,
        fit: BoxFit.cover,
        cacheWidth: cacheWidth,
        errorBuilder: (_, __, ___) => _localThumb(photo, palette),
      );
    }
    return _localThumb(photo, palette);
  }

  Widget _localThumb(MediaAttachment photo, AppPalette palette) {
    final bytes = photo.localBytes;
    if (bytes == null) {
      return Container(
        width: 68,
        height: 68,
        color: palette.bgDeep,
        child: Icon(Icons.image_outlined, color: palette.muted),
      );
    }
    return Image.memory(
      bytes,
      width: 68,
      height: 68,
      fit: BoxFit.cover,
      cacheWidth: (68 * MediaQuery.devicePixelRatioOf(context)).round(),
    );
  }

  Future<void> _pickDate() async {
    final picked = await showDatePicker(
      context: context,
      initialDate: _date,
      firstDate: DateTime(2000),
      lastDate: DateTime.now().add(const Duration(days: 1)),
    );
    if (picked != null) setState(() => _date = picked);
  }
}
