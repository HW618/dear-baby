import 'dart:io';

import 'package:flutter/material.dart';
import 'package:video_player/video_player.dart';

import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/features/growth/video_cellular_prompt.dart';

/// In-app video playback through the signed media proxy.
///
/// `video_player` issues HTTP Range requests, so seeking works without
/// downloading the whole file and never exposes the storage object key.
class VideoPlaybackPage extends StatefulWidget {
  const VideoPlaybackPage({
    super.key,
    required this.url,
    this.sizeBytes = 0,
    this.localPath,
    this.title,
  });

  final String url;
  final int sizeBytes;
  final String? localPath;
  final String? title;

  @override
  State<VideoPlaybackPage> createState() => _VideoPlaybackPageState();
}

class _VideoPlaybackPageState extends State<VideoPlaybackPage> {
  VideoPlayerController? _controller;
  String? _error;
  bool _initializing = true;

  @override
  void initState() {
    super.initState();
    _init();
  }

  Future<void> _init() async {
    final local = widget.localPath;
    final hasLocal =
        local != null && local.isNotEmpty && File(local).existsSync();
    if (hasLocal &&
        await _start(VideoPlayerController.file(File(local)))) {
      return;
    }
    if (!mounted) return;
    // A local copy that exists but cannot be opened falls back to streaming;
    // that network playback must still honor the cellular data reminder.
    if (hasLocal &&
        !await confirmCellularVideoPlayback(
          context,
          sizeBytes: widget.sizeBytes,
          localPath: null,
        )) {
      if (mounted) Navigator.of(context).maybePop();
      return;
    }
    if (!mounted) return;
    // The local copy was evicted or failed to open: fall back to streaming
    // instead of reporting a network error for a missing file.
    final ok = await _start(
      VideoPlayerController.networkUrl(Uri.parse(_resolvedUrl())),
    );
    if (!ok) _fail();
  }

  Future<bool> _start(VideoPlayerController controller) async {
    _controller = controller;
    try {
      await controller.initialize();
      await controller.setLooping(false);
      await controller.play();
      if (mounted) setState(() => _initializing = false);
      return true;
    } catch (_) {
      try {
        await controller.dispose();
      } catch (_) {}
      if (identical(_controller, controller)) _controller = null;
      return false;
    }
  }

  void _fail() {
    if (!mounted) return;
    setState(() {
      _error = '视频加载失败，请检查网络或稍后重试';
      _initializing = false;
    });
  }

  String _resolvedUrl() {
    final raw = widget.url;
    if (raw.startsWith('http://') || raw.startsWith('https://')) return raw;
    final base = StoreProvider.read(context).activeServerBaseUrl;
    final path = raw.startsWith('/') ? raw : '/$raw';
    return '$base$path';
  }

  @override
  void dispose() {
    _controller?.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return Scaffold(
      backgroundColor: Colors.black,
      body: SafeArea(
        child: Stack(
          children: [
            Center(child: _content(palette)),
            Positioned(
              left: 8,
              top: 6,
              child: IconButton(
                onPressed: () => Navigator.of(context).pop(),
                style: IconButton.styleFrom(
                  backgroundColor: Colors.black45,
                  foregroundColor: Colors.white,
                ),
                icon: const Icon(Icons.close_rounded),
              ),
            ),
            if (widget.title != null && widget.title!.isNotEmpty)
              Positioned(
                left: 56,
                right: 16,
                top: 14,
                child: Text(
                  widget.title!,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(
                    color: Colors.white,
                    fontSize: 14,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }

  Widget _content(AppPalette palette) {
    if (_initializing) {
      return const Center(
        child: SizedBox(
          width: 28,
          height: 28,
          child: CircularProgressIndicator(strokeWidth: 2.4),
        ),
      );
    }
    final controller = _controller;
    if (_error != null || controller == null || !controller.value.isInitialized) {
      return Padding(
        padding: const EdgeInsets.all(28),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            SoftIcon(
              icon: Icons.videocam_off_outlined,
              background: palette.coralSoft,
              foreground: palette.coralInk,
              size: 60,
            ),
            const SizedBox(height: 14),
            Text(
              _error ?? '视频不可用',
              textAlign: TextAlign.center,
              style: const TextStyle(color: Colors.white70, fontSize: 13),
            ),
            const SizedBox(height: 14),
            OutlinedButton(
              onPressed: () {
                setState(() {
                  _error = null;
                  _initializing = true;
                });
                _controller?.dispose();
                _init();
              },
              style: OutlinedButton.styleFrom(
                foregroundColor: Colors.white,
                side: const BorderSide(color: Colors.white38),
              ),
              child: const Text('重试'),
            ),
          ],
        ),
      );
    }
    return AspectRatio(
      aspectRatio: controller.value.aspectRatio == 0
          ? 16 / 9
          : controller.value.aspectRatio,
      child: Stack(
        alignment: Alignment.bottomCenter,
        children: [
          VideoPlayer(controller),
          GestureDetector(
            behavior: HitTestBehavior.opaque,
            onTap: () {
              setState(() {
                if (controller.value.isPlaying) {
                  controller.pause();
                } else {
                  controller.play();
                }
              });
            },
            child: AnimatedOpacity(
              opacity: controller.value.isPlaying ? 0 : 1,
              duration: const Duration(milliseconds: 180),
              child: Container(
                color: Colors.black26,
                alignment: Alignment.center,
                child: const Icon(
                  Icons.play_circle_fill_rounded,
                  size: 64,
                  color: Colors.white70,
                ),
              ),
            ),
          ),
          Container(
            padding: const EdgeInsets.fromLTRB(8, 0, 8, 6),
            decoration: const BoxDecoration(
              gradient: LinearGradient(
                begin: Alignment.topCenter,
                end: Alignment.bottomCenter,
                colors: [Colors.transparent, Colors.black54],
              ),
            ),
            child: Row(
              children: [
                IconButton(
                  onPressed: () {
                    setState(() {
                      if (controller.value.isPlaying) {
                        controller.pause();
                      } else {
                        controller.play();
                      }
                    });
                  },
                  color: Colors.white,
                  icon: Icon(
                    controller.value.isPlaying
                        ? Icons.pause_rounded
                        : Icons.play_arrow_rounded,
                  ),
                ),
                Expanded(
                  child: VideoProgressIndicator(
                    controller,
                    allowScrubbing: true,
                    padding: const EdgeInsets.symmetric(vertical: 8),
                    colors: VideoProgressColors(
                      playedColor: palette.coral,
                      bufferedColor: Colors.white24,
                      backgroundColor: Colors.white12,
                    ),
                  ),
                ),
                const SizedBox(width: 8),
                Text(
                  _durationText(controller.value.position,
                      controller.value.duration),
                  style: const TextStyle(
                    color: Colors.white,
                    fontSize: 11,
                    fontFeatures: [FontFeature.tabularFigures()],
                  ),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }

  String _durationText(Duration position, Duration total) {
    String two(int value) => value.toString().padLeft(2, '0');
    final p = '${two(position.inMinutes)}:${two(position.inSeconds % 60)}';
    final t = '${two(total.inMinutes)}:${two(total.inSeconds % 60)}';
    return '$p / $t';
  }
}
