import 'dart:convert';

import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// Lifecycle of one resumable upload.
///
/// `waitingNetwork` is distinct from `failed`: the queue keeps the session and
/// resumes automatically when connectivity returns. `expired` means the server
/// no longer accepts the session (24h TTL) and a fresh session is required.
enum UploadTaskState {
  queued,
  uploading,
  paused,
  waitingNetwork,
  expired,
  failed,
  completed,
  canceled,
}

extension UploadTaskStateLabel on UploadTaskState {
  String get label {
    switch (this) {
      case UploadTaskState.queued:
        return '准备上传';
      case UploadTaskState.uploading:
        return '上传中';
      case UploadTaskState.paused:
        return '已暂停';
      case UploadTaskState.waitingNetwork:
        return '等待网络';
      case UploadTaskState.expired:
        return '已过期';
      case UploadTaskState.failed:
        return '上传失败';
      case UploadTaskState.completed:
        return '已完成';
      case UploadTaskState.canceled:
        return '已取消';
    }
  }

  bool get isTerminal =>
      this == UploadTaskState.completed ||
      this == UploadTaskState.canceled ||
      this == UploadTaskState.failed ||
      this == UploadTaskState.expired;
}

/// Album-specific completion payload. The upload itself only produces a
/// `storage_object_id`; creating the album row is the purpose-specific step.
class AlbumUploadMeta {
  const AlbumUploadMeta({
    required this.babyId,
    required this.mediaType,
    required this.takenAt,
    this.takenOffsetMinutes,
    this.latitude,
    this.longitude,
    this.city,
    this.district,
    this.locationSource = 'none',
    this.metadataSource = 'none',
    this.title,
    this.description,
    this.message,
    this.tags = const [],
    this.width,
    this.height,
    this.durationSec,
  });

  final String babyId;
  final String mediaType;
  final DateTime takenAt;
  final int? takenOffsetMinutes;
  final double? latitude;
  final double? longitude;
  final String? city;
  final String? district;
  final String locationSource;
  final String metadataSource;
  final String? title;
  final String? description;
  final String? message;
  final List<String> tags;
  final int? width;
  final int? height;
  final int? durationSec;

  Map<String, dynamic> toJson() => <String, dynamic>{
        'baby_id': babyId,
        'media_type': mediaType,
        'taken_at': takenAt.toIso8601String(),
        if (takenOffsetMinutes != null)
          'taken_offset_minutes': takenOffsetMinutes,
        if (latitude != null) 'latitude': latitude,
        if (longitude != null) 'longitude': longitude,
        if (city != null) 'city': city,
        if (district != null) 'district': district,
        'location_source': locationSource,
        'metadata_source': metadataSource,
        if (title != null) 'title': title,
        if (description != null) 'description': description,
        if (message != null) 'message': message,
        if (tags.isNotEmpty) 'tags': tags,
        if (width != null) 'width': width,
        if (height != null) 'height': height,
        if (durationSec != null) 'duration_sec': durationSec,
      };

  factory AlbumUploadMeta.fromJson(Map<String, dynamic> json) {
    return AlbumUploadMeta(
      babyId: json['baby_id'] as String? ?? '',
      mediaType: json['media_type'] as String? ?? 'image',
      takenAt: DateTime.tryParse(json['taken_at'] as String? ?? '') ??
          DateTime.now(),
      takenOffsetMinutes: (json['taken_offset_minutes'] as num?)?.toInt(),
      latitude: (json['latitude'] as num?)?.toDouble(),
      longitude: (json['longitude'] as num?)?.toDouble(),
      city: json['city'] as String?,
      district: json['district'] as String?,
      locationSource: json['location_source'] as String? ?? 'none',
      metadataSource: json['metadata_source'] as String? ?? 'none',
      title: json['title'] as String?,
      description: json['description'] as String?,
      message: json['message'] as String?,
      tags: ((json['tags'] as List?) ?? const [])
          .whereType<String>()
          .toList(growable: false),
      width: (json['width'] as num?)?.toInt(),
      height: (json['height'] as num?)?.toInt(),
      durationSec: (json['duration_sec'] as num?)?.toInt(),
    );
  }
}

class UploadTask {
  UploadTask({
    required this.id,
    required this.serverId,
    required this.purpose,
    required this.filename,
    required this.contentType,
    required this.sizeBytes,
    required this.sha256,
    required this.localPath,
    required this.createdAt,
    this.album,
    this.uploadId = '',
    this.uploadUrl = '',
    this.uploadToken = '',
    this.offsetBytes = 0,
    this.chunkSizeBytes = 4 * 1024 * 1024,
    this.expiresAt,
    this.state = UploadTaskState.queued,
    this.retries = 0,
    this.errorCode,
    this.errorMessage,
    this.storageObjectId,
    this.albumItemId,
    this.updatedAt,
    this.completedAt,
  });

  final String id;
  final String serverId;
  final String purpose;
  final String filename;
  final String contentType;
  final int sizeBytes;
  final String sha256;
  final String localPath;
  final AlbumUploadMeta? album;
  final DateTime createdAt;

  String uploadId;
  String uploadUrl;
  String uploadToken;
  int offsetBytes;
  int chunkSizeBytes;
  DateTime? expiresAt;
  UploadTaskState state;
  int retries;
  String? errorCode;
  String? errorMessage;
  String? storageObjectId;
  String? albumItemId;
  DateTime? updatedAt;
  DateTime? completedAt;

  double get progress {
    if (sizeBytes <= 0) return 0;
    return (offsetBytes / sizeBytes).clamp(0.0, 1.0);
  }

  bool get isActive =>
      state == UploadTaskState.queued ||
      state == UploadTaskState.uploading ||
      state == UploadTaskState.waitingNetwork ||
      state == UploadTaskState.paused;

  Map<String, dynamic> toJson() => <String, dynamic>{
        'id': id,
        'server_id': serverId,
        'purpose': purpose,
        'filename': filename,
        'content_type': contentType,
        'size_bytes': sizeBytes,
        'sha256': sha256,
        'local_path': localPath,
        'album': album?.toJson(),
        'upload_id': uploadId,
        'upload_url': uploadUrl,
        'upload_token': uploadToken,
        'offset_bytes': offsetBytes,
        'chunk_size_bytes': chunkSizeBytes,
        'expires_at': expiresAt?.toIso8601String(),
        'state': state.name,
        'retries': retries,
        'error_code': errorCode,
        'error_message': errorMessage,
        'storage_object_id': storageObjectId,
        'album_item_id': albumItemId,
        'created_at': createdAt.toIso8601String(),
        'updated_at': updatedAt?.toIso8601String(),
        'completed_at': completedAt?.toIso8601String(),
      };

  factory UploadTask.fromJson(Map<String, dynamic> json) {
    final albumJson = json['album'];
    final stateName = json['state'] as String? ?? 'queued';
    return UploadTask(
      id: json['id'] as String? ?? '',
      serverId: json['server_id'] as String? ?? '',
      purpose: json['purpose'] as String? ?? 'baby_album',
      filename: json['filename'] as String? ?? '',
      contentType:
          json['content_type'] as String? ?? 'application/octet-stream',
      sizeBytes: (json['size_bytes'] as num?)?.toInt() ?? 0,
      sha256: json['sha256'] as String? ?? '',
      localPath: json['local_path'] as String? ?? '',
      createdAt: DateTime.tryParse(json['created_at'] as String? ?? '') ??
          DateTime.now(),
      album: albumJson is Map
          ? AlbumUploadMeta.fromJson(albumJson.cast<String, dynamic>())
          : null,
      uploadId: json['upload_id'] as String? ?? '',
      uploadUrl: json['upload_url'] as String? ?? '',
      uploadToken: json['upload_token'] as String? ?? '',
      offsetBytes: (json['offset_bytes'] as num?)?.toInt() ?? 0,
      chunkSizeBytes:
          (json['chunk_size_bytes'] as num?)?.toInt() ?? 4 * 1024 * 1024,
      expiresAt: DateTime.tryParse(json['expires_at'] as String? ?? ''),
      state: UploadTaskState.values.firstWhere(
        (value) => value.name == stateName,
        orElse: () => UploadTaskState.queued,
      ),
      retries: (json['retries'] as num?)?.toInt() ?? 0,
      errorCode: json['error_code'] as String?,
      errorMessage: json['error_message'] as String?,
      storageObjectId: json['storage_object_id'] as String?,
      albumItemId: json['album_item_id'] as String?,
      updatedAt: DateTime.tryParse(json['updated_at'] as String? ?? ''),
      completedAt: DateTime.tryParse(json['completed_at'] as String? ?? ''),
    );
  }
}

/// Persists upload tasks per server profile so switching profiles never mixes
/// queues and unfinished transfers survive app restarts.
/// Secret storage for TUS `Upload-Token` values.
///
/// Tokens are scoped by `server_id` and task id, never written to
/// `SharedPreferences`. When the platform secure store is unavailable (unit
/// tests, desktop dev), the failure is swallowed: the queue then re-creates the
/// session, which is safe and merely loses the resume offset.
class UploadTokenVault {
  UploadTokenVault({FlutterSecureStorage? storage})
      : _storage = storage ?? const FlutterSecureStorage();

  final FlutterSecureStorage _storage;

  String _key(String serverId, String taskId) =>
      'dear_baby_upload_token_${serverId}_$taskId';

  Future<void> write(String serverId, String taskId, String token) async {
    if (serverId.isEmpty || taskId.isEmpty || token.isEmpty) return;
    try {
      await _storage.write(key: _key(serverId, taskId), value: token);
    } catch (_) {
      // See class docs: losing the token only costs a session restart.
    }
  }

  Future<void> delete(String serverId, String taskId) async {
    if (serverId.isEmpty || taskId.isEmpty) return;
    try {
      await _storage.delete(key: _key(serverId, taskId));
    } catch (_) {}
  }

  Future<String> read(String serverId, String taskId) async {
    if (serverId.isEmpty || taskId.isEmpty) return '';
    try {
      return await _storage.read(key: _key(serverId, taskId)) ?? '';
    } catch (_) {
      return '';
    }
  }
}

/// Persists upload tasks per server profile.
///
/// Task JSON deliberately excludes `upload_token`; the token lives in
/// [UploadTokenVault] under the platform secure store. The non-secret token id
/// index lets [save] delete vault entries for tasks the user removed.
class UploadTaskStore {
  UploadTaskStore(
    this._prefs, {
    required this.serverId,
    UploadTokenVault? tokenVault,
  }) : _tokens = tokenVault ?? UploadTokenVault();

  static const String _baseKey = 'dear_baby_upload_tasks_v1';
  static const String _tokenIndexBaseKey = 'dear_baby_upload_token_ids_v1';

  final SharedPreferences _prefs;
  final UploadTokenVault _tokens;
  final String serverId;

  String get _key => '${_baseKey}_$serverId';
  String get _tokenIndexKey => '${_tokenIndexBaseKey}_$serverId';

  List<UploadTask> load() {
    final raw = _prefs.getString(_key);
    if (raw == null || raw.isEmpty) return <UploadTask>[];
    try {
      final decoded = jsonDecode(raw);
      if (decoded is! List) return <UploadTask>[];
      return decoded
          .whereType<Map>()
          .map((item) => UploadTask.fromJson(item.cast<String, dynamic>()))
          .where((task) => task.id.isNotEmpty)
          .toList();
    } catch (_) {
      return <UploadTask>[];
    }
  }

  /// Restores tokens from the secure store into [tasks].
  Future<void> hydrateTokens(List<UploadTask> tasks) async {
    for (final task in tasks) {
      if (task.uploadId.isEmpty) continue;
      final token = await _tokens.read(serverId, task.id);
      if (token.isNotEmpty) task.uploadToken = token;
    }
  }

  Future<void> save(List<UploadTask> tasks) async {
    // Persist from a snapshot: the caller's queue may enqueue another task
    // while a secure-store write below is still in flight.
    final ids = <String>{};
    final json = <Map<String, dynamic>>[];
    for (final task in List<UploadTask>.of(tasks)) {
      ids.add(task.id);
      final map = task.toJson()..remove('upload_token');
      json.add(map);
      if (task.uploadToken.isEmpty) {
        await _tokens.delete(serverId, task.id);
      } else {
        await _tokens.write(serverId, task.id, task.uploadToken);
      }
    }
    // Remove secure entries for tasks that finished or were cleared.
    final previous = _prefs.getStringList(_tokenIndexKey) ?? const <String>[];
    for (final id in previous) {
      if (!ids.contains(id)) await _tokens.delete(serverId, id);
    }
    await _prefs.setStringList(_tokenIndexKey, ids.toList());
    await _prefs.setString(_key, jsonEncode(json));
  }
}
