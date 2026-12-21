import 'dart:async';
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
  final Map<String, ({String babyId, String localPath, int bytes, String partition, int lastUsedMs})> _index = {};
  final Map<String, _InFlightDownload> _inFlight = {};
  // Tracks every in-progress attempt (including non-shared cacheMedia and
  // cancellable cacheImage calls) so clearPartition can invalidate only the
  // keys that belong to the cleared partition/baby.
  final Map<int, _ActiveDownload> _activeDownloads = {};
  int _downloadSeq = 0;
  int _fileSeq = 0;
  // Invalidation counters: a download that completes after its entry (or the
  // whole cache) was cleared must not resurrect the file/index entry.
  int _cacheEpoch = 0;
  final Map<String, int> _keyInvalidations = {};

  /// Cache partitions, counted and evicted independently (design V1.4 §7).
  static const String partitionThumb = 'thumb';
  static const String partitionOriginal = 'original';
  static const int thumbCapBytes = 200 * 1024 * 1024;
  static const int originalCapBytes = 500 * 1024 * 1024;

  void attachSession(SessionStorage session) {
    _session = session;
    _index.clear();
    var migrated = false;
    for (final entry in session.readMediaCacheIndex().entries) {
      final key = entry.key;
      // Pre-V1.4 indexes keyed originals by the bare object hash.
      if (key.startsWith('${partitionThumb}_') ||
          key.startsWith('${partitionOriginal}_')) {
        _index[key] = entry.value;
      } else {
        _index['${partitionOriginal}_$key'] = entry.value;
        migrated = true;
      }
    }
    if (migrated) unawaited(session.writeMediaCacheIndex(_index));
  }

  static String? _keyForUrl(String? url, {String partition = partitionOriginal}) {
    final base = AvatarCacheManager.stableKeyForUrl(url);
    if (base == null) return null;
    return '${partition}_$base';
  }

  /// Resolves the cached file path for [url] if a file was downloaded for its
  /// stable object path and still exists on disk.
  String? resolveCachedPath(String babyId, String? url) {
    if (babyId.isEmpty || url == null || url.trim().isEmpty) return null;
    final key = _keyForUrl(url, partition: partitionOriginal);
    if (key == null) return null;
    final entry = _index[key];
    if (entry == null ||
        entry.babyId != babyId ||
        entry.partition != partitionOriginal) {
      return null;
    }
    if (!File(entry.localPath).existsSync()) return null;
    _touch(key);
    return entry.localPath;
  }

  /// Resolves a cached image for [partition] ('thumb' or 'original'),
  /// refreshing its LRU timestamp on a hit.
  String? resolveCachedImage(String babyId, String? url, String partition) {
    if (babyId.isEmpty || url == null || url.trim().isEmpty) return null;
    final key = _keyForUrl(url, partition: partition);
    if (key == null) return null;
    final entry = _index[key];
    if (entry == null ||
        entry.babyId != babyId ||
        entry.partition != partition) {
      return null;
    }
    if (!File(entry.localPath).existsSync()) return null;
    _touch(key);
    return entry.localPath;
  }

  int _lastTouchPersistMs = 0;

  void _touch(String key) {
    final entry = _index[key];
    if (entry == null) return;
    final now = DateTime.now().millisecondsSinceEpoch;
    _index[key] = (
      babyId: entry.babyId,
      localPath: entry.localPath,
      bytes: entry.bytes,
      partition: entry.partition,
      lastUsedMs: now,
    );
    // Persist LRU timestamps at most every 5s so grid hits do not turn
    // into a prefs write per image; the next explicit write also flushes.
    if (_session != null && now - _lastTouchPersistMs > 5000) {
      _lastTouchPersistMs = now;
      unawaited(_session!.writeMediaCacheIndex(_index));
    }
  }

  /// Actual on-disk length of [entry]'s file, healing the indexed byte
  /// count when it has drifted (V1.4 §7.1 self-correction).
  Future<int> _actualBytes(
    String key,
    ({String babyId, String localPath, int bytes, String partition, int lastUsedMs}) entry,
  ) async {
    try {
      final file = File(entry.localPath);
      if (!await file.exists()) {
        _index.remove(key);
        unawaited(_session?.writeMediaCacheIndex(_index));
        return 0;
      }
      final actual = await file.length();
      if (actual != entry.bytes) {
        _index[key] = (
          babyId: entry.babyId,
          localPath: entry.localPath,
          bytes: actual,
          partition: entry.partition,
          lastUsedMs: entry.lastUsedMs,
        );
        unawaited(_session?.writeMediaCacheIndex(_index));
      }
      return actual;
    } catch (_) {
      return entry.bytes;
    }
  }

  /// Downloads [url] and stores it under the media cache directory. Returns the
  /// local path, or null when the download failed or produced no bytes.
  Future<String?> cacheMedia(
    String babyId,
    String url, {
    String? contentType,
  }) async {
    if (babyId.isEmpty || url.trim().isEmpty) return null;
    final key = _keyForUrl(url, partition: partitionOriginal);
    if (key == null) return null;

    final existing = _index[key];
    if (existing != null &&
        existing.babyId == babyId &&
        await File(existing.localPath).exists()) {
      _touch(key);
      return existing.localPath;
    }

    final epoch = _cacheEpoch;
    final keyGen = _keyInvalidations[key] ?? 0;
    final activeID = ++_downloadSeq;
    _activeDownloads[activeID] =
        _ActiveDownload(key: key, babyId: babyId, partition: partitionOriginal);
    try {
      final dir = await _mediaCacheDir();
      final safeBabyId = babyId.replaceAll(RegExp(r'[^a-zA-Z0-9_-]'), '_');
      final ext = _extensionFor(contentType, url);
      // A unique per-attempt path keeps a stale download from deleting the
      // file a newer download for the same key has already written.
      final target =
          File('${dir.path}/media_${safeBabyId}_$key.${_nextFileId()}$ext');
      // Stream to file: loading a whole video into memory risks OOM on
      // low-end devices.
      final written = await _downloadToFile(url, target);
      if (written == null || written <= 0) return null;
      if (epoch != _cacheEpoch || (_keyInvalidations[key] ?? 0) != keyGen) {
        try {
          await target.delete();
        } catch (_) {}
        return null;
      }

      _index[key] = (
        babyId: babyId,
        localPath: target.path,
        bytes: written,
        partition: partitionOriginal,
        lastUsedMs: DateTime.now().millisecondsSinceEpoch,
      );
      await _session?.writeMediaCacheIndex(_index);
      await _evictPartition(babyId, partitionOriginal, protectKey: key);
      return target.path;
    } finally {
      _activeDownloads.remove(activeID);
    }
  }

  /// Downloads an image to disk under [partition], stream-to-file so large
  /// originals never sit fully in memory. Concurrent requests for the same
  /// stable object path share one download. Returns the local path or null.
  Future<String?> cacheImage(
    String babyId,
    String url, {
    required String partition,
    void Function(int received, int total)? onProgress,
    CancelToken? cancelToken,
  }) {
    if (babyId.isEmpty || url.trim().isEmpty) return Future.value(null);
    final key = _keyForUrl(url, partition: partition);
    if (key == null) return Future.value(null);
    final pending = _inFlight[key];
    if (pending != null) {
      // A cancellable joiner must not receive a result after cancelling;
      // the underlying shared download still completes for other joiners.
      if (cancelToken != null) {
        return pending.future.then(
          (path) => cancelToken.isCancelled ? null : path,
        );
      }
      return pending.future;
    }
    final future = _cacheImageUncached(
      babyId,
      url,
      key,
      partition: partition,
      onProgress: onProgress,
      cancelToken: cancelToken,
      epoch: _cacheEpoch,
      keyGen: _keyInvalidations[key] ?? 0,
    );
    // A cancellable download is never shared: joiners would inherit its
    // owner's cancellation and progress callback.
    if (cancelToken != null) return future;
    _inFlight[key] = _InFlightDownload(
      future: future,
      babyId: babyId,
      partition: partition,
    );
    return future.whenComplete(() {
      final current = _inFlight[key];
      if (current != null && identical(current.future, future)) {
        _inFlight.remove(key);
      }
    });
  }

  Future<String?> _cacheImageUncached(
    String babyId,
    String url,
    String key, {
    required String partition,
    void Function(int received, int total)? onProgress,
    CancelToken? cancelToken,
    required int epoch,
    required int keyGen,
  }) async {
    final activeID = ++_downloadSeq;
    _activeDownloads[activeID] =
        _ActiveDownload(key: key, babyId: babyId, partition: partition);
    try {
      final existing = _index[key];
      if (existing != null &&
          existing.babyId == babyId &&
          existing.partition == partition &&
          await File(existing.localPath).exists()) {
        _touch(key);
        return existing.localPath;
      }

      final dir = await _mediaCacheDir();
      final safeBabyId = babyId.replaceAll(RegExp(r'[^a-zA-Z0-9_-]'), '_');
      final guessedExt = _extensionFor(null, url);
      final ext = guessedExt == '.bin' ? '.jpg' : guessedExt;
      final target =
          File('${dir.path}/img_${safeBabyId}_$key.${_nextFileId()}$ext');
      final bytes = await _downloadToFile(
        url,
        target,
        onProgress: onProgress,
        cancelToken: cancelToken,
      );
      if (bytes == null || bytes <= 0) return null;
      if (epoch != _cacheEpoch || (_keyInvalidations[key] ?? 0) != keyGen) {
        // Cleared (or this entry removed) while downloading: do not resurrect.
        try {
          await target.delete();
        } catch (_) {}
        return null;
      }

      _index[key] = (
        babyId: babyId,
        localPath: target.path,
        bytes: bytes,
        partition: partition,
        lastUsedMs: DateTime.now().millisecondsSinceEpoch,
      );
      await _session?.writeMediaCacheIndex(_index);
      await _evictPartition(babyId, partition, protectKey: key);
      return target.path;
    } finally {
      _activeDownloads.remove(activeID);
    }
  }

  Future<void> removeMedia(String babyId, String? url) async {
    final key = _keyForUrl(url, partition: partitionOriginal);
    if (key == null) return;
    _keyInvalidations[key] = (_keyInvalidations[key] ?? 0) + 1;
    _inFlight.remove(key);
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
    _cacheEpoch++;
    _keyInvalidations.clear();
    _inFlight.clear();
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
    for (final entry in _index.entries.toList()) {
      if (entry.value.babyId != babyId) continue;
      total += await _actualBytes(entry.key, entry.value);
    }
    return total;
  }

  /// On-disk bytes of one partition for [babyId] (settings statistics).
  /// Sums actual file lengths rather than indexed counts so manual cache
  /// edits and interrupted writes self-heal (V1.4 §7.1).
  Future<int> partitionBytes(String babyId, String partition) async {
    var total = 0;
    for (final entry in _index.entries.toList()) {
      if (entry.value.babyId != babyId || entry.value.partition != partition) {
        continue;
      }
      total += await _actualBytes(entry.key, entry.value);
    }
    return total;
  }

  /// Deletes every cached file of one partition for [babyId].
  Future<void> clearPartition(String babyId, String partition) async {
    final invalidatedKeys = <String>{};
    final doomed = _index.entries
        .where((e) =>
            e.value.babyId == babyId && e.value.partition == partition)
        .toList();
    for (final entry in doomed) {
      invalidatedKeys.add(entry.key);
      _index.remove(entry.key);
    }
    final staleInFlight = _inFlight.entries
        .where((e) =>
            e.value.babyId == babyId && e.value.partition == partition)
        .toList();
    for (final entry in staleInFlight) {
      invalidatedKeys.add(entry.key);
      _inFlight.remove(entry.key);
    }
    for (final active in _activeDownloads.values) {
      if (active.babyId == babyId && active.partition == partition) {
        invalidatedKeys.add(active.key);
      }
    }
    for (final key in invalidatedKeys) {
      _keyInvalidations[key] = (_keyInvalidations[key] ?? 0) + 1;
    }
    for (final entry in doomed) {
      final file = File(entry.value.localPath);
      if (await file.exists()) {
        try {
          await file.delete();
        } catch (_) {}
      }
    }
    await _session?.writeMediaCacheIndex(_index);
  }

  /// Evicts least-recently-used files of [partition] while it exceeds its
  /// cap. The just-written [protectKey] entry is evicted last and kept if
  /// it alone exceeds the cap.
  Future<void> _evictPartition(
    String babyId,
    String partition, {
    String? protectKey,
  }) async {
    final cap = partition == partitionThumb
        ? thumbCapBytes
        : originalCapBytes;
    // Heal indexed sizes against real file lengths first so drift cannot
    // mis-evict (or under-evict) the partition.
    for (final e in _index.entries
        .where((e) =>
            e.value.babyId == babyId && e.value.partition == partition)
        .toList()) {
      await _actualBytes(e.key, e.value);
    }
    var changed = false;
    while (true) {
      final entries = _index.entries
          .where((e) =>
              e.value.babyId == babyId && e.value.partition == partition)
          .toList();
      final total =
          entries.fold<int>(0, (sum, e) => sum + e.value.bytes);
      if (total <= cap || entries.length <= 1) break;
      entries.sort((a, b) => a.value.lastUsedMs.compareTo(b.value.lastUsedMs));
      final victim =
          entries.firstWhere((e) => e.key != protectKey, orElse: () => entries.first);
      if (victim.key == protectKey) break;
      _index.remove(victim.key);
      changed = true;
      final file = File(victim.value.localPath);
      if (await file.exists()) {
        try {
          await file.delete();
        } catch (_) {}
      }
    }
    if (changed) {
      await _session?.writeMediaCacheIndex(_index);
    }
  }

  Future<int?> _downloadToFile(
    String url,
    File target, {
    void Function(int received, int total)? onProgress,
    CancelToken? cancelToken,
  }) async {
    if (_downloader != null) {
      final bytes = await _downloader(url);
      if (bytes == null ||
          bytes.isEmpty ||
          (cancelToken?.isCancelled ?? false)) {
        return null;
      }
      await target.writeAsBytes(bytes, flush: true);
      onProgress?.call(bytes.length, bytes.length);
      return bytes.length;
    }
    final part =
        File('${target.path}.${DateTime.now().microsecondsSinceEpoch}.part');
    try {
      final dio = Dio(
        BaseOptions(
          connectTimeout: const Duration(seconds: 10),
          receiveTimeout: const Duration(seconds: 60),
        ),
      );
      await dio.download(
        url,
        part.path,
        onReceiveProgress: onProgress,
        cancelToken: cancelToken,
      );
      if (!await part.exists()) return null;
      final bytes = await part.length();
      await part.rename(target.path);
      return bytes;
    } catch (_) {
      try {
        if (await part.exists()) await part.delete();
      } catch (_) {}
      return null;
    }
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

  String _nextFileId() =>
      '${DateTime.now().microsecondsSinceEpoch}_${++_fileSeq}';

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

class _InFlightDownload {
  const _InFlightDownload({
    required this.future,
    required this.babyId,
    required this.partition,
  });

  final Future<String?> future;
  final String babyId;
  final String partition;
}

class _ActiveDownload {
  const _ActiveDownload({
    required this.key,
    required this.babyId,
    required this.partition,
  });

  final String key;
  final String babyId;
  final String partition;
}
