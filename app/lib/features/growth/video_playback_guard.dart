import 'dart:io';

import 'package:flutter/material.dart';

import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/features/growth/video_cellular_prompt.dart';
import 'package:dear_baby/features/growth/video_playback_page.dart';

export 'package:dear_baby/features/growth/video_cellular_prompt.dart';

/// Opens [VideoPlaybackPage], preferring the managed local copy and asking
/// before streaming over cellular data.
Future<void> openGuardedVideoPlayback(
  BuildContext context, {
  required String url,
  required int sizeBytes,
  String? localPath,
  String? title,
}) async {
  if (url.isEmpty && localPath == null) {
    showToast(context, '视频地址尚未同步，请稍后重试');
    return;
  }
  final rawPath =
      localPath ?? StoreProvider.read(context).resolveCachedMediaPath(url);
  // A cached path resolved earlier may have been LRU-evicted since; only a
  // file that still exists counts as a local copy (prompt + player source).
  final path =
      rawPath != null && File(rawPath).existsSync() ? rawPath : null;
  if (!await confirmCellularVideoPlayback(
    context,
    sizeBytes: sizeBytes,
    localPath: path,
  )) {
    return;
  }
  if (!context.mounted) return;
  await Navigator.of(context).push(
    MaterialPageRoute(
      builder: (_) => VideoPlaybackPage(
        url: url,
        sizeBytes: sizeBytes,
        localPath: path,
        title: title,
      ),
    ),
  );
}
