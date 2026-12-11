import 'dart:io';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:image_picker/image_picker.dart';

import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/theme/app_theme.dart';

class PhotoAttachmentPicker extends StatelessWidget {
  const PhotoAttachmentPicker({
    super.key,
    required this.photos,
    required this.onAdd,
    required this.onRemove,
    this.maxCount = 3,
    this.enabled = true,
  });

  final List<MediaAttachment> photos;
  final Future<void> Function() onAdd;
  final Future<void> Function(MediaAttachment photo) onRemove;
  final int maxCount;
  final bool enabled;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          children: [
            Text(
              '照片（选填）',
              style: TextStyle(
                fontSize: 13,
                fontWeight: FontWeight.w600,
                color: palette.ink,
              ),
            ),
            const Spacer(),
            Text(
              '${photos.length}/$maxCount',
              style: TextStyle(fontSize: 12, color: palette.muted),
            ),
          ],
        ),
        const SizedBox(height: 8),
        Wrap(
          spacing: 8,
          runSpacing: 8,
          children: [
            for (final photo in photos)
              _Thumb(
                photo: photo,
                onRemove: enabled ? () => onRemove(photo) : null,
              ),
            if (enabled && photos.length < maxCount)
              InkWell(
                onTap: onAdd,
                borderRadius: BorderRadius.circular(12),
                child: Container(
                  width: 72,
                  height: 72,
                  decoration: BoxDecoration(
                    color: palette.cardSoft,
                    borderRadius: BorderRadius.circular(12),
                    border: Border.all(color: palette.line),
                  ),
                  child: Icon(
                    Icons.add_a_photo_outlined,
                    color: palette.coralInk,
                    size: 22,
                  ),
                ),
              ),
          ],
        ),
      ],
    );
  }
}

class _Thumb extends StatelessWidget {
  const _Thumb({required this.photo, this.onRemove});

  final MediaAttachment photo;
  final VoidCallback? onRemove;

  @override
  Widget build(BuildContext context) {
    final bytes = photo.localBytes;
    final url = photo.url;
    final localPath = photo.localPath;
    final cacheWidth = (72 * MediaQuery.devicePixelRatioOf(context)).round();
    Widget image;
    if (bytes != null) {
      image = Image.memory(bytes, fit: BoxFit.cover, cacheWidth: cacheWidth);
    } else if (localPath != null && File(localPath).existsSync()) {
      image = Image.file(File(localPath),
          fit: BoxFit.cover, cacheWidth: cacheWidth);
    } else if (url != null && url.isNotEmpty) {
      image = Image.network(url, fit: BoxFit.cover, cacheWidth: cacheWidth);
    } else {
      image = const Icon(Icons.image_outlined);
    }
    return SizedBox(
      width: 72,
      height: 72,
      child: Stack(
        fit: StackFit.expand,
        children: [
          ClipRRect(borderRadius: BorderRadius.circular(12), child: image),
          if (onRemove != null)
            Positioned(
              top: 2,
              right: 2,
              child: GestureDetector(
                onTap: onRemove,
                child: const CircleAvatar(
                  radius: 10,
                  backgroundColor: Colors.black54,
                  child: Icon(Icons.close, size: 14, color: Colors.white),
                ),
              ),
            ),
        ],
      ),
    );
  }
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
