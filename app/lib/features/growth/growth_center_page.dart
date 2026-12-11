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
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/features/care/growth_curve_page.dart';
import 'package:dear_baby/features/care/growth_sheet.dart';
import 'package:dear_baby/features/growth/album_view.dart';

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
  final _albumKey = GlobalKey<AlbumSegmentState>();
  final _milestoneKey = GlobalKey<MilestoneSegmentState>();
  final _fabKey = GlobalKey();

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
              key: _fabKey,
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
        _openAlbumAddMenu();
        break;
    }
  }

  Future<void> _openAlbumAddMenu() async {
    final fabBox = _fabKey.currentContext?.findRenderObject() as RenderBox?;
    final overlayBox =
        Overlay.of(context).context.findRenderObject() as RenderBox?;
    if (fabBox == null || overlayBox == null) return;
    final fabTopLeft = fabBox.localToGlobal(Offset.zero, ancestor: overlayBox);
    final choice = await showMenu<String>(
      context: context,
      position: RelativeRect.fromRect(
        Rect.fromLTWH(
          fabTopLeft.dx,
          fabTopLeft.dy,
          fabBox.size.width,
          fabBox.size.height,
        ),
        Offset.zero & overlayBox.size,
      ),
      items: const [
        PopupMenuItem<String>(
          value: 'camera',
          child: Row(
            children: [
              Icon(Icons.photo_camera_outlined, size: 20),
              SizedBox(width: 10),
              Text('拍照'),
            ],
          ),
        ),
        PopupMenuItem<String>(
          value: 'video',
          child: Row(
            children: [
              Icon(Icons.videocam_outlined, size: 20),
              SizedBox(width: 10),
              Text('拍视频'),
            ],
          ),
        ),
        PopupMenuItem<String>(
          value: 'gallery',
          child: Row(
            children: [
              Icon(Icons.photo_library_outlined, size: 20),
              SizedBox(width: 10),
              Text('从相册上传'),
            ],
          ),
        ),
      ],
    );
    if (choice == null || !mounted) return;
    await _albumKey.currentState?.pickAndUpload(source: choice);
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
    final store = StoreProvider.read(context);
    setState(() {
      _loading = !store.hasDiaryCache;
      _error = null;
    });
    try {
      // Cache-first: the build below already renders store.diaryEntries, so
      // refreshing the store in place fills the list without a re-list flash.
      await store.refreshFromServer();
      await store.refreshMilestoneCatalogNow();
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
    final saved = await showModalBottomSheet<bool>(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.transparent,
      builder: (_) => DiaryEditorSheet(
        milestones: StoreProvider.read(context).milestoneCatalog,
      ),
    );
    if (saved == true) await load();
  }

  Future<void> _openEdit(DiaryEntry entry) async {
    final saved = await showModalBottomSheet<bool>(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.transparent,
      builder: (_) => DiaryEditorSheet(
        milestones: StoreProvider.read(context).milestoneCatalog,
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
    final palette = AppPalette.of(context);
    final entries = _visible(StoreProvider.of(context).diaryEntries);
    if (_loading && entries.isEmpty) {
      return const Center(child: CircularProgressIndicator());
    }
    if (_error != null && entries.isEmpty) {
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
    final photos = entry.photos.take(4).toList();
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
                        child: photo.isVideo
                            ? const _DiaryVideoTile(size: 64)
                            : Image.network(
                                photo.url,
                                width: 64,
                                height: 64,
                                fit: BoxFit.cover,
                                cacheWidth: (64 *
                                        MediaQuery.devicePixelRatioOf(context))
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
              const SizedBox(height: 6),
              Text(
                _diaryMediaSummary(entry.photos),
                style: TextStyle(fontSize: 11, color: palette.muted),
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

  Future<MediaAttachment?> _uploadMedia(XFile file, String contentType) async {
    final store = StoreProvider.of(context);
    final isVideo = contentType.startsWith('video/');
    if (await file.length() > 50 * 1024 * 1024) {
      if (mounted) {
        showToast(context, isVideo ? '视频超过 50MB，请换一个' : '文件超过 50MB，请换一个');
      }
      return null;
    }
    final bytes = await file.readAsBytes();
    try {
      final objectId = await store.api.uploadDiaryPhoto(
        babyId: store.baby.id,
        bytes: bytes,
        contentType: contentType,
      );
      return MediaAttachment(
        storageObjectId: objectId,
        contentType: contentType,
        sizeBytes: bytes.length,
        // Images use the local bytes for their in-sheet preview; videos render
        // a poster tile instead, so do not keep a 50MB buffer alive.
        localBytes: isVideo ? null : bytes,
        mediaType: isVideo ? 'video' : 'image',
      );
    } on ApiException catch (e) {
      if (mounted) {
        showToast(
          context,
          e.code == 'FILE_TOO_LARGE'
              ? (isVideo ? '视频超过 50MB，请换一个' : '文件超过 50MB，请换一个')
              : e.message,
        );
      }
      return null;
    } catch (_) {
      if (mounted) showToast(context, isVideo ? '视频上传失败，请重试' : '照片上传失败，请重试');
      return null;
    }
  }

  Future<void> _pickCamera() async {
    if (_imageFull || _mediaFull) return;
    try {
      final file = await ImagePicker().pickImage(
        source: ImageSource.camera,
        imageQuality: 82,
        maxWidth: 1600,
      );
      if (file == null) return;
      final att = await _uploadMedia(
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
      final att = await _uploadMedia(file, contentType);
      if (att != null && mounted) setState(() => _photos = [..._photos, att]);
    } catch (_) {
      if (mounted) showToast(context, '无法打开相机，请检查系统权限');
    }
  }

  Future<void> _pickFromAlbum() async {
    final remaining = 3 - _imageCount;
    if (remaining <= 0 || _mediaFull) return;
    try {
      final files = await ImagePicker().pickMultiImage(
        limit: remaining,
        imageQuality: 82,
        maxWidth: 1600,
      );
      if (files.isEmpty || !mounted) return;
      final added = <MediaAttachment>[];
      for (final file in files.take(remaining)) {
        final att = await _uploadMedia(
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
                ],
              ),
              const SizedBox(height: 2),
              Text(
                '图片 $_imageCount/3 · 视频 $_videoCount/1',
                style: TextStyle(fontSize: 12, color: palette.muted),
              ),
              const SizedBox(height: 2),
              Row(
                children: [
                  Expanded(
                    child: TextButton.icon(
                      onPressed:
                          _imageFull || _mediaFull ? null : _pickCamera,
                      style: TextButton.styleFrom(
                        padding: const EdgeInsets.symmetric(horizontal: 2),
                        minimumSize: const Size(0, 40),
                        tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                      ),
                      icon: const Icon(Icons.camera_alt_outlined, size: 18),
                      label: const Text('拍照', style: TextStyle(fontSize: 12.5)),
                    ),
                  ),
                  Expanded(
                    child: TextButton.icon(
                      onPressed:
                          _videoFull || _mediaFull ? null : _pickVideo,
                      style: TextButton.styleFrom(
                        padding: const EdgeInsets.symmetric(horizontal: 2),
                        minimumSize: const Size(0, 40),
                        tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                      ),
                      icon: const Icon(Icons.videocam_outlined, size: 18),
                      label: const Text('拍视频',
                          style: TextStyle(fontSize: 12.5)),
                    ),
                  ),
                  Expanded(
                    child: TextButton.icon(
                      onPressed:
                          _imageFull || _mediaFull ? null : _pickFromAlbum,
                      style: TextButton.styleFrom(
                        padding: const EdgeInsets.symmetric(horizontal: 2),
                        minimumSize: const Size(0, 40),
                        tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                      ),
                      icon: const Icon(Icons.photo_library_outlined, size: 18),
                      label: const Text('从相册上传',
                          style: TextStyle(fontSize: 12.5)),
                    ),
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
    if (photo.isVideo) return const _DiaryVideoTile(size: 68);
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
