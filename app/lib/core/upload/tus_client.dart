import 'dart:typed_data';

import 'package:dear_baby/core/data/api_mapper.dart';
import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/network/api_client.dart';
import 'package:dear_baby/core/network/api_error.dart';

/// Result of `POST /api/v1/babies/{babyId}/uploads`.
///
/// The server may short-circuit album uploads when the content hash already
/// exists in the family album. In that case [alreadyExists] is true and
/// [existingAlbumItem] carries the existing record.
class UploadSession {
  const UploadSession({
    required this.uploadId,
    required this.uploadUrl,
    required this.uploadToken,
    required this.offsetBytes,
    required this.sizeBytes,
    required this.chunkSizeBytes,
    required this.expiresAt,
    this.alreadyExists = false,
    this.existingAlbumItem,
  });

  final String uploadId;
  final String uploadUrl;
  final String uploadToken;
  final int offsetBytes;
  final int sizeBytes;
  final int chunkSizeBytes;
  final DateTime? expiresAt;
  final bool alreadyExists;
  final AlbumItem? existingAlbumItem;

  factory UploadSession.fromJson(Map<String, dynamic> json) {
    final existing = json['existing_album_item'];
    return UploadSession(
      uploadId: json['upload_id'] as String? ?? '',
      uploadUrl: json['upload_url'] as String? ?? '',
      uploadToken: json['upload_token'] as String? ?? '',
      offsetBytes: (json['offset_bytes'] as num?)?.toInt() ?? 0,
      sizeBytes: (json['size_bytes'] as num?)?.toInt() ?? 0,
      chunkSizeBytes: (json['chunk_size_bytes'] as num?)?.toInt() ?? 4194304,
      expiresAt: DateTime.tryParse(json['expires_at'] as String? ?? ''),
      alreadyExists: json['already_exists'] == true,
      existingAlbumItem: existing is Map
          ? ApiMapper.albumItemFromApi(existing.cast<String, dynamic>())
          : null,
    );
  }
}

class UploadCompleteResult {
  const UploadCompleteResult({
    required this.storageObjectId,
    required this.contentType,
    required this.sizeBytes,
    required this.sha256,
    this.url,
    this.thumbUrl,
    this.thumbStatus = 'none',
  });

  final String storageObjectId;
  final String contentType;
  final int sizeBytes;
  final String sha256;
  final String? url;
  final String? thumbUrl;
  final String thumbStatus;

  factory UploadCompleteResult.fromJson(Map<String, dynamic> json) {
    return UploadCompleteResult(
      storageObjectId: json['storage_object_id'] as String? ?? '',
      contentType: json['content_type'] as String? ?? '',
      sizeBytes: (json['size_bytes'] as num?)?.toInt() ?? 0,
      sha256: json['sha256'] as String? ?? '',
      url: json['url'] as String?,
      thumbUrl: json['thumb_url'] as String?,
      thumbStatus: json['thumb_status'] as String? ?? 'none',
    );
  }
}

class UploadSessionStatus {
  const UploadSessionStatus({
    required this.offsetBytes,
    required this.sizeBytes,
    required this.status,
    this.expiresAt,
  });

  final int offsetBytes;
  final int sizeBytes;
  final String status;
  final DateTime? expiresAt;

  bool get isCompleted => status == 'completed';
  bool get isExpired => status == 'expired';
  bool get isCancelled => status == 'cancelled';
}

/// Transport surface used by the upload queue.
///
/// Keeping this narrow lets the queue be unit-tested with an in-memory fake
/// while [ApiRepository] remains the single production implementation.
abstract class TusUploadApi {
  Future<UploadSession> createUploadSession({
    String? babyId,
    required String purpose,
    required String filename,
    required String contentType,
    required int sizeBytes,
    String? sha256,
  });

  Future<UploadSessionStatus> uploadHead({
    required String uploadUrl,
    required String uploadToken,
  });

  Future<int> uploadChunk({
    required String uploadUrl,
    required String uploadToken,
    required int offsetBytes,
    required Uint8List chunk,
  });

  Future<UploadCompleteResult> uploadComplete({
    required String uploadUrl,
    required String uploadToken,
    String? sha256,
  });

  Future<void> uploadCancel({
    required String uploadUrl,
    required String uploadToken,
  });

  Future<AlbumItem> createAlbumItem(
    String babyId, {
    required String id,
    required String storageObjectId,
    required String mediaType,
    required DateTime takenAt,
    int? takenOffsetMinutes,
    double? latitude,
    double? longitude,
    String? city,
    String? district,
    String locationSource,
    String metadataSource,
    String? title,
    String? description,
    String? message,
    List<String> tags,
    int? width,
    int? height,
    int? durationSec,
  });
}

/// TUS 1.0 subset client.
///
/// The relative [uploadUrl] is resolved against the *current* base URL on every
/// call, so a LAN -> WAN switch mid-upload continues on the reachable endpoint
/// without persisting an absolute host.
class TusClient {
  TusClient({required ApiClient client}) : _client = client;

  final ApiClient _client;

  Future<UploadSession> createSession({
    String? babyId,
    required String purpose,
    required String filename,
    required String contentType,
    required int sizeBytes,
    String? sha256,
  }) {
    final path = babyId == null
        ? '/api/v1/uploads'
        : '/api/v1/babies/$babyId/uploads';
    return _client
        .postJson(
          path,
          body: {
            'purpose': purpose,
            'filename': filename,
            'content_type': contentType,
            'size_bytes': sizeBytes,
            if (sha256 != null && sha256.isNotEmpty) 'sha256': sha256,
          },
        )
        .then(UploadSession.fromJson);
  }

  Future<UploadSessionStatus> head({
    required String uploadUrl,
    required String uploadToken,
  }) async {
    final response = await _client.tusHead(uploadUrl, uploadToken);
    final headers = response.headers;
    int readInt(String name) {
      final raw = headers.value(name);
      return int.tryParse(raw ?? '') ?? 0;
    }

    return UploadSessionStatus(
      offsetBytes: readInt('upload-offset'),
      sizeBytes: readInt('upload-length'),
      status: headers.value('upload-status') ?? 'uploading',
      expiresAt: DateTime.tryParse(headers.value('upload-expires') ?? ''),
    );
  }

  Future<int> patch({
    required String uploadUrl,
    required String uploadToken,
    required int offsetBytes,
    required Uint8List chunk,
  }) async {
    final response = await _client.tusPatch(
      uploadUrl,
      uploadToken,
      offsetBytes,
      chunk,
    );
    final raw = response.headers.value('upload-offset');
    final next = int.tryParse(raw ?? '');
    if (next == null) {
      throw ApiException(
        statusCode: 0,
        code: 'UPLOAD_OFFSET_MISSING',
        message: '上传响应缺少偏移量，请重试',
      );
    }
    return next;
  }

  Future<UploadCompleteResult> complete({
    required String uploadUrl,
    required String uploadToken,
    String? sha256,
  }) async {
    final json = await _client.tusComplete(uploadUrl, uploadToken, sha256);
    return UploadCompleteResult.fromJson(json);
  }

  Future<void> cancel({
    required String uploadUrl,
    required String uploadToken,
  }) {
    return _client.tusDelete(uploadUrl, uploadToken);
  }
}
