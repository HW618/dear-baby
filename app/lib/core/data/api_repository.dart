import 'dart:convert';
import 'dart:io';
import 'dart:math' as math;
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
import 'package:dio/dio.dart';
import 'package:uuid/uuid.dart';

import 'package:dear_baby/core/config/app_config.dart';
import 'package:dear_baby/core/config/server_profile.dart';
import 'package:dear_baby/core/data/api_mapper.dart';
import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/models/voice_models.dart';
import 'package:dear_baby/core/network/api_client.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/network/server_certificate.dart';
import 'package:dear_baby/core/network/server_info.dart';
import 'package:dear_baby/core/network/server_tls_policy.dart';
import 'package:dear_baby/core/upload/tus_client.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';

class AuthSessionResult {
  AuthSessionResult({
    required this.tokens,
    required this.member,
    required this.family,
    required this.babies,
    required this.mustChangePassword,
  });

  final AuthTokenPair tokens;
  final FamilyMember member;
  final FamilyInfo family;
  final List<BabyProfile> babies;
  final bool mustChangePassword;
}

class SyncResult {
  SyncResult({
    required this.nextSince,
    required this.nextSinceId,
    required this.hasMore,
    required this.upsertedRecords,
    required this.deletedRecordIds,
    required this.activeSleep,
    required this.customTags,
    required this.customTagIds,
  });

  final String nextSince;
  final String nextSinceId;
  final bool hasMore;
  final List<CareRecord> upsertedRecords;
  final List<String> deletedRecordIds;
  final CareRecord? activeSleep;
  final List<String> customTags;
  final Map<String, String> customTagIds;
}

class GrowthSyncResult {
  GrowthSyncResult({
    required this.nextSince,
    required this.nextSinceId,
    required this.hasMore,
    required this.upsertedMeasurements,
    required this.deletedMeasurementIds,
    this.upsertedDiaryEntries = const [],
    this.deletedDiaryEntryIds = const [],
  });

  final String nextSince;
  final String nextSinceId;
  final bool hasMore;
  final List<GrowthMeasurement> upsertedMeasurements;
  final List<String> deletedMeasurementIds;
  final List<DiaryEntry> upsertedDiaryEntries;
  final List<String> deletedDiaryEntryIds;
}

class AlbumSyncResult {
  AlbumSyncResult({
    this.nextSince = '',
    this.nextSinceId = '',
    this.hasMore = false,
    this.upsertedItems = const [],
    this.deletedItemIds = const [],
  });

  final String nextSince;
  final String nextSinceId;
  final bool hasMore;
  final List<AlbumItem> upsertedItems;
  final List<String> deletedItemIds;
}

/// One `BatchMediaURLItem` from `POST .../media-urls` (V1.4 adds the
/// thumbnail pair alongside the original signed URL).
class BatchMediaUrl {
  const BatchMediaUrl({
    required this.url,
    this.thumbUrl,
    this.thumbStatus = 'none',
  });

  final String url;
  final String? thumbUrl;
  final String thumbStatus;

  factory BatchMediaUrl.fromJson(Map<dynamic, dynamic> json) {
    return BatchMediaUrl(
      url: json['url'] as String? ?? '',
      thumbUrl: json['thumb_url'] as String?,
      thumbStatus: json['thumb_status'] as String? ?? 'none',
    );
  }
}

class ApiRepository implements TusUploadApi {
  ApiRepository(this.client, {bool Function()? tusUploadsEnabled})
      : _tusUploadsEnabled = tusUploadsEnabled;

  late final TusClient _tus = TusClient(client: client);

  factory ApiRepository.fromConfig({
    TokenPairReader? readTokens,
    TokenPairWriter? writeTokens,
    SessionExpiredCallback? onSessionExpired,
    BaseUrlProvider? baseUrlProvider,
    EndpointFailoverCallback? onEndpointFailover,
    bool Function()? tusUploadsEnabled,
    ServerTlsPolicy? tlsPolicy,
  }) {
    return ApiRepository(
      ApiClient(
        baseUrl: AppConfig.apiBaseUrl,
        baseUrlProvider: baseUrlProvider,
        readTokens: readTokens,
        writeTokens: writeTokens,
        onSessionExpired: onSessionExpired,
        onEndpointFailover: onEndpointFailover,
        tlsPolicy: tlsPolicy,
      ),
      tusUploadsEnabled: tusUploadsEnabled,
    );
  }

  final ApiClient client;
  final bool Function()? _tusUploadsEnabled;

  /// V1.3 servers advertise `tus_upload=true`. It stays false for a V1.2
  /// server, which still exposes the legacy presigned endpoints and would
  /// otherwise return 404 for every upload.
  bool get usesTusUploads => _tusUploadsEnabled?.call() ?? true;

  /// Fetches `/api/v1/public/server-info` from a candidate address without
  /// auth or the active client base URL. Used by LAN/WAN probing.
  ///
  /// HTTPS probes run through [tlsPolicy]: a certificate the system rejects
  /// surfaces as [ServerCertificateUntrustedException] carrying the presented
  /// certificate, unless the policy holds an exact endpoint pin or an
  /// explicit temporary approval for it. Probing never creates trust.
  static Future<ServerInfo> probeServerInfo(
    String baseUrl, [
    Duration timeout = const Duration(milliseconds: 2500),
    ServerTlsPolicy? tlsPolicy,
  ]) async {
    final normalized = ServerUrlPolicy.normalize(baseUrl);
    if (normalized == null) {
      throw ApiException(
        statusCode: 0,
        code: 'INVALID_SERVER_URL',
        message: '服务器地址格式不正确',
      );
    }
    final policy = tlsPolicy ?? ServerTlsPolicy.instance;
    final options = BaseOptions(
      connectTimeout: timeout,
      receiveTimeout: timeout,
      sendTimeout: timeout,
      headers: const {'Accept': 'application/json'},
      validateStatus: (_) => true,
    );
    final dio = normalized.startsWith('https://')
        ? policy.createDio(options: options)
        : Dio(options);
    try {
      final resp = await dio.get<dynamic>(
        '$normalized/api/v1/public/server-info',
      );
      final status = resp.statusCode ?? 0;
      final data = resp.data;
      if (status != 200 || data is! Map) {
        throw ApiException(
          statusCode: status,
          code: status == 0 ? 'NETWORK_ERROR' : 'HTTP_$status',
          message: status == 0 ? '无法连接服务器' : '服务器返回 $status',
        );
      }
      return ServerInfo.fromJson(data.cast<String, dynamic>());
    } on DioException catch (error) {
      if (normalized.startsWith('https://') && _looksLikeTlsFailure(error)) {
        final untrusted = policy.untrustedFor(normalized);
        if (untrusted != null) throw untrusted;
      }
      throw ApiException(
        statusCode: error.response?.statusCode ?? 0,
        code: 'NETWORK_ERROR',
        message: '无法连接服务器，请检查地址与网络',
      );
    } finally {
      dio.close(force: true);
    }
  }

  static bool _looksLikeTlsFailure(Object error) {
    Object? current = error;
    for (var depth = 0; depth < 4 && current != null; depth++) {
      final text = current.toString().toLowerCase();
      if (text.contains('handshake') ||
          text.contains('certificate') ||
          text.contains('tls') ||
          text.contains('ssl')) {
        return true;
      }
      current = current is DioException ? current.error : null;
    }
    return false;
  }

  /// Offline reverse geocoding. A missing geo database (`503 GEO_NOT_AVAILABLE`)
  /// degrades silently to no city/district instead of blocking the album import.
  Future<List<GeoPlace?>> reverseGeocode(List<GeoPoint> points) async {
    if (points.isEmpty) return const <GeoPlace?>[];
    try {
      final json = await client.postJson(
        '/api/v1/geo/reverse',
        body: {
          'points': [
            for (var i = 0; i < points.length; i++)
              {
                'id': '$i',
                'lat': points[i].latitude,
                'lng': points[i].longitude,
              },
          ],
        },
      );
      final items = (json['items'] as List?) ?? const [];
      return List<GeoPlace?>.generate(points.length, (index) {
        if (index >= items.length) return null;
        final item = items[index];
        if (item is! Map) return null;
        final map = item.cast<String, dynamic>();
        if (map['matched'] != true) return null;
        return GeoPlace(
          city: map['city'] as String?,
          district: map['district'] as String?,
        );
      });
    } on ApiException catch (error) {
      if (error.statusCode == 503 || error.code == 'GEO_NOT_AVAILABLE') {
        return List<GeoPlace?>.filled(points.length, null);
      }
      rethrow;
    }
  }

  String get _platform {
    try {
      if (Platform.isAndroid) return 'android';
      if (Platform.isIOS) return 'ios';
    } catch (_) {}
    return 'web';
  }

  // ------------------------------------------------------------------ Public

  Future<PublicRegistrationPolicy> getRegistrationPolicy() async {
    final json = await client.getJson(
      '/api/v1/public/registration-policy',
      skipAuth: true,
    );
    return PublicRegistrationPolicy.fromJson(json);
  }

  Future<PublicInvitePreview> getPublicInvite(String tokenOrLink) async {
    final token = extractInviteToken(tokenOrLink);
    if (token == null || token.isEmpty) {
      throw ApiException(
        statusCode: 404,
        code: 'INVALID_INVITE_QR',
        message: '没有识别到可用的家庭邀请',
      );
    }
    final json = await client.getJson(
      '/api/v1/public/invite/${Uri.encodeComponent(token)}',
      skipAuth: true,
    );
    return PublicInvitePreview.fromJson(json);
  }

  Future<({String captchaId, String imageDataUrl})> getPublicCaptcha() async {
    final json = await client.getJson(
      '/api/v1/public/auth/captcha',
      skipAuth: true,
    );
    return (
      captchaId: json['captcha_id'] as String? ?? '',
      imageDataUrl: json['image_data_url'] as String? ?? '',
    );
  }

  Future<FamilyCodeCheckResult> checkFamilyCode(String familyCode) async {
    final json = await client.getJson(
      '/api/v1/public/auth/family-code-check',
      query: {'family_code': familyCode.trim()},
      skipAuth: true,
    );
    return FamilyCodeCheckResult.fromJson(json);
  }

  // ------------------------------------------------------------------ Auth

  Future<int> sendVerificationCode({
    required String channel,
    required String target,
  }) async {
    final json = await client.postJson(
      '/api/v1/auth/verification-codes',
      skipAuth: true,
      body: {
        'channel': channel,
        'target': target.trim(),
        'purpose': 'register_family',
      },
    );
    return (json['cooldown_seconds'] as num?)?.toInt() ?? 60;
  }

  Future<AuthSessionResult> registerFamily({
    required String email,
    required String password,
    required String familyCode,
    required String familyName,
    required String adminUsername,
    required String babyNickname,
    required DateTime babyBirthday,
    String babyGender = 'unknown',
    String? emailCode,
    String? phone,
    String? smsCode,
    String? registrationInviteCode,
  }) async {
    final body = <String, dynamic>{
      'email': email.trim(),
      'password': password,
      'family_code': familyCode.trim(),
      'family_name': familyName.trim(),
      'admin_username': adminUsername.trim(),
      'privacy_consent': true,
      'platform': _platform,
      'baby': {
        'nickname': babyNickname.trim(),
        'gender': ApiMapper.genderToApi(babyGender),
        'birthday': dateKey(babyBirthday),
      },
    };
    if (emailCode != null && emailCode.trim().isNotEmpty) {
      body['email_code'] = emailCode.trim();
    }
    if (phone != null && phone.trim().isNotEmpty) {
      body['phone'] = phone.trim();
    }
    if (smsCode != null && smsCode.trim().isNotEmpty) {
      body['sms_code'] = smsCode.trim();
    }
    if (registrationInviteCode != null &&
        registrationInviteCode.trim().isNotEmpty) {
      body['registration_invite_code'] = registrationInviteCode.trim();
    }
    final json = await client.postJson(
      '/api/v1/auth/register-family',
      skipAuth: true,
      body: body,
    );
    return _parseAuthSession(json);
  }

  Future<AuthSessionResult> loginFamily({
    String familyCode = '',
    required String username,
    required String password,
    String? captchaId,
    String? captchaCode,
  }) async {
    final body = <String, dynamic>{
      'username': username.trim(),
      'password': password,
      'platform': _platform,
    };
    if (familyCode.trim().isNotEmpty) {
      body['family_code'] = familyCode.trim();
    }
    if (captchaId != null && captchaId.isNotEmpty) {
      body['captcha_id'] = captchaId;
      body['captcha_code'] = captchaCode ?? '';
    }
    final json = await client.postJson(
      '/api/v1/auth/login/family',
      skipAuth: true,
      body: body,
    );
    return _parseAuthSession(json);
  }

  Future<AuthSessionResult> loginInvite(String tokenOrLink) async {
    final json = await client.postJson(
      '/api/v1/auth/login/invite',
      skipAuth: true,
      body: {
        'token_or_link': tokenOrLink.trim(),
        'platform': _platform,
      },
    );
    return _parseAuthSession(json);
  }

  Future<void> logout(String? refreshToken) async {
    await client.postJson(
      '/api/v1/auth/logout',
      body: {
        if (refreshToken != null && refreshToken.isNotEmpty)
          'refresh_token': refreshToken,
      },
    );
  }

  Future<void> changePassword({
    required String currentPassword,
    required String newPassword,
  }) async {
    await client.putJson(
      '/api/v1/auth/password',
      body: {
        'current_password': currentPassword,
        'new_password': newPassword,
      },
    );
  }

  AuthSessionResult _parseAuthSession(Map<String, dynamic> json) {
    final tokensJson =
        (json['tokens'] as Map?)?.cast<String, dynamic>() ?? const {};
    final memberJson =
        (json['member'] as Map?)?.cast<String, dynamic>() ?? const {};
    final familyJson =
        (json['family'] as Map?)?.cast<String, dynamic>() ?? const {};
    final babiesList = (json['babies'] as List?) ?? const [];

    final tokens = AuthTokenPair.fromJson(tokensJson);
    final member = ApiMapper.memberFromApi(
      memberJson,
      currentMemberId: memberJson['id'] as String?,
    );
    final family = ApiMapper.familyFromApi(
      familyJson,
      memberName: member.name,
      memberRole: member.role,
    );
    final babies = babiesList
        .whereType<Map>()
        .map((b) => ApiMapper.babyFromApi(b.cast<String, dynamic>()))
        .toList();

    return AuthSessionResult(
      tokens: tokens,
      member: member,
      family: family,
      babies: babies,
      mustChangePassword: json['must_change_password'] as bool? ?? false,
    );
  }

  // ------------------------------------------------------------------ Family

  Future<
      ({
        FamilyInfo family,
        FamilyMember currentMember,
        List<BabyProfile> babies
      })> getFamilyDetail() async {
    final json = await client.getJson('/api/v1/family');
    final memberJson =
        (json['current_member'] as Map?)?.cast<String, dynamic>() ?? const {};
    final familyJson =
        (json['family'] as Map?)?.cast<String, dynamic>() ?? const {};
    final currentMember = ApiMapper.memberFromApi(
      memberJson,
      currentMemberId: memberJson['id'] as String?,
    );
    final family = ApiMapper.familyFromApi(
      familyJson,
      memberName: currentMember.name,
      memberRole: currentMember.role,
    );
    final babies = ((json['babies'] as List?) ?? const [])
        .whereType<Map>()
        .map((b) => ApiMapper.babyFromApi(b.cast<String, dynamic>()))
        .toList();
    return (family: family, currentMember: currentMember, babies: babies);
  }

  Future<void> updateFamily({String? name, bool? allowMutualEdit}) async {
    final body = <String, dynamic>{};
    if (name != null) body['name'] = name.trim();
    if (allowMutualEdit != null) body['allow_mutual_edit'] = allowMutualEdit;
    await client.patchJson('/api/v1/family', body: body);
  }

  Future<List<FamilyMember>> listMembers(String currentMemberId) async {
    final json = await client.getJson('/api/v1/family/members');
    final items = (json['items'] as List?) ?? const [];
    return items
        .whereType<Map>()
        .map((m) => ApiMapper.memberFromApi(
              m.cast<String, dynamic>(),
              currentMemberId: currentMemberId,
            ))
        .toList();
  }

  Future<FamilyMember> createMember({
    required String username,
    required String uiRole,
    String? initialPassword,
  }) async {
    final body = <String, dynamic>{
      'username': username.trim(),
      'role': ApiMapper.roleToApi(uiRole),
    };
    if (initialPassword != null && initialPassword.trim().isNotEmpty) {
      body['initial_password'] = initialPassword.trim();
    }
    final json = await client.postJson('/api/v1/family/members', body: body);
    final memberJson =
        (json['member'] as Map?)?.cast<String, dynamic>() ?? const {};
    final inviteJson =
        (json['invite'] as Map?)?.cast<String, dynamic>() ?? const {};
    return ApiMapper.memberFromApi(
      memberJson,
      initialPassword: json['initial_password'] as String?,
      inviteUrl: inviteJson['invite_url'] as String?,
      inviteCode: inviteJson['invite_code'] as String?,
    );
  }

  Future<FamilyMember> updateMember({
    required String memberId,
    required String currentMemberId,
    String? uiRole,
    bool? isActive,
    int? version,
  }) async {
    final body = <String, dynamic>{};
    if (uiRole != null) body['role'] = ApiMapper.roleToApi(uiRole);
    if (isActive != null) body['is_active'] = isActive;
    final json = await client.patchJson(
      '/api/v1/family/members/$memberId',
      body: body,
      ifMatchVersion: version,
    );
    return ApiMapper.memberFromApi(json, currentMemberId: currentMemberId);
  }

  Future<void> deleteMember(String memberId) async {
    await client.deleteJson('/api/v1/family/members/$memberId');
  }

  Future<({String inviteUrl, String inviteCode})> issueInviteToken(
      String memberId) async {
    final json =
        await client.postJson('/api/v1/family/members/$memberId/invite-token');
    return (
      inviteUrl: json['invite_url'] as String? ?? '',
      inviteCode: json['invite_code'] as String? ?? '',
    );
  }

  Future<String> resetMemberPassword(String memberId) async {
    final json = await client
        .postJson('/api/v1/family/members/$memberId/reset-password');
    return json['temp_password'] as String? ?? '';
  }

  // ------------------------------------------------------------------ Tags

  Future<({String id, String name})> createCustomTag(String name) async {
    final json = await client
        .postJson('/api/v1/family/tags', body: {'name': name.trim()});
    return (
      id: json['id'] as String? ?? '',
      name: json['name'] as String? ?? name.trim(),
    );
  }

  Future<void> deleteCustomTag(String tagId) async {
    await client.deleteJson('/api/v1/family/tags/$tagId');
  }

  // ------------------------------------------------------------------ Baby & Avatar

  static String _sha256Bytes(Uint8List bytes) =>
      sha256.convert(bytes).toString();

  static String _filenameFor(String stem, String contentType) {
    final extension = switch (contentType) {
      'image/png' => 'png',
      'image/webp' => 'webp',
      'application/pdf' => 'pdf',
      'video/mp4' => 'mp4',
      'video/quicktime' => 'mov',
      _ => 'jpg',
    };
    return '$stem.$extension';
  }

  /// Uploads [bytes] with the V1.3 TUS subset and returns the completed object.
  Future<UploadCompleteResult> _uploadWithTus({
    String? babyId,
    required String purpose,
    required Uint8List bytes,
    required String filename,
    required String contentType,
    String? sha256Hex,
  }) async {
    final digest = sha256Hex ?? _sha256Bytes(bytes);
    final session = await createUploadSession(
      babyId: babyId,
      purpose: purpose,
      filename: filename,
      contentType: contentType,
      sizeBytes: bytes.length,
      sha256: digest,
    );
    if (session.alreadyExists) {
      final existing = session.existingAlbumItem;
      if (existing == null) {
        throw ApiException(
          statusCode: 0,
          code: 'UPLOAD_DEDUP_MISSING_ITEM',
          message: '服务器报告已存在但未返回相册条目',
        );
      }
      return UploadCompleteResult(
        storageObjectId: existing.storageObjectId,
        contentType: existing.contentType,
        sizeBytes: existing.sizeBytes,
        sha256: digest,
        url: existing.url.isEmpty ? null : existing.url,
      );
    }

    var offset = session.offsetBytes;
    final chunkSize =
        session.chunkSizeBytes > 0 ? session.chunkSizeBytes : 4 * 1024 * 1024;
    var retries = 0;
    while (offset < bytes.length) {
      final end = math.min(offset + chunkSize, bytes.length);
      try {
        offset = await uploadChunk(
          uploadUrl: session.uploadUrl,
          uploadToken: session.uploadToken,
          offsetBytes: offset,
          chunk: Uint8List.sublistView(bytes, offset, end),
        );
        retries = 0;
      } on ApiException catch (error) {
        if (error.code == 'UPLOAD_OFFSET_MISMATCH') {
          final expected = (error.details?['expected_offset'] as num?)?.toInt();
          final received = (error.details?['received_offset'] as num?)?.toInt();
          offset = expected ?? received ?? offset;
          continue;
        }
        final network = error.statusCode == 0 || error.code == 'NETWORK_ERROR';
        if (!network || retries >= 3) rethrow;
        retries++;
        await Future<void>.delayed(Duration(milliseconds: 400 * retries));
        // Realign with the server after a dropped connection; a completed
        // session makes the final `complete` idempotent.
        final status = await uploadHead(
          uploadUrl: session.uploadUrl,
          uploadToken: session.uploadToken,
        );
        offset = status.sizeBytes > 0
            ? math.min(status.offsetBytes, status.sizeBytes)
            : status.offsetBytes;
      }
    }
    return uploadComplete(
      uploadUrl: session.uploadUrl,
      uploadToken: session.uploadToken,
      sha256: digest,
    );
  }

  Future<BabyProfile> updateBaby(BabyProfile profile) async {
    final json = await client.patchJson(
      '/api/v1/babies/${profile.id}',
      body: ApiMapper.babyUpdatePayload(profile),
      ifMatchVersion: profile.version,
    );
    return ApiMapper.babyFromApi(json);
  }

  Future<BabyProfile> uploadBabyAvatar({
    required String babyId,
    required Uint8List bytes,
    required String contentType,
  }) async {
    Map<String, dynamic> json;
    if (usesTusUploads) {
      final completed = await _uploadWithTus(
        babyId: babyId,
        purpose: 'baby_avatar',
        bytes: bytes,
        filename: _filenameFor('avatar', contentType),
        contentType: contentType,
      );
      json = await client.putJson(
        '/api/v1/babies/$babyId/avatar',
        body: {'storage_object_id': completed.storageObjectId},
      );
    } else {
      final uploadMeta = await client.postJson(
        '/api/v1/babies/$babyId/avatar/upload-url',
        body: {
          'content_type': contentType,
          'size_bytes': bytes.length,
        },
      );
      final uploadUrl = uploadMeta['upload_url'] as String? ?? '';
      final objectKey = uploadMeta['object_key'] as String? ?? '';
      await client.putRawBytes(uploadUrl, bytes, contentType);
      json = await client.putJson(
        '/api/v1/babies/$babyId/avatar',
        body: {'object_key': objectKey},
      );
    }
    return ApiMapper.babyFromApi(json);
  }

  Future<BabyProfile> clearBabyAvatar(String babyId) async {
    final json = await client.putJson(
      '/api/v1/babies/$babyId/avatar',
      body: {
        if (usesTusUploads) 'storage_object_id': null else 'object_key': null,
      },
    );
    return ApiMapper.babyFromApi(json);
  }

  // ------------------------------------------------------------------ Care & Sync

  Future<MediaAttachment> uploadCarePhoto({
    required String babyId,
    required String category,
    required Uint8List bytes,
    required String contentType,
  }) async {
    if (usesTusUploads) {
      final purpose = category == 'diaper' ? 'diaper_photo' : 'health_photo';
      final completed = await _uploadWithTus(
        babyId: babyId,
        purpose: purpose,
        bytes: bytes,
        filename: _filenameFor('care', contentType),
        contentType: contentType,
      );
      return MediaAttachment(
        storageObjectId: completed.storageObjectId,
        contentType: contentType,
        sizeBytes: bytes.length,
        localBytes: bytes,
      );
    }
    final meta = await client.postJson(
      '/api/v1/babies/$babyId/care-records/photo-upload-url',
      body: {
        'content_type': contentType,
        'size_bytes': bytes.length,
        'category': category,
      },
    );
    final uploadUrl = meta['upload_url'] as String? ?? '';
    final objectId = meta['storage_object_id'] as String? ?? '';
    if (uploadUrl.isEmpty || objectId.isEmpty) {
      throw ApiException(
        statusCode: 0,
        code: 'UPLOAD_URL_MISSING',
        message: '照片上传地址获取失败',
      );
    }
    await client.putRawBytes(uploadUrl, bytes, contentType);
    return MediaAttachment(
      storageObjectId: objectId,
      contentType: contentType,
      sizeBytes: bytes.length,
      localBytes: bytes,
    );
  }

  /// 下载记录照片字节（用于健康报告内嵌缩略图）。
  Future<Uint8List> downloadMediaBytes(String url) async {
    final resolved = client.resolveUploadUrl(url);
    final resp = await Dio().get<List<int>>(
      resolved,
      options: Options(responseType: ResponseType.bytes),
    );
    return Uint8List.fromList(resp.data ?? const []);
  }

  // ------------------------------------------------------------------ Voice

  Future<VoiceQuickRecordResult> voiceQuickRecord({
    required String babyId,
    required Uint8List audioBytes,
    required String contentType,
    String? transcript,
    List<String> clientRecordIds = const [],
    bool autoSave = true,
    bool force = false,
    String tz = 'Asia/Shanghai',
    String asrProvider = 'server',
  }) async {
    final json = await client.postMultipart(
      '/api/v1/babies/$babyId/voice-records',
      bytes: audioBytes,
      filename: 'voice.m4a',
      contentType: contentType,
      fields: {
        'auto_save': autoSave ? 'true' : 'false',
        'force': force ? 'true' : 'false',
        'asr_provider': asrProvider,
        'tz': tz,
        if (clientRecordIds.isNotEmpty)
          'client_record_ids': jsonEncode(clientRecordIds.take(3).toList()),
        if (transcript != null && transcript.trim().isNotEmpty)
          'transcript': transcript.trim(),
      },
    );
    return VoiceQuickRecordResult.fromJson(json);
  }

  Future<VoiceQuickRecordResult> voiceQuickRecordText({
    required String babyId,
    required String transcript,
    List<String> clientRecordIds = const [],
    bool autoSave = true,
    bool force = false,
    String tz = 'Asia/Shanghai',
    String asrProvider = 'system',
  }) async {
    final json = await client.postJson(
      '/api/v1/babies/$babyId/voice-records',
      body: {
        'transcript': transcript,
        'asr_provider': asrProvider,
        if (clientRecordIds.isNotEmpty)
          'client_record_ids': clientRecordIds.take(3).toList(),
        'auto_save': autoSave,
        'force': force,
        'tz': tz,
      },
    );
    return VoiceQuickRecordResult.fromJson(json);
  }

  Future<CareRecord> createCareRecord(
    String babyId,
    CareRecord record, {
    bool force = false,
  }) async {
    final json = await client.postJson(
      '/api/v1/babies/$babyId/care-records',
      body: ApiMapper.careCreatePayload(record, force: force),
      headers: {'Idempotency-Key': record.id},
    );
    return ApiMapper.careRecordFromApi(json);
  }

  Future<CareRecord> updateCareRecord(String babyId, CareRecord record) async {
    final json = await client.patchJson(
      '/api/v1/babies/$babyId/care-records/${record.id}',
      body: ApiMapper.careUpdatePayload(record),
      ifMatchVersion: record.version,
    );
    return ApiMapper.careRecordFromApi(json);
  }

  Future<void> deleteCareRecord(String babyId, String recordId) async {
    await client.deleteJson('/api/v1/babies/$babyId/care-records/$recordId');
  }

  Future<CareRecord> startSleep(
    String babyId, {
    required String recordId,
    required DateTime startTime,
    String? note,
  }) async {
    final body = <String, dynamic>{
      'id': recordId,
      'start_time': startTime.toUtc().toIso8601String(),
    };
    if (note != null && note.trim().isNotEmpty) {
      body['note'] = note.trim();
    }
    final json = await client.postJson(
      '/api/v1/babies/$babyId/sleep/start',
      body: body,
    );
    return ApiMapper.careRecordFromApi(json);
  }

  Future<({bool discarded, CareRecord? record})> stopSleep(
    String babyId, {
    required String recordId,
    required DateTime endTime,
    required bool discard,
    String? note,
  }) async {
    final body = <String, dynamic>{
      'record_id': recordId,
      'end_time': endTime.toUtc().toIso8601String(),
      'discard': discard,
    };
    if (note != null && note.trim().isNotEmpty) {
      body['note'] = note.trim();
    }
    final json = await client.postJson(
      '/api/v1/babies/$babyId/sleep/stop',
      body: body,
    );
    final discarded = json['discarded'] as bool? ?? false;
    final recMap = (json['record'] as Map?)?.cast<String, dynamic>();
    return (
      discarded: discarded,
      record: recMap != null ? ApiMapper.careRecordFromApi(recMap) : null,
    );
  }

  Future<SyncResult> syncCareRecords(
    String babyId, {
    String? since,
    String? sinceId,
    int limit = 200,
  }) async {
    final query = <String, dynamic>{'limit': limit};
    if (since != null && since.isNotEmpty) query['since'] = since;
    if (sinceId != null && sinceId.isNotEmpty) query['since_id'] = sinceId;
    final json = await client.getJson(
      '/api/v1/babies/$babyId/sync',
      query: query,
    );
    final upserted = ((json['upserted_records'] as List?) ?? const [])
        .whereType<Map>()
        .map((r) => ApiMapper.careRecordFromApi(r.cast<String, dynamic>()))
        .toList();
    final deleted = ((json['deleted_record_ids'] as List?) ?? const [])
        .whereType<String>()
        .toList();
    final activeMap = (json['active_sleep'] as Map?)?.cast<String, dynamic>();
    final tagNames = <String>[];
    final tagIds = <String, String>{};
    for (final t
        in ((json['custom_tags'] as List?) ?? const []).whereType<Map>()) {
      final name = t['name'] as String? ?? '';
      final id = t['id'] as String? ?? '';
      if (name.isNotEmpty) {
        tagNames.add(name);
        if (id.isNotEmpty) tagIds[name] = id;
      }
    }
    return SyncResult(
      nextSince: json['next_since'] as String? ?? '',
      nextSinceId: json['next_since_id'] as String? ?? '',
      hasMore: json['has_more'] as bool? ?? false,
      upsertedRecords: upserted,
      deletedRecordIds: deleted,
      activeSleep:
          activeMap != null ? ApiMapper.careRecordFromApi(activeMap) : null,
      customTags: tagNames,
      customTagIds: tagIds,
    );
  }

  Future<List<CareRecord>> listCareRecordsForDate(
    String babyId,
    DateTime date,
  ) async {
    final json = await client.getJson(
      '/api/v1/babies/$babyId/care-records',
      query: {
        'date': dateKey(date),
        'tz':
            deviceTimeZoneParam(DateTime(date.year, date.month, date.day, 12)),
        'limit': 200,
      },
    );
    final items = (json['items'] as List?) ?? const [];
    return items
        .whereType<Map>()
        .map((r) => ApiMapper.careRecordFromApi(r.cast<String, dynamic>()))
        .toList();
  }

  // ------------------------------------------------------------------ Growth

  Future<List<GrowthMeasurement>> listGrowthMeasurements(
    String babyId, {
    int limit = 200,
  }) async {
    final json = await client.getJson(
      '/api/v1/babies/$babyId/growth/measurements',
      query: {'limit': limit},
    );
    final items = (json['items'] as List?) ?? const [];
    return items
        .whereType<Map>()
        .map((m) =>
            ApiMapper.growthMeasurementFromApi(m.cast<String, dynamic>()))
        .toList();
  }

  Future<GrowthMeasurement> createGrowthMeasurement(
    String babyId,
    GrowthMeasurement measurement,
  ) async {
    final json = await client.postJson(
      '/api/v1/babies/$babyId/growth/measurements',
      body: ApiMapper.growthCreatePayload(measurement),
      headers: {'Idempotency-Key': measurement.id},
    );
    return ApiMapper.growthMeasurementFromApi(json);
  }

  Future<GrowthMeasurement> updateGrowthMeasurement(
    String babyId,
    GrowthMeasurement measurement,
  ) async {
    final json = await client.patchJson(
      '/api/v1/babies/$babyId/growth/measurements/${measurement.id}',
      body: ApiMapper.growthUpdatePayload(measurement),
      ifMatchVersion: measurement.version,
    );
    return ApiMapper.growthMeasurementFromApi(json);
  }

  Future<void> deleteGrowthMeasurement(String babyId, String id) async {
    await client.deleteJson('/api/v1/babies/$babyId/growth/measurements/$id');
  }

  Future<GrowthSyncResult> syncGrowthDiary(
    String babyId, {
    String? since,
    String? sinceId,
    int limit = 200,
    bool includeDiary = true,
  }) async {
    final query = <String, dynamic>{'limit': limit};
    if (since != null && since.isNotEmpty) query['since'] = since;
    if (sinceId != null && sinceId.isNotEmpty) query['since_id'] = sinceId;
    if (!includeDiary) query['include_diary'] = 'false';
    final json = await client.getJson(
      '/api/v1/babies/$babyId/growth/sync',
      query: query,
    );
    final upserted = ((json['upserted_measurements'] as List?) ?? const [])
        .whereType<Map>()
        .map((m) =>
            ApiMapper.growthMeasurementFromApi(m.cast<String, dynamic>()))
        .toList();
    final deleted = ((json['deleted_measurement_ids'] as List?) ?? const [])
        .whereType<String>()
        .toList();
    final diaryUpserts = ((json['upserted_diary_entries'] as List?) ?? const [])
        .whereType<Map>()
        .map((m) => ApiMapper.diaryEntryFromApi(m.cast<String, dynamic>()))
        .toList();
    final diaryDeletes =
        ((json['deleted_diary_entry_ids'] as List?) ?? const [])
            .whereType<String>()
            .toList();
    return GrowthSyncResult(
      nextSince: json['next_since'] as String? ?? '',
      nextSinceId: json['next_since_id'] as String? ?? '',
      hasMore: json['has_more'] as bool? ?? false,
      upsertedMeasurements: upserted,
      deletedMeasurementIds: deleted,
      upsertedDiaryEntries: diaryUpserts,
      deletedDiaryEntryIds: diaryDeletes,
    );
  }

  Future<AlbumSyncResult> syncAlbum(
    String babyId, {
    String? since,
    String? sinceId,
    int limit = 100,
  }) async {
    final json = await client.getJson(
      '/api/v1/babies/$babyId/album/sync',
      query: {
        'limit': limit,
        if (since != null && since.isNotEmpty) 'since': since,
        if (sinceId != null && sinceId.isNotEmpty) 'since_id': sinceId,
      },
    );
    return AlbumSyncResult(
      nextSince: json['next_since'] as String? ?? '',
      nextSinceId: json['next_since_id'] as String? ?? '',
      hasMore: json['has_more'] as bool? ?? false,
      upsertedItems: ((json['upserted_items'] as List?) ?? const [])
          .whereType<Map>()
          .map((m) => ApiMapper.albumItemFromApi(m.cast<String, dynamic>()))
          .toList(),
      deletedItemIds: ((json['deleted_item_ids'] as List?) ?? const [])
          .whereType<String>()
          .toList(),
    );
  }

  /// Refreshes short-lived presigned GET URLs for cached media in one batch.
  Future<Map<String, BatchMediaUrl>> resolveMediaURLs(
    String babyId,
    List<String> objectIds,
  ) async {
    if (objectIds.isEmpty) return const {};
    final json = await client.postJson(
      '/api/v1/babies/$babyId/media-urls',
      body: {'storage_object_ids': objectIds},
    );
    final out = <String, BatchMediaUrl>{};
    for (final raw in ((json['items'] as List?) ?? const []).whereType<Map>()) {
      final id = raw['storage_object_id'] as String? ?? '';
      final parsed = BatchMediaUrl.fromJson(raw);
      if (id.isNotEmpty && parsed.url.isNotEmpty) out[id] = parsed;
    }
    return out;
  }

  // ------------------------------------------------------------------ Growth center

  Future<List<MilestoneItem>> listMilestoneCatalog(String babyId) async {
    final json = await client.getJson(
      '/api/v1/babies/$babyId/diary',
      query: const {'entry_type': 'all', 'limit': 1},
    );
    return ((json['milestones'] as List?) ?? const [])
        .whereType<Map>()
        .map((m) => ApiMapper.milestoneFromApi(m.cast<String, dynamic>()))
        .toList();
  }

  Future<DiaryList> listDiary(
    String babyId, {
    String entryType = 'all',
    int limit = 100,
    String? cursor,
  }) async {
    final entries = <DiaryEntry>[];
    List<MilestoneItem> milestones = const [];
    String? next = cursor;
    var pages = 0;
    // Walk every page so the growth center never hides older entries.
    do {
      final json = await client.getJson(
        '/api/v1/babies/$babyId/diary',
        query: {
          'entry_type': entryType,
          'limit': limit,
          if (next != null && next.isNotEmpty) 'cursor': next,
        },
      );
      if (pages == 0) {
        milestones = ((json['milestones'] as List?) ?? const [])
            .whereType<Map>()
            .map((m) => ApiMapper.milestoneFromApi(m.cast<String, dynamic>()))
            .toList();
      }
      entries.addAll(((json['entries'] as List?) ?? const [])
          .whereType<Map>()
          .map((m) => ApiMapper.diaryEntryFromApi(m.cast<String, dynamic>())));
      next = json['next_cursor'] as String?;
      pages++;
    } while (next != null && next.isNotEmpty && pages < 30);
    return DiaryList(
      milestones: milestones,
      entries: entries,
      nextCursor: next,
    );
  }

  Future<DiaryEntry> createDiaryEntry(
    String babyId, {
    required String id,
    required DiaryEntryType entryType,
    String? catalogCode,
    required DateTime entryDate,
    required String title,
    String? content,
    List<String> photoObjectIds = const [],
    List<String> albumRefs = const [],
  }) async {
    final json = await client.postJson(
      '/api/v1/babies/$babyId/diary',
      body: ApiMapper.diaryCreatePayload(
        id: id,
        entryType: entryType,
        catalogCode: catalogCode,
        entryDate: entryDate,
        title: title,
        content: content,
        photoObjectIds: photoObjectIds,
        albumRefs: albumRefs,
      ),
    );
    return ApiMapper.diaryEntryFromApi(json);
  }

  Future<DiaryEntry> updateDiaryEntry(
    String babyId,
    DiaryEntry entry, {
    List<String>? photoObjectIds,
    List<String>? albumRefs,
  }) async {
    final json = await client.patchJson(
      '/api/v1/babies/$babyId/diary/${entry.id}',
      body: ApiMapper.diaryUpdatePayload(
        entryDate: entry.entryDate,
        title: entry.title,
        content: entry.content,
        photoObjectIds: photoObjectIds,
        albumRefs: albumRefs,
      ),
      ifMatchVersion: entry.version,
    );
    return ApiMapper.diaryEntryFromApi(json);
  }

  Future<void> deleteDiaryEntry(String babyId, String entryId) async {
    await client.deleteJson('/api/v1/babies/$babyId/diary/$entryId');
  }

  Future<String> uploadDiaryPhoto({
    required String babyId,
    required Uint8List bytes,
    required String contentType,
  }) async {
    if (usesTusUploads) {
      final completed = await _uploadWithTus(
        babyId: babyId,
        purpose: 'diary_photo',
        bytes: bytes,
        filename: _filenameFor('diary', contentType),
        contentType: contentType,
      );
      return completed.storageObjectId;
    }
    final meta = await client.postJson(
      '/api/v1/babies/$babyId/diary/photo-upload-url',
      body: {'content_type': contentType, 'size_bytes': bytes.length},
    );
    final uploadUrl = meta['upload_url'] as String? ?? '';
    final objectId = meta['storage_object_id'] as String? ?? '';
    if (uploadUrl.isEmpty || objectId.isEmpty) {
      throw ApiException(
        statusCode: 0,
        code: 'UPLOAD_URL_MISSING',
        message: '照片上传地址获取失败',
      );
    }
    await client.putRawBytes(uploadUrl, bytes, contentType);
    return objectId;
  }

  Future<List<AlbumItem>> listAlbum(
    String babyId, {
    bool favoriteOnly = false,
    String? tag,
    String? month,
    String? tz,
  }) async {
    final items = <AlbumItem>[];
    String? next;
    var pages = 0;
    // Walk every page: the server pages at 30 by default and the album tab
    // needs the full set for its grids and counts.
    do {
      final json = await client.getJson(
        '/api/v1/babies/$babyId/album',
        query: {
          'limit': 100,
          if (favoriteOnly) 'favorite_only': 'true',
          if (tag != null && tag.isNotEmpty) 'tag': tag,
          if (month != null && month.isNotEmpty) 'month': month,
          if (tz != null && tz.isNotEmpty) 'tz': tz,
          if (next != null && next.isNotEmpty) 'cursor': next,
        },
      );
      items.addAll(((json['items'] as List?) ?? const [])
          .whereType<Map>()
          .map((m) => ApiMapper.albumItemFromApi(m.cast<String, dynamic>())));
      next = json['next_cursor'] as String?;
      pages++;
    } while (next != null && next.isNotEmpty && pages < 50);
    return items;
  }

  @override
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
    String locationSource = 'none',
    String metadataSource = 'none',
    String? title,
    String? description,
    String? message,
    List<String> tags = const [],
    int? width,
    int? height,
    int? durationSec,
  }) async {
    final json = await client.postJson(
      '/api/v1/babies/$babyId/album',
      body: ApiMapper.albumCreatePayload(
        id: id,
        storageObjectId: storageObjectId,
        mediaType: mediaType,
        takenAt: takenAt,
        takenOffsetMinutes: takenOffsetMinutes,
        latitude: latitude,
        longitude: longitude,
        city: city,
        district: district,
        locationSource: locationSource,
        metadataSource: metadataSource,
        title: title,
        description: description,
        message: message,
        tags: tags,
        width: width,
        height: height,
        durationSec: durationSec,
      ),
      headers: {'Idempotency-Key': id},
    );
    return ApiMapper.albumItemFromApi(json);
  }

  // ------------------------------------------------------------ TUS uploads

  @override
  Future<UploadSession> createUploadSession({
    String? babyId,
    required String purpose,
    required String filename,
    required String contentType,
    required int sizeBytes,
    String? sha256,
  }) {
    return _tus.createSession(
      babyId: babyId,
      purpose: purpose,
      filename: filename,
      contentType: contentType,
      sizeBytes: sizeBytes,
      sha256: sha256,
    );
  }

  @override
  Future<UploadSessionStatus> uploadHead({
    required String uploadUrl,
    required String uploadToken,
  }) {
    return _tus.head(uploadUrl: uploadUrl, uploadToken: uploadToken);
  }

  @override
  Future<int> uploadChunk({
    required String uploadUrl,
    required String uploadToken,
    required int offsetBytes,
    required Uint8List chunk,
  }) {
    return _tus.patch(
      uploadUrl: uploadUrl,
      uploadToken: uploadToken,
      offsetBytes: offsetBytes,
      chunk: chunk,
    );
  }

  @override
  Future<UploadCompleteResult> uploadComplete({
    required String uploadUrl,
    required String uploadToken,
    String? sha256,
  }) {
    return _tus.complete(
      uploadUrl: uploadUrl,
      uploadToken: uploadToken,
      sha256: sha256,
    );
  }

  @override
  Future<void> uploadCancel({
    required String uploadUrl,
    required String uploadToken,
  }) {
    return _tus.cancel(uploadUrl: uploadUrl, uploadToken: uploadToken);
  }

  Future<AlbumItem> uploadAlbumItem({
    required String babyId,
    required Uint8List bytes,
    required String contentType,
    required String mediaType,
    required DateTime takenAt,
    String? title,
    String? description,
    String? message,
    List<String> tags = const [],
    double? latitude,
    double? longitude,
    String? city,
    String? district,
    String locationSource = 'none',
  }) async {
    final String objectId;
    if (usesTusUploads) {
      final completed = await _uploadWithTus(
        babyId: babyId,
        purpose: 'baby_album',
        bytes: bytes,
        filename: _filenameFor('album', contentType),
        contentType: contentType,
      );
      objectId = completed.storageObjectId;
    } else {
      final meta = await client.postJson(
        '/api/v1/babies/$babyId/album/upload-url',
        body: {'content_type': contentType, 'size_bytes': bytes.length},
      );
      final uploadUrl = meta['upload_url'] as String? ?? '';
      objectId = meta['storage_object_id'] as String? ?? '';
      if (uploadUrl.isEmpty || objectId.isEmpty) {
        throw ApiException(
          statusCode: 0,
          code: 'UPLOAD_URL_MISSING',
          message: '相册上传地址获取失败',
        );
      }
      await client.putRawBytes(uploadUrl, bytes, contentType);
    }
    return createAlbumItem(
      babyId,
      id: const Uuid().v4(),
      storageObjectId: objectId,
      mediaType: mediaType,
      takenAt: takenAt,
      takenOffsetMinutes: takenAt.timeZoneOffset.inMinutes,
      latitude: latitude,
      longitude: longitude,
      city: city,
      district: district,
      locationSource: locationSource,
      title: title,
      description: description,
      message: message,
      tags: tags,
    );
  }

  Future<AlbumItem> updateAlbumItem(
    String babyId,
    AlbumItem item, {
    required DateTime takenAt,
    int? takenOffsetMinutes,
    String? title,
    String? description,
    String? message,
    List<String>? tags,
    bool? isFavorite,
    String? city,
    String? district,
    String? locationSource,
  }) async {
    final json = await client.patchJson(
      '/api/v1/babies/$babyId/album/${item.id}',
      body: ApiMapper.albumUpdatePayload(
        takenAt: takenAt,
        takenOffsetMinutes: takenOffsetMinutes,
        title: title,
        description: description,
        message: message,
        tags: tags,
        isFavorite: isFavorite,
        city: city,
        district: district,
        locationSource: locationSource,
      ),
      ifMatchVersion: item.version,
    );
    return ApiMapper.albumItemFromApi(json);
  }

  /// Writes the offline-geo city/district after an album item already exists.
  /// Location enrichment must not delay the upload itself.
  Future<AlbumItem> updateAlbumItemLocation(
    String babyId,
    String itemId, {
    required String? city,
    required String? district,
    required int version,
    String locationSource = 'offline_geo',
  }) async {
    final json = await client.patchJson(
      '/api/v1/babies/$babyId/album/$itemId',
      body: {
        'location_city': city,
        'location_district': district,
        'location_source': locationSource,
      },
      ifMatchVersion: version,
    );
    return ApiMapper.albumItemFromApi(json);
  }

  Future<void> deleteAlbumItem(String babyId, String itemId) async {
    await client.deleteJson('/api/v1/babies/$babyId/album/$itemId');
  }

  Future<int> batchDeleteAlbumItems(
    String babyId,
    List<String> itemIds,
  ) async {
    final json = await client.postJson(
      '/api/v1/babies/$babyId/album/batch-delete',
      body: {'item_ids': itemIds},
    );
    return (json['deleted_count'] as num?)?.toInt() ?? 0;
  }

  // ------------------------------------------------------------------ Health archive

  Future<String> uploadHealthDocumentFile({
    required String babyId,
    required Uint8List bytes,
    required String contentType,
  }) async {
    if (usesTusUploads) {
      final completed = await _uploadWithTus(
        babyId: babyId,
        purpose: 'health_document',
        bytes: bytes,
        filename: _filenameFor('health', contentType),
        contentType: contentType,
      );
      return completed.storageObjectId;
    }
    final meta = await client.postJson(
      '/api/v1/babies/$babyId/health-documents/upload-url',
      body: {'content_type': contentType, 'size_bytes': bytes.length},
    );
    final uploadUrl = meta['upload_url'] as String? ?? '';
    final objectId = meta['storage_object_id'] as String? ?? '';
    if (uploadUrl.isEmpty || objectId.isEmpty) {
      throw ApiException(
        statusCode: 0,
        code: 'UPLOAD_URL_MISSING',
        message: '健康档案上传地址获取失败',
      );
    }
    await client.putRawBytes(uploadUrl, bytes, contentType);
    return objectId;
  }

  Future<List<HealthDocument>> listHealthDocuments(
    String babyId, {
    String docType = 'all',
    String query = '',
    int limit = 100,
    String? cursor,
  }) async {
    final docs = <HealthDocument>[];
    String? next = cursor;
    var pages = 0;
    // Walk every page; families can hold up to 1000 documents.
    do {
      final json = await client.getJson(
        '/api/v1/babies/$babyId/health-documents',
        query: {
          'doc_type': docType,
          'limit': limit,
          if (query.trim().isNotEmpty) 'q': query.trim(),
          if (next != null && next.isNotEmpty) 'cursor': next,
        },
      );
      docs.addAll(((json['items'] as List?) ?? const []).whereType<Map>().map(
          (m) => ApiMapper.healthDocumentFromApi(m.cast<String, dynamic>())));
      next = json['next_cursor'] as String?;
      pages++;
    } while (next != null && next.isNotEmpty && pages < 20);
    return docs;
  }

  Future<HealthDocument> createHealthDocument(
    String babyId, {
    required String id,
    required HealthDocType docType,
    required String title,
    String? organization,
    required DateTime documentDate,
    String? note,
    required List<String> fileObjectIds,
  }) async {
    final json = await client.postJson(
      '/api/v1/babies/$babyId/health-documents',
      body: {
        'id': id,
        'doc_type': docType.apiValue,
        'title': title.trim(),
        if (organization != null && organization.trim().isNotEmpty)
          'organization': organization.trim(),
        'document_date': dateKey(documentDate),
        if (note != null && note.trim().isNotEmpty) 'note': note.trim(),
        'file_object_ids': fileObjectIds,
      },
      headers: {'Idempotency-Key': id},
    );
    return ApiMapper.healthDocumentFromApi(json);
  }

  Future<HealthDocument> updateHealthDocument(
    String babyId,
    HealthDocument doc, {
    HealthDocType? docType,
    String? title,
    String? organization,
    DateTime? documentDate,
    String? note,
    List<String>? fileObjectIds,
  }) async {
    final json = await client.patchJson(
      '/api/v1/babies/$babyId/health-documents/${doc.id}',
      body: {
        if (docType != null) 'doc_type': docType.apiValue,
        if (title != null) 'title': title.trim(),
        'organization':
            (organization ?? '').trim().isEmpty ? null : organization!.trim(),
        if (documentDate != null) 'document_date': dateKey(documentDate),
        'note': (note ?? '').trim().isEmpty ? null : note!.trim(),
        if (fileObjectIds != null) 'file_object_ids': fileObjectIds,
      },
      ifMatchVersion: doc.version,
    );
    return ApiMapper.healthDocumentFromApi(json);
  }

  Future<void> deleteHealthDocument(String babyId, String docId) async {
    await client.deleteJson(
      '/api/v1/babies/$babyId/health-documents/$docId',
    );
  }

  Future<HealthDocSyncResult> syncHealthDocuments(
    String babyId, {
    String? since,
    String? sinceId,
    int limit = 200,
  }) async {
    final json = await client.getJson(
      '/api/v1/babies/$babyId/health-documents/sync',
      query: {
        'limit': limit,
        if (since != null && since.isNotEmpty) 'since': since,
        if (sinceId != null && sinceId.isNotEmpty) 'since_id': sinceId,
      },
    );
    return HealthDocSyncResult(
      nextSince: json['next_since'] as String? ?? '',
      nextSinceId: json['next_since_id'] as String? ?? '',
      hasMore: json['has_more'] as bool? ?? false,
      upserted: ((json['upserted_documents'] as List?) ?? const [])
          .whereType<Map>()
          .map(
            (m) => ApiMapper.healthDocumentFromApi(m.cast<String, dynamic>()),
          )
          .toList(),
      deletedIds: ((json['deleted_document_ids'] as List?) ?? const [])
          .whereType<String>()
          .toList(),
    );
  }

  // ------------------------------------------------------------------ Vaccines

  Future<List<VaccineRecord>> listVaccines(String babyId) async {
    final json = await client.getJson('/api/v1/babies/$babyId/vaccines');
    final items = (json['items'] as List?) ?? const [];
    return items
        .whereType<Map>()
        .map((v) => ApiMapper.vaccineFromApi(v.cast<String, dynamic>()))
        .toList();
  }

  Future<VaccineRecord> createCustomVaccine(
    String babyId,
    VaccineRecord vaccine,
  ) async {
    final reminder = vaccine.reminder?.trim() ?? '';
    final json = await client.postJson(
      '/api/v1/babies/$babyId/vaccines',
      body: {
        'client_ref': vaccine.id,
        'vaccine_name': vaccine.name,
        'is_free': vaccine.type == VaccineType.free,
        'dose_number': vaccine.dose,
        'total_doses': vaccine.total,
        'scheduled_date': dateKey(vaccine.dueDate),
        if (reminder.isNotEmpty) 'special_reminder': reminder,
      },
    );
    return ApiMapper.vaccineFromApi(json);
  }

  Future<VaccineRecord> patchVaccine(
    String babyId,
    VaccineRecord next,
    VaccineRecord? prev,
  ) async {
    final String action;
    final body = <String, dynamic>{};
    switch (next.status) {
      case VaccineStatus.done:
        action = 'register';
        body['actual_date'] = dateKey(next.doneAt ?? DateTime.now());
        if (next.clinicName != null && next.clinicName!.isNotEmpty) {
          body['clinic_name'] = next.clinicName;
        }
        if (next.batchNumber != null && next.batchNumber!.isNotEmpty) {
          body['batch_number'] = next.batchNumber;
        }
        if (next.reactionNote != null && next.reactionNote!.isNotEmpty) {
          body['reaction_note'] = next.reactionNote;
        }
        break;
      case VaccineStatus.booked:
        action = 'book';
        body['scheduled_date'] = dateKey(next.bookedAt ?? next.dueDate);
        break;
      case VaccineStatus.skipped:
        action = 'skip';
        break;
      case VaccineStatus.due:
      case VaccineStatus.overdue:
        if (prev?.status == VaccineStatus.booked) {
          action = 'unbook';
        } else {
          action = 'restore';
        }
        break;
    }
    body['action'] = action;
    final json = await client.patchJson(
      '/api/v1/babies/$babyId/vaccines/${next.id}',
      body: body,
    );
    return ApiMapper.vaccineFromApi(json);
  }

  // ------------------------------------------------------------------ Report & Feedback

  Future<Map<String, dynamic>> getHealthReport(
    String babyId, {
    required DateTime startDate,
    required DateTime endDate,
  }) async {
    return client.getJson(
      '/api/v1/babies/$babyId/health-report',
      query: {
        'start_date': dateKey(startDate),
        'end_date': dateKey(endDate),
        'tz': deviceTimeZoneParam(
          DateTime(endDate.year, endDate.month, endDate.day, 12),
        ),
      },
    );
  }

  /// Uploads one feedback screenshot with the member-scoped TUS session
  /// (`POST /api/v1/uploads`, `purpose=feedback_screenshot`, no babyId).
  Future<String> uploadFeedbackScreenshot({
    required Uint8List bytes,
    required String contentType,
  }) async {
    final completed = await _uploadWithTus(
      purpose: 'feedback_screenshot',
      bytes: bytes,
      filename: _filenameFor('feedback', contentType),
      contentType: contentType,
    );
    return completed.storageObjectId;
  }

  Future<void> submitFeedback({
    String category = 'other',
    required String content,
    String? contactName,
    List<String> screenshotObjectIds = const [],
  }) async {
    await client.postJson(
      '/api/v1/feedback',
      body: {
        'category': category,
        'content': content.trim(),
        if (contactName != null && contactName.trim().isNotEmpty)
          'contact_name': contactName.trim(),
        if (screenshotObjectIds.isNotEmpty)
          'screenshot_object_ids': screenshotObjectIds,
      },
    );
  }

  /// Extracts a raw invite token from a URL, deep link, copied invitation text,
  /// or bare invite code. Returns `null` when the payload is not a family invite.
  static String? extractInviteToken(String input) {
    final trimmed = input.trim();
    if (trimmed.isEmpty) return null;

    final tokenPattern = RegExp(r'^[A-Za-z0-9_-]{6,128}$');

    final urlMatch =
        RegExp(r'(?:https?|dearbaby)://[^\s]+', caseSensitive: false)
            .firstMatch(trimmed);
    final candidateUrl = urlMatch?.group(0);
    if (candidateUrl != null) {
      final uri = Uri.tryParse(candidateUrl);
      if (uri != null) {
        final qToken = (uri.queryParameters['token'] ?? '').trim();
        if (tokenPattern.hasMatch(qToken)) {
          return qToken;
        }
        final segs = uri.pathSegments.where((s) => s.isNotEmpty).toList();
        final scheme = uri.scheme.toLowerCase();
        final host = uri.host.toLowerCase();
        if (scheme == 'dearbaby' && (host == 'invite' || host == 'join')) {
          if (segs.isNotEmpty && tokenPattern.hasMatch(segs.first.trim())) {
            return segs.first.trim();
          }
        }
        for (var i = 0; i < segs.length - 1; i++) {
          final seg = segs[i].toLowerCase();
          if (seg == 'invite' || seg == 'join') {
            final tok = segs[i + 1].trim();
            if (tokenPattern.hasMatch(tok)) {
              return tok;
            }
          }
        }
      }
      return null;
    }

    final textMatch = RegExp(
      r'(?:/invite/|/join/|口令[:：\s]*)([A-Za-z0-9_-]{6,128})',
      caseSensitive: false,
    ).firstMatch(trimmed);
    if (textMatch != null) {
      return textMatch.group(1);
    }

    if (tokenPattern.hasMatch(trimmed)) {
      return trimmed;
    }
    return null;
  }
}

class GeoPoint {
  const GeoPoint({required this.latitude, required this.longitude});

  final double latitude;
  final double longitude;
}

class GeoPlace {
  const GeoPlace({this.city, this.district});

  final String? city;
  final String? district;
}
