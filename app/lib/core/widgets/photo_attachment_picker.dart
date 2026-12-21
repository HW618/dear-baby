import 'dart:io';
import 'dart:math' as math;

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:image_picker/image_picker.dart';

import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/cdn_image.dart';
import 'package:dear_baby/core/widgets/common.dart';

/// Record photo attachment picker matching the V1.2 prototype:
/// a bordered card with a three-column square grid, per-tile upload state,
/// and the centered "添加照片附件" source dialog.
class PhotoAttachmentPicker extends StatefulWidget {
  const PhotoAttachmentPicker({
    super.key,
    required this.photos,
    required this.babyId,
    required this.category,
    required this.upload,
    required this.onPhotosChanged,
    this.maxCount = 3,
    this.enabled = true,
  });

  final List<MediaAttachment> photos;
  final String babyId;
  final String category;
  final Future<MediaAttachment> Function({
    required String babyId,
    required String category,
    required Uint8List bytes,
    required String contentType,
  }) upload;
  final ValueChanged<List<MediaAttachment>> onPhotosChanged;
  final int maxCount;
  final bool enabled;

  @override
  State<PhotoAttachmentPicker> createState() => _PhotoAttachmentPickerState();
}

enum _DraftStatus { uploading, failed, done }

class _PhotoDraft {
  _PhotoDraft({
    required this.bytes,
    required this.contentType,
    this.attachment,
    this.status = _DraftStatus.uploading,
  });

  factory _PhotoDraft.fromAttachment(MediaAttachment photo) => _PhotoDraft(
        bytes: photo.localBytes ?? Uint8List(0),
        contentType: photo.contentType ?? 'image/jpeg',
        attachment: photo,
        status: _DraftStatus.done,
      );

  final Uint8List bytes;
  final String contentType;
  MediaAttachment? attachment;
  _DraftStatus status;
}

class _PhotoAttachmentPickerState extends State<PhotoAttachmentPicker> {
  late List<_PhotoDraft> _items;

  @override
  void initState() {
    super.initState();
    _items = widget.photos.map(_PhotoDraft.fromAttachment).toList();
  }

  @override
  void didUpdateWidget(covariant PhotoAttachmentPicker oldWidget) {
    super.didUpdateWidget(oldWidget);
    final externalIds =
        widget.photos.map((photo) => photo.storageObjectId).toList();
    final localIds =
        _donePhotos.map((photo) => photo.storageObjectId).toList();
    final hasTransient =
        _items.any((item) => item.status != _DraftStatus.done);
    if (!hasTransient && !listEquals(externalIds, localIds)) {
      _items = widget.photos.map(_PhotoDraft.fromAttachment).toList();
    }
  }

  List<MediaAttachment> get _donePhotos => [
        for (final item in _items)
          if (item.status == _DraftStatus.done && item.attachment != null)
            item.attachment!,
      ];

  int get _failedCount =>
      _items.where((item) => item.status == _DraftStatus.failed).length;

  void _emit() => widget.onPhotosChanged(_donePhotos);

  Future<void> _addPhotos() async {
    if (!widget.enabled) return;
    final remaining = widget.maxCount - _items.length;
    if (remaining <= 0) {
      showToast(context, '最多添加 ${widget.maxCount} 张照片');
      return;
    }
    final source = await _showSourceDialog();
    if (source == null || !mounted) return;

    final picker = ImagePicker();
    List<XFile> files;
    try {
      if (source == ImageSource.camera) {
        final one = await picker.pickImage(
          source: ImageSource.camera,
          imageQuality: 82,
          maxWidth: 1600,
        );
        files = one == null ? const [] : [one];
      } else {
        files = await picker.pickMultiImage(
          imageQuality: 82,
          maxWidth: 1600,
          limit: remaining,
        );
      }
    } catch (_) {
      if (mounted) showToast(context, '无法打开相机或相册，请检查系统权限');
      return;
    }
    if (!mounted) return;

    for (final file in files.take(remaining)) {
      final Uint8List bytes;
      try {
        bytes = await file.readAsBytes();
      } catch (_) {
        continue;
      }
      if (bytes.isEmpty) continue;
      final draft = _PhotoDraft(
        bytes: bytes,
        contentType: _contentTypeOf(file),
      );
      setState(() => _items.add(draft));
      await _upload(draft);
      if (!mounted) return;
    }
  }

  Future<void> _upload(_PhotoDraft draft) async {
    try {
      final attachment = await widget.upload(
        babyId: widget.babyId,
        category: widget.category,
        bytes: draft.bytes,
        contentType: draft.contentType,
      );
      if (!mounted || !_items.contains(draft)) return;
      setState(() {
        draft.attachment = attachment;
        draft.status = _DraftStatus.done;
      });
      _emit();
    } catch (error) {
      if (!mounted || !_items.contains(draft)) return;
      setState(() => draft.status = _DraftStatus.failed);
      final message =
          error is ApiException && error.message.isNotEmpty
              ? error.message
              : '照片上传失败，请重试';
      showToast(context, message);
    }
  }

  Future<void> _retry(_PhotoDraft draft) async {
    if (draft.status != _DraftStatus.failed) return;
    setState(() => draft.status = _DraftStatus.uploading);
    await _upload(draft);
  }

  void _remove(_PhotoDraft draft) {
    setState(() => _items.remove(draft));
    _emit();
  }

  String _contentTypeOf(XFile file) {
    final mime = file.mimeType;
    if (mime != null && mime.isNotEmpty) return mime;
    final name = file.name.toLowerCase();
    if (name.endsWith('.png')) return 'image/png';
    if (name.endsWith('.webp')) return 'image/webp';
    return 'image/jpeg';
  }

  Future<ImageSource?> _showSourceDialog() {
    final palette = AppPalette.of(context);
    return showDialog<ImageSource>(
      context: context,
      barrierColor: Colors.black.withValues(alpha: .40),
      builder: (dialogContext) => Dialog(
        backgroundColor: palette.bg,
        insetPadding: const EdgeInsets.symmetric(horizontal: 18),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(24)),
        child: SingleChildScrollView(
          padding: const EdgeInsets.fromLTRB(16, 14, 16, 16),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Expanded(
                    child: Padding(
                      padding: const EdgeInsets.only(top: 8),
                      child: Text(
                        '添加照片附件',
                        style: TextStyle(
                          fontSize: 18,
                          fontWeight: FontWeight.w800,
                          color: palette.ink,
                          height: 1.35,
                        ),
                      ),
                    ),
                  ),
                  IconButton(
                    onPressed: () => Navigator.of(dialogContext).pop(),
                    style: IconButton.styleFrom(
                      backgroundColor: palette.bgDeep,
                      foregroundColor: palette.muted,
                      minimumSize: const Size(40, 40),
                    ),
                    icon: const Icon(Icons.close_rounded, size: 19),
                  ),
                ],
              ),
              const SizedBox(height: 2),
              Text(
                '每条记录最多可附 3 张照片，保存后可在时间轴与详情九宫格中查看。',
                style: TextStyle(
                  fontSize: 13,
                  color: palette.muted,
                  height: 1.65,
                ),
              ),
              const SizedBox(height: 10),
              _sourceItem(
                palette,
                icon: Icons.photo_camera_outlined,
                title: '拍照',
                subtitle: '调用相机现场拍摄',
                onTap: () => Navigator.of(dialogContext).pop(ImageSource.camera),
              ),
              const SizedBox(height: 7),
              _sourceItem(
                palette,
                icon: Icons.photo_library_outlined,
                title: '从相册选择',
                subtitle: '从手机相册挑选照片',
                onTap: () => Navigator.of(dialogContext).pop(ImageSource.gallery),
              ),
              const SizedBox(height: 10),
              SizedBox(
                width: double.infinity,
                child: OutlinedButton(
                  onPressed: () => Navigator.of(dialogContext).pop(),
                  style: OutlinedButton.styleFrom(
                    foregroundColor: palette.ink,
                    backgroundColor: palette.card,
                    side: BorderSide(color: palette.line),
                    minimumSize: const Size.fromHeight(46),
                    shape: RoundedRectangleBorder(
                      borderRadius: BorderRadius.circular(14),
                    ),
                  ),
                  child: const Text(
                    '取消',
                    style: TextStyle(fontWeight: FontWeight.w700),
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _sourceItem(
    AppPalette palette, {
    required IconData icon,
    required String title,
    required String subtitle,
    required VoidCallback onTap,
  }) {
    return Material(
      color: palette.card,
      clipBehavior: Clip.antiAlias,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(15),
        side: BorderSide(color: palette.line),
      ),
      child: InkWell(
        onTap: onTap,
        child: ConstrainedBox(
          constraints: const BoxConstraints(minHeight: 56),
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 9),
            child: Row(
              children: [
                Container(
                  width: 34,
                  height: 34,
                  decoration: BoxDecoration(
                    color: palette.bgDeep,
                    borderRadius: BorderRadius.circular(11),
                  ),
                  child: Icon(icon, size: 18, color: palette.coralInk),
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        title,
                        style: TextStyle(
                          fontSize: 13,
                          fontWeight: FontWeight.w700,
                          color: palette.ink,
                          height: 1.35,
                        ),
                      ),
                      Text(
                        subtitle,
                        style: TextStyle(
                          fontSize: 10,
                          color: palette.muted,
                          height: 1.4,
                        ),
                      ),
                    ],
                  ),
                ),
                Icon(
                  Icons.chevron_right_rounded,
                  size: 18,
                  color: palette.muted2,
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final canAdd = widget.enabled && _items.length < widget.maxCount;
    return Container(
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
                  fontSize: 13,
                  fontWeight: FontWeight.w700,
                  color: palette.ink,
                ),
              ),
              const Spacer(),
              Text(
                '${_items.length} / ${widget.maxCount} 张',
                style: TextStyle(
                  fontSize: 11,
                  fontWeight: FontWeight.w700,
                  color: palette.muted,
                ),
              ),
            ],
          ),
          const SizedBox(height: 8),
          GridView.count(
            crossAxisCount: 3,
            shrinkWrap: true,
            physics: const NeverScrollableScrollPhysics(),
            mainAxisSpacing: 8,
            crossAxisSpacing: 8,
            childAspectRatio: 1,
            children: [
              for (final item in _items)
                _PhotoTile(
                  key: ObjectKey(item),
                  draft: item,
                  palette: palette,
                  onRemove: () => _remove(item),
                  onRetry: () => _retry(item),
                ),
              if (canAdd)
                _AddTile(palette: palette, onTap: _addPhotos),
            ],
          ),
          if (_failedCount > 0) ...[
            const SizedBox(height: 8),
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Icon(
                  Icons.error_outline_rounded,
                  size: 13,
                  color: palette.danger,
                ),
                const SizedBox(width: 5),
                Expanded(
                  child: Text(
                    '有 $_failedCount 个附件上传失败，请点击重试或移除',
                    style: TextStyle(
                      fontSize: 10.5,
                      fontWeight: FontWeight.w600,
                      color: palette.danger,
                      height: 1.45,
                    ),
                  ),
                ),
              ],
            ),
          ],
        ],
      ),
    );
  }
}

class _PhotoTile extends StatelessWidget {
  const _PhotoTile({
    super.key,
    required this.draft,
    required this.palette,
    required this.onRemove,
    required this.onRetry,
  });

  final _PhotoDraft draft;
  final AppPalette palette;
  final VoidCallback onRemove;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    final attachment = draft.attachment;
    final image = _image(context, attachment);
    return Container(
      decoration: BoxDecoration(
        color: palette.bgDeep,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: palette.line),
      ),
      clipBehavior: Clip.antiAlias,
      child: Stack(
        fit: StackFit.expand,
        children: [
          ClipRRect(borderRadius: BorderRadius.circular(13), child: image),
          if (draft.status == _DraftStatus.uploading)
            const _TileOverlay(
              background: Color(0xA82B1A12),
              child: _UploadingState(),
            ),
          if (draft.status == _DraftStatus.failed)
            _TileOverlay(
              background: const Color(0xD6B94A3B),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  const Text(
                    '上传失败',
                    style: TextStyle(
                      fontSize: 10.5,
                      fontWeight: FontWeight.w700,
                      color: Color(0xFFFFF9F2),
                    ),
                  ),
                  const SizedBox(height: 4),
                  GestureDetector(
                    onTap: onRetry,
                    child: Container(
                      padding:
                          const EdgeInsets.symmetric(horizontal: 9, vertical: 3),
                      decoration: BoxDecoration(
                        color: const Color(0xFFFFF9F2),
                        borderRadius: BorderRadius.circular(999),
                      ),
                      child: Text(
                        '重试',
                        style: TextStyle(
                          fontSize: 10,
                          fontWeight: FontWeight.w800,
                          color: palette.ink,
                        ),
                      ),
                    ),
                  ),
                ],
              ),
            ),
          Positioned(
            top: 5,
            right: 5,
            child: _RemoveButton(onTap: onRemove),
          ),
        ],
      ),
    );
  }

  Widget _image(BuildContext context, MediaAttachment? attachment) {
    final bytes = draft.bytes.isNotEmpty ? draft.bytes : attachment?.localBytes;
    final localPath = attachment?.localPath;
    final url = attachment?.url;
    const cacheWidth = 240;
    if (bytes != null && bytes.isNotEmpty) {
      return Image.memory(
        bytes,
        fit: BoxFit.cover,
        cacheWidth: cacheWidth,
      );
    }
    if (localPath != null && File(localPath).existsSync()) {
      return Image.file(
        File(localPath),
        fit: BoxFit.cover,
        cacheWidth: cacheWidth,
      );
    }
    if (url != null && url.isNotEmpty) {
      return CdnThumbnail(
        url: attachment?.previewUrl ?? url,
        logicalWidth: 96,
        maxWidth: 480,
        fit: BoxFit.cover,
        cacheWidth: cacheWidth,
      );
    }
    return Icon(Icons.image_outlined, color: palette.muted2);
  }
}

class _UploadingState extends StatelessWidget {
  const _UploadingState();

  @override
  Widget build(BuildContext context) {
    return const Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        SizedBox(
          width: 20,
          height: 20,
          child: CircularProgressIndicator(
            strokeWidth: 2.5,
            color: Color(0xFFFFF9F2),
            backgroundColor: Colors.white24,
          ),
        ),
        SizedBox(height: 4),
        Text(
          '上传中…',
          style: TextStyle(
            fontSize: 10.5,
            fontWeight: FontWeight.w700,
            color: Color(0xFFFFF9F2),
          ),
        ),
      ],
    );
  }
}

class _TileOverlay extends StatelessWidget {
  const _TileOverlay({required this.background, required this.child});

  final Color background;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    return Positioned.fill(
      child: Container(
        color: background,
        padding: const EdgeInsets.all(6),
        alignment: Alignment.center,
        child: child,
      ),
    );
  }
}

class _RemoveButton extends StatelessWidget {
  const _RemoveButton({required this.onTap});

  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return GestureDetector(
      onTap: onTap,
      behavior: HitTestBehavior.opaque,
      child: Container(
        width: 24,
        height: 24,
        decoration: const BoxDecoration(
          color: Color(0xB82B1A12),
          shape: BoxShape.circle,
        ),
        child: const Icon(
          Icons.close_rounded,
          size: 13,
          color: Color(0xFFFFF9F2),
        ),
      ),
    );
  }
}

class _AddTile extends StatelessWidget {
  const _AddTile({required this.palette, required this.onTap});

  final AppPalette palette;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return Semantics(
      button: true,
      label: '添加照片',
      child: GestureDetector(
        onTap: onTap,
        behavior: HitTestBehavior.opaque,
        child: CustomPaint(
          painter: _DashedBorderPainter(color: palette.lineStrong),
          child: Container(
            decoration: BoxDecoration(
              color: palette.bgDeep,
              borderRadius: BorderRadius.circular(14),
            ),
            child: Column(
              mainAxisAlignment: MainAxisAlignment.center,
              children: [
                Icon(
                  Icons.photo_camera_outlined,
                  size: 20,
                  color: palette.coralInk,
                ),
                const SizedBox(height: 4),
                Text(
                  '添加照片',
                  style: TextStyle(
                    fontSize: 11,
                    fontWeight: FontWeight.w700,
                    color: palette.muted,
                  ),
                ),
              ],
            ),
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
    final path = Path()
      ..addRRect(
        RRect.fromRectAndRadius(
          Offset.zero & size,
          const Radius.circular(14),
        ),
      );
    final paint = Paint()
      ..color = color
      ..style = PaintingStyle.stroke
      ..strokeWidth = 1.5;
    const dash = 4.0;
    const gap = 3.0;
    for (final metric in path.computeMetrics()) {
      var distance = 0.0;
      while (distance < metric.length) {
        canvas.drawPath(
          metric.extractPath(distance, math.min(distance + dash, metric.length)),
          paint,
        );
        distance += dash + gap;
      }
    }
  }

  @override
  bool shouldRepaint(covariant _DashedBorderPainter oldDelegate) =>
      oldDelegate.color != color;
}

class CarePhotoException implements Exception {
  const CarePhotoException(this.message);

  final String message;

  @override
  String toString() => message;
}

Future<List<MediaAttachment>> pickAndUploadCarePhotos({
  required BuildContext context,
  required String babyId,
  required String category,
  required int remaining,
  required Future<MediaAttachment> Function({
    required String babyId,
    required String category,
    required Uint8List bytes,
    required String contentType,
  }) upload,
}) async {
  if (remaining <= 0) return const [];
  final source = await showModalBottomSheet<ImageSource>(
    context: context,
    builder: (ctx) => SafeArea(
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          ListTile(
            leading: const Icon(Icons.photo_camera_outlined),
            title: const Text('拍照'),
            onTap: () => Navigator.pop(ctx, ImageSource.camera),
          ),
          ListTile(
            leading: const Icon(Icons.photo_library_outlined),
            title: const Text('从相册选择'),
            onTap: () => Navigator.pop(ctx, ImageSource.gallery),
          ),
        ],
      ),
    ),
  );
  if (source == null) return const [];

  final picker = ImagePicker();
  List<XFile> images;
  try {
    if (source == ImageSource.camera) {
      final one = await picker.pickImage(
        source: ImageSource.camera,
        imageQuality: 82,
        maxWidth: 1600,
      );
      images = one == null ? const [] : [one];
    } else {
      images = await picker.pickMultiImage(
        imageQuality: 82,
        maxWidth: 1600,
        limit: remaining,
      );
    }
  } catch (_) {
    throw const CarePhotoException('无法打开相机或相册，请检查系统权限');
  }

  // `limit` is a hint the platform picker may ignore; clamp what it returns.
  final picked = images.take(remaining).toList();
  final result = <MediaAttachment>[];
  for (final image in picked) {
    final bytes = await image.readAsBytes();
    final lower = image.name.toLowerCase();
    final contentType = image.mimeType ??
        (lower.endsWith('.png')
            ? 'image/png'
            : lower.endsWith('.webp')
                ? 'image/webp'
                : 'image/jpeg');
    try {
      result.add(await upload(
        babyId: babyId,
        category: category,
        bytes: bytes,
        contentType: contentType,
      ));
    } catch (e) {
      throw CarePhotoException(
        e is ApiException && e.message.isNotEmpty ? e.message : '照片上传失败，请重试',
      );
    }
  }
  return result;
}
