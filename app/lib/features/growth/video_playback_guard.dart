import 'dart:io';

import 'package:connectivity_plus/connectivity_plus.dart';
import 'package:flutter/material.dart';

import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/features/growth/video_playback_page.dart';

/// V1.4 §6.5: whether streaming a video should first warn about cellular
/// data. Local (cached) playback and Wi-Fi/ethernet never prompt.
bool needsCellularVideoPrompt({
  required bool reminderEnabled,
  required bool hasLocalCopy,
  required List<ConnectivityResult> connectivity,
}) {
  if (!reminderEnabled || hasLocalCopy) return false;
  if (connectivity.contains(ConnectivityResult.wifi) ||
      connectivity.contains(ConnectivityResult.ethernet)) {
    return false;
  }
  return connectivity.contains(ConnectivityResult.mobile);
}

String formatMediaSize(int bytes) {
  if (bytes <= 0) return '';
  if (bytes < 1024) return '$bytes B';
  final kb = bytes / 1024;
  if (kb.round() < 1024) {
    return '${kb.toStringAsFixed(0)} KB';
  }
  return '${(bytes / (1024 * 1024)).toStringAsFixed(1)} MB';
}

String cellularVideoPromptMessage(int sizeBytes) => sizeBytes > 0
    ? '该视频约 ${formatMediaSize(sizeBytes)}，当前正在使用移动网络，在线播放将消耗较多流量。'
    : '当前正在使用移动网络，在线播放将消耗较多流量。';

/// Returns true when playback may proceed. Connectivity probe failures fail
/// open so the check itself never blocks playback.
Future<bool> confirmCellularVideoPlayback(
  BuildContext context, {
  required int sizeBytes,
  required String? localPath,
}) async {
  final store = StoreProvider.read(context);
  List<ConnectivityResult> results;
  try {
    results = await Connectivity().checkConnectivity();
  } catch (_) {
    return true;
  }
  final prompt = needsCellularVideoPrompt(
    reminderEnabled: store.settings.cellularVideoReminder,
    hasLocalCopy: localPath != null,
    connectivity: results,
  );
  if (!prompt) return true;
  if (!context.mounted) return false;
  return showConfirmDialog(
    context,
    title: '移动网络提醒',
    message: cellularVideoPromptMessage(sizeBytes),
    confirmText: '继续播放',
  );
}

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
        localPath: path,
        title: title,
      ),
    ),
  );
}
