import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:image_picker/image_picker.dart';

import 'package:dear_baby/core/navigation/home_nav.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/features/family/family_page.dart';
import 'package:dear_baby/features/growth/album_view.dart';
import 'package:dear_baby/features/growth/growth_center_page.dart';
import 'package:dear_baby/features/growth/home_photo_preview.dart';
import 'package:dear_baby/features/home/home_page.dart';
import 'package:dear_baby/features/update/update_dialog.dart';

class HomeShell extends StatefulWidget {
  const HomeShell({super.key});

  @override
  State<HomeShell> createState() => _HomeShellState();
}

class _HomeShellState extends State<HomeShell> {
  // Default landing tab is 宝宝养成, matching the V1.2.1 design contract.
  int _index = 1;
  // Build other tabs on first visit so their network loads do not compete with
  // the home screen at launch.
  final Set<int> _visited = {1};

  @override
  void initState() {
    super.initState();
    homeShellTabRequest.addListener(_onTabRequest);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      _recoverLostMedia();
      _autoCheckUpdate();
    });
  }

  Future<void> _autoCheckUpdate() async {
    if (!mounted) return;
    final store = StoreProvider.read(context);
    final service = store.updateService;
    if (!store.loggedIn || service == null) return;
    if (!service.preferences.autoCheck) return;
    final status = await store.checkForUpdate();
    if (!mounted) return;
    await presentUpdateStatus(
      context,
      service: service,
      status: status,
      onlyMandatory: true,
      silentWhenUpToDate: true,
    );
  }

  Future<void> _recoverLostMedia() async {
    if (kIsWeb || defaultTargetPlatform != TargetPlatform.android) return;
    if (!mounted) return;
    final store = StoreProvider.read(context);
    if (!store.loggedIn || !store.canRecord) return;
    final LostDataResponse response;
    try {
      response = await ImagePicker().retrieveLostData();
    } catch (_) {
      return;
    }
    if (response.isEmpty || !mounted) return;
    final pendingAction = await store.consumePendingCameraAction();
    if (response.exception != null) {
      if (mounted) showToast(context, '未能获取拍摄内容，请重试');
      return;
    }
    final file = response.file;
    if (file == null || !mounted) return;
    try {
      if (await file.length() > 50 * 1024 * 1024) {
        if (mounted) showToast(context, '文件超过 50MB，请换一个');
        return;
      }
      final bytes = await file.readAsBytes();
      if (bytes.isEmpty || !mounted) return;
      final lower = file.name.toLowerCase();
      final isVideo = response.type == RetrieveType.video ||
          pendingAction == 'album_video' ||
          lower.endsWith('.mp4') ||
          lower.endsWith('.mov');
      final contentType = file.mimeType ??
          (isVideo
              ? (lower.endsWith('.mov') ? 'video/quicktime' : 'video/mp4')
              : (lower.endsWith('.png')
                  ? 'image/png'
                  : lower.endsWith('.webp')
                      ? 'image/webp'
                      : 'image/jpeg'));
      if (pendingAction == 'album_photo' || pendingAction == 'album_video') {
        if (store.isDemoMode) return;
        final saved = await showAlbumMediaDrafts(context, [
          PendingAlbumMedia(
            bytes: bytes,
            contentType: contentType,
            mediaType: isVideo ? 'video' : 'image',
            takenAt: DateTime.now(),
          ),
        ]);
        if (saved && mounted) {
          setState(() {
            _index = 0;
            _visited.add(0);
          });
          growthCenterSegmentRequest.value = 2;
          showToast(context, '已保存到相册');
        }
        return;
      }
      if (!isVideo) {
        await showModalBottomSheet<void>(
          context: context,
          useRootNavigator: true,
          isScrollControlled: true,
          backgroundColor: Colors.transparent,
          builder: (_) => HomePhotoPreviewSheet(
            bytes: bytes,
            contentType: contentType,
          ),
        );
      }
    } catch (_) {
      if (mounted) showToast(context, '未能读取拍摄内容，请重试');
    }
  }

  @override
  void dispose() {
    homeShellTabRequest.removeListener(_onTabRequest);
    super.dispose();
  }

  void _onTabRequest() {
    final requested = homeShellTabRequest.value;
    if (requested < 0) return;
    homeShellTabRequest.value = -1;
    if (!mounted) return;
    setState(() {
      _index = requested;
      _visited.add(requested);
    });
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    StoreProvider.of(context);
    return PopScope(
      canPop: false,
      onPopInvokedWithResult: (didPop, _) {
        if (didPop) return;
        FocusManager.instance.primaryFocus?.unfocus();
        if (_index != 1) {
          setState(() => _index = 1);
        } else {
          SystemNavigator.pop();
        }
      },
      child: Scaffold(
      body: Column(
        children: [
          Expanded(
            child: IndexedStack(
              index: _index,
              children: [
                _visited.contains(0)
                    ? const GrowthCenterPage()
                    : const SizedBox.shrink(),
                _visited.contains(1)
                    ? const HomePage()
                    : const SizedBox.shrink(),
                _visited.contains(2)
                    ? const FamilyPage()
                    : const SizedBox.shrink(),
              ],
            ),
          ),
          Container(
            margin: const EdgeInsets.fromLTRB(14, 0, 14, 8),
            padding: const EdgeInsets.all(5),
            decoration: BoxDecoration(
              color: palette.card,
              borderRadius: BorderRadius.circular(22),
              boxShadow: [
                BoxShadow(
                  color: palette.shadow,
                  blurRadius: 18,
                  offset: const Offset(0, 6),
                ),
              ],
            ),
            child: SafeArea(
              top: false,
              child: Row(
                children: [
                  _tab(
                    palette,
                    index: 0,
                    icon: Icons.auto_awesome_rounded,
                    label: '成长中心',
                  ),
                  _tab(
                    palette,
                    index: 1,
                    icon: Icons.home_rounded,
                    label: '宝宝养成',
                  ),
                  _tab(
                    palette,
                    index: 2,
                    icon: Icons.family_restroom_rounded,
                    label: '我的家',
                  ),
                ],
              ),
            ),
          ),
        ],
      ),
      ),
    );
  }

  Widget _tab(
    AppPalette palette, {
    required int index,
    required IconData icon,
    required String label,
  }) {
    final active = _index == index;
    return Expanded(
      child: GestureDetector(
        onTap: () {
          FocusManager.instance.primaryFocus?.unfocus();
          final store = StoreProvider.read(context);
          if (index == 1) {
            if (!store.selectedDateIsToday) {
              store.goToToday();
            } else if (_index == 1) {
              homeScrollToTopRequest.value++;
            }
          }
          setState(() {
            _index = index;
            _visited.add(index);
          });
        },
        behavior: HitTestBehavior.opaque,
        child: AnimatedContainer(
          duration: const Duration(milliseconds: 180),
          height: 52,
          decoration: BoxDecoration(
            // Fade to a transparent coral, not transparent black: lerping an
            // opaque colour to Colors.transparent darkens through grey and
            // reads as a stray shadow while the pill animates.
            color: active
                ? palette.coralSoft
                : palette.coralSoft.withValues(alpha: 0),
            borderRadius: BorderRadius.circular(17),
          ),
          child: Column(
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              Icon(
                icon,
                size: 21,
                color: active ? palette.coralInk : palette.muted2,
              ),
              const SizedBox(height: 2),
              Text(
                label,
                style: TextStyle(
                  fontSize: 11.5,
                  fontWeight: active ? FontWeight.w700 : FontWeight.w500,
                  color: active ? palette.coralInk : palette.muted2,
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
