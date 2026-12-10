import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:image_picker/image_picker.dart';

import 'package:dear_baby/core/models/models.dart';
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
    Widget image;
    if (bytes != null) {
      image = Image.memory(bytes, fit: BoxFit.cover);
    } else if (url != null && url.isNotEmpty) {
      image = Image.network(url, fit: BoxFit.cover);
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
  final picker = ImagePicker();
  final images = await picker.pickMultiImage(
    imageQuality: 82,
    maxWidth: 1600,
    limit: remaining,
  );
  final result = <MediaAttachment>[];
  for (final image in images) {
    final bytes = await image.readAsBytes();
    final lower = image.name.toLowerCase();
    final contentType = image.mimeType ??
        (lower.endsWith('.png')
            ? 'image/png'
            : lower.endsWith('.webp')
                ? 'image/webp'
                : 'image/jpeg');
    result.add(await upload(
      babyId: babyId,
      category: category,
      bytes: bytes,
      contentType: contentType,
    ));
  }
  return result;
}
