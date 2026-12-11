import 'dart:convert';
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:dio/dio.dart';
import 'package:flutter/services.dart';
import 'package:path_provider/path_provider.dart';

import 'package:dear_baby/core/storage/session_storage.dart';

typedef AvatarBytesDownloader = Future<Uint8List?> Function(String url);
typedef CacheDirProvider = Future<Directory> Function();

/// Persists baby avatar files locally keyed by the stable object path
/// (ignoring transient S3/MinIO presigned query signatures).
class AvatarCacheManager {
  AvatarCacheManager({
    SessionStorage? session,
    AvatarBytesDownloader? downloader,
    CacheDirProvider? dirProvider,
  })  : _session = session,
        _downloader = downloader,
        _dirProvider = dirProvider;

  SessionStorage? _session;
  final AvatarBytesDownloader? _downloader;
  final CacheDirProvider? _dirProvider;
  final Map<String, ({String key, String localPath})> _memoryIndex = {};

  void attachSession(SessionStorage session) {
    _session = session;
    _memoryIndex
      ..clear()
      ..addAll(session.readAvatarCacheIndex());
  }

  /// Extracts a stable cache key from [urlOrPath] by hashing only the URL
  /// path (discarding transient query signatures such as X-Amz-Signature).
  static String? stableKeyForUrl(String? urlOrPath) {
    if (urlOrPath == null || urlOrPath.trim().isEmpty) return null;
    final trimmed = urlOrPath.trim();
    if (!_isRemoteUrl(trimmed)) return null;
    final uri = Uri.tryParse(trimmed);
    if (uri == null || uri.path.isEmpty) return null;
    final basis = uri.path;
    return sha256.convert(utf8.encode(basis)).toString().substring(0, 24);
  }

  static bool _isRemoteUrl(String value) =>
      value.startsWith('http://') || value.startsWith('https://');

  /// Synchronously resolves the cached local file path if [remoteOrLocal]
  /// matches our cached object key and exists on disk.
  String? resolveCachedPath(String babyId, String? remoteOrLocal) {
    if (remoteOrLocal == null || remoteOrLocal.trim().isEmpty) return null;
    if (!_isRemoteUrl(remoteOrLocal)) {
      return File(remoteOrLocal).existsSync() ? remoteOrLocal : null;
    }
    if (babyId.isEmpty) return null;
    final key = stableKeyForUrl(remoteOrLocal);
    if (key == null) return null;
    final entry = _memoryIndex[babyId];
    if (entry == null || entry.key != key) return null;
    if (!File(entry.localPath).existsSync()) return null;
    return entry.localPath;
  }

  /// Ensures [remoteOrLocal] is cached on disk when its stable object path
  /// changed, deleting any stale cached file for [babyId].
  Future<String?> syncAvatar(String babyId, String? remoteOrLocal) async {
    if (babyId.isEmpty) return null;
    if (remoteOrLocal == null || remoteOrLocal.trim().isEmpty) {
      await clearBabyAvatar(babyId);
      return null;
    }
    if (!_isRemoteUrl(remoteOrLocal)) {
      return remoteOrLocal;
    }

    final key = stableKeyForUrl(remoteOrLocal);
    if (key == null) return null;

    final existing = _memoryIndex[babyId];
    if (existing != null &&
        existing.key == key &&
        await File(existing.localPath).exists()) {
      return existing.localPath;
    }

    final bytes = await _download(remoteOrLocal);
    if (bytes == null || bytes.isEmpty) {
      return existing != null && await File(existing.localPath).exists()
          ? existing.localPath
          : null;
    }
    return saveAvatarBytes(babyId, remoteOrLocal, bytes);
  }

  /// Writes already-available [bytes] (e.g. freshly cropped 512x512 PNG)
  /// directly to disk under [remoteUrl]'s stable object path key.
  Future<String?> saveAvatarBytes(
    String babyId,
    String? remoteUrl,
    Uint8List bytes,
  ) async {
    if (babyId.isEmpty || bytes.isEmpty) return null;
    final key = stableKeyForUrl(remoteUrl) ??
        sha256.convert(bytes).toString().substring(0, 24);
    final dir = await _mediaCacheDir();
    final safeBabyId = babyId.replaceAll(RegExp(r'[^a-zA-Z0-9_-]'), '_');
    final target = File('${dir.path}/avatar_${safeBabyId}_$key.png');

    final previous = _memoryIndex[babyId];
    await target.writeAsBytes(bytes, flush: true);

    if (previous != null && previous.localPath != target.path) {
      final oldFile = File(previous.localPath);
      if (await oldFile.exists()) {
        try {
          await oldFile.delete();
        } catch (_) {}
      }
    }

    _memoryIndex[babyId] = (key: key, localPath: target.path);
    await _session?.writeAvatarCacheIndex(_memoryIndex);
    return target.path;
  }

  Future<void> clearBabyAvatar(String babyId) async {
    final prev = _memoryIndex.remove(babyId);
    if (prev != null) {
      final f = File(prev.localPath);
      if (await f.exists()) {
        try {
          await f.delete();
        } catch (_) {}
      }
    }
    await _session?.writeAvatarCacheIndex(_memoryIndex);
  }

  Future<void> clearAll() async {
    _memoryIndex.clear();
    await _session?.writeAvatarCacheIndex(const {});
    try {
      final dir = await _mediaCacheDir(create: false);
      if (await dir.exists()) {
        await dir.delete(recursive: true);
      }
    } catch (_) {}
  }

  Future<Uint8List?> _download(String url) async {
    if (_downloader != null) {
      return _downloader(url);
    }
    try {
      final dio = Dio(
        BaseOptions(
          connectTimeout: const Duration(seconds: 10),
          receiveTimeout: const Duration(seconds: 20),
          responseType: ResponseType.bytes,
        ),
      );
      final resp = await dio.get<List<int>>(url);
      final data = resp.data;
      if (data == null || data.isEmpty) return null;
      return Uint8List.fromList(data);
    } catch (_) {
      return null;
    }
  }

  Future<Directory> _mediaCacheDir({bool create = true}) async {
    Directory base;
    if (_dirProvider != null) {
      base = await _dirProvider();
    } else {
      try {
        base = await getApplicationSupportDirectory();
      } on MissingPluginException {
        base = Directory.systemTemp;
      } catch (_) {
        base = Directory.systemTemp;
      }
    }
    final dir = Directory('${base.path}/dear_baby_media_cache');
    if (create && !await dir.exists()) {
      await dir.create(recursive: true);
    }
    return dir;
  }
}

/// Caches explicitly downloaded media (videos) on disk. Keyed by the stable
/// object path so a refreshed presigned URL resolves to the same cached file.
class MediaCacheManager {
  MediaCacheManager({
    SessionStorage? session,
    AvatarBytesDownloader? downloader,
    CacheDirProvider? dirProvider,
  })  : _session = session,
        _downloader = downloader,
        _dirProvider = dirProvider;

  SessionStorage? _session;
  final AvatarBytesDownloader? _downloader;
  final CacheDirProvider? _dirProvider;
  final Map<String, ({String babyId, String localPath, int bytes})> _index = {};

  void attachSession(SessionStorage session) {
    _session = session;
    _index
      ..clear()
      ..addAll(session.readMediaCacheIndex());
  }

  static String? _keyForUrl(String? url) => AvatarCacheManager.stableKeyForUrl(url);

  /// Resolves the cached file path for [url] if a file was downloaded for its
  /// stable object path and still exists on disk.
  String? resolveCachedPath(String babyId, String? url) {
    if (babyId.isEmpty || url == null || url.trim().isEmpty) return null;
    final key = _keyForUrl(url);
    if (key == null) return null;
    final entry = _index[key];
    if (entry == null || entry.babyId != babyId) return null;
    if (!File(entry.localPath).existsSync()) return null;
    return entry.localPath;
  }

  /// Downloads [url] and stores it under the media cache directory. Returns the
  /// local path, or null when the download failed or produced no bytes.
  Future<String?> cacheMedia(
    String babyId,
    String url, {
    String? contentType,
  }) async {
    if (babyId.isEmpty || url.trim().isEmpty) return null;
    final key = _keyForUrl(url);
    if (key == null) return null;

    final existing = _index[key];
    if (existing != null &&
        existing.babyId == babyId &&
        await File(existing.localPath).exists()) {
      return existing.localPath;
    }

    final bytes = await _download(url);
    if (bytes == null || bytes.isEmpty) return null;

    final dir = await _mediaCacheDir();
    final safeBabyId = babyId.replaceAll(RegExp(r'[^a-zA-Z0-9_-]'), '_');
    final ext = _extensionFor(contentType, url);
    final target = File('${dir.path}/media_${safeBabyId}_$key$ext');
    await target.writeAsBytes(bytes, flush: true);

    _index[key] =
        (babyId: babyId, localPath: target.path, bytes: bytes.length);
    await _session?.writeMediaCacheIndex(_index);
    return target.path;
  }

  Future<void> removeMedia(String babyId, String? url) async {
    final key = _keyForUrl(url);
    if (key == null) return;
    final entry = _index[key];
    if (entry == null || entry.babyId != babyId) return;
    _index.remove(key);
    final file = File(entry.localPath);
    if (await file.exists()) {
      try {
        await file.delete();
      } catch (_) {}
    }
    await _session?.writeMediaCacheIndex(_index);
  }

  /// Deletes only indexed media files and empties the index. Avatar files are
  /// untouched.
  Future<void> clearAll() async {
    for (final entry in _index.values) {
      final file = File(entry.localPath);
      if (await file.exists()) {
        try {
          await file.delete();
        } catch (_) {}
      }
    }
    _index.clear();
    await _session?.writeMediaCacheIndex(_index);
  }

  Future<int> totalBytes(String babyId) async {
    var total = 0;
    for (final entry in _index.values) {
      if (entry.babyId != babyId) continue;
      if (await File(entry.localPath).exists()) {
        total += entry.bytes;
      }
    }
    return total;
  }

  static String _extensionFor(String? contentType, String url) {
    final ct = (contentType ?? '').toLowerCase();
    if (ct.contains('mp4')) return '.mp4';
    if (ct.contains('mov') || ct.contains('quicktime')) return '.mov';
    if (ct.contains('webm')) return '.webm';
    if (ct.contains('png')) return '.png';
    if (ct.contains('webp')) return '.webp';
    if (ct.contains('jpeg') || ct.contains('jpg')) return '.jpg';
    final path = Uri.tryParse(url)?.path.toLowerCase() ?? '';
    for (final ext in const ['.mp4', '.mov', '.webm', '.png', '.webp', '.jpg']) {
      if (path.endsWith(ext)) return ext;
    }
    return '.bin';
  }

  Future<Uint8List?> _download(String url) async {
    if (_downloader != null) {
      return _downloader(url);
    }
    try {
      final dio = Dio(
        BaseOptions(
          connectTimeout: const Duration(seconds: 10),
          receiveTimeout: const Duration(seconds: 60),
          responseType: ResponseType.bytes,
        ),
      );
      final resp = await dio.get<List<int>>(url);
      final data = resp.data;
      if (data == null || data.isEmpty) return null;
      return Uint8List.fromList(data);
    } catch (_) {
      return null;
    }
  }

  Future<Directory> _mediaCacheDir({bool create = true}) async {
    Directory base;
    if (_dirProvider != null) {
      base = await _dirProvider();
    } else {
      try {
        base = await getApplicationSupportDirectory();
      } on MissingPluginException {
        base = Directory.systemTemp;
      } catch (_) {
        base = Directory.systemTemp;
      }
    }
    final dir = Directory('${base.path}/dear_baby_media_cache');
    if (create && !await dir.exists()) {
      await dir.create(recursive: true);
    }
    return dir;
  }
}
