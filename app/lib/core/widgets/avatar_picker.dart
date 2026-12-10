import 'dart:io';
import 'dart:math' as math;
import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter/material.dart';
import 'package:image_picker/image_picker.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/widgets/common.dart';

const int _maxAvatarBytes = 5 * 1024 * 1024;
const int _avatarTargetSide = 512;

/// Shared baby avatar picker used by HomePage and ProfilePage. Enforces
/// JPG/PNG/WebP + <=5MB, center-crops to 512x512, and previews in a circle
/// before saving.
Future<void> openBabyAvatarSheet(BuildContext context, AppStore store) async {
  if (!store.isAdmin) {
    showToast(context, '仅家庭管理员可修改宝宝头像');
    return;
  }
  final palette = AppPalette.of(context);
  final hasAvatar =
      store.baby.avatarPath != null && store.baby.avatarPath!.isNotEmpty;

  await showAppSheet(
    context,
    SheetFrame(
      title: '宝宝头像',
      subtitle: '头像全家共享，上传后首页与档案页同步',
      child: Column(
        children: [
          _avatarActionRow(
            context,
            palette,
            icon: Icons.photo_camera_rounded,
            title: '拍照',
            subtitle: '用相机拍一张',
            onTap: () => _pickAndCrop(context, store, ImageSource.camera),
          ),
          const SizedBox(height: 8),
          _avatarActionRow(
            context,
            palette,
            icon: Icons.photo_library_rounded,
            title: '从相册选择',
            subtitle: 'JPG / PNG / WebP，最大 5MB',
            onTap: () => _pickAndCrop(context, store, ImageSource.gallery),
          ),
          if (hasAvatar) ...[
            const SizedBox(height: 8),
            _avatarActionRow(
              context,
              palette,
              icon: Icons.refresh_rounded,
              title: '恢复默认头像',
              subtitle: '回到${store.baby.name}的插画头像',
              onTap: () async {
                await store.setAvatar(null);
                if (context.mounted) {
                  Navigator.of(context).pop();
                  showToast(context, '已恢复默认头像');
                }
              },
            ),
          ],
          const SizedBox(height: 12),
          Container(
            width: double.infinity,
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
            decoration: BoxDecoration(
              color: palette.cardSoft,
              borderRadius: BorderRadius.circular(14),
            ),
            child: Text(
              store.isOnlineMode
                  ? '头像会居中裁成 512×512 PNG 并上传保存，全家设备同步可见。'
                  : '头像图片仅保存在本机演示存储，选中后会居中裁为 512×512 并圆形预览。',
              style: TextStyle(fontSize: 11.5, color: palette.muted2, height: 1.5),
            ),
          ),
        ],
      ),
    ),
  );
}

Widget _avatarActionRow(
  BuildContext context,
  AppPalette palette, {
  required IconData icon,
  required String title,
  required String subtitle,
  required VoidCallback onTap,
}) {
  return Material(
    color: palette.cardSoft,
    borderRadius: BorderRadius.circular(16),
    child: InkWell(
      borderRadius: BorderRadius.circular(16),
      onTap: onTap,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 13, vertical: 12),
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
            Icon(Icons.chevron_right_rounded, size: 18, color: palette.muted2),
          ],
        ),
      ),
    ),
  );
}

Future<void> _pickAndCrop(
  BuildContext context,
  AppStore store,
  ImageSource source,
) async {
  try {
    final picked = await ImagePicker().pickImage(source: source);
    if (picked == null || !context.mounted) return;
    final lowerName = picked.name.toLowerCase();
    final lowerPath = picked.path.toLowerCase();
    final mime = (picked.mimeType ?? '').toLowerCase();
    final extOk = _isAllowedExt(lowerName) || _isAllowedExt(lowerPath);
    final mimeOk =
        mime == 'image/jpeg' || mime == 'image/png' || mime == 'image/webp';
    if (!extOk && !mimeOk) {
      showToast(context, '请选择 JPG、PNG 或 WebP 图片');
      return;
    }
    final bytes = await picked.readAsBytes();
    if (bytes.length > _maxAvatarBytes) {
      if (context.mounted) showToast(context, '图片不能超过 5MB');
      return;
    }

    final croppedBytes = await cropCenterSquare512(bytes);
    if (!context.mounted) return;
    final dir = await Directory.systemTemp.createTemp('dear_baby_avatar_');
    final file = File('${dir.path}/avatar_512.png');
    await file.writeAsBytes(croppedBytes);
    if (!context.mounted) return;

    Navigator.of(context).pop();
    await _showCircularPreview(context, store, file.path, source);
  } catch (_) {
    if (context.mounted) showToast(context, '无法读取或处理所选图片');
  }
}

/// Center-crops [sourceBytes] to a 512x512 square PNG.
Future<Uint8List> cropCenterSquare512(Uint8List sourceBytes) async {
  final codec = await ui.instantiateImageCodec(sourceBytes);
  final frame = await codec.getNextFrame();
  final image = frame.image;
  try {
    final side = math.min(image.width, image.height).toDouble();
    final srcLeft = (image.width - side) / 2;
    final srcTop = (image.height - side) / 2;

    final recorder = ui.PictureRecorder();
    final canvas = Canvas(recorder);
    canvas.drawRect(
      const Rect.fromLTWH(0, 0, 512, 512),
      Paint()..color = const Color(0xFFFFF9F2),
    );
    canvas.drawImageRect(
      image,
      Rect.fromLTWH(srcLeft, srcTop, side, side),
      Rect.fromLTWH(
          0, 0, _avatarTargetSide.toDouble(), _avatarTargetSide.toDouble()),
      Paint()..filterQuality = FilterQuality.high,
    );
    final picture = recorder.endRecording();
    final outImage =
        await picture.toImage(_avatarTargetSide, _avatarTargetSide);
    try {
      final byteData =
          await outImage.toByteData(format: ui.ImageByteFormat.png);
      if (byteData == null) {
        throw StateError('Failed to encode cropped avatar');
      }
      return byteData.buffer.asUint8List();
    } finally {
      outImage.dispose();
    }
  } finally {
    image.dispose();
  }
}

bool _isAllowedExt(String path) =>
    path.endsWith('.jpg') ||
    path.endsWith('.jpeg') ||
    path.endsWith('.png') ||
    path.endsWith('.webp');

Future<void> _showCircularPreview(
  BuildContext context,
  AppStore store,
  String croppedPath,
  ImageSource source,
) async {
  final palette = AppPalette.of(context);
  final confirmed = await showDialog<bool>(
    context: context,
    builder: (dialogContext) => AlertDialog(
      backgroundColor: palette.card,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(24)),
      title: const Text('预览头像'),
      content: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Container(
            width: 148,
            height: 148,
            decoration: BoxDecoration(
              shape: BoxShape.circle,
              border: Border.all(color: palette.coralSoft, width: 4),
              boxShadow: [
                BoxShadow(
                  color: palette.shadow,
                  blurRadius: 16,
                  offset: const Offset(0, 6),
                ),
              ],
            ),
            child: ClipOval(
              child: Image.file(File(croppedPath), fit: BoxFit.cover),
            ),
          ),
          const SizedBox(height: 12),
          Text(
            '照片已居中裁成 512×512 正方形，并以圆形显示。',
            textAlign: TextAlign.center,
            style: TextStyle(fontSize: 12, color: palette.muted, height: 1.5),
          ),
        ],
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(dialogContext).pop(false),
          child: const Text('重新选择'),
        ),
        FilledButton(
          onPressed: () => Navigator.of(dialogContext).pop(true),
          child: const Text('使用这张照片'),
        ),
      ],
    ),
  );
  if (!context.mounted) return;
  if (confirmed == true) {
    try {
      if (store.isOnlineMode) {
        final bytes = await File(croppedPath).readAsBytes();
        await store.uploadBabyAvatarBytes(bytes, contentType: 'image/png');
      } else {
        await store.setAvatar(croppedPath);
      }
      if (context.mounted) showToast(context, '头像已更新');
    } on ApiException catch (e) {
      if (context.mounted) showToast(context, '头像上传失败：${e.message}');
    } catch (_) {
      if (context.mounted) showToast(context, '头像上传失败，请稍后重试');
    }
  } else if (confirmed == false) {
    await openBabyAvatarSheet(context, store);
  }
}
