import 'package:flutter/material.dart';

import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/upload/upload_queue.dart';
import 'package:dear_baby/core/upload/upload_task.dart';
import 'package:dear_baby/core/widgets/common.dart';

/// Upload center for persisted TUS transfers.
///
/// A force-killed app cannot keep a transfer alive; the page shows the parked
/// task honestly and resumes from the server offset when the user returns.
class UploadCenterPage extends StatelessWidget {
  const UploadCenterPage({super.key});

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final store = StoreProvider.of(context);
    final queue = store.uploadQueue;
    final tasks = queue?.tasks ?? const <UploadTask>[];
    return Scaffold(
      body: SafeArea(
        child: Column(
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(10, 6, 14, 4),
              child: Row(
                children: [
                  SquareIconButton(
                    icon: Icons.chevron_left_rounded,
                    onTap: () => Navigator.of(context).pop(),
                  ),
                  const SizedBox(width: 4),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          '上传中心',
                          style: TextStyle(
                            fontSize: 22,
                            fontWeight: FontWeight.w700,
                            color: palette.ink,
                          ),
                        ),
                        Text(
                          queue == null
                              ? '连接家庭服务器后可用'
                              : '${queue.activeCount} 项进行中 · 回到应用后会自动从断点继续',
                          style:
                              TextStyle(fontSize: 11.5, color: palette.muted),
                        ),
                      ],
                    ),
                  ),
                  if (queue != null && tasks.any((t) => !t.isActive))
                    TextButton(
                      onPressed: () => queue.clearFinished(),
                      child: const Text('清除记录'),
                    ),
                ],
              ),
            ),
            if (queue != null && queue.notificationsDenied)
              _permissionBanner(palette),
            Expanded(
              child: queue == null
                  ? _empty(
                      palette,
                      icon: Icons.cloud_off_outlined,
                      title: '尚未连接服务器',
                      message: '连接家庭服务器后，相册上传会在后台排队并支持续传。',
                    )
                  : tasks.isEmpty
                      ? _empty(
                          palette,
                          icon: Icons.cloud_upload_outlined,
                          title: '没有上传任务',
                          message: '从成长中心「相册」选择照片或视频，'
                              '上传会自动进入这里。',
                        )
                      : ListView.separated(
                          padding: const EdgeInsets.fromLTRB(16, 10, 16, 28),
                          itemCount: tasks.length,
                          separatorBuilder: (_, __) =>
                              const SizedBox(height: 10),
                          itemBuilder: (context, index) => _taskCard(
                            context,
                            palette,
                            queue,
                            tasks[tasks.length - 1 - index],
                          ),
                        ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _permissionBanner(AppPalette palette) {
    return Container(
      margin: const EdgeInsets.fromLTRB(16, 8, 16, 0),
      padding: const EdgeInsets.fromLTRB(12, 10, 12, 10),
      decoration: BoxDecoration(
        color: palette.amberSoft,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: palette.amber.withValues(alpha: .35)),
      ),
      child: Row(
        children: [
          Icon(Icons.notifications_off_outlined,
              size: 18, color: palette.amberInk),
          const SizedBox(width: 8),
          Expanded(
            child: Text(
              '系统通知未开启，上传进度只在应用内显示；传输本身不受影响。',
              style: TextStyle(
                fontSize: 11,
                height: 1.45,
                color: palette.amberInk,
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _taskCard(
    BuildContext context,
    AppPalette palette,
    UploadQueue queue,
    UploadTask task,
  ) {
    final isVideo = task.album?.mediaType == 'video';
    final statusColor = switch (task.state) {
      UploadTaskState.completed => palette.sageInk,
      UploadTaskState.failed || UploadTaskState.expired => palette.danger,
      UploadTaskState.waitingNetwork => palette.amberInk,
      UploadTaskState.paused => palette.muted,
      UploadTaskState.canceled => palette.muted2,
      _ => palette.coralInk,
    };
    final statusBackground = switch (task.state) {
      UploadTaskState.completed => palette.sageSoft,
      UploadTaskState.failed || UploadTaskState.expired => palette.dangerSoft,
      UploadTaskState.waitingNetwork => palette.amberSoft,
      UploadTaskState.canceled => palette.cardSoft,
      _ => palette.coralSoft,
    };
    return Container(
      padding: const EdgeInsets.fromLTRB(13, 12, 13, 11),
      decoration: BoxDecoration(
        color: palette.card,
        borderRadius: BorderRadius.circular(18),
        border: Border.all(color: palette.line),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              SoftIcon(
                icon: isVideo ? Icons.videocam_outlined : Icons.image_outlined,
                background: palette.cardSoft,
                foreground: palette.inkSoft,
                size: 40,
              ),
              const SizedBox(width: 10),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      task.filename,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        fontSize: 13,
                        fontWeight: FontWeight.w700,
                        color: palette.ink,
                      ),
                    ),
                    const SizedBox(height: 2),
                    Text(
                      '${_sizeText(task.sizeBytes)} · '
                      '${_progressText(task)}',
                      style: TextStyle(fontSize: 10.5, color: palette.muted),
                    ),
                  ],
                ),
              ),
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                decoration: BoxDecoration(
                  color: statusBackground,
                  borderRadius: BorderRadius.circular(8),
                ),
                child: Text(
                  task.state.label,
                  style: TextStyle(
                    fontSize: 9.5,
                    fontWeight: FontWeight.w800,
                    color: statusColor,
                  ),
                ),
              ),
            ],
          ),
          if (task.isActive) ...[
            const SizedBox(height: 10),
            ClipRRect(
              borderRadius: BorderRadius.circular(4),
              child: LinearProgressIndicator(
                value: task.state == UploadTaskState.waitingNetwork ||
                        task.state == UploadTaskState.paused
                    ? task.progress
                    : (task.progress > 0 ? task.progress : null),
                minHeight: 5,
                backgroundColor: palette.cardSoft,
                color: statusColor,
              ),
            ),
          ],
          if (task.errorMessage != null &&
              task.state != UploadTaskState.completed) ...[
            const SizedBox(height: 8),
            Text(
              task.errorMessage!,
              style: TextStyle(
                fontSize: 10.8,
                height: 1.45,
                color: task.state == UploadTaskState.waitingNetwork
                    ? palette.amberInk
                    : palette.danger,
              ),
            ),
          ],
          if (task.state == UploadTaskState.completed &&
              task.albumItemId != null) ...[
            const SizedBox(height: 8),
            Row(
              children: [
                Icon(Icons.check_circle_outline_rounded,
                    size: 14, color: palette.sageInk),
                const SizedBox(width: 5),
                Expanded(
                  child: Text(
                    '已加入宝宝相册',
                    style: TextStyle(
                      fontSize: 10.8,
                      fontWeight: FontWeight.w600,
                      color: palette.sageInk,
                    ),
                  ),
                ),
              ],
            ),
          ],
          const SizedBox(height: 8),
          Row(
            mainAxisAlignment: MainAxisAlignment.end,
            children: _actions(context, palette, queue, task),
          ),
        ],
      ),
    );
  }

  List<Widget> _actions(
    BuildContext context,
    AppPalette palette,
    UploadQueue queue,
    UploadTask task,
  ) {
    final widgets = <Widget>[];
    void add(String label, IconData icon, VoidCallback onTap,
        {bool danger = false}) {
      widgets.add(
        TextButton.icon(
          onPressed: onTap,
          icon: Icon(icon, size: 15, color: danger ? palette.danger : null),
          label: Text(
            label,
            style: TextStyle(
              fontSize: 11.5,
              color: danger ? palette.danger : null,
            ),
          ),
          style: TextButton.styleFrom(
            padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 5),
            minimumSize: const Size(0, 32),
            tapTargetSize: MaterialTapTargetSize.shrinkWrap,
          ),
        ),
      );
    }

    switch (task.state) {
      case UploadTaskState.queued:
        add('暂停', Icons.pause_rounded, () => queue.pause(task.id));
        break;
      case UploadTaskState.uploading:
        add('暂停', Icons.pause_rounded, () => queue.pause(task.id));
        break;
      case UploadTaskState.paused:
        add('继续', Icons.play_arrow_rounded, () => queue.resume(task.id));
        break;
      case UploadTaskState.waitingNetwork:
        add('立即重试', Icons.wifi_tethering_rounded, () => queue.resume(task.id));
        break;
      case UploadTaskState.failed:
      case UploadTaskState.expired:
        // A task that lost its baby id fails the same way on every retry;
        // only「清除记录」can resolve it, so no retry action is offered.
        if (task.errorCode != 'MISSING_BABY') {
          add('重试', Icons.refresh_rounded, () => queue.retry(task.id));
        }
        break;
      case UploadTaskState.completed:
      case UploadTaskState.canceled:
        break;
    }
    if (task.isActive) {
      add(
        '取消',
        Icons.close_rounded,
        () => _confirmCancel(context, queue, task),
        danger: true,
      );
    }
    return widgets;
  }

  Future<void> _confirmCancel(
    BuildContext context,
    UploadQueue queue,
    UploadTask task,
  ) async {
    final yes = await showConfirmDialog(
      context,
      title: '取消上传？',
      message: '「${task.filename}」将停止上传，已传输的分片会被服务端清理。',
      confirmText: '取消上传',
      danger: true,
    );
    if (yes) await queue.cancel(task.id);
  }

  Widget _empty(
    AppPalette palette, {
    required IconData icon,
    required String title,
    required String message,
  }) {
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(30),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            SoftIcon(
              icon: icon,
              background: palette.coralSoft,
              foreground: palette.coralInk,
              size: 64,
            ),
            const SizedBox(height: 16),
            Text(
              title,
              style: TextStyle(
                fontSize: 16.5,
                fontWeight: FontWeight.w800,
                color: palette.ink,
              ),
            ),
            const SizedBox(height: 6),
            Text(
              message,
              textAlign: TextAlign.center,
              style: TextStyle(fontSize: 12, color: palette.muted, height: 1.5),
            ),
          ],
        ),
      ),
    );
  }

  String _sizeText(int bytes) {
    if (bytes >= 1024 * 1024) {
      return '${(bytes / (1024 * 1024)).toStringAsFixed(1)} MB';
    }
    if (bytes >= 1024) return '${(bytes / 1024).toStringAsFixed(0)} KB';
    return '$bytes B';
  }

  String _progressText(UploadTask task) {
    final percent = (task.progress * 100).clamp(0, 100).toStringAsFixed(0);
    if (task.state == UploadTaskState.completed) return '100%';
    return '$percent%';
  }
}
