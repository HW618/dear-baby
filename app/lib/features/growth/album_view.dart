import 'dart:async';
import 'dart:io';

import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:gal/gal.dart';
import 'package:image_picker/image_picker.dart';
import 'package:path_provider/path_provider.dart';
import 'package:uuid/uuid.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/cdn_image.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/utils/system_settings.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/features/growth/album_import_controller.dart';
import 'package:dear_baby/features/growth/album_import_sheet.dart';
import 'package:dear_baby/features/growth/video_playback_guard.dart';

/// A camera or gallery pick that has not been uploaded yet. The bytes stay on
/// the device until the user confirms the preview or the edit sheet.
class PendingAlbumMedia {
  const PendingAlbumMedia({
    required this.bytes,
    required this.contentType,
    required this.mediaType,
    required this.takenAt,
  });

  final Uint8List bytes;
  final String contentType;
  final String mediaType;
  final DateTime takenAt;

  bool get isVideo => mediaType == 'video';
}

enum _PreviewAction { save, edit, retake, cancel }

enum _LightboxActionType { edit, delete }

class _LightboxAction {
  const _LightboxAction(this.type, this.item);

  final _LightboxActionType type;
  final AlbumItem item;
}

String _guessContentType(String name, {bool video = false}) {
  final lower = name.toLowerCase();
  if (lower.endsWith('.png')) return 'image/png';
  if (lower.endsWith('.webp')) return 'image/webp';
  if (lower.endsWith('.mov')) return 'video/quicktime';
  if (lower.endsWith('.mp4')) return 'video/mp4';
  return video ? 'video/mp4' : 'image/jpeg';
}

/// Shows the local preview for one or more picks. Uploading starts only when
/// the user taps "保存到相册" or confirms the edit sheet.
Future<bool> showAlbumMediaDrafts(
  BuildContext context,
  List<PendingAlbumMedia> drafts, {
  Future<PendingAlbumMedia?> Function()? onRetake,
}) async {
  if (drafts.isEmpty) return false;
  final store = StoreProvider.read(context);
  if (store.isDemoMode) {
    showToast(context, '演示模式暂不支持上传相册，请连接服务器后使用');
    return false;
  }

  var current = List<PendingAlbumMedia>.from(drafts);
  while (true) {
    if (!context.mounted) return false;
    final action = await showModalBottomSheet<_PreviewAction>(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      backgroundColor: Colors.transparent,
      builder: (_) => _LocalMediaPreviewSheet(
        media: current,
        canRetake: current.length == 1 && onRetake != null,
      ),
    );
    if (!context.mounted || action == null || action == _PreviewAction.cancel) {
      return false;
    }
    if (action == _PreviewAction.retake) {
      final next = await onRetake!();
      if (next == null) return false;
      current = [next];
      continue;
    }
    if (action == _PreviewAction.edit) {
      return openAlbumEditorForDraft(context, current.first);
    }
    return _uploadDrafts(context, store, current);
  }
}

/// Opens the unified photo edit sheet for a not-yet-uploaded pick.
Future<bool> openAlbumEditorForDraft(
  BuildContext context,
  PendingAlbumMedia draft,
) async {
  final store = StoreProvider.read(context);
  await store.ensureMilestoneCatalogLoaded();
  if (!context.mounted) return false;
  final saved = await showModalBottomSheet<bool>(
    context: context,
    isScrollControlled: true,
    useSafeArea: true,
    backgroundColor: Colors.transparent,
    builder: (_) => AlbumEditSheet(
      pending: draft,
      milestones: StoreProvider.read(context)
          .milestoneCatalog
          .where((m) => !m.achieved)
          .toList(growable: false),
    ),
  );
  return saved == true;
}

Future<bool> _uploadDrafts(
  BuildContext context,
  AppStore store,
  List<PendingAlbumMedia> drafts,
) async {
  final uploaded = <AlbumItem>[];
  String? failure;
  await _runBusy(context, () async {
    for (final draft in drafts) {
      try {
        final item = await store.api.uploadAlbumItem(
          babyId: store.baby.id,
          bytes: draft.bytes,
          contentType: draft.contentType,
          mediaType: draft.mediaType,
          takenAt: draft.takenAt,
        );
        uploaded.add(item);
      } on ApiException catch (e) {
        failure = e.code == 'FILE_TOO_LARGE' ? '这张照片过大，请换一张' : e.message;
        break;
      } catch (_) {
        failure = '上传失败，请重试';
        break;
      }
    }
  });
  if (uploaded.isNotEmpty) store.mergeAlbumItems(uploaded);
  if (context.mounted) {
    showToast(
      context,
      failure ??
          (uploaded.length > 1 ? '已保存 ${uploaded.length} 张到相册' : '已保存到相册'),
    );
  }
  return uploaded.isNotEmpty;
}

Future<T> _runBusy<T>(BuildContext context, Future<T> Function() task) async {
  final navigator = Navigator.of(context, rootNavigator: true);
  unawaited(
    showDialog<void>(
      context: context,
      barrierDismissible: false,
      builder: (_) => const _BusyDialog(),
    ),
  );
  try {
    return await task();
  } finally {
    if (navigator.canPop()) navigator.pop();
  }
}

class _BusyDialog extends StatelessWidget {
  const _BusyDialog();

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return Dialog(
      backgroundColor: palette.card,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(20)),
      child: const Padding(
        padding: EdgeInsets.symmetric(horizontal: 28, vertical: 24),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            SizedBox(
              width: 22,
              height: 22,
              child: CircularProgressIndicator(strokeWidth: 2.4),
            ),
            SizedBox(width: 14),
            Text('正在上传…'),
          ],
        ),
      ),
    );
  }
}

class _LocalMediaPreviewSheet extends StatelessWidget {
  const _LocalMediaPreviewSheet({
    required this.media,
    required this.canRetake,
  });

  final List<PendingAlbumMedia> media;
  final bool canRetake;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final single = media.length == 1;
    final first = media.first;
    return Container(
      constraints:
          BoxConstraints(maxHeight: MediaQuery.sizeOf(context).height * .9),
      decoration: BoxDecoration(
        color: palette.bg,
        borderRadius: const BorderRadius.vertical(top: Radius.circular(28)),
      ),
      child: SafeArea(
        top: false,
        child: SingleChildScrollView(
          padding: const EdgeInsets.fromLTRB(16, 10, 16, 16),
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
                          single ? '拍好了' : '已选择 ${media.length} 张',
                          style: TextStyle(
                            fontSize: 21,
                            fontWeight: FontWeight.w700,
                            color: palette.ink,
                          ),
                        ),
                        const SizedBox(height: 3),
                        Text(
                          single
                              ? '保存到相册，或先补标题、说明和里程碑'
                              : '确认后将这 ${media.length} 张照片存入宝贝相册',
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
                    onPressed: () =>
                        Navigator.of(context).pop(_PreviewAction.cancel),
                    style: IconButton.styleFrom(
                      backgroundColor: palette.coralSoft,
                      foregroundColor: palette.coralInk,
                      minimumSize: const Size(44, 44),
                    ),
                    icon: const Icon(Icons.close_rounded, size: 22),
                  ),
                ],
              ),
              const SizedBox(height: 12),
              if (single)
                _singlePreview(first, palette)
              else
                _multiPreview(context, palette),
              const SizedBox(height: 12),
              if (single) ...[
                Row(
                  children: [
                    Expanded(
                      child: _PreviewButton(
                        label: '保存到相册',
                        background: palette.coral,
                        foreground: palette.onCoral,
                        onTap: () =>
                            Navigator.of(context).pop(_PreviewAction.save),
                      ),
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: _PreviewButton(
                        label: '编辑',
                        background: palette.coralSoft,
                        foreground: palette.coralInk,
                        onTap: () =>
                            Navigator.of(context).pop(_PreviewAction.edit),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 8),
                Row(
                  children: [
                    if (canRetake)
                      Expanded(
                        child: _PreviewButton(
                          label: '重拍',
                          background: palette.bgDeep,
                          foreground: palette.muted,
                          onTap: () =>
                              Navigator.of(context).pop(_PreviewAction.retake),
                        ),
                      ),
                    if (canRetake) const SizedBox(width: 8),
                    Expanded(
                      child: _PreviewButton(
                        label: '取消',
                        background: palette.bgDeep,
                        foreground: palette.muted,
                        onTap: () =>
                            Navigator.of(context).pop(_PreviewAction.cancel),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 10),
                Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Icon(Icons.info_outline_rounded,
                        size: 13, color: palette.muted2),
                    const SizedBox(width: 5),
                    Expanded(
                      child: Text(
                        '不进入编辑时，照片会原样保存到宝贝相册，之后仍可补写说明或里程碑。',
                        style: TextStyle(
                          fontSize: 10,
                          height: 1.5,
                          color: palette.muted,
                        ),
                      ),
                    ),
                  ],
                ),
              ] else
                Row(
                  children: [
                    Expanded(
                      child: _PreviewButton(
                        label: '保存到相册',
                        background: palette.coral,
                        foreground: palette.onCoral,
                        onTap: () =>
                            Navigator.of(context).pop(_PreviewAction.save),
                      ),
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: _PreviewButton(
                        label: '取消',
                        background: palette.bgDeep,
                        foreground: palette.muted,
                        onTap: () =>
                            Navigator.of(context).pop(_PreviewAction.cancel),
                      ),
                    ),
                  ],
                ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _singlePreview(PendingAlbumMedia media, AppPalette palette) {
    return ClipRRect(
      borderRadius: BorderRadius.circular(18),
      child: Container(
        height: 280,
        width: double.infinity,
        color: palette.bgDeep,
        child: media.isVideo
            ? const _VideoTile()
            : Image.memory(
                media.bytes,
                fit: BoxFit.contain,
                cacheWidth: 1080,
              ),
      ),
    );
  }

  Widget _multiPreview(BuildContext context, AppPalette palette) {
    return GridView.builder(
      shrinkWrap: true,
      physics: const NeverScrollableScrollPhysics(),
      itemCount: media.length,
      gridDelegate: const SliverGridDelegateWithFixedCrossAxisCount(
        crossAxisCount: 3,
        mainAxisSpacing: 6,
        crossAxisSpacing: 6,
      ),
      itemBuilder: (context, index) {
        final item = media[index];
        return ClipRRect(
          borderRadius: BorderRadius.circular(14),
          child: Container(
            color: palette.bgDeep,
            child: item.isVideo
                ? const _VideoTile()
                : Image.memory(item.bytes, fit: BoxFit.cover, cacheWidth: 320),
          ),
        );
      },
    );
  }
}

class _PreviewButton extends StatelessWidget {
  const _PreviewButton({
    required this.label,
    required this.background,
    required this.foreground,
    required this.onTap,
  });

  final String label;
  final Color background;
  final Color foreground;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return TextButton(
      onPressed: onTap,
      style: TextButton.styleFrom(
        backgroundColor: background,
        foregroundColor: foreground,
        minimumSize: const Size(0, 48),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(14)),
      ),
      child: Text(label,
          style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w700)),
    );
  }
}

/// Baby album grid: month groups, multi-select batch delete, full-screen
/// lightbox and the unified photo edit sheet.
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
  bool _loading = false;
  bool _busy = false;
  String? _error;
  bool _selecting = false;

  Future<void> load() async {
    if (!mounted) return;
    final store = StoreProvider.read(context);
    setState(() {
      _loading = !store.hasAlbumCache;
      _error = null;
    });
    try {
      await store.refreshGrowthCenter();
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

  /// Picks media into local drafts. Nothing is uploaded until the preview is
  /// confirmed with 保存到相册 or the edit sheet is saved.
  Future<void> pickLocal({required String source}) async {
    if (!widget.canEdit) {
      showToast(context, '当前身份为只读，无法上传照片');
      return;
    }
    final store = StoreProvider.read(context);
    if (store.isDemoMode) {
      showToast(context, '演示模式暂不支持上传相册，请连接服务器后使用');
      return;
    }
    final List<PendingAlbumMedia> drafts;
    try {
      if (source == 'gallery') {
        var info = store.activeServerInfo;
        if (info == null && store.hasServerProfile) {
          // Capabilities are probed asynchronously at startup/login; wait for
          // one probe instead of degrading to the legacy 9-image picker.
          info = (await store.refreshActiveServer(silent: true))?.info;
          if (!mounted) return;
        }
        if (info == null && store.hasServerProfile) {
          // The probe failed (network down, or the server identity changed
          // and needs a manual reconnect in settings). Do not silently
          // degrade to the legacy presigned path, whose direct-to-storage
          // URL is typically unreachable from a phone.
          showToast(context, '服务器状态确认失败，请检查网络，或在设置中重新连接服务器');
          return;
        }
        final tusReady = info?.capabilities.tusUpload ?? false;
        if (tusReady) {
          final controller = AlbumImportController(api: store.api);
          final items = await _runBusy(
            context,
            () => controller.pick(limit: AlbumImportController.maxBatchSize),
          );
          if (!mounted) return;
          if (items.isEmpty) {
            if (controller.lastSkippedCount > 0) {
              showToast(
                context,
                '已跳过 ${controller.lastSkippedCount} 个文件：仅支持 JPG/PNG/WebP 图片与 MP4/MOV 视频，且单个不超过 50MB',
              );
            }
            return;
          }
          final queued = await showAlbumImportSheet(context, items);
          if (queued) widget.onChanged?.call();
          return;
        }
        // V1.2 servers have no resumable upload endpoint yet: keep the legacy
        // presigned path and its 9-item batch limit instead of failing.
        if (!store.hasServerProfile) {
          showToast(context, '请先连接家庭服务器再上传相册');
          return;
        }
        showToast(context, '当前服务器尚未启用断点续传，本批最多 9 张');
        final files = await ImagePicker().pickMultiImage(limit: 9);
        drafts = await _toDrafts(files.take(9).toList(growable: false));
      } else {
        final draft = await _pickOne(source);
        drafts = draft == null ? const [] : [draft];
      }
    } catch (_) {
      if (mounted) showToast(context, '无法打开相机或相册，请检查系统权限');
      return;
    }
    if (drafts.isEmpty || !mounted) return;
    final saved = await showAlbumMediaDrafts(
      context,
      drafts,
      onRetake: source == 'gallery'
          ? null
          : () async {
              try {
                return await _pickOne(source);
              } catch (_) {
                if (mounted) showToast(context, '无法打开相机，请检查系统权限');
                return null;
              }
            },
    );
    if (saved) widget.onChanged?.call();
  }

  /// Legacy presigned batch for servers that do not advertise TUS yet.
  Future<List<PendingAlbumMedia>> _toDrafts(List<XFile> files) async {
    final drafts = <PendingAlbumMedia>[];
    for (final file in files) {
      if (await file.length() > 50 * 1024 * 1024) {
        if (mounted) showToast(context, '文件超过 50MB，请换一个');
        continue;
      }
      final bytes = await file.readAsBytes();
      if (bytes.isEmpty) continue;
      final contentType = file.mimeType ?? _guessContentType(file.name);
      drafts.add(PendingAlbumMedia(
        bytes: bytes,
        contentType: contentType,
        mediaType: contentType.startsWith('video/') ? 'video' : 'image',
        takenAt: DateTime.now(),
      ));
    }
    return drafts;
  }

  Future<PendingAlbumMedia?> _pickOne(String source) async {
    final store = StoreProvider.read(context);
    final picker = ImagePicker();
    XFile? picked;
    final isVideo = source == 'video';
    await store.setPendingCameraAction(isVideo ? 'album_video' : 'album_photo');
    try {
      picked = isVideo
          ? await picker.pickVideo(source: ImageSource.camera)
          : await picker.pickImage(source: ImageSource.camera);
      if (picked == null &&
          !kIsWeb &&
          defaultTargetPlatform == TargetPlatform.android) {
        try {
          final lost = await picker.retrieveLostData();
          if (!lost.isEmpty) picked = lost.file;
        } catch (_) {}
      }
    } finally {
      await store.clearPendingCameraAction();
    }
    if (picked == null) return null;
    if (await picked.length() > 50 * 1024 * 1024) {
      if (mounted) showToast(context, '文件超过 50MB，请换一个');
      return null;
    }
    final bytes = await picked.readAsBytes();
    if (bytes.isEmpty) return null;
    final contentType =
        picked.mimeType ?? _guessContentType(picked.name, video: isVideo);
    return PendingAlbumMedia(
      bytes: bytes,
      contentType: contentType,
      mediaType:
          isVideo || contentType.startsWith('video/') ? 'video' : 'image',
      takenAt: DateTime.now(),
    );
  }

  void _exitSelection() {
    setState(() {
      _selecting = false;
      _selected.clear();
    });
  }

  Future<void> _deleteSelected() async {
    if (_selected.isEmpty) return;
    final store = StoreProvider.read(context);
    final hasVideo = store.albumItems
        .where((item) => _selected.contains(item.id))
        .any((item) => item.isVideo);
    final confirmed = await showConfirmDialog(
      context,
      title: hasVideo
          ? '删除 ${_selected.length} 项？'
          : '删除 ${_selected.length} 张照片？',
      message: '家人也将看不到，且无法恢复。已关联的里程碑文字会保留。',
      confirmText: '删除',
      danger: true,
    );
    if (!confirmed || !mounted) return;
    final toDelete = _selected.toList();
    setState(() => _busy = true);
    try {
      final count = await store.api.batchDeleteAlbumItems(
        store.baby.id,
        toDelete,
      );
      if (!mounted) return;
      _exitSelection();
      store.removeAlbumItemsFromCache(toDelete);
      widget.onChanged?.call();
      if (mounted) showToast(context, '已删除 $count ${hasVideo ? '项' : '张'}');
    } on ApiException catch (e) {
      if (mounted) showToast(context, e.message);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _openDetail(List<AlbumItem> items, int index) async {
    final action = await showGeneralDialog<_LightboxAction>(
      context: context,
      barrierDismissible: true,
      barrierLabel: '关闭',
      barrierColor: Colors.black.withValues(alpha: .95),
      transitionDuration: const Duration(milliseconds: 180),
      pageBuilder: (_, __, ___) => const SizedBox.shrink(),
      transitionBuilder: (_, animation, __, ___) => FadeTransition(
        opacity: animation,
        child: _AlbumLightbox(
          items: items,
          initialIndex: index,
          canEdit: widget.canEdit,
        ),
      ),
    );
    if (!mounted || action == null) return;
    if (action.type == _LightboxActionType.edit) {
      await _edit(action.item);
    } else {
      await _deleteOne(action.item);
    }
  }

  Future<void> _deleteOne(AlbumItem item) async {
    final confirmed = await showConfirmDialog(
      context,
      title: item.isVideo ? '删除这个视频？' : '删除这张照片？',
      message: '家人也将看不到，且无法恢复。已关联的里程碑文字会保留。',
      confirmText: '删除',
      danger: true,
    );
    if (!confirmed || !mounted) return;
    final store = StoreProvider.read(context);
    try {
      await store.api.deleteAlbumItem(store.baby.id, item.id);
      store.removeAlbumItemsFromCache([item.id]);
      widget.onChanged?.call();
      if (mounted) showToast(context, item.isVideo ? '视频已删除' : '照片已删除');
    } on ApiException catch (e) {
      if (mounted) showToast(context, e.message);
    }
  }

  Future<void> _edit(AlbumItem item) async {
    final store = StoreProvider.read(context);
    await store.ensureMilestoneCatalogLoaded();
    if (!mounted) return;
    final saved = await showModalBottomSheet<bool>(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      backgroundColor: Colors.transparent,
      builder: (_) => AlbumEditSheet(
        item: item,
        milestones: StoreProvider.read(context)
            .milestoneCatalog
            .where((m) => !m.achieved)
            .toList(growable: false),
      ),
    );
    if (saved == true) {
      widget.onChanged?.call();
    }
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final items = StoreProvider.of(context).albumItems;
    if (_loading && items.isEmpty) {
      return const _AlbumSkeleton();
    }
    if (_error != null) {
      return _AlbumState(
        icon: Icons.wifi_off_rounded,
        title: '网络不太稳定',
        body: '相册没能加载出来，检查网络后再试一次。',
        actionLabel: '重新加载',
        onAction: load,
      );
    }
    if (items.isEmpty) {
      return RefreshIndicator(
        onRefresh: load,
        color: palette.coral,
        child: ListView(
          physics: const AlwaysScrollableScrollPhysics(),
          padding: const EdgeInsets.fromLTRB(16, 18, 16, 24),
          children: [
            _AlbumState(
              icon: Icons.image_outlined,
              title: '相册还是空的',
              body: '上传第一张照片，把每个月的样子留在这里。',
              actionLabel: widget.canEdit ? '添加第一张照片' : null,
              onAction:
                  widget.canEdit ? () => pickLocal(source: 'gallery') : null,
            ),
          ],
        ),
      );
    }
    return Stack(
      children: [
        RefreshIndicator(
          onRefresh: load,
          color: palette.coral,
          child: _buildGroupedGrid(palette, items),
        ),
        if (_busy)
          const Positioned.fill(
            child: ColoredBox(
              color: Colors.black26,
              child: Center(child: CircularProgressIndicator()),
            ),
          ),
      ],
    );
  }

  Widget _buildGroupedGrid(AppPalette palette, List<AlbumItem> items) {
    final groups = <String, List<AlbumItem>>{};
    for (final item in items) {
      // `taken_month` is computed by the server in the shooting location's
      // time zone; fall back to the device-local date for older payloads.
      final month = item.takenMonth;
      final monthParts = month.split('-');
      final serverYear =
          monthParts.length == 2 ? int.tryParse(monthParts[0]) : null;
      final serverMonth =
          monthParts.length == 2 ? int.tryParse(monthParts[1]) : null;
      final key = (serverYear != null && serverMonth != null)
          ? '$serverYear年$serverMonth月'
          : '${item.takenAt.year}年${item.takenAt.month}月';
      groups.putIfAbsent(key, () => []).add(item);
    }
    final keys = groups.keys.toList()
      ..sort((a, b) => _monthKey(b).compareTo(_monthKey(a)));
    final selectedCount = _selected.length;
    // V1.3 albums mix photos and videos; 「张」 only fits a photo-only batch.
    String countLabel(int count, List<AlbumItem> group) =>
        '$count ${group.any((item) => item.mediaType == 'video') ? '项' : '张'}';
    return CustomScrollView(
      physics: const AlwaysScrollableScrollPhysics(),
      slivers: [
        SliverToBoxAdapter(
          child: Padding(
            padding: const EdgeInsets.fromLTRB(16, 8, 10, 2),
            child: Row(
              children: [
                Expanded(
                  child: Text(
                    '共 ${countLabel(items.length, items)} · 点击查看',
                    style: TextStyle(fontSize: 10.5, color: palette.muted),
                  ),
                ),
                if (widget.canEdit)
                  TextButton(
                    onPressed: () {
                      if (_selecting) {
                        _exitSelection();
                      } else {
                        setState(() => _selecting = true);
                      }
                    },
                    style: TextButton.styleFrom(
                      foregroundColor: palette.coralInk,
                      minimumSize: const Size(48, 40),
                    ),
                    child: Text(_selecting ? '取消' : '选择'),
                  ),
              ],
            ),
          ),
        ),
        if (_selecting)
          SliverToBoxAdapter(
            child: Padding(
              padding: const EdgeInsets.fromLTRB(16, 4, 16, 4),
              child: Container(
                padding: const EdgeInsets.fromLTRB(12, 6, 6, 6),
                decoration: BoxDecoration(
                  color: palette.card,
                  borderRadius: BorderRadius.circular(14),
                  border: Border.all(color: palette.line),
                ),
                child: Row(
                  children: [
                    Expanded(
                      child: Text(
                        '已选择 ${countLabel(selectedCount, items)}',
                        style: TextStyle(
                          fontSize: 11,
                          fontWeight: FontWeight.w700,
                          color: palette.muted,
                        ),
                      ),
                    ),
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
                      style: TextButton.styleFrom(
                        backgroundColor: palette.coralSoft,
                        foregroundColor: palette.coralInk,
                        minimumSize: const Size(0, 40),
                        padding: const EdgeInsets.symmetric(horizontal: 12),
                      ),
                      child: Text(
                        selectedCount == items.length ? '取消全选' : '全选',
                        style: const TextStyle(
                            fontSize: 11.5, fontWeight: FontWeight.w700),
                      ),
                    ),
                    const SizedBox(width: 6),
                    TextButton(
                      onPressed:
                          selectedCount == 0 || _busy ? null : _deleteSelected,
                      style: TextButton.styleFrom(
                        backgroundColor: palette.coralSoft,
                        foregroundColor: palette.coralInk,
                        disabledForegroundColor: palette.muted,
                        minimumSize: const Size(0, 40),
                        padding: const EdgeInsets.symmetric(horizontal: 12),
                      ),
                      child: Text(
                        selectedCount == 0 ? '删除' : '删除 ($selectedCount)',
                        style: const TextStyle(
                            fontSize: 11.5, fontWeight: FontWeight.w700),
                      ),
                    ),
                  ],
                ),
              ),
            ),
          ),
        for (final key in keys) ...[
          SliverToBoxAdapter(
            child: Padding(
              padding: const EdgeInsets.fromLTRB(16, 14, 16, 7),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.baseline,
                textBaseline: TextBaseline.alphabetic,
                children: [
                  Text(
                    key,
                    style: TextStyle(
                      fontSize: 13,
                      fontWeight: FontWeight.w800,
                      color: palette.ink,
                    ),
                  ),
                  const SizedBox(width: 7),
                  Text(
                    countLabel(groups[key]!.length, groups[key]!),
                    style: TextStyle(fontSize: 10, color: palette.muted),
                  ),
                ],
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
          _openDetail(
            StoreProvider.read(context).albumItems,
            StoreProvider.read(context)
                .albumItems
                .indexWhere((e) => e.id == item.id),
          );
        }
      },
      onLongPress: widget.canEdit && !_selecting
          ? () => setState(() {
                _selecting = true;
                _selected.add(item.id);
              })
          : null,
      child: Stack(
        fit: StackFit.expand,
        children: [
          ClipRRect(
            borderRadius: BorderRadius.circular(14),
            child: Stack(
              fit: StackFit.expand,
              children: [
                if (item.isVideo)
                  Stack(
                    fit: StackFit.expand,
                    children: [
                      if (item.hasThumb)
                        ManagedCachedImage(
                          url: item.thumbUrl!,
                          babyId: item.babyId,
                          partition: AppStore.cachePartitionThumb,
                          logicalWidth: MediaQuery.sizeOf(context).width / 3,
                          maxWidth: 640,
                          fit: BoxFit.cover,
                          cacheWidth: (MediaQuery.sizeOf(context).width /
                                  3 *
                                  MediaQuery.devicePixelRatioOf(context))
                              .round(),
                          errorBuilder: (_, __, ___) =>
                              const _VideoTile(iconSize: 30),
                        )
                      else
                        Container(
                          color: palette.bgDeep,
                          child: const _VideoTile(iconSize: 30),
                        ),
                      if (item.hasThumb)
                        const Center(
                          child: Icon(
                            Icons.play_circle_fill_rounded,
                            color: Color(0xE6FFFFFF),
                            size: 32,
                          ),
                        ),
                      if (item.durationSec != null && item.durationSec! > 0)
                        Positioned(
                          right: 5,
                          bottom: 5,
                          child: Container(
                            padding: const EdgeInsets.symmetric(
                                horizontal: 5, vertical: 1),
                            decoration: BoxDecoration(
                              color: const Color(0xB318110E),
                              borderRadius: BorderRadius.circular(99),
                            ),
                            child: Text(
                              '${item.durationSec! ~/ 60}:${(item.durationSec! % 60).toString().padLeft(2, '0')}',
                              style: const TextStyle(
                                color: Color(0xFFFFF9F2),
                                fontSize: 8.5,
                                fontWeight: FontWeight.w700,
                              ),
                            ),
                          ),
                        ),
                    ],
                  )
                else
                  ManagedCachedImage(
                    url: item.previewUrl,
                    babyId: item.babyId,
                    partition: item.hasThumb
                        ? AppStore.cachePartitionThumb
                        : AppStore.cachePartitionOriginal,
                    logicalWidth: MediaQuery.sizeOf(context).width / 3,
                    maxWidth: 640,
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
                  left: 5,
                  bottom: 5,
                  right: 5,
                  child: Align(
                    alignment: Alignment.centerLeft,
                    child: Container(
                      padding: const EdgeInsets.symmetric(
                          horizontal: 6, vertical: 1),
                      decoration: BoxDecoration(
                        color: const Color(0x942B1A12),
                        borderRadius: BorderRadius.circular(99),
                      ),
                      child: Text(
                        item.displayTitle,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(
                          color: Color(0xFFFFF9F2),
                          fontSize: 8.5,
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                    ),
                  ),
                ),
                if (item.milestoneLinked && !_selecting)
                  Positioned(
                    top: 5,
                    right: 5,
                    child: Container(
                      padding: const EdgeInsets.symmetric(
                          horizontal: 5, vertical: 1),
                      decoration: BoxDecoration(
                        color: palette.coral,
                        borderRadius: BorderRadius.circular(99),
                      ),
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          const Icon(Icons.check_rounded,
                              size: 10, color: Colors.white),
                          Text(
                            '里程碑',
                            style: TextStyle(
                              fontSize: 8.5,
                              fontWeight: FontWeight.w700,
                              color: palette.onCoral,
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
              ],
            ),
          ),
          if (selected)
            Positioned.fill(
              child: IgnorePointer(
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    borderRadius: BorderRadius.circular(14),
                    border: Border.all(color: palette.coral, width: 3),
                  ),
                ),
              ),
            ),
          if (_selecting)
            Positioned(
              top: 5,
              right: 5,
              child: Container(
                width: 22,
                height: 22,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  color: selected ? palette.coral : const Color(0x382B1A12),
                  border: Border.all(
                    color: const Color(0xFFFFF9F2),
                    width: 2.5,
                  ),
                ),
                child: selected
                    ? const Icon(Icons.check_rounded,
                        size: 13, color: Colors.white)
                    : null,
              ),
            ),
        ],
      ),
    );
  }
}

class _VideoTile extends StatelessWidget {
  const _VideoTile({this.iconSize = 44});

  final double iconSize;

  @override
  Widget build(BuildContext context) {
    return Container(
      color: const Color(0xFF2B1A12),
      alignment: Alignment.center,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(Icons.play_circle_fill_rounded,
              color: Colors.white, size: iconSize),
          const SizedBox(height: 2),
          const Text(
            '视频',
            style: TextStyle(
              fontSize: 10,
              fontWeight: FontWeight.w700,
              color: Colors.white,
            ),
          ),
        ],
      ),
    );
  }
}

class _AlbumState extends StatelessWidget {
  const _AlbumState({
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

class _AlbumSkeleton extends StatelessWidget {
  const _AlbumSkeleton();

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    Widget box(double height) => Container(
          height: height,
          decoration: BoxDecoration(
            color: palette.bgDeep,
            borderRadius: BorderRadius.circular(14),
          ),
        );
    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 14, 16, 24),
      children: [
        for (var i = 0; i < 3; i++)
          Padding(
            padding: const EdgeInsets.only(bottom: 12),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                box(12),
                const SizedBox(height: 8),
                box(82),
              ],
            ),
          ),
      ],
    );
  }
}

enum _GalleryPermissionAction { openSettings, retry }

class _AlbumLightbox extends StatefulWidget {
  const _AlbumLightbox({
    required this.items,
    required this.initialIndex,
    required this.canEdit,
  });

  final List<AlbumItem> items;
  final int initialIndex;
  final bool canEdit;

  @override
  State<_AlbumLightbox> createState() => _AlbumLightboxState();
}

class _AlbumLightboxState extends State<_AlbumLightbox> {
  late int _index = widget.initialIndex.clamp(0, widget.items.length - 1);
  late final PageController _pageController = PageController(initialPage: _index);
  final Set<String> _loadedOriginals = {};
  final Map<String, CancelToken> _downloadTokens = {};
  final Map<String, ({int received, int total})> _originalProgress = {};
  final Map<int, TransformationController> _zoomControllers = {};
  final Set<String> _urlRefreshAttempted = {};
  bool _immersive = false;
  String? _cachedPath;
  bool _cacheBusy = false;
  bool _savingToAlbum = false;
  bool _zoomLocked = false;

  AlbumItem get _item => widget.items[_index];

  CancelToken _tokenFor(String itemId) =>
      _downloadTokens.putIfAbsent(itemId, () => CancelToken());

  void _cancelDownloadsExcept(String? keepItemId) {
    for (final entry in _downloadTokens.entries.toList()) {
      if (entry.key == keepItemId) continue;
      entry.value.cancel('page changed');
      _downloadTokens.remove(entry.key);
      _originalProgress.remove(entry.key);
    }
  }

  TransformationController _zoomControllerFor(int page) =>
      _zoomControllers.putIfAbsent(page, () => TransformationController());

  void _syncZoomLock(int page) {
    final locked = _zoomControllerFor(page).value.getMaxScaleOnAxis() > 1.01;
    if (locked != _zoomLocked) setState(() => _zoomLocked = locked);
  }

  void _toggleZoom(int page) {
    final controller = _zoomControllerFor(page);
    final scale = controller.value.getMaxScaleOnAxis();
    if (scale > 1.5) {
      controller.value = Matrix4.identity();
      if (_zoomLocked) setState(() => _zoomLocked = false);
      return;
    }
    final size = MediaQuery.sizeOf(context);
    controller.value = Matrix4.identity()
      ..translate(size.width / 2, size.height / 2)
      ..scale(2.0)
      ..translate(-size.width / 2, -size.height / 2);
    if (!_zoomLocked) setState(() => _zoomLocked = true);
  }

  @override
  void initState() {
    super.initState();
    _cachedPath = StoreProvider.read(context).resolveCachedMediaPath(_item.url);
  }

  @override
  void dispose() {
    _cancelDownloadsExcept(null);
    for (final controller in _zoomControllers.values) {
      controller.dispose();
    }
    _pageController.dispose();
    super.dispose();
  }

  void _onPageChanged(int next) {
    if (next < 0 || next >= widget.items.length) return;
    // Leaving a page discards its unfinished original download (V1.4 §6.2)
    // and resets any pinch zoom so the new page starts unscaled.
    _cancelDownloadsExcept(widget.items[next].id);
    for (final controller in _zoomControllers.values) {
      controller.value = Matrix4.identity();
    }
    setState(() {
      _index = next;
      _immersive = false;
      _zoomLocked = false;
      _cachedPath =
          StoreProvider.read(context).resolveCachedMediaPath(_item.url);
    });
  }

  void _go(int delta) {
    final next = _index + delta;
    if (next < 0 || next >= widget.items.length) return;
    _pageController.animateToPage(
      next,
      duration: const Duration(milliseconds: 220),
      curve: Curves.easeOut,
    );
  }

  /// Copies [sourcePath] to a temp file named `宝宝相册_YYYYMMDD_标题.ext`
  /// (illegal filename characters stripped, id short-code as fallback).
  static Future<String> _namedGalleryCopy(
    String sourcePath,
    AlbumItem item,
  ) async {
    try {
      final source = File(sourcePath);
      if (!await source.exists()) return sourcePath;
      final dot = sourcePath.lastIndexOf('.');
      final ext = dot > 0 && sourcePath.length - dot <= 5
          ? sourcePath.substring(dot).toLowerCase()
          : (item.isVideo ? '.mp4' : '.jpg');
      final taken = item.takenAt.toLocal();
      final datePart =
          '${taken.year}${taken.month.toString().padLeft(2, '0')}${taken.day.toString().padLeft(2, '0')}';
      var label = (item.title ?? '')
          .replaceAll(RegExp(r'[\\/:*?"<>|\s]+'), '_')
          .trim();
      if (label.runes.length > 24) {
        label = String.fromCharCodes(label.runes.take(24));
      }
      if (label.isEmpty) {
        label = item.id.length > 8 ? item.id.substring(0, 8) : item.id;
      }
      final dir = await getTemporaryDirectory();
      final target = File('${dir.path}/宝宝相册_${datePart}_$label$ext');
      if (source.path != target.path) {
        await source.copy(target.path);
      }
      return target.path;
    } catch (_) {
      return sourcePath;
    }
  }

  Future<void> _play([AlbumItem? target]) async {
    final item = _fresh(target ?? _item);
    await openGuardedVideoPlayback(
      context,
      url: item.url,
      sizeBytes: item.sizeBytes,
      localPath: item.id == _item.id ? _cachedPath : null,
      title: item.title,
    );
  }

  /// V1.4 §6.2: a failed original download usually means the signed URL
  /// expired; re-sign once per item and rebuild with the fresh URL instead
  /// of retrying the stale one.
  Future<void> _refreshExpiredUrl(String itemId) async {
    setState(() => _originalProgress.remove(itemId));
    if (!_urlRefreshAttempted.add(itemId)) return;
    final refreshed =
        await StoreProvider.read(context).forceRefreshMediaURLs();
    if (mounted && refreshed) setState(() {});
  }

  /// Latest store copy of [item]: lightbox pages hold a snapshot, while
  /// signed URLs may have been re-signed since it was opened.
  AlbumItem _fresh(AlbumItem item) =>
      StoreProvider.read(context).albumItemById(item.id) ?? item;

  /// Downloads [item]'s original into the managed cache. When the download
  /// fails the signed URL is re-signed once and retried (V1.4 §6.2).
  Future<String?> _downloadOriginal(AlbumItem item) async {
    final store = StoreProvider.read(context);
    Future<String?> attempt(AlbumItem target) {
      if (target.isVideo) {
        if (target.id == _item.id && _cachedPath != null) {
          // The file may have been LRU-evicted while this lightbox stayed
          // open; never hand a dead path to the player or the gallery.
          if (File(_cachedPath!).existsSync()) {
            return Future.value(_cachedPath);
          }
          _cachedPath = null;
        }
        return store.cacheVideo(target);
      }
      return store.ensureImageCached(
        target.babyId,
        store.resolveMediaUrl(target.url),
        partition: AppStore.cachePartitionOriginal,
      );
    }

    final path = await attempt(_fresh(item));
    if (path != null || !mounted) return path;
    if (!await store.forceRefreshMediaURLs() || !mounted) return null;
    return attempt(_fresh(item));
  }

  /// Saves the original photo/video to the system photo album (V1.4 §6.6).
  /// Downloads into the managed cache first when needed, then hands the
  /// local file to the platform gallery.
  Future<void> _saveToAlbum() async {
    if (_savingToAlbum) return;
    setState(() => _savingToAlbum = true);
    var retry = false;
    try {
      final item = _item;
      final path = await _downloadOriginal(item);
      if (!mounted) return;
      if (path == null) {
        showToast(context, '保存失败，请稍后重试');
        return;
      }
      if (item.isVideo && item.id == _item.id) {
        setState(() => _cachedPath = path);
      }
      var granted = await Gal.hasPermission();
      if (!granted) granted = await Gal.requestPermission();
      if (!mounted) return;
      if (!granted) {
        final action = await _showGalleryPermissionGuide();
        if (!mounted) return;
        if (action == _GalleryPermissionAction.openSettings &&
            !await openAppSystemSettings() &&
            mounted) {
          showToast(context, '无法打开系统设置，请手动开启相册权限');
        }
        retry = action == _GalleryPermissionAction.retry;
        return;
      }
      // Hand the gallery a friendly file name (宝宝相册_日期_标题) instead
      // of the managed cache's hash-based internal name (V1.4 §6.6).
      final galleryPath = await _namedGalleryCopy(path, item);
      try {
        if (item.isVideo) {
          await Gal.putVideo(galleryPath);
        } else {
          await Gal.putImage(galleryPath);
        }
      } finally {
        if (galleryPath != path) unawaited(_deleteQuietly(galleryPath));
      }
      if (mounted) showToast(context, '已保存到手机相册');
    } catch (_) {
      if (mounted) showToast(context, '保存失败，请稍后重试');
    } finally {
      if (mounted) setState(() => _savingToAlbum = false);
      if (retry && mounted) unawaited(_saveToAlbum());
    }
  }

  static Future<void> _deleteQuietly(String path) async {
    try {
      await File(path).delete();
    } catch (_) {}
  }

  Future<_GalleryPermissionAction?> _showGalleryPermissionGuide() {
    final palette = AppPalette.of(context);
    return showDialog<_GalleryPermissionAction>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        backgroundColor: palette.card,
        shape:
            RoundedRectangleBorder(borderRadius: BorderRadius.circular(24)),
        title: Text(
          '需要相册权限',
          style: TextStyle(
            fontSize: 18,
            fontWeight: FontWeight.w700,
            color: palette.ink,
          ),
        ),
        content: Text(
          '保存到手机相册需要相册写入权限。请在系统设置中允许「亲亲宝贝」访问相册，然后点「重试」。',
          style: TextStyle(fontSize: 14, color: palette.muted, height: 1.65),
        ),
        actionsPadding: const EdgeInsets.fromLTRB(16, 0, 16, 14),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(dialogContext).pop(),
            style: TextButton.styleFrom(foregroundColor: palette.muted),
            child: const Text('取消'),
          ),
          TextButton(
            onPressed: () => Navigator.of(dialogContext)
                .pop(_GalleryPermissionAction.retry),
            style: TextButton.styleFrom(foregroundColor: palette.coral),
            child: const Text('重试'),
          ),
          FilledButton(
            onPressed: () => Navigator.of(dialogContext)
                .pop(_GalleryPermissionAction.openSettings),
            style: FilledButton.styleFrom(
              backgroundColor: palette.coral,
              minimumSize: const Size(88, 44),
            ),
            child: const Text('去设置'),
          ),
        ],
      ),
    );
  }

  Future<void> _cacheVideo() async {
    if (_cacheBusy) return;
    setState(() => _cacheBusy = true);
    try {
      final path = await StoreProvider.read(context).cacheVideo(_item);
      if (!mounted) return;
      setState(() => _cachedPath = path);
      showToast(context, path == null ? '缓存失败，请稍后重试' : '视频已缓存到本机');
    } catch (_) {
      if (mounted) showToast(context, '缓存失败，请稍后重试');
    } finally {
      if (mounted) setState(() => _cacheBusy = false);
    }
  }

  Future<void> _removeCache() async {
    if (_cacheBusy) return;
    setState(() => _cacheBusy = true);
    try {
      await StoreProvider.read(context).removeCachedVideo(_item);
      if (!mounted) return;
      setState(() => _cachedPath = null);
      showToast(context, '已移除本机缓存');
    } finally {
      if (mounted) setState(() => _cacheBusy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final item = _item;
    final palette = AppPalette.of(context);
    final hasDetail = item.displayTitle.isNotEmpty ||
        (item.description ?? '').trim().isNotEmpty ||
        (item.message ?? '').trim().isNotEmpty;
    final originalProgress = _originalProgress[item.id];
    final showOriginalProgress = !_immersive &&
        !item.isVideo &&
        originalProgress != null &&
        originalProgress.total > 0 &&
        originalProgress.received < originalProgress.total;
    return Material(
      color: const Color(0xF218110E),
      child: SafeArea(
        child: Padding(
          padding: const EdgeInsets.fromLTRB(16, 8, 16, 12),
          child: Column(
            children: [
              if (!_immersive)
                Row(
                  children: [
                    Text(
                      '${_index + 1} / ${widget.items.length}',
                      style: const TextStyle(
                        fontSize: 12,
                        fontWeight: FontWeight.w700,
                        color: Color(0xFFFFF9F2),
                      ),
                    ),
                    const Spacer(),
                    IconButton(
                      onPressed: () => Navigator.of(context).pop(),
                      style: IconButton.styleFrom(
                        backgroundColor: const Color(0x24FFF9F2),
                        foregroundColor: const Color(0xFFFFF9F2),
                        minimumSize: const Size(44, 44),
                      ),
                      icon: const Icon(Icons.close_rounded),
                    ),
                  ],
                ),
              Expanded(
                child: Stack(
                  children: [
                    PageView.builder(
                  controller: _pageController,
                  // While a photo is zoomed in, horizontal drags belong to
                  // the InteractiveViewer (pan), not page flipping.
                  physics: _zoomLocked
                      ? const NeverScrollableScrollPhysics()
                      : null,
                  itemCount: widget.items.length,
                  onPageChanged: _onPageChanged,
                  itemBuilder: (context, pageIdx) {
                    final pageItem = _fresh(widget.items[pageIdx]);
                    final showOriginal = !pageItem.hasThumb ||
                        _loadedOriginals.contains(pageItem.id);
                    final displayUrl =
                        showOriginal ? pageItem.url : pageItem.thumbUrl!;
                    final page = Center(
                      child: pageItem.isVideo
                          ? GestureDetector(
                              onTap: () => _play(pageItem),
                              child: ClipRRect(
                                borderRadius: BorderRadius.circular(18),
                                child: SizedBox(
                                  width: 240,
                                  height: 240,
                                  child: Stack(
                                    fit: StackFit.expand,
                                    children: [
                                      if (pageItem.hasThumb)
                                        ManagedCachedImage(
                                          url: pageItem.thumbUrl!,
                                          babyId: pageItem.babyId,
                                          partition:
                                              AppStore.cachePartitionThumb,
                                          logicalWidth: 240,
                                          maxWidth: 960,
                                          fit: BoxFit.cover,
                                          errorBuilder: (_, __, ___) =>
                                              const _VideoTile(iconSize: 64),
                                        )
                                      else
                                        const _VideoTile(iconSize: 64),
                                      if (pageItem.hasThumb)
                                        const Center(
                                          child: Icon(
                                            Icons.play_circle_fill_rounded,
                                            color: Color(0xE6FFFFFF),
                                            size: 64,
                                          ),
                                        ),
                                    ],
                                  ),
                                ),
                              ),
                            )
                          : GestureDetector(
                              onTap: () {
                                if (!showOriginal) {
                                  setState(
                                      () => _loadedOriginals.add(pageItem.id));
                                } else {
                                  setState(() => _immersive = !_immersive);
                                }
                              },
                              onDoubleTap: () => _toggleZoom(pageIdx),
                              child: InteractiveViewer(
                                transformationController:
                                    _zoomControllerFor(pageIdx),
                                onInteractionUpdate: (_) =>
                                    _syncZoomLock(pageIdx),
                                onInteractionEnd: (_) =>
                                    _syncZoomLock(pageIdx),
                                child: ManagedCachedImage(
                                  url: displayUrl,
                                  babyId: pageItem.babyId,
                                  partition: showOriginal
                                      ? AppStore.cachePartitionOriginal
                                      : AppStore.cachePartitionThumb,
                                  logicalWidth:
                                      MediaQuery.sizeOf(context).width,
                                  maxWidth: showOriginal ? 2048 : 960,
                                  fit: BoxFit.contain,
                                  cacheWidth: showOriginal
                                      ? null
                                      : (MediaQuery.sizeOf(context).width *
                                              MediaQuery.devicePixelRatioOf(
                                                  context))
                                          .round(),
                                  cancelToken: showOriginal
                                      ? _tokenFor(pageItem.id)
                                      : null,
                                  onDownloadFailed: showOriginal
                                      ? () => _refreshExpiredUrl(pageItem.id)
                                      : null,
                                  onDownloadProgress: showOriginal
                                      ? (received, total) {
                                          if (!mounted) return;
                                          // Rebuild at most once per whole
                                          // percent; per-chunk setState would
                                          // rebuild the whole PageView.
                                          final prev =
                                              _originalProgress[pageItem.id];
                                          final pct = total > 0
                                              ? received * 100 ~/ total
                                              : 0;
                                          if (prev != null &&
                                              prev.total > 0 &&
                                              prev.received * 100 ~/
                                                      prev.total ==
                                                  pct &&
                                              received != total) {
                                            return;
                                          }
                                          setState(() => _originalProgress[
                                              pageItem.id] = (
                                              received: received,
                                              total: total,
                                            ));
                                        }
                                      : null,
                                  errorBuilder: (_, __, ___) => const Icon(
                                    Icons.broken_image_outlined,
                                    color: Color(0xFFFFF9F2),
                                    size: 44,
                                  ),
                                ),
                              ),
                            ),
                    );
                    if (pageItem.isVideo) return page;
                    // Taps on the black area around the photo toggle
                    // immersive mode (V1.4 §6.4); the photo's own tap wins.
                    return GestureDetector(
                      behavior: HitTestBehavior.opaque,
                      onTap: () => setState(() => _immersive = !_immersive),
                      child: page,
                    );
                  },
                    ),
                    if (!item.isVideo &&
                        item.hasThumb &&
                        !_loadedOriginals.contains(item.id))
                      const Positioned(
                        top: 8,
                        left: 8,
                        child: DecoratedBox(
                          decoration: BoxDecoration(
                            color: Color(0x8C18110E),
                            borderRadius:
                                BorderRadius.all(Radius.circular(99)),
                          ),
                          child: Padding(
                            padding: EdgeInsets.symmetric(
                                horizontal: 9, vertical: 4),
                            child: Text(
                              '预览图',
                              style: TextStyle(
                                fontSize: 10.5,
                                fontWeight: FontWeight.w700,
                                color: Color(0xFFFFF9F2),
                              ),
                            ),
                          ),
                        ),
                      ),
                  ],
                ),
              ),
              if (showOriginalProgress)
                Padding(
                  padding: const EdgeInsets.fromLTRB(4, 6, 4, 8),
                  child: Row(
                    children: [
                      const Text(
                        '原图加载中',
                        style: TextStyle(
                          fontSize: 11.5,
                          fontWeight: FontWeight.w700,
                          color: Color(0xFFFFF9F2),
                        ),
                      ),
                      const SizedBox(width: 10),
                      Expanded(
                        child: LinearProgressIndicator(
                          value: originalProgress.total > 0
                              ? originalProgress.received /
                                  originalProgress.total
                              : null,
                          color: palette.coral,
                          backgroundColor: const Color(0x24FFF9F2),
                        ),
                      ),
                      const SizedBox(width: 10),
                      Text(
                        '${(originalProgress.received * 100 ~/ originalProgress.total)}% · ${formatMediaSize(originalProgress.received)} / ${formatMediaSize(originalProgress.total)}',
                        style: const TextStyle(
                          fontSize: 10.5,
                          color: Color(0xD1FFF9F2),
                        ),
                      ),
                    ],
                  ),
                ),
              if (!_immersive && !item.isVideo)
                Padding(
                  padding: const EdgeInsets.only(bottom: 6),
                  child: Wrap(
                    spacing: 8,
                    runSpacing: 8,
                    crossAxisAlignment: WrapCrossAlignment.center,
                    children: [
                      if (item.hasThumb &&
                          !_loadedOriginals.contains(item.id))
                        _LightboxButton(
                          label: item.sizeBytes > 0
                              ? '查看原图 · ${formatMediaSize(item.sizeBytes)}'
                              : '查看原图',
                          icon: Icons.hd_outlined,
                          onTap: () =>
                              setState(() => _loadedOriginals.add(item.id)),
                        ),
                      _LightboxButton(
                        label: _savingToAlbum ? '保存中…' : '保存到相册',
                        icon: Icons.save_alt_outlined,
                        onTap: _savingToAlbum ? null : _saveToAlbum,
                      ),
                    ],
                  ),
                ),
              if (!_immersive && hasDetail)
                Container(
                  width: double.infinity,
                  constraints: BoxConstraints(
                    maxHeight: MediaQuery.sizeOf(context).height * .34,
                  ),
                  margin: const EdgeInsets.only(top: 4),
                  padding: const EdgeInsets.fromLTRB(12, 10, 12, 10),
                  decoration: BoxDecoration(
                    color: const Color(0x14FFF9F2),
                    borderRadius: BorderRadius.circular(14),
                  ),
                  child: SingleChildScrollView(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Row(
                          children: [
                            Expanded(
                              child: Text(
                                item.displayTitle,
                                style: const TextStyle(
                                  fontSize: 14,
                                  fontWeight: FontWeight.w800,
                                  color: Color(0xFFFFF9F2),
                                ),
                              ),
                            ),
                            if (item.milestoneLinked)
                              Container(
                                padding: const EdgeInsets.symmetric(
                                    horizontal: 7, vertical: 2),
                                decoration: BoxDecoration(
                                  color: palette.coral,
                                  borderRadius: BorderRadius.circular(99),
                                ),
                                child: Text(
                                  '里程碑',
                                  style: TextStyle(
                                    fontSize: 9,
                                    fontWeight: FontWeight.w800,
                                    color: palette.onCoral,
                                  ),
                                ),
                              ),
                          ],
                        ),
                        if ((item.description ?? '').trim().isNotEmpty) ...[
                          const SizedBox(height: 4),
                          Text(
                            item.description!.trim(),
                            style: const TextStyle(
                              fontSize: 11.5,
                              height: 1.6,
                              color: Color(0xCCFFF9F2),
                            ),
                          ),
                        ],
                        if ((item.message ?? '').trim().isNotEmpty) ...[
                          const SizedBox(height: 8),
                          Container(
                            width: double.infinity,
                            padding: const EdgeInsets.fromLTRB(10, 8, 10, 8),
                            decoration: BoxDecoration(
                              color: const Color(0x29E9895B),
                              borderRadius: const BorderRadius.only(
                                topRight: Radius.circular(10),
                                bottomRight: Radius.circular(10),
                              ),
                              border: Border(
                                left:
                                    BorderSide(color: palette.coral, width: 3),
                              ),
                            ),
                            child: Text(
                              '「${item.message!.trim()}」',
                              style: const TextStyle(
                                fontSize: 11.5,
                                height: 1.6,
                                color: Color(0xFFFFF9F2),
                              ),
                            ),
                          ),
                        ],
                      ],
                    ),
                  ),
                ),
              if (!_immersive)
              Row(
                children: [
                  IconButton(
                    onPressed: _index == 0 ? null : () => _go(-1),
                    style: IconButton.styleFrom(
                      backgroundColor: const Color(0x24FFF9F2),
                      foregroundColor: const Color(0xFFFFF9F2),
                      disabledForegroundColor: const Color(0x4DFFF9F2),
                      minimumSize: const Size(48, 48),
                    ),
                    icon: const Icon(Icons.chevron_left_rounded),
                  ),
                  Expanded(
                    child: Text(
                      [
                        formatDateLabel(item.takenAt),
                        item.displayTitle,
                        if (item.locationLabel.isNotEmpty) item.locationLabel,
                      ].join(' · '),
                      textAlign: TextAlign.center,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: const TextStyle(
                        fontSize: 12,
                        color: Color(0xD1FFF9F2),
                      ),
                    ),
                  ),
                  IconButton(
                    onPressed:
                        _index >= widget.items.length - 1 ? null : () => _go(1),
                    style: IconButton.styleFrom(
                      backgroundColor: const Color(0x24FFF9F2),
                      foregroundColor: const Color(0xFFFFF9F2),
                      disabledForegroundColor: const Color(0x4DFFF9F2),
                      minimumSize: const Size(48, 48),
                    ),
                    icon: const Icon(Icons.chevron_right_rounded),
                  ),
                ],
              ),
              if (item.isVideo) ...[
                const SizedBox(height: 8),
                Wrap(
                  spacing: 8,
                  runSpacing: 8,
                  crossAxisAlignment: WrapCrossAlignment.center,
                  children: [
                    _LightboxButton(label: '在线播放', onTap: _play),
                    _LightboxButton(
                      label: _savingToAlbum ? '保存中…' : '保存到相册',
                      icon: Icons.save_alt_outlined,
                      onTap: _savingToAlbum ? null : _saveToAlbum,
                    ),
                    if (_cachedPath == null)
                      _LightboxButton(
                        label: _cacheBusy ? '缓存中…' : '缓存到本机',
                        onTap: _cacheBusy ? null : _cacheVideo,
                      )
                    else ...[
                      const Text(
                        '已缓存到本机',
                        style: TextStyle(
                          fontSize: 11.5,
                          fontWeight: FontWeight.w700,
                          color: Color(0xFFBFE6C8),
                        ),
                      ),
                      _LightboxButton(
                        label: '移除缓存',
                        danger: true,
                        onTap: _cacheBusy ? null : _removeCache,
                      ),
                    ],
                  ],
                ),
              ],
              if (!_immersive && widget.canEdit) ...[
                const SizedBox(height: 10),
                Row(
                  children: [
                    Expanded(
                      child: _LightboxButton(
                        label: item.isVideo ? '编辑视频' : '编辑照片',
                        icon: Icons.edit_outlined,
                        onTap: () => Navigator.of(context).pop(
                          _LightboxAction(_LightboxActionType.edit, item),
                        ),
                      ),
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: _LightboxButton(
                        label: item.isVideo ? '删除视频' : '删除照片',
                        icon: Icons.close_rounded,
                        danger: true,
                        onTap: () => Navigator.of(context).pop(
                          _LightboxAction(_LightboxActionType.delete, item),
                        ),
                      ),
                    ),
                  ],
                ),
              ],
            ],
          ),
        ),
      ),
    );
  }
}

class _LightboxButton extends StatelessWidget {
  const _LightboxButton({
    required this.label,
    this.icon,
    this.onTap,
    this.danger = false,
  });

  final String label;
  final IconData? icon;
  final VoidCallback? onTap;
  final bool danger;

  @override
  Widget build(BuildContext context) {
    return TextButton(
      onPressed: onTap,
      style: TextButton.styleFrom(
        backgroundColor:
            danger ? const Color(0x47B94A3B) : const Color(0x24FFF9F2),
        foregroundColor: const Color(0xFFFFF9F2),
        minimumSize: const Size(0, 44),
        padding: const EdgeInsets.symmetric(horizontal: 14),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (icon != null) ...[
            Icon(icon, size: 17),
            const SizedBox(width: 6),
          ],
          Text(label,
              style:
                  const TextStyle(fontSize: 12, fontWeight: FontWeight.w700)),
        ],
      ),
    );
  }
}

/// Unified album edit sheet. Field order is fixed: preview → milestone →
/// title → description → message, matching the V1.2 prototype.
class AlbumEditSheet extends StatefulWidget {
  const AlbumEditSheet({
    super.key,
    this.item,
    this.pending,
    required this.milestones,
  }) : assert(item != null || pending != null);

  final AlbumItem? item;
  final PendingAlbumMedia? pending;
  final List<MilestoneItem> milestones;

  @override
  State<AlbumEditSheet> createState() => _AlbumEditSheetState();
}

class _AlbumEditSheetState extends State<AlbumEditSheet> {
  late final TextEditingController _title;
  late final TextEditingController _description;
  late final TextEditingController _message;
  late final TextEditingController _customMilestone;
  late final TextEditingController _city;
  late final TextEditingController _district;
  late DateTime _takenAt;
  bool _milestoneOn = false;
  String? _milestoneCode;
  bool _showAllMilestones = false;
  bool _busy = false;

  AlbumItem? get _existing => widget.item;
  PendingAlbumMedia? get _pending => widget.pending;
  bool get _isVideo => _existing?.isVideo ?? _pending?.mediaType == 'video';

  @override
  void initState() {
    super.initState();
    final item = widget.item;
    _title = TextEditingController(text: item?.title ?? '');
    _description = TextEditingController(text: item?.description ?? '');
    _message = TextEditingController(text: item?.message ?? '');
    _customMilestone = TextEditingController();
    _city = TextEditingController(text: item?.city ?? '');
    _district = TextEditingController(text: item?.district ?? '');
    _takenAt = item?.takenAt ?? widget.pending!.takenAt;
    _milestoneOn = item?.milestoneLinked ?? false;
  }

  @override
  void dispose() {
    _title.dispose();
    _description.dispose();
    _message.dispose();
    _customMilestone.dispose();
    _city.dispose();
    _district.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    final store = StoreProvider.of(context);
    if (_description.text.trim().length > 500) {
      showToast(context, '说明最多 500 字');
      return;
    }
    if (_message.text.trim().length > 200) {
      showToast(context, '写给宝宝的话最多 200 字');
      return;
    }
    final custom = _customMilestone.text.trim();
    final wantsMilestone = _milestoneOn;
    final linked = _existing?.milestoneLinked ?? false;
    MilestoneItem? milestone;
    for (final m in widget.milestones) {
      if (m.code == _milestoneCode) {
        milestone = m;
        break;
      }
    }
    final milestoneKey = milestone?.title ?? custom;
    if (wantsMilestone && !linked) {
      if (milestoneKey.isEmpty) {
        showToast(context, '请选择一个里程碑或填写自定义里程碑');
        return;
      }
      if (custom.length > 20) {
        showToast(context, '自定义里程碑最多 20 字');
        return;
      }
    }
    final typedTitle = _title.text.trim();
    if (typedTitle.length > 40) {
      showToast(context, '标题最多 40 字');
      return;
    }
    final title = typedTitle.isNotEmpty
        ? typedTitle
        : (wantsMilestone ? milestoneKey : '');
    final finalTitle = title.isNotEmpty ? title : (_isVideo ? '新视频' : '新照片');
    final city = _city.text.trim();
    final district = _district.text.trim();
    final existingCity = _existing?.city?.trim() ?? '';
    final existingDistrict = _existing?.district?.trim() ?? '';
    final locationChanged = _existing == null ||
        city != existingCity ||
        district != existingDistrict;
    final locationSource = !locationChanged
        ? null
        : ((city.isNotEmpty || district.isNotEmpty) ? 'manual' : 'none');

    setState(() => _busy = true);
    try {
      var updated = _existing;
      if (_existing == null) {
        updated = await store.api.uploadAlbumItem(
          babyId: store.baby.id,
          bytes: _pending!.bytes,
          contentType: _pending!.contentType,
          mediaType: _pending!.mediaType,
          takenAt: _takenAt,
          title: finalTitle,
          description: _description.text.trim(),
          message: _message.text.trim(),
          city: city,
          district: district,
          locationSource: locationSource ?? 'none',
        );
        if (wantsMilestone && milestoneKey.isNotEmpty) {
          final entry = await store.api.createDiaryEntry(
            store.baby.id,
            id: const Uuid().v4(),
            entryType: DiaryEntryType.milestone,
            catalogCode: milestone?.code,
            entryDate: _takenAt,
            title: milestoneKey,
            content: _description.text.trim().isEmpty
                ? _message.text.trim()
                : _description.text.trim(),
            albumRefs: [updated.id],
          );
          store.mergeDiaryEntries([entry]);
          updated = updated.copyWith(milestoneLinked: true);
        }
      } else {
        updated = await store.api.updateAlbumItem(
          store.baby.id,
          _existing!,
          takenAt: _takenAt,
          takenOffsetMinutes:
              _existing!.takenOffsetMinutes ?? _takenAt.timeZoneOffset.inMinutes,
          title: finalTitle,
          description: _description.text.trim(),
          message: _message.text.trim(),
          city: city,
          district: district,
          locationSource: locationSource,
        );
        if (wantsMilestone && !linked && milestoneKey.isNotEmpty) {
          final entry = await store.api.createDiaryEntry(
            store.baby.id,
            id: const Uuid().v4(),
            entryType: DiaryEntryType.milestone,
            catalogCode: milestone?.code,
            entryDate: _takenAt,
            title: milestoneKey,
            content: _description.text.trim().isEmpty
                ? _message.text.trim()
                : _description.text.trim(),
            albumRefs: [updated.id],
          );
          store.mergeDiaryEntries([entry]);
          updated = updated.copyWith(milestoneLinked: true);
        } else if (!wantsMilestone && linked) {
          final current = updated;
          final linkedEntry = store.diaryEntries
              .where((e) => e.albumRefs.contains(current.id))
              .toList(growable: false);
          for (final entry in linkedEntry) {
            final refs =
                entry.albumRefs.where((id) => id != current.id).toList();
            final patched = await store.api.updateDiaryEntry(
              store.baby.id,
              entry.copyWith(albumRefs: refs),
              albumRefs: refs,
            );
            store.mergeDiaryEntries([patched]);
          }
          updated = current.copyWith(milestoneLinked: false);
        }
      }
      store.mergeAlbumItems([updated]);
      if (!mounted) return;
      Navigator.pop(context, true);
      showToast(
        context,
        wantsMilestone
            ? '已保存，并同步到里程碑'
            : (_isVideo ? '视频信息已保存' : '照片信息已保存'),
      );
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
          BoxConstraints(maxHeight: MediaQuery.sizeOf(context).height * .9),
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
                          _isVideo ? '编辑这个视频' : '编辑这张照片',
                          style: TextStyle(
                            fontSize: 21,
                            fontWeight: FontWeight.w700,
                            color: palette.ink,
                          ),
                        ),
                        const SizedBox(height: 3),
                        Text(
                          '标题写地点或正在做什么，说明写经过，想说的话放在最后',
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
                    onPressed: () => Navigator.of(context).pop(false),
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
                    _preview(palette),
                    const SizedBox(height: 12),
                    _LabeledField(
                      label: '拍摄时间',
                      child: Row(
                        children: [
                          Expanded(
                            child: InkWell(
                              borderRadius: BorderRadius.circular(12),
                              onTap: _pickDate,
                              child: InputDecorator(
                                decoration: const InputDecoration(
                                  suffixIcon: Icon(
                                      Icons.calendar_today_outlined,
                                      size: 18),
                                ),
                                child: Text(
                                  '${_takenAt.year}/${twoDigits(_takenAt.month)}/${twoDigits(_takenAt.day)}',
                                  style: TextStyle(
                                      fontSize: 14, color: palette.ink),
                                ),
                              ),
                            ),
                          ),
                          const SizedBox(width: 8),
                          Expanded(
                            child: InkWell(
                              borderRadius: BorderRadius.circular(12),
                              onTap: _pickTime,
                              child: InputDecorator(
                                decoration: const InputDecoration(
                                  suffixIcon:
                                      Icon(Icons.schedule_rounded, size: 18),
                                ),
                                child: Text(
                                  '${twoDigits(_takenAt.hour)}:${twoDigits(_takenAt.minute)}',
                                  style: TextStyle(
                                      fontSize: 14, color: palette.ink),
                                ),
                              ),
                            ),
                          ),
                        ],
                      ),
                    ),
                    const SizedBox(height: 12),
                    Container(
                      padding: const EdgeInsets.all(12),
                      decoration: BoxDecoration(
                        color: palette.card,
                        borderRadius: BorderRadius.circular(16),
                        border: Border.all(color: palette.line),
                      ),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Row(
                            children: [
                              Expanded(
                                child: Column(
                                  crossAxisAlignment: CrossAxisAlignment.start,
                                  children: [
                                    Text(
                                      '设为里程碑',
                                      style: TextStyle(
                                        fontSize: 13,
                                        fontWeight: FontWeight.w800,
                                        color: palette.ink,
                                      ),
                                    ),
                                    const SizedBox(height: 1),
                                    Text(
                                      '勾选后再选事件；不勾选则只保存在相册',
                                      style: TextStyle(
                                        fontSize: 10.5,
                                        color: palette.muted,
                                      ),
                                    ),
                                  ],
                                ),
                              ),
                              Switch(
                                value: _milestoneOn,
                                activeThumbColor: palette.coral,
                                onChanged: (value) =>
                                    setState(() => _milestoneOn = value),
                              ),
                            ],
                          ),
                          if (_milestoneOn) ...[
                            const SizedBox(height: 10),
                            Wrap(
                              spacing: 6,
                              runSpacing: 6,
                              children: [
                                for (final m in visible)
                                  TagPill(
                                    label: m.title,
                                    dense: true,
                                    softActive: true,
                                    isActive: _milestoneCode == m.code,
                                    onTap: () => setState(() {
                                      _milestoneCode = m.code;
                                      _customMilestone.clear();
                                    }),
                                  ),
                              ],
                            ),
                            if (widget.milestones.length > 5) ...[
                              const SizedBox(height: 8),
                              TextButton(
                                onPressed: () => setState(() =>
                                    _showAllMilestones = !_showAllMilestones),
                                style: TextButton.styleFrom(
                                  backgroundColor: palette.bgDeep,
                                  foregroundColor: palette.coralInk,
                                  minimumSize: const Size(0, 36),
                                  padding: const EdgeInsets.symmetric(
                                      horizontal: 12),
                                ),
                                child: Text(
                                  _showAllMilestones
                                      ? '收起'
                                      : '展开更多（${widget.milestones.length - 5}）',
                                  style: const TextStyle(
                                      fontSize: 11,
                                      fontWeight: FontWeight.w700),
                                ),
                              ),
                            ],
                            const SizedBox(height: 8),
                            _LabeledField(
                              label: '自定义里程碑（可选）',
                              child: TextField(
                                controller: _customMilestone,
                                maxLength: 20,
                                decoration: const InputDecoration(
                                  hintText: '例如：第一次去海边',
                                  counterText: '',
                                ),
                                onChanged: (_) =>
                                    setState(() => _milestoneCode = null),
                              ),
                            ),
                          ],
                        ],
                      ),
                    ),
                    const SizedBox(height: 12),
                    _LabeledField(
                      label: '标题',
                      child: TextField(
                        controller: _title,
                        maxLength: 40,
                        decoration: const InputDecoration(
                          hintText: '记录地点，或宝宝正在做什么',
                          counterText: '',
                        ),
                      ),
                    ),
                    const SizedBox(height: 10),
                    Row(
                      children: [
                        Expanded(
                          child: _LabeledField(
                            label: '城市（可选）',
                            child: TextField(
                              controller: _city,
                              maxLength: 40,
                              decoration: const InputDecoration(
                                hintText: '例如：杭州',
                                counterText: '',
                              ),
                            ),
                          ),
                        ),
                        const SizedBox(width: 10),
                        Expanded(
                          child: _LabeledField(
                            label: '区县（可选）',
                            child: TextField(
                              controller: _district,
                              maxLength: 40,
                              decoration: const InputDecoration(
                                hintText: '例如：西湖区',
                                counterText: '',
                              ),
                            ),
                          ),
                        ),
                      ],
                    ),
                    const SizedBox(height: 10),
                    _LabeledField(
                      label: '说明',
                      child: TextField(
                        controller: _description,
                        maxLines: 4,
                        maxLength: 500,
                        decoration: const InputDecoration(
                          hintText: '这张照片背后的经过，写清楚之后回看更方便',
                          counterText: '',
                        ),
                      ),
                    ),
                    const SizedBox(height: 10),
                    _LabeledField(
                      label: '写给宝宝的话（可选）',
                      child: TextField(
                        controller: _message,
                        maxLines: 3,
                        maxLength: 200,
                        decoration: const InputDecoration(
                          hintText: '多年以后再看到这张照片时，想对宝宝说的话',
                          counterText: '',
                        ),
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
                  Expanded(
                    child: OutlinedButton(
                      onPressed:
                          _busy ? null : () => Navigator.of(context).pop(false),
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

  Widget _preview(AppPalette palette) {
    final item = _existing;
    final pending = _pending;
    final isVideo = item?.isVideo ?? pending!.isVideo;
    return ClipRRect(
      borderRadius: BorderRadius.circular(18),
      child: Container(
        height: 190,
        width: double.infinity,
        color: palette.bgDeep,
        child: isVideo
            ? const _VideoTile()
            : pending != null
                ? Image.memory(pending.bytes,
                    fit: BoxFit.contain, cacheWidth: 1080)
                : CdnThumbnail(
                    url: item!.previewUrl,
                    logicalWidth: MediaQuery.sizeOf(context).width,
                    maxWidth: 1080,
                    quality: 85,
                    fit: BoxFit.contain,
                    cacheWidth: (MediaQuery.sizeOf(context).width *
                            MediaQuery.devicePixelRatioOf(context))
                        .round(),
                    errorBuilder: (_, __, ___) => Icon(
                      Icons.broken_image_outlined,
                      color: palette.muted,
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
      lastDate: DateTime.now(),
    );
    if (picked != null) {
      final next = DateTime(
        picked.year,
        picked.month,
        picked.day,
        _takenAt.hour,
        _takenAt.minute,
      );
      if (next.isAfter(DateTime.now())) {
        if (mounted) showToast(context, '拍摄时间不能晚于现在');
        return;
      }
      setState(() => _takenAt = next);
    }
  }

  Future<void> _pickTime() async {
    final picked = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.fromDateTime(_takenAt),
    );
    if (picked == null) return;
    final next = DateTime(
      _takenAt.year,
      _takenAt.month,
      _takenAt.day,
      picked.hour,
      picked.minute,
    );
    if (next.isAfter(DateTime.now())) {
      if (mounted) showToast(context, '拍摄时间不能晚于现在');
      return;
    }
    setState(() => _takenAt = next);
  }
}

class _LabeledField extends StatelessWidget {
  const _LabeledField({required this.label, required this.child});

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
