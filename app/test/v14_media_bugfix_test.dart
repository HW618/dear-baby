import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/storage/media_cache.dart';
import 'package:dear_baby/core/storage/session_storage.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/utils/cdn_image.dart';

const _thumbA =
    'https://srv.example/api/v1/media/objA?exp=1&sig=t&variant=thumb';
const _originalA = 'https://srv.example/api/v1/media/objA?exp=1&sig=o';
const _thumbB =
    'https://srv.example/api/v1/media/objB?exp=1&sig=t&variant=thumb';

final _pngBytes = base64Decode(
    'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==');

/// Fake downloader whose responses can be held back per URL.
class _Downloads {
  final Map<String, List<Completer<void>>> gates = {};
  final List<String> requested = [];

  Completer<void> hold(String url) {
    final gate = Completer<void>();
    (gates[url] ??= []).add(gate);
    return gate;
  }

  Future<Uint8List?> call(String url) async {
    requested.add(url);
    final queue = gates[url];
    final gate = queue != null && queue.isNotEmpty ? queue.removeAt(0) : null;
    await gate?.future;
    return _pngBytes;
  }
}

Future<void> _waitForRequests(_Downloads downloads, int count) async {
  for (var i = 0; i < 100 && downloads.requested.length < count; i++) {
    await Future<void>.delayed(Duration.zero);
  }
  expect(downloads.requested.length, count);
}

Future<Directory> _tempDir() async {
  final dir = await Directory.systemTemp.createTemp('v14_bugfix');
  addTearDown(() async {
    if (await dir.exists()) await dir.delete(recursive: true);
  });
  return dir;
}

/// Path of the file currently painted, or null when nothing / a network
/// image is shown.
String? _shownFile(WidgetTester tester) {
  final images = tester.widgetList<Image>(find.byType(Image)).toList();
  if (images.isEmpty) return null;
  final provider = images.single.image;
  return provider is FileImage ? provider.file.path : null;
}

bool _showsNetworkImage(WidgetTester tester) => tester
    .widgetList<Image>(find.byType(Image))
    .any((image) => image.image is NetworkImage);

Future<void> _settleIo(WidgetTester tester) async {
  for (var i = 0; i < 30; i++) {
    await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 20)));
    await tester.pump();
  }
}

class _Host extends StatefulWidget {
  const _Host({super.key, required this.store, required this.child});

  final AppStore store;
  final Widget Function() child;

  @override
  State<_Host> createState() => _HostState();
}

class _HostState extends State<_Host> {
  void rebuild() => setState(() {});

  @override
  Widget build(BuildContext context) => StoreProvider(
        store: widget.store,
        child: MaterialApp(home: Scaffold(body: widget.child())),
      );
}

void main() {
  late Directory dir;
  late _Downloads downloads;
  late MediaCacheManager cache;

  Future<AppStore> storeWithCache(WidgetTester tester) async {
    SharedPreferences.setMockInitialValues({});
    final store = AppStore(mediaCache: cache);
    addTearDown(store.dispose);
    await tester.runAsync(store.load);
    return store;
  }

  group('MediaCacheManager', () {
    setUp(() async {
      dir = await _tempDir();
      downloads = _Downloads();
      cache = MediaCacheManager(
        downloader: downloads.call,
        dirProvider: () async => dir,
      );
    });

    test('videos cached before V1.4 (bare-hash index keys) still resolve',
        () async {
      const video = 'https://srv.example/api/v1/media/vid1?exp=1&sig=a';
      final file = File('${dir.path}/legacy.mp4')..writeAsBytesSync([1, 2]);
      SharedPreferences.setMockInitialValues({});
      final session = SessionStorage(await SharedPreferences.getInstance());
      await session.writeMediaCacheIndex({
        AvatarCacheManager.stableKeyForUrl(video)!: (
          babyId: 'baby1',
          localPath: file.path,
          bytes: 2,
          partition: 'original',
          lastUsedMs: 0,
        ),
      });

      cache.attachSession(session);

      expect(cache.resolveCachedPath('baby1', video), file.path);
      await cache.removeMedia('baby1', video);
      expect(file.existsSync(), isFalse);
    });

    test('a file deleted behind the index stops counting toward eviction',
        () async {
      SharedPreferences.setMockInitialValues({});
      final session = SessionStorage(await SharedPreferences.getInstance());
      cache.attachSession(session);
      final first = await cache.cacheImage('baby1', _thumbA,
          partition: MediaCacheManager.partitionThumb);
      File(first!).deleteSync();

      expect(
          await cache.partitionBytes(
              'baby1', MediaCacheManager.partitionThumb),
          0);
      await Future<void>.delayed(Duration.zero);
      expect(session.readMediaCacheIndex(), isEmpty);
    });

    test('cancelling one caller does not fail an uncancellable caller',
        () async {
      final gate = downloads.hold(_originalA);
      final token = CancelToken();
      final viewing = cache.cacheImage('baby1', _originalA,
          partition: MediaCacheManager.partitionOriginal, cancelToken: token);
      final saving = cache.cacheImage('baby1', _originalA,
          partition: MediaCacheManager.partitionOriginal);

      token.cancel('page changed');
      gate.complete();

      expect(await viewing, isNull);
      expect(await saving, isNotNull);
    });

    test('a download finishing after clearAll does not resurrect the entry',
        () async {
      final gate = downloads.hold(_thumbA);
      final pending = cache.cacheImage('baby1', _thumbA,
          partition: MediaCacheManager.partitionThumb);
      await cache.clearAll();
      gate.complete();

      expect(await pending, isNull);
      expect(
          await cache.partitionBytes(
              'baby1', MediaCacheManager.partitionThumb),
          0);
    });

    test('a download finishing after removeMedia does not resurrect it',
        () async {
      final gate = downloads.hold(_originalA);
      final pending = cache.cacheImage('baby1', _originalA,
          partition: MediaCacheManager.partitionOriginal);
      await cache.removeMedia('baby1', _originalA);
      gate.complete();

      expect(await pending, isNull);
      expect(cache.resolveCachedPath('baby1', _originalA), isNull);
    });

    test('a stale download does not delete a newer cached file', () async {
      final staleGate = downloads.hold(_originalA);
      final stale = cache.cacheImage('baby1', _originalA,
          partition: MediaCacheManager.partitionOriginal);
      await _waitForRequests(downloads, 1);
      await cache.removeMedia('baby1', _originalA);

      final newerPath = await cache.cacheImage('baby1', _originalA,
          partition: MediaCacheManager.partitionOriginal);
      expect(newerPath, isNotNull);

      staleGate.complete();
      expect(await stale, isNull);
      expect(File(newerPath!).existsSync(), isTrue);
      expect(cache.resolveCachedPath('baby1', _originalA), newerPath);
    });

    test('clearing one partition leaves unrelated downloads intact',
        () async {
      final gate = downloads.hold(_originalA);
      final pending = cache.cacheImage('baby1', _originalA,
          partition: MediaCacheManager.partitionOriginal);

      await cache.clearPartition('baby1', MediaCacheManager.partitionThumb);
      gate.complete();

      final path = await pending;
      expect(path, isNotNull);
      expect(File(path!).existsSync(), isTrue);
      expect(
        cache.resolveCachedImage(
            'baby1', _originalA, MediaCacheManager.partitionOriginal),
        path,
      );
    });

    test('clearing a partition still discards its own in-flight download',
        () async {
      final gate = downloads.hold(_thumbA);
      final pending = cache.cacheImage('baby1', _thumbA,
          partition: MediaCacheManager.partitionThumb);

      await cache.clearPartition('baby1', MediaCacheManager.partitionThumb);
      gate.complete();

      expect(await pending, isNull);
      expect(
        cache.resolveCachedImage(
            'baby1', _thumbA, MediaCacheManager.partitionThumb),
        isNull,
      );
      expect(
        await cache.partitionBytes('baby1', MediaCacheManager.partitionThumb),
        0,
      );
    });

    test('a finished stale download keeps a newer in-flight entry', () async {
      final staleGate = downloads.hold(_originalA);
      final stale = cache.cacheImage('baby1', _originalA,
          partition: MediaCacheManager.partitionOriginal);
      await _waitForRequests(downloads, 1);
      await cache.removeMedia('baby1', _originalA);

      final newerGate = downloads.hold(_originalA);
      final newer = cache.cacheImage('baby1', _originalA,
          partition: MediaCacheManager.partitionOriginal);
      await _waitForRequests(downloads, 2);

      staleGate.complete();
      expect(await stale, isNull);

      final joiner = cache.cacheImage('baby1', _originalA,
          partition: MediaCacheManager.partitionOriginal);
      expect(downloads.requested.length, 2);

      newerGate.complete();
      final newerPath = await newer;
      expect(newerPath, isNotNull);
      expect(await joiner, newerPath);
      expect(downloads.requested.length, 2);
    });
  });

  group('ManagedCachedImage', () {
    setUp(() async {
      dir = await _tempDir();
      downloads = _Downloads();
      cache = MediaCacheManager(
        downloader: downloads.call,
        dirProvider: () async => dir,
      );
    });

    testWidgets('keeps the thumbnail on screen while the original loads',
        (tester) async {
      final store = await storeWithCache(tester);
      var url = _thumbA;
      var partition = AppStore.cachePartitionThumb;
      final host = GlobalKey<_HostState>();
      await tester.pumpWidget(_Host(
        key: host,
        store: store,
        child: () => ManagedCachedImage(
            url: url, babyId: 'baby1', partition: partition),
      ));
      await _settleIo(tester);
      final thumbPath = _shownFile(tester);
      expect(thumbPath, contains('thumb'));

      final gate = downloads.hold(_originalA);
      url = _originalA;
      partition = AppStore.cachePartitionOriginal;
      host.currentState!.rebuild();
      await _settleIo(tester);
      expect(_shownFile(tester), thumbPath);

      gate.complete();
      await _settleIo(tester);
      expect(_shownFile(tester), contains('original'));
    });

    testWidgets('a late download for a previous URL is ignored',
        (tester) async {
      final store = await storeWithCache(tester);
      final gate = downloads.hold(_thumbA);
      var url = _thumbA;
      final host = GlobalKey<_HostState>();
      await tester.pumpWidget(_Host(
        key: host,
        store: store,
        child: () => ManagedCachedImage(
            url: url,
            babyId: 'baby1',
            partition: AppStore.cachePartitionThumb),
      ));
      await _settleIo(tester);

      url = _thumbB;
      host.currentState!.rebuild();
      await _settleIo(tester);
      final shownB = _shownFile(tester);
      expect(shownB, isNotNull);

      gate.complete();
      await _settleIo(tester);
      expect(_shownFile(tester), shownB);
    });

    testWidgets('reloads after its cached file is cleared', (tester) async {
      final store = await storeWithCache(tester);
      final host = GlobalKey<_HostState>();
      await tester.pumpWidget(_Host(
        key: host,
        store: store,
        // Non-const so host rebuilds reach the image, as album tiles do.
        // ignore: prefer_const_constructors
        child: () => ManagedCachedImage(
            url: _thumbA,
            babyId: 'baby1',
            partition: AppStore.cachePartitionThumb),
      ));
      await _settleIo(tester);
      expect(_shownFile(tester), isNotNull);

      await tester.runAsync(() =>
          cache.clearPartition('baby1', MediaCacheManager.partitionThumb));
      host.currentState!.rebuild();
      await _settleIo(tester);

      final shown = _shownFile(tester);
      expect(shown, isNotNull);
      expect(File(shown!).existsSync(), isTrue);
      expect(downloads.requested, [_thumbA, _thumbA]);
    });

    testWidgets('a cancelled original neither fails nor streams from network',
        (tester) async {
      final store = await storeWithCache(tester);
      final gate = downloads.hold(_originalA);
      final token = CancelToken();
      var failures = 0;
      await tester.pumpWidget(_Host(
        store: store,
        child: () => ManagedCachedImage(
          url: _originalA,
          babyId: 'baby1',
          partition: AppStore.cachePartitionOriginal,
          cancelToken: token,
          onDownloadFailed: () => failures++,
        ),
      ));
      await _settleIo(tester);

      token.cancel('page changed');
      gate.complete();
      await _settleIo(tester);

      expect(failures, 0);
      expect(_showsNetworkImage(tester), isFalse);
    });
  });
}
