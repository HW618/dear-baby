import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:image_picker/image_picker.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/navigation/home_nav.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/features/growth/album_view.dart';

/// The home camera preview. The picked photo stays on the device until the
/// user saves it or confirms the edit sheet.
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

  static String _guessImageMime(String name) {
    final lower = name.toLowerCase();
    if (lower.endsWith('.png')) return 'image/png';
    if (lower.endsWith('.webp')) return 'image/webp';
    return 'image/jpeg';
  }

  PendingAlbumMedia get _draft => PendingAlbumMedia(
        bytes: _bytes,
        contentType: _contentType,
        mediaType: 'image',
        takenAt: DateTime.now(),
      );

  Future<void> _retake() async {
    final store = StoreProvider.read(context);
    final picker = ImagePicker();
    XFile? picked;
    try {
      await store.setPendingCameraAction('home_photo');
      picked = await picker.pickImage(source: ImageSource.camera);
      if (picked == null &&
          !kIsWeb &&
          defaultTargetPlatform == TargetPlatform.android) {
        try {
          final lost = await picker.retrieveLostData();
          if (!lost.isEmpty) picked = lost.file;
        } catch (_) {}
      }
    } catch (_) {
      await store.clearPendingCameraAction();
      if (mounted) showToast(context, '无法打开相机，请检查系统权限');
      return;
    }
    await store.clearPendingCameraAction();
    if (picked == null || !mounted) return;
    try {
      if (await picked.length() > 50 * 1024 * 1024) {
        if (mounted) showToast(context, '这张照片过大，请换一张');
        return;
      }
      final bytes = await picked.readAsBytes();
      if (bytes.isEmpty) {
        if (mounted) showToast(context, '未能读取拍摄的照片，请重试');
        return;
      }
      if (!mounted) return;
      setState(() {
        _bytes = bytes;
        _contentType = picked!.mimeType ?? _guessImageMime(picked.name);
      });
    } catch (_) {
      if (mounted) showToast(context, '未能读取拍摄的照片，请重试');
    }
  }

  void _afterSaved() {
    if (!mounted) return;
    Navigator.pop(context);
    growthCenterSegmentRequest.value = 2;
    homeShellTabRequest.value = 0;
    showToast(context, '已保存到相册');
  }

  Future<void> _save(AppStore store) async {
    if (store.isDemoMode) {
      showToast(context, '演示模式暂不支持上传相册，请连接服务器后使用');
      return;
    }
    setState(() => _busy = true);
    try {
      final item = await store.api.uploadAlbumItem(
        babyId: store.baby.id,
        bytes: _bytes,
        contentType: _contentType,
        mediaType: 'image',
        takenAt: DateTime.now(),
      );
      store.mergeAlbumItems([item]);
      _afterSaved();
    } on ApiException catch (e) {
      if (mounted) {
        showToast(
          context,
          e.code == 'FILE_TOO_LARGE' ? '这张照片过大，请换一张' : e.message,
        );
      }
    } catch (_) {
      if (mounted) showToast(context, '上传失败，请重试');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _edit(AppStore store) async {
    await store.ensureMilestoneCatalogLoaded();
    if (!mounted) return;
    final saved = await showModalBottomSheet<bool>(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      backgroundColor: Colors.transparent,
      builder: (_) => AlbumEditSheet(
        pending: _draft,
        milestones: StoreProvider.read(context)
            .milestoneCatalog
            .where((m) => !m.achieved)
            .toList(growable: false),
      ),
    );
    if (saved == true) _afterSaved();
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
        borderRadius: const BorderRadius.vertical(top: Radius.circular(28)),
      ),
      child: SafeArea(
        top: false,
        child: Padding(
          padding: EdgeInsets.fromLTRB(
              16, 10, 16, 14 + MediaQuery.viewInsetsOf(context).bottom),
          child: Column(
            mainAxisSize: MainAxisSize.min,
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
              const SizedBox(height: 8),
              Row(
                children: [
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          '拍好了',
                          style: TextStyle(
                            fontSize: 21,
                            fontWeight: FontWeight.w700,
                            color: palette.ink,
                          ),
                        ),
                        const SizedBox(height: 2),
                        Text(
                          '保存到相册，或先补标题、说明和里程碑',
                          style: TextStyle(
                              fontSize: 12.5, color: palette.muted),
                        ),
                      ],
                    ),
                  ),
                  IconButton(
                    onPressed: () => Navigator.pop(context),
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
              Flexible(
                child: ClipRRect(
                  borderRadius: BorderRadius.circular(18),
                  child: Image.memory(
                    _bytes,
                    fit: BoxFit.contain,
                    cacheWidth: (MediaQuery.sizeOf(context).width *
                            MediaQuery.devicePixelRatioOf(context))
                        .round(),
                  ),
                ),
              ),
              const SizedBox(height: 12),
              GridView.count(
                crossAxisCount: 2,
                shrinkWrap: true,
                physics: const NeverScrollableScrollPhysics(),
                mainAxisSpacing: 8,
                crossAxisSpacing: 8,
                childAspectRatio: 3.1,
                children: [
                  _PreviewAction(
                    icon: Icons.check_rounded,
                    label: '保存到相册',
                    primary: true,
                    onTap: _busy ? null : () => _save(store),
                  ),
                  _PreviewAction(
                    icon: Icons.edit_outlined,
                    label: '编辑',
                    onTap: _busy ? null : () => _edit(store),
                  ),
                  _PreviewAction(
                    icon: Icons.camera_alt_outlined,
                    label: '重拍',
                    onTap: _busy ? null : _retake,
                  ),
                  _PreviewAction(
                    icon: Icons.delete_outline_rounded,
                    label: '取消',
                    onTap: _busy ? null : () => Navigator.pop(context),
                  ),
                ],
              ),
              const SizedBox(height: 10),
              Text(
                '照片和视频先只保存在本机，只有点击「保存到相册」或在编辑页确认保存后，才会开始上传。',
                textAlign: TextAlign.center,
                style: TextStyle(
                    fontSize: 10.5, height: 1.5, color: palette.muted),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _PreviewAction extends StatelessWidget {
  const _PreviewAction({
    required this.icon,
    required this.label,
    required this.onTap,
    this.primary = false,
  });

  final IconData icon;
  final String label;
  final VoidCallback? onTap;
  final bool primary;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return Material(
      color: primary ? palette.coral : palette.card,
      borderRadius: BorderRadius.circular(14),
      child: InkWell(
        borderRadius: BorderRadius.circular(14),
        onTap: onTap,
        child: Container(
          alignment: Alignment.center,
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(14),
            border: primary ? null : Border.all(color: palette.line),
          ),
          child: Row(
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              Icon(
                icon,
                size: 18,
                color: primary ? palette.onCoral : palette.inkSoft,
              ),
              const SizedBox(width: 6),
              Text(
                label,
                style: TextStyle(
                  fontSize: 12.5,
                  fontWeight: FontWeight.w700,
                  color: primary ? palette.onCoral : palette.ink,
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
