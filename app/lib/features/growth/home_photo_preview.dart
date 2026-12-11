import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:image_picker/image_picker.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/navigation/home_nav.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/features/growth/album_view.dart';

/// The home camera preview. Photos taken from the home composer always land in
/// the baby album; there is no "record vs album" choice in V1.2.1.
class HomePhotoPreviewSheet extends StatefulWidget {
  const HomePhotoPreviewSheet({
    super.key,
    required this.bytes,
    required this.contentType,
  });

  final Uint8List bytes;
  final String contentType;

  @override
  State<HomePhotoPreviewSheet> createState() => _HomePhotoPreviewSheetState();
}

class _HomePhotoPreviewSheetState extends State<HomePhotoPreviewSheet> {
  late Uint8List _bytes = widget.bytes;
  late String _contentType = widget.contentType;
  bool _busy = false;

  Future<void> _retake() async {
    try {
      final picked = await ImagePicker().pickImage(source: ImageSource.camera);
      if (picked == null) return;
      final bytes = await picked.readAsBytes();
      if (!mounted) return;
      setState(() {
        _bytes = bytes;
        _contentType = picked.mimeType ?? 'image/jpeg';
      });
    } catch (_) {
      if (mounted) showToast(context, '无法打开相机，请检查系统权限');
    }
  }

  Future<void> _pickFromGallery() async {
    try {
      final picked = await ImagePicker().pickImage(source: ImageSource.gallery);
      if (picked == null) return;
      final bytes = await picked.readAsBytes();
      if (!mounted) return;
      setState(() {
        _bytes = bytes;
        _contentType = picked.mimeType ?? 'image/jpeg';
      });
    } catch (_) {
      if (mounted) showToast(context, '无法打开相册，请检查系统权限');
    }
  }

  Future<AlbumItem?> _upload(AppStore store) async {
    setState(() => _busy = true);
    try {
      return await store.api.uploadAlbumItem(
        babyId: store.baby.id,
        bytes: _bytes,
        contentType: _contentType,
        mediaType: 'image',
        takenAt: DateTime.now(),
      );
    } on ApiException catch (e) {
      if (mounted) {
        showToast(
          context,
          e.code == 'FILE_TOO_LARGE' ? '这张照片过大，请换一张' : e.message,
        );
      }
      return null;
    } catch (_) {
      if (mounted) showToast(context, '上传失败，请重试');
      return null;
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  void _afterSaved() {
    if (!mounted) return;
    Navigator.pop(context);
    homeShellTabRequest.value = 0;
    growthCenterSegmentRequest.value = 2;
    showToast(context, '已保存到相册');
  }

  Future<void> _save(AppStore store) async {
    final item = await _upload(store);
    if (item == null) return;
    _afterSaved();
  }

  Future<void> _edit(AppStore store) async {
    final item = await _upload(store);
    if (item == null || !mounted) return;
    final List<MilestoneItem> milestones;
    try {
      milestones =
          (await store.api.listDiary(store.baby.id)).milestones;
    } on ApiException catch (e) {
      if (mounted) showToast(context, e.message);
      return;
    }
    if (!mounted) return;
    final saved = await showModalBottomSheet<bool>(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.transparent,
      builder: (_) => AlbumEditSheet(item: item, milestones: milestones),
    );
    if (!mounted) return;
    if (saved == true) {
      _afterSaved();
    } else {
      // The photo was already uploaded; keep it rather than losing it.
      _afterSaved();
    }
  }

  @override
  Widget build(BuildContext context) {
    final store = StoreProvider.of(context);
    final palette = AppPalette.of(context);
    return Container(
      constraints:
          BoxConstraints(maxHeight: MediaQuery.sizeOf(context).height * 0.9),
      decoration: BoxDecoration(
        color: palette.bg,
        borderRadius: const BorderRadius.vertical(top: Radius.circular(24)),
      ),
      child: SafeArea(
        top: false,
        child: Padding(
          padding: EdgeInsets.fromLTRB(
              16, 14, 16, 14 + MediaQuery.viewInsetsOf(context).bottom),
          child: Column(
            mainAxisSize: MainAxisSize.min,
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
              const SizedBox(height: 10),
              Row(
                children: [
                  Text(
                    '照片预览',
                    style: TextStyle(
                      fontSize: 17,
                      fontWeight: FontWeight.w800,
                      color: palette.ink,
                    ),
                  ),
                  const Spacer(),
                  TextButton.icon(
                    onPressed: _busy ? null : _pickFromGallery,
                    icon: const Icon(Icons.photo_library_outlined, size: 17),
                    label: const Text('从相册选择'),
                  ),
                ],
              ),
              const SizedBox(height: 8),
              Flexible(
                child: ClipRRect(
                  borderRadius: BorderRadius.circular(16),
                  child: Image.memory(
                    _bytes,
                    fit: BoxFit.contain,
                    cacheWidth: (MediaQuery.sizeOf(context).width *
                            MediaQuery.devicePixelRatioOf(context))
                        .round(),
                  ),
                ),
              ),
              const SizedBox(height: 14),
              Row(
                children: [
                  Expanded(
                    child: FilledButton(
                      onPressed: _busy ? null : () => _save(store),
                      child: _busy
                          ? const SizedBox(
                              width: 18,
                              height: 18,
                              child: CircularProgressIndicator(strokeWidth: 2),
                            )
                          : const Text('保存到相册'),
                    ),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: OutlinedButton(
                      onPressed: _busy ? null : () => _edit(store),
                      child: const Text('编辑'),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 8),
              Row(
                children: [
                  Expanded(
                    child: TextButton.icon(
                      onPressed: _busy ? null : _retake,
                      icon: const Icon(Icons.camera_alt_outlined, size: 18),
                      label: const Text('重拍'),
                    ),
                  ),
                  Expanded(
                    child: TextButton(
                      onPressed: _busy ? null : () => Navigator.pop(context),
                      child: const Text('取消'),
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
}
