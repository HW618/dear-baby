import 'dart:convert';

import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/network/api_client.dart';

const _authTokensKey = 'dear_baby_auth_tokens_v1';
const _authMetaKey = 'dear_baby_auth_meta_v1';
const _syncCursorKey = 'dear_baby_sync_cursor_v1';
const _growthSyncCursorKey = 'dear_baby_growth_sync_cursor_v2';
const _legacyGrowthSyncCursorKey = 'dear_baby_growth_sync_cursor_v1';
const _diaryCacheKey = 'dear_baby_diary_cache_v1';
const _milestoneCatalogCacheKey = 'dear_baby_milestone_catalog_cache_v1';
const _albumCacheKey = 'dear_baby_album_cache_v1';
const _albumSyncCursorKey = 'dear_baby_album_sync_cursor_v1';
const _mediaFilesIndexKey = 'dear_baby_media_files_v1';
const _offlineQueueKey = 'dear_baby_offline_queue_v1';
const _offlineConflictsKey = 'dear_baby_offline_conflicts_v1';
const _customTagIdsKey = 'dear_baby_custom_tag_ids_v1';
const _hydratedDatesKey = 'dear_baby_hydrated_dates_v1';
const _avatarCacheIndexKey = 'dear_baby_avatar_cache_v1';

class AuthMeta {
  AuthMeta({
    required this.familyId,
    required this.familyCode,
    required this.memberId,
    required this.babyId,
    this.mustChangePassword = false,
  });

  final String familyId;
  final String familyCode;
  final String memberId;
  final String babyId;
  final bool mustChangePassword;

  Map<String, dynamic> toJson() => {
        'familyId': familyId,
        'familyCode': familyCode,
        'memberId': memberId,
        'babyId': babyId,
        'mustChangePassword': mustChangePassword,
      };

  factory AuthMeta.fromJson(Map<String, dynamic> json) => AuthMeta(
        familyId: json['familyId'] as String? ?? '',
        familyCode: json['familyCode'] as String? ?? '',
        memberId: json['memberId'] as String? ?? '',
        babyId: json['babyId'] as String? ?? '',
        mustChangePassword: json['mustChangePassword'] as bool? ?? false,
      );
}

class SyncCursor {
  SyncCursor({required this.since, required this.sinceId});

  final String since;
  final String sinceId;

  Map<String, dynamic> toJson() => {
        'since': since,
        'sinceId': sinceId,
      };

  factory SyncCursor.fromJson(Map<String, dynamic> json) => SyncCursor(
        since: json['since'] as String? ?? '',
        sinceId: json['sinceId'] as String? ?? '',
      );
}

enum OfflineOpType {
  createCare,
  updateCare,
  deleteCare,
  startSleep,
  stopSleep,
  createGrowth,
  updateGrowth,
  deleteGrowth,
}

class OfflineMutation {
  OfflineMutation({
    required this.opId,
    required this.type,
    required this.babyId,
    required this.recordId,
    required this.payload,
    required this.createdAt,
    this.force = false,
    this.rollbackSnapshot,
  });

  final String opId;
  final OfflineOpType type;
  final String babyId;
  final String recordId;
  final Map<String, dynamic> payload;
  final DateTime createdAt;
  final bool force;
  final Map<String, dynamic>? rollbackSnapshot;

  Map<String, dynamic> toJson() => {
        'opId': opId,
        'type': type.name,
        'babyId': babyId,
        'recordId': recordId,
        'payload': payload,
        'createdAt': createdAt.toIso8601String(),
        if (force) 'force': true,
        if (rollbackSnapshot != null) 'rollbackSnapshot': rollbackSnapshot,
      };

  factory OfflineMutation.fromJson(Map<String, dynamic> json) {
    final typeName = json['type'] as String? ?? 'createCare';
    final type = OfflineOpType.values.firstWhere(
      (e) => e.name == typeName,
      orElse: () => OfflineOpType.createCare,
    );
    return OfflineMutation(
      opId: json['opId'] as String? ?? '',
      type: type,
      babyId: json['babyId'] as String? ?? '',
      recordId: json['recordId'] as String? ?? '',
      payload: (json['payload'] as Map?)?.cast<String, dynamic>() ?? const {},
      createdAt:
          DateTime.tryParse(json['createdAt'] as String? ?? '') ?? DateTime.now(),
      force: (json['force'] as bool?) ?? false,
      rollbackSnapshot:
          (json['rollbackSnapshot'] as Map?)?.cast<String, dynamic>(),
    );
  }
}

class OfflineSyncConflict {
  OfflineSyncConflict({
    required this.mutation,
    required this.creatorName,
    this.minutesAgo,
    required this.message,
  });

  final OfflineMutation mutation;
  final String creatorName;
  final int? minutesAgo;
  final String message;

  Map<String, dynamic> toJson() => {
        'mutation': mutation.toJson(),
        'creatorName': creatorName,
        if (minutesAgo != null) 'minutesAgo': minutesAgo,
        'message': message,
      };

  factory OfflineSyncConflict.fromJson(Map<String, dynamic> json) =>
      OfflineSyncConflict(
        mutation: OfflineMutation.fromJson(
          (json['mutation'] as Map?)?.cast<String, dynamic>() ?? const {},
        ),
        creatorName: json['creatorName'] as String? ?? '家人',
        minutesAgo: (json['minutesAgo'] as num?)?.toInt(),
        message: json['message'] as String? ?? '',
      );
}

/// Manages persisted auth session tokens, sync cursors, tag IDs, and offline
/// mutation queue independently from local-only UI preferences.
///
/// When [serverId] is non-empty every key is prefixed with that stable server
/// identity, so switching between private servers never reuses another
/// server's tokens, cursors, offline queue or caches. The legacy blank
/// namespace is kept for existing installs and unit tests.
class SessionStorage {
  SessionStorage(this._prefs, {this.serverId = ''});

  final SharedPreferences _prefs;
  final String serverId;

  String _k(String key) => serverId.isEmpty ? key : 'srv:$serverId:$key';

  AuthTokenPair? readTokens() {
    final raw = _prefs.getString(_k(_authTokensKey));
    if (raw == null || raw.isEmpty) return null;
    try {
      final map = (jsonDecode(raw) as Map).cast<String, dynamic>();
      final access = map['access_token'] as String? ?? '';
      final refresh = map['refresh_token'] as String? ?? '';
      if (access.isEmpty || refresh.isEmpty) return null;
      return AuthTokenPair(
        accessToken: access,
        refreshToken: refresh,
        expiresInSeconds: (map['expires_in_seconds'] as num?)?.toInt() ?? 7200,
      );
    } catch (_) {
      return null;
    }
  }

  Future<void> writeTokens(AuthTokenPair? tokens) async {
    if (tokens == null) {
      await _prefs.remove(_k(_authTokensKey));
      return;
    }
    await _prefs.setString(
      _k(_authTokensKey),
      jsonEncode({
        'access_token': tokens.accessToken,
        'refresh_token': tokens.refreshToken,
        'expires_in_seconds': tokens.expiresInSeconds,
      }),
    );
  }

  AuthMeta? readAuthMeta() {
    final raw = _prefs.getString(_k(_authMetaKey));
    if (raw == null || raw.isEmpty) return null;
    try {
      return AuthMeta.fromJson(
          (jsonDecode(raw) as Map).cast<String, dynamic>());
    } catch (_) {
      return null;
    }
  }

  Future<void> writeAuthMeta(AuthMeta? meta) async {
    if (meta == null) {
      await _prefs.remove(_k(_authMetaKey));
      return;
    }
    await _prefs.setString(_k(_authMetaKey), jsonEncode(meta.toJson()));
  }

  SyncCursor? readSyncCursor() {
    final raw = _prefs.getString(_k(_syncCursorKey));
    if (raw == null || raw.isEmpty) return null;
    try {
      final c =
          SyncCursor.fromJson((jsonDecode(raw) as Map).cast<String, dynamic>());
      return c.since.isEmpty ? null : c;
    } catch (_) {
      return null;
    }
  }

  Future<void> writeSyncCursor(SyncCursor? cursor) async {
    if (cursor == null) {
      await _prefs.remove(_k(_syncCursorKey));
      return;
    }
    await _prefs.setString(_k(_syncCursorKey), jsonEncode(cursor.toJson()));
  }

  SyncCursor? readGrowthSyncCursor() {
    final raw = _prefs.getString(_k(_growthSyncCursorKey));
    if (raw == null || raw.isEmpty) return null;
    try {
      final c =
          SyncCursor.fromJson((jsonDecode(raw) as Map).cast<String, dynamic>());
      return c.since.isEmpty ? null : c;
    } catch (_) {
      return null;
    }
  }

  Future<void> writeGrowthSyncCursor(SyncCursor? cursor) async {
    if (cursor == null) {
      await _prefs.remove(_k(_growthSyncCursorKey));
      return;
    }
    await _prefs.setString(_k(_growthSyncCursorKey), jsonEncode(cursor.toJson()));
  }

  Map<String, String> readCustomTagIds() {
    final raw = _prefs.getString(_k(_customTagIdsKey));
    if (raw == null || raw.isEmpty) return {};
    try {
      final map = (jsonDecode(raw) as Map).cast<String, dynamic>();
      return map.map((k, v) => MapEntry(k, v.toString()));
    } catch (_) {
      return {};
    }
  }

  Future<void> writeCustomTagIds(Map<String, String> map) async {
    await _prefs.setString(_k(_customTagIdsKey), jsonEncode(map));
  }

  List<OfflineMutation> readOfflineQueue() {
    final raw = _prefs.getString(_k(_offlineQueueKey));
    if (raw == null || raw.isEmpty) return [];
    try {
      final list = (jsonDecode(raw) as List).whereType<Map>();
      return list
          .map((m) => OfflineMutation.fromJson(m.cast<String, dynamic>()))
          .toList();
    } catch (_) {
      return [];
    }
  }

  Future<void> writeOfflineQueue(List<OfflineMutation> queue) async {
    await _prefs.setString(
      _k(_offlineQueueKey),
      jsonEncode(queue.map((e) => e.toJson()).toList()),
    );
  }

  List<OfflineSyncConflict> readOfflineConflicts() {
    final raw = _prefs.getString(_k(_offlineConflictsKey));
    if (raw == null || raw.isEmpty) return [];
    try {
      final list = (jsonDecode(raw) as List).whereType<Map>();
      return list
          .map((m) => OfflineSyncConflict.fromJson(m.cast<String, dynamic>()))
          .toList();
    } catch (_) {
      return [];
    }
  }

  Future<void> writeOfflineConflicts(List<OfflineSyncConflict> conflicts) async {
    if (conflicts.isEmpty) {
      await _prefs.remove(_k(_offlineConflictsKey));
      return;
    }
    await _prefs.setString(
      _k(_offlineConflictsKey),
      jsonEncode(conflicts.map((e) => e.toJson()).toList()),
    );
  }

  Set<String> readHydratedDates(String babyId) {
    if (babyId.isEmpty) return {};
    final raw = _prefs.getString(_k(_hydratedDatesKey));
    if (raw == null || raw.isEmpty) return {};
    try {
      final map = (jsonDecode(raw) as Map).cast<String, dynamic>();
      final list = (map[babyId] as List?)?.whereType<String>() ?? const [];
      return list.toSet();
    } catch (_) {
      return {};
    }
  }

  Future<void> writeHydratedDates(String babyId, Set<String> dates) async {
    if (babyId.isEmpty) return;
    Map<String, dynamic> map = {};
    final raw = _prefs.getString(_k(_hydratedDatesKey));
    if (raw != null && raw.isNotEmpty) {
      try {
        map = (jsonDecode(raw) as Map).cast<String, dynamic>();
      } catch (_) {}
    }
    final sorted = dates.toList()..sort();
    map[babyId] = sorted;
    await _prefs.setString(_k(_hydratedDatesKey), jsonEncode(map));
  }

  Map<String, ({String key, String localPath})> readAvatarCacheIndex() {
    final raw = _prefs.getString(_k(_avatarCacheIndexKey));
    if (raw == null || raw.isEmpty) return {};
    try {
      final decoded = (jsonDecode(raw) as Map).cast<String, dynamic>();
      final result = <String, ({String key, String localPath})>{};
      for (final entry in decoded.entries) {
        final v = entry.value;
        if (v is Map) {
          final key = v['key'] as String? ?? '';
          final localPath = v['localPath'] as String? ?? '';
          if (key.isNotEmpty && localPath.isNotEmpty) {
            result[entry.key] = (key: key, localPath: localPath);
          }
        }
      }
      return result;
    } catch (_) {
      return {};
    }
  }

  Future<void> writeAvatarCacheIndex(
    Map<String, ({String key, String localPath})> index,
  ) async {
    final encoded = <String, dynamic>{
      for (final entry in index.entries)
        entry.key: {
          'key': entry.value.key,
          'localPath': entry.value.localPath,
        },
    };
    await _prefs.setString(_k(_avatarCacheIndexKey), jsonEncode(encoded));
  }

  List<Map<String, dynamic>> readDiaryCache() {
    return _readJsonMapList(_diaryCacheKey);
  }

  Future<void> writeDiaryCache(List<Map<String, dynamic>> entries) async {
    await _prefs.setString(_k(_diaryCacheKey), jsonEncode(entries));
  }

  List<Map<String, dynamic>> readMilestoneCatalogCache() {
    return _readJsonMapList(_milestoneCatalogCacheKey);
  }

  Future<void> writeMilestoneCatalogCache(
      List<Map<String, dynamic>> milestones) async {
    await _prefs.setString(
        _k(_milestoneCatalogCacheKey), jsonEncode(milestones));
  }

  List<Map<String, dynamic>> readAlbumCache() {
    return _readJsonMapList(_albumCacheKey);
  }

  Future<void> writeAlbumCache(List<Map<String, dynamic>> items) async {
    await _prefs.setString(_k(_albumCacheKey), jsonEncode(items));
  }

  SyncCursor? readAlbumSyncCursor() {
    final raw = _prefs.getString(_k(_albumSyncCursorKey));
    if (raw == null || raw.isEmpty) return null;
    try {
      final c =
          SyncCursor.fromJson((jsonDecode(raw) as Map).cast<String, dynamic>());
      return c.since.isEmpty ? null : c;
    } catch (_) {
      return null;
    }
  }

  Future<void> writeAlbumSyncCursor(SyncCursor? cursor) async {
    if (cursor == null) {
      await _prefs.remove(_k(_albumSyncCursorKey));
      return;
    }
    await _prefs.setString(
        _k(_albumSyncCursorKey), jsonEncode(cursor.toJson()));
  }

  List<Map<String, dynamic>> _readJsonMapList(String key) {
    final raw = _prefs.getString(_k(key));
    if (raw == null || raw.isEmpty) return [];
    try {
      return (jsonDecode(raw) as List)
          .whereType<Map>()
          .map((m) => m.cast<String, dynamic>())
          .toList();
    } catch (_) {
      return [];
    }
  }

  Map<String, ({String babyId, String localPath, int bytes, String partition, int lastUsedMs})>
      readMediaCacheIndex() {
    final raw = _prefs.getString(_k(_mediaFilesIndexKey));
    if (raw == null || raw.isEmpty) return {};
    try {
      final decoded = (jsonDecode(raw) as Map).cast<String, dynamic>();
      final result = <String, ({String babyId, String localPath, int bytes, String partition, int lastUsedMs})>{};
      for (final entry in decoded.entries) {
        final v = entry.value;
        if (v is Map) {
          final babyId = v['babyId'] as String? ?? '';
          final localPath = v['localPath'] as String? ?? '';
          final bytes = (v['bytes'] as num?)?.toInt() ?? 0;
          final partition = v['partition'] as String? ?? 'original';
          final lastUsedMs = (v['lastUsedMs'] as num?)?.toInt() ?? 0;
          if (babyId.isNotEmpty && localPath.isNotEmpty) {
            result[entry.key] = (
              babyId: babyId,
              localPath: localPath,
              bytes: bytes,
              partition: partition,
              lastUsedMs: lastUsedMs,
            );
          }
        }
      }
      return result;
    } catch (_) {
      return {};
    }
  }

  Future<void> writeMediaCacheIndex(
    Map<String, ({String babyId, String localPath, int bytes, String partition, int lastUsedMs})> index,
  ) async {
    final encoded = <String, dynamic>{
      for (final entry in index.entries)
        entry.key: {
          'babyId': entry.value.babyId,
          'localPath': entry.value.localPath,
          'bytes': entry.value.bytes,
          'partition': entry.value.partition,
          'lastUsedMs': entry.value.lastUsedMs,
        },
    };
    await _prefs.setString(_k(_mediaFilesIndexKey), jsonEncode(encoded));
  }

  Future<void> clearSession() async {
    await _prefs.remove(_k(_authTokensKey));
    await _prefs.remove(_k(_authMetaKey));
    await _prefs.remove(_k(_syncCursorKey));
    await _prefs.remove(_k(_growthSyncCursorKey));
    await _prefs.remove(_k(_legacyGrowthSyncCursorKey));
    await _prefs.remove(_k(_diaryCacheKey));
    await _prefs.remove(_k(_milestoneCatalogCacheKey));
    await _prefs.remove(_k(_albumCacheKey));
    await _prefs.remove(_k(_albumSyncCursorKey));
    await _prefs.remove(_k(_mediaFilesIndexKey));
    await _prefs.remove(_k(_offlineQueueKey));
    await _prefs.remove(_k(_offlineConflictsKey));
    await _prefs.remove(_k(_customTagIdsKey));
    await _prefs.remove(_k(_hydratedDatesKey));
    await _prefs.remove(_k(_avatarCacheIndexKey));
  }
}
