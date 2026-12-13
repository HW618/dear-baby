import 'dart:io';

import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'package:dear_baby/core/update/apk_downloader.dart';
import 'package:dear_baby/core/update/apk_installer.dart';
import 'package:dear_baby/core/update/app_release.dart';
import 'package:dear_baby/core/update/update_service.dart';
import 'package:dear_baby/core/widgets/common.dart';

/// Presents [status] and, when an update is available, offers to install it.
///
/// [silentWhenUpToDate] is used by the startup check so an up-to-date or
/// offline client sees nothing. [onlyMandatory] restricts the prompt to
/// releases the server marked as required.
Future<void> presentUpdateStatus(
  BuildContext context, {
  required UpdateService? service,
  required AppReleaseStatus? status,
  bool onlyMandatory = false,
  bool silentWhenUpToDate = false,
}) async {
  if (service == null) {
    if (!silentWhenUpToDate) showToast(context, '更新服务尚未初始化');
    return;
  }
  if (status == null) {
    if (!silentWhenUpToDate) showToast(context, '检查更新失败，请稍后重试');
    return;
  }
  final latest = status.latest;
  if (status.updateAvailable && latest != null) {
    if (!onlyMandatory || status.mandatory) {
      await showUpdateDialog(context, status: status, service: service);
    }
    return;
  }
  if (silentWhenUpToDate) return;
  if (status.mandatory) {
    showToast(context, '当前版本已不受支持，请联系管理员获取更新');
    return;
  }
  showToast(context, '当前已是最新版本');
}

Future<void> showUpdateDialog(
  BuildContext context, {
  required AppReleaseStatus status,
  required UpdateService service,
}) {
  final mandatory = status.mandatory;
  return showDialog<void>(
    context: context,
    barrierDismissible: !mandatory,
    builder: (dialogContext) {
      return PopScope(
        canPop: !mandatory,
        child: AlertDialog(
          title: Text('发现新版本 ${status.latest?.version ?? ''}'),
          content: SingleChildScrollView(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: [
                if (mandatory)
                  const Padding(
                    padding: EdgeInsets.only(bottom: 8),
                    child: Text('当前版本已不受支持，更新后才能继续使用。'),
                  ),
                Text(status.latest?.releaseNotes.isNotEmpty == true
                    ? status.latest!.releaseNotes
                    : '包含稳定性与体验改进。'),
                const SizedBox(height: 12),
                Text(
                  _sizeLabel(status.latest?.sizeBytes ?? 0),
                  style: Theme.of(dialogContext).textTheme.bodySmall,
                ),
              ],
            ),
          ),
          actions: [
            if (!mandatory)
              TextButton(
                onPressed: () => Navigator.of(dialogContext).pop(),
                child: const Text('稍后'),
              ),
            // iOS rejects apps that terminate themselves; mandatory iOS users
            // are steered to the store instead of an exit button.
            if (mandatory && !Platform.isIOS)
              TextButton(
                onPressed: () => SystemNavigator.pop(),
                child: const Text('退出 App'),
              ),
            FilledButton(
              onPressed: () => _startUpdate(context, dialogContext, status, service),
              child: const Text('立即更新'),
            ),
          ],
        ),
      );
    },
  );
}

Future<void> _startUpdate(
  BuildContext hostContext,
  BuildContext dialogContext,
  AppReleaseStatus status,
  UpdateService service,
) async {
  final release = status.latest;
  if (release == null) return;
  final navigator = Navigator.of(dialogContext);

  if (status.platform == 'ios') {
    navigator.pop();
    if (release.externalUrl.isEmpty) {
      showToast(hostContext, '服务器尚未配置 iOS 商店链接');
      return;
    }
    try {
      await service.openStore(release.externalUrl);
    } catch (_) {
      if (hostContext.mounted) showToast(hostContext, '无法打开商店链接');
    }
    return;
  }

  final progress = ValueNotifier<double?>(null);
  final cancel = CancelToken();
  var progressVisible = true;
  var cancelled = false;
  void closeProgress() {
    if (!progressVisible) return;
    progressVisible = false;
    if (navigator.canPop()) navigator.pop();
  }

  showDialog<void>(
    context: dialogContext,
    barrierDismissible: false,
    builder: (_) => PopScope(
      canPop: false,
      child: AlertDialog(
        title: const Text('正在下载安装包'),
        content: ValueListenableBuilder<double?>(
          valueListenable: progress,
          builder: (_, value, __) => Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              LinearProgressIndicator(value: value),
              const SizedBox(height: 8),
              Text(value == null
                  ? '准备中…'
                  : '${(value * 100).clamp(0, 100).toStringAsFixed(0)}%'),
            ],
          ),
        ),
        actions: [
          TextButton(
            onPressed: () {
              cancelled = true;
              cancel.cancel('user_cancelled');
              closeProgress();
            },
            child: const Text('取消'),
          ),
        ],
      ),
    ),
  );

  try {
    final file = await service.download(
      release,
      cancelToken: cancel,
      onProgress: (received, total) {
        if (total > 0) progress.value = received / total;
      },
    );
    closeProgress();
    // The cancel token cannot interrupt the final checksum pass, so honour a
    // tap that landed after the bytes arrived.
    if (cancelled) return;
    if (navigator.canPop()) navigator.pop();
    await service.install(file);
  } catch (error) {
    closeProgress();
    if (cancelled) return;
    if (hostContext.mounted) showToast(hostContext, _friendlyError(error));
  }
}

String _friendlyError(Object error) {
  if (error is ApkDownloadException) return error.message;
  if (error is ApkInstallException) return error.message;
  if (error is DioException) {
    if (error.type == DioExceptionType.cancel) return '下载已取消';
    final code = error.response?.statusCode;
    if (code == 429) return '下载请求过于频繁，请稍后再试';
    if (code == 404) return '安装包不存在，请联系管理员';
    return '下载失败，请检查网络后重试';
  }
  return '安装包下载失败，请稍后重试';
}

String _sizeLabel(int bytes) {
  if (bytes <= 0) return '';
  return '安装包大小 ${(bytes / 1024 / 1024).toStringAsFixed(1)} MB';
}
