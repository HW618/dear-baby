import 'dart:async';
import 'dart:io';
import 'dart:math' as math;

import 'package:crypto/crypto.dart';
import 'package:flutter/foundation.dart';
import 'package:path_provider/path_provider.dart';
import 'package:uuid/uuid.dart';

import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/upload/tus_client.dart';
import 'package:dear_baby/core/upload/upload_task.dart';

typedef UploadPermissionRequester = Future<bool> Function();
typedef UploadNoticeShower = Future<void> Function({
  required int id,
  required String title,
  required String body,
});
typedef AlbumCreatedCallback = Future<void> Function(
  AlbumItem item,
  UploadTask task,
);

/// Sequential, persistent TUS upload queue.
///
/// Only one task transfers at a time to keep progress deterministic on weak
/// networks. Every state transition is persisted, so a process restart recovers
/// the exact offset and the next `PATCH` continues from there.
class UploadQueue extends ChangeNotifier {
  UploadQueue({
    required TusUploadApi api,
    required UploadTaskStore store,
    required this.serverId,
    UploadPermissionRequester? requestNotificationPermission,
    UploadNoticeShower? showNotice,
    AlbumCreatedCallback? onAlbumCreated,
  })  : _api = api,
        _store = store,
        _requestNotificationPermission = requestNotificationPermission,
        _showNotice = showNotice,
        _onAlbumCreated = onAlbumCreated;

  final TusUploadApi _api;
  final UploadTaskStore _store;
  final String serverId;
  final UploadPermissionRequester? _requestNotificationPermission;
  final UploadNoticeShower? _showNotice;
  final AlbumCreatedCallback? _onAlbumCreated;

  final Map<String, int> _lastProgressNoticePercent = <String, int>{};

  final List<UploadTask> _tasks = <UploadTask>[];
  final Set<String> _cancelRequested = <String>{};
  Future<void> _saveChain = Future<void>.value();
  bool _running = false;
  bool _permissionChecked = false;
  bool notificationsDenied = false;

  List<UploadTask> get tasks => List<UploadTask>.unmodifiable(_tasks);

  List<UploadTask> get activeTasks =>
      _tasks.where((task) => task.isActive).toList(growable: false);

  int get activeCount => activeTasks.length;

  UploadTask? byId(String id) {
    for (final task in _tasks) {
      if (task.id == id) return task;
    }
    return null;
  }

  Future<void> init() async {
    _tasks
      ..clear()
      ..addAll(
          _store.load()..sort((a, b) => a.createdAt.compareTo(b.createdAt)));
    // Upload-Token values are kept in the platform secure store, not in the
    // task JSON. Restore them before any HEAD/PATCH so a restart can resume.
    await _store.hydrateTokens(_tasks);
    // A process killed mid-transfer leaves `uploading` on disk. Demote it to
    // `waitingNetwork` so the UI never pretends an interrupted transfer is
    // still running; the next pump resumes from the persisted offset.
    for (final task in _tasks) {
      if (task.state == UploadTaskState.uploading) {
        task.state = UploadTaskState.waitingNetwork;
      }
    }
    await _save();
    notifyListeners();
    if (_tasks.any((task) => task.isActive)) {
      unawaited(pump());
    }
  }

  Future<UploadTask> enqueueAlbumFile({
    required String babyId,
    required String localPath,
    required String filename,
    required String contentType,
    required int sizeBytes,
    required AlbumUploadMeta album,
    String? sha256,
  }) async {
    final hash = sha256 ?? await sha256File(localPath);
    final taskId = const Uuid().v4();
    // The picker's cache can be purged by iOS/Android before a retry. Copy the
    // bytes into application support so a process restart can still resume.
    final durablePath = await _persistLocalCopy(taskId, localPath);
    final task = UploadTask(
      id: taskId,
      serverId: serverId,
      purpose: 'baby_album',
      filename: filename,
      contentType: contentType,
      sizeBytes: sizeBytes,
      sha256: hash,
      localPath: durablePath,
      album: album,
      createdAt: DateTime.now(),
      updatedAt: DateTime.now(),
    );
    _tasks.add(task);
    await _save();
    notifyListeners();
    await _ensureNotificationPermission();
    unawaited(pump());
    return task;
  }

  Future<void> pump() async {
    if (_running) return;
    _running = true;
    try {
      while (true) {
        UploadTask? next;
        for (final task in _tasks) {
          if (task.state == UploadTaskState.queued) {
            next = task;
            break;
          }
        }
        if (next == null) break;
        await _process(next);
        if (next.state == UploadTaskState.waitingNetwork) {
          // Do not spin through the remaining queue on a dead network.
          break;
        }
      }
    } finally {
      _running = false;
      notifyListeners();
    }
  }

  Future<void> _process(UploadTask task) async {
    if (task.state != UploadTaskState.queued) return;
    task.state = UploadTaskState.uploading;
    task.errorCode = null;
    task.errorMessage = null;
    await _save();
    notifyListeners();

    try {
      await _ensureSession(task);
      if (task.state != UploadTaskState.uploading) return;

      final file = File(task.localPath);
      if (!await file.exists()) {
        await _fail(task, 'FILE_MISSING', '本地文件已被移动或删除，无法继续上传');
        return;
      }

      final raf = await file.open();
      try {
        while (task.offsetBytes < task.sizeBytes) {
          if (_cancelRequested.contains(task.id)) {
            _cancelRequested.remove(task.id);
            return;
          }
          if (task.state == UploadTaskState.paused) {
            await _save();
            notifyListeners();
            return;
          }
          final remaining = task.sizeBytes - task.offsetBytes;
          final length = math.min(task.chunkSizeBytes, remaining);
          await raf.setPosition(task.offsetBytes);
          final chunk = await raf.read(length);
          if (chunk.isEmpty) {
            await _fail(task, 'FILE_TRUNCATED', '本地文件长度与上传会话不一致');
            return;
          }
          try {
            final nextOffset = await _api.uploadChunk(
              uploadUrl: task.uploadUrl,
              uploadToken: task.uploadToken,
              offsetBytes: task.offsetBytes,
              chunk: Uint8List.fromList(chunk),
            );
            task.offsetBytes = nextOffset;
            task.updatedAt = DateTime.now();
            await _save();
            notifyListeners();
            _maybeNotifyProgress(task);
          } on ApiException catch (error) {
            if (error.code == 'UPLOAD_OFFSET_MISMATCH') {
              final expected =
                  (error.details?['expected_offset'] as num?)?.toInt();
              final received =
                  (error.details?['received_offset'] as num?)?.toInt();
              if (expected != null) {
                task.offsetBytes = expected;
              } else if (received != null) {
                task.offsetBytes = received;
              }
              await _save();
              notifyListeners();
              continue;
            }
            rethrow;
          }
        }
      } finally {
        await raf.close();
      }

      if (task.state != UploadTaskState.uploading) return;

      final completed = await _api.uploadComplete(
        uploadUrl: task.uploadUrl,
        uploadToken: task.uploadToken,
        sha256: task.sha256,
      );
      task.storageObjectId = completed.storageObjectId;

      final album = task.album;
      if (album != null && completed.storageObjectId.isNotEmpty) {
        // Persist the client-generated album id before the request so a lost
        // response can be retried without creating a duplicate record.
        final recordId = (task.albumItemId ?? '').isNotEmpty
            ? task.albumItemId!
            : const Uuid().v4();
        task.albumItemId = recordId;
        await _save();
        final item = await _api.createAlbumItem(
          album.babyId,
          id: recordId,
          storageObjectId: completed.storageObjectId,
          mediaType: album.mediaType,
          takenAt: album.takenAt,
          takenOffsetMinutes: album.takenOffsetMinutes,
          latitude: album.latitude,
          longitude: album.longitude,
          city: album.city,
          district: album.district,
          locationSource: album.locationSource,
          metadataSource: album.metadataSource,
          title: album.title,
          description: album.description,
          message: album.message,
          tags: album.tags,
          width: album.width,
          height: album.height,
          durationSec: album.durationSec,
        );
        task.albumItemId = item.id;
        // Location lookup runs after the bytes are safely uploaded; a missing
        // offline geo database must never block the transfer.
        unawaited(_onAlbumCreated?.call(item, task) ?? Future<void>.value());
      }

      task.state = UploadTaskState.completed;
      task.offsetBytes = task.sizeBytes;
      task.completedAt = DateTime.now();
      task.updatedAt = task.completedAt;
      await _save();
      notifyListeners();
      await _deleteLocalCopy(task);
      unawaited(_notify(
        task,
        title: '上传完成',
        body: '${task.filename} 已加入宝宝相册',
      ));
    } on ApiException catch (error) {
      if (error.code == 'NETWORK_ERROR' || error.statusCode == 0) {
        task.state = UploadTaskState.waitingNetwork;
        task.errorCode = error.code;
        task.errorMessage = '网络已断开，联网后会自动继续';
        await _save();
        notifyListeners();
        return;
      }
      if (error.statusCode == 410 || error.code == 'UPLOAD_SESSION_EXPIRED') {
        task.state = UploadTaskState.expired;
        task.errorCode = error.code;
        task.errorMessage = '上传会话已过期，请重试';
        await _save();
        notifyListeners();
        unawaited(_notify(
          task,
          title: '上传已过期',
          body: '${task.filename} 需要重新上传',
        ));
        return;
      }
      if (error.code == 'UPLOAD_HASH_MISMATCH' || error.statusCode == 422) {
        await _fail(
          task,
          'UPLOAD_HASH_MISMATCH',
          '文件内容与上传前不一致，请重新选择文件',
        );
        return;
      }
      if (error.statusCode == 413 || error.code == 'FILE_TOO_LARGE') {
        await _fail(task, 'FILE_TOO_LARGE', '文件超过服务器允许的大小');
        return;
      }
      task.retries += 1;
      if (task.retries >= 3) {
        await _fail(task, error.code, error.message);
        return;
      }
      task.state = UploadTaskState.queued;
      task.errorCode = error.code;
      task.errorMessage = error.message;
      await _save();
      notifyListeners();
    } catch (error) {
      await _fail(task, 'UPLOAD_FAILED', '上传失败，请重试');
    }
  }

  Future<void> _ensureSession(UploadTask task) async {
    final album = task.album;
    if (task.purpose == 'baby_album' &&
        (album == null || album.babyId.trim().isEmpty)) {
      // Persisted tasks can outlive the login session that created them. A
      // missing baby can never resolve to an upload endpoint, so fail with an
      // actionable message instead of retrying a malformed URL.
      await _fail(task, 'MISSING_BABY', '宝宝信息已失效，请重新选择照片上传');
      return;
    }
    if (task.uploadId.isNotEmpty) {
      try {
        final status = await _api.uploadHead(
          uploadUrl: task.uploadUrl,
          uploadToken: task.uploadToken,
        );
        if (status.isCancelled || status.isExpired) {
          _clearSession(task);
        } else if (status.isCompleted) {
          task.offsetBytes =
              status.sizeBytes > 0 ? status.sizeBytes : task.sizeBytes;
          return;
        } else {
          task.offsetBytes = status.offsetBytes;
          if (status.expiresAt != null) task.expiresAt = status.expiresAt;
          return;
        }
      } on ApiException catch (error) {
        if (error.statusCode == 404 || error.statusCode == 410) {
          _clearSession(task);
        } else {
          rethrow;
        }
      }
    }

    final session = await _api.createUploadSession(
      babyId: task.album?.babyId,
      purpose: task.purpose,
      filename: task.filename,
      contentType: task.contentType,
      sizeBytes: task.sizeBytes,
      sha256: task.sha256,
    );
    if (session.alreadyExists) {
      task.storageObjectId = session.existingAlbumItem?.storageObjectId;
      task.albumItemId = session.existingAlbumItem?.id;
      task.state = UploadTaskState.completed;
      task.offsetBytes = task.sizeBytes;
      task.completedAt = DateTime.now();
      task.updatedAt = task.completedAt;
      task.errorCode = null;
      task.errorMessage = null;
      await _save();
      notifyListeners();
      return;
    }
    task.uploadId = session.uploadId;
    task.uploadUrl = session.uploadUrl;
    task.uploadToken = session.uploadToken;
    task.offsetBytes = session.offsetBytes;
    task.chunkSizeBytes = session.chunkSizeBytes > 0
        ? session.chunkSizeBytes
        : task.chunkSizeBytes;
    task.expiresAt = session.expiresAt;
    await _save();
    notifyListeners();
  }

  void _clearSession(UploadTask task) {
    task.uploadId = '';
    task.uploadUrl = '';
    task.uploadToken = '';
    task.offsetBytes = 0;
    task.expiresAt = null;
  }

  Future<void> pause(String id) async {
    final task = byId(id);
    if (task == null) return;
    if (task.state == UploadTaskState.queued ||
        task.state == UploadTaskState.uploading) {
      task.state = UploadTaskState.paused;
      await _save();
      notifyListeners();
    }
  }

  Future<void> resume(String id) async {
    final task = byId(id);
    if (task == null) return;
    if (task.state == UploadTaskState.paused ||
        task.state == UploadTaskState.waitingNetwork ||
        task.state == UploadTaskState.failed ||
        task.state == UploadTaskState.expired) {
      if (task.state == UploadTaskState.expired) {
        _clearSession(task);
      }
      task.state = UploadTaskState.queued;
      task.errorCode = null;
      task.errorMessage = null;
      task.retries = 0;
      await _save();
      notifyListeners();
      await _ensureNotificationPermission();
      unawaited(pump());
    }
  }

  Future<void> cancel(String id) async {
    final task = byId(id);
    if (task == null) return;
    _cancelRequested.add(id);
    task.state = UploadTaskState.canceled;
    task.errorCode = 'UPLOAD_CANCELED';
    task.errorMessage = '已取消上传';
    await _save();
    notifyListeners();
    if (task.uploadId.isNotEmpty && task.uploadToken.isNotEmpty) {
      try {
        await _api.uploadCancel(
          uploadUrl: task.uploadUrl,
          uploadToken: task.uploadToken,
        );
      } catch (_) {
        // Local cancellation wins even when the server is unreachable.
      }
      _clearSession(task);
      await _save();
    }
    await _deleteLocalCopy(task);
  }

  Future<void> retry(String id) => resume(id);

  Future<void> clearFinished() async {
    final removed = _tasks
        .where((task) =>
            task.state == UploadTaskState.completed ||
            task.state == UploadTaskState.canceled ||
            task.state == UploadTaskState.failed ||
            task.state == UploadTaskState.expired)
        .toList(growable: false);
    _tasks.removeWhere((task) => removed.contains(task));
    await _save();
    for (final task in removed) {
      await _deleteLocalCopy(task);
    }
    notifyListeners();
  }

  /// Called on app resume and after a successful API call: promotes tasks that
  /// were parked because the network was down.
  Future<void> resumeWaiting() async {
    var changed = false;
    for (final task in _tasks) {
      if (task.state == UploadTaskState.waitingNetwork) {
        task.state = UploadTaskState.queued;
        task.errorCode = null;
        task.errorMessage = null;
        changed = true;
      }
    }
    if (changed) {
      await _save();
      notifyListeners();
      unawaited(pump());
    }
  }

  Future<void> _fail(UploadTask task, String code, String message) async {
    task.state = UploadTaskState.failed;
    task.errorCode = code;
    task.errorMessage = message;
    task.updatedAt = DateTime.now();
    await _save();
    notifyListeners();
    unawaited(_notify(task, title: '上传失败', body: '${task.filename}：$message'));
  }

  /// Persists a snapshot of the queue. Writes are serialized so a secure-store
  /// write from one transition cannot interleave with (or overwrite) a newer
  /// state written by another, which previously raced with concurrent enqueues.
  Future<void> _save() {
    final snapshot = List<UploadTask>.of(_tasks);
    final next = _saveChain.then((_) => _store.save(snapshot));
    _saveChain = next.catchError((Object _) {});
    return next;
  }

  /// Copies a picked file into app support storage and returns the new path.
  /// Falls back to the original path when path_provider is unavailable (unit
  /// tests, unsupported desktop platforms).
  Future<String> _persistLocalCopy(String taskId, String sourcePath) async {
    try {
      final support = await getApplicationSupportDirectory();
      final dir = Directory(
        '${support.path}${Platform.pathSeparator}dear_baby_uploads'
        '${Platform.pathSeparator}$serverId',
      );
      await dir.create(recursive: true);
      final source = File(sourcePath);
      if (!await source.exists()) return sourcePath;
      final dot = sourcePath.lastIndexOf('.');
      final extension = dot >= 0 && sourcePath.length - dot <= 8
          ? sourcePath.substring(dot)
          : '';
      final target = '${dir.path}${Platform.pathSeparator}$taskId$extension';
      await source.copy(target);
      return target;
    } catch (_) {
      return sourcePath;
    }
  }

  Future<void> _deleteLocalCopy(UploadTask task) async {
    try {
      if (!task.localPath.contains(
          '${Platform.pathSeparator}dear_baby_uploads${Platform.pathSeparator}')) {
        return;
      }
      final file = File(task.localPath);
      if (await file.exists()) await file.delete();
    } catch (_) {
      // Best effort: an orphaned copy is harmless and will be replaced.
    }
  }

  void _maybeNotifyProgress(UploadTask task) {
    if (_showNotice == null || notificationsDenied || task.sizeBytes <= 0) {
      return;
    }
    final percent = ((task.offsetBytes / task.sizeBytes) * 100).floor();
    if (percent >= 100) return;
    final last = _lastProgressNoticePercent[task.id] ?? -10;
    if (percent - last < 10) return;
    _lastProgressNoticePercent[task.id] = percent;
    unawaited(_notify(
      task,
      title: '正在上传',
      body: '${task.filename} · $percent%',
    ));
  }

  Future<void> _ensureNotificationPermission() async {
    if (_permissionChecked || _requestNotificationPermission == null) return;
    _permissionChecked = true;
    try {
      final granted = await _requestNotificationPermission();
      notificationsDenied = !granted;
    } catch (_) {
      notificationsDenied = true;
    }
    notifyListeners();
  }

  Future<void> _notify(
    UploadTask task, {
    required String title,
    required String body,
  }) async {
    if (_showNotice == null || notificationsDenied) return;
    try {
      await _showNotice(
        id: task.id.hashCode & 0x7fffffff,
        title: title,
        body: body,
      );
    } catch (_) {
      // Notifications are best-effort; the upload center remains authoritative.
    }
  }

  static Future<String> sha256File(String path) async {
    final file = File(path);
    final digest = await sha256.bind(file.openRead()).first;
    return digest.toString();
  }
}
