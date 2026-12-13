import 'dart:io';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/upload/tus_client.dart';
import 'package:dear_baby/core/upload/upload_queue.dart';
import 'package:dear_baby/core/upload/upload_task.dart';

class _FakeTusApi implements TusUploadApi {
  _FakeTusApi({this.deduplicate = false});

  final bool deduplicate;
  final List<int> uploaded = <int>[];
  int chunkCalls = 0;
  int completedCalls = 0;
  int createdAlbumItems = 0;
  bool offline = false;
  String? dedupStorageObjectId;

  @override
  Future<UploadSession> createUploadSession({
    String? babyId,
    required String purpose,
    required String filename,
    required String contentType,
    required int sizeBytes,
    String? sha256,
  }) async {
    if (deduplicate) {
      return UploadSession(
        uploadId: '',
        uploadUrl: '',
        uploadToken: '',
        offsetBytes: 0,
        sizeBytes: 0,
        chunkSizeBytes: 0,
        expiresAt: null,
        alreadyExists: true,
        existingAlbumItem: AlbumItem(
          id: 'existing-album',
          babyId: 'baby-1',
          uploaderId: 'member-1',
          uploaderName: '妈妈',
          storageObjectId: 'object-existing',
          mediaType: 'image',
          contentType: 'image/jpeg',
          sizeBytes: 8,
          url: '/api/v1/media/object-existing?exp=1&sig=x',
          takenAt: _fixedTakenAt,
          ageLabel: '6 个月',
        ),
      );
    }
    return const UploadSession(
      uploadId: 'upload-1',
      uploadUrl: '/api/v1/uploads/upload-1',
      uploadToken: 'token-abcdefghijklmnop',
      offsetBytes: 0,
      sizeBytes: 8,
      chunkSizeBytes: 4,
      expiresAt: null,
    );
  }

  @override
  Future<UploadSessionStatus> uploadHead({
    required String uploadUrl,
    required String uploadToken,
  }) async {
    if (offline) throw _networkError();
    return UploadSessionStatus(
      offsetBytes: uploaded.length,
      sizeBytes: 8,
      status: uploaded.length >= 8 ? 'completed' : 'uploading',
    );
  }

  @override
  Future<int> uploadChunk({
    required String uploadUrl,
    required String uploadToken,
    required int offsetBytes,
    required Uint8List chunk,
  }) async {
    if (offline) throw _networkError();
    chunkCalls++;
    if (offsetBytes != uploaded.length) {
      throw ApiException(
        statusCode: 409,
        code: 'UPLOAD_OFFSET_MISMATCH',
        message: 'offset mismatch',
        details: {
          'expected_offset': uploaded.length,
          'received_offset': offsetBytes,
        },
      );
    }
    uploaded.addAll(chunk);
    return uploaded.length;
  }

  @override
  Future<UploadCompleteResult> uploadComplete({
    required String uploadUrl,
    required String uploadToken,
    String? sha256,
  }) async {
    if (offline) throw _networkError();
    completedCalls++;
    return UploadCompleteResult(
      storageObjectId: 'object-1',
      contentType: 'image/jpeg',
      sizeBytes: uploaded.length,
      sha256: sha256 ?? '',
      url: '/api/v1/media/object-1?exp=1&sig=x',
    );
  }

  @override
  Future<void> uploadCancel({
    required String uploadUrl,
    required String uploadToken,
  }) async {
    uploaded.clear();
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
    createdAlbumItems++;
    return AlbumItem(
      id: id,
      babyId: babyId,
      uploaderId: 'member-1',
      uploaderName: '妈妈',
      storageObjectId: storageObjectId,
      mediaType: mediaType,
      contentType: 'image/jpeg',
      sizeBytes: 8,
      url: '/api/v1/media/$storageObjectId?exp=1&sig=x',
      takenAt: takenAt,
      ageLabel: '6 个月',
      title: title,
      description: description,
      message: message,
      tags: tags,
    );
  }

  ApiException _networkError() => ApiException(
        statusCode: 0,
        code: 'NETWORK_ERROR',
        message: 'offline',
      );
}

final DateTime _fixedTakenAt = DateTime.utc(2026, 12, 1, 8);

void main() {
  late Directory tempDir;
  late File sample;

  setUp(() async {
    SharedPreferences.setMockInitialValues({});
    tempDir = await Directory.systemTemp.createTemp('dear_baby_upload_test');
    sample = File('${tempDir.path}/photo.jpg')
      ..writeAsBytesSync(<int>[1, 2, 3, 4, 5, 6, 7, 8]);
  });

  tearDown(() async {
    if (await tempDir.exists()) {
      await tempDir.delete(recursive: true);
    }
  });

  Future<UploadQueue> buildQueue(_FakeTusApi api) async {
    final prefs = await SharedPreferences.getInstance();
    final queue = UploadQueue(
      api: api,
      store: UploadTaskStore(prefs, serverId: 'srv_test'),
      serverId: 'srv_test',
    );
    await queue.init();
    return queue;
  }

  AlbumUploadMeta albumMeta() => AlbumUploadMeta(
        babyId: 'baby-1',
        mediaType: 'image',
        takenAt: _fixedTakenAt,
        metadataSource: 'exif',
        locationSource: 'none',
      );

  Future<void> waitUntil(bool Function() condition) async {
    for (var i = 0; i < 100; i++) {
      if (condition()) return;
      await Future<void>.delayed(const Duration(milliseconds: 10));
    }
    fail('condition not reached');
  }

  test('does not persist the TUS upload token in SharedPreferences', () async {
    final prefs = await SharedPreferences.getInstance();
    final store = UploadTaskStore(prefs, serverId: 'srv_test');
    await store.save([
      UploadTask(
        id: 'task-secret',
        serverId: 'srv_test',
        purpose: 'baby_album',
        filename: 'photo.jpg',
        contentType: 'image/jpeg',
        sizeBytes: 8,
        sha256: 'a' * 64,
        localPath: sample.path,
        createdAt: DateTime.utc(2026, 12, 1),
        uploadId: 'upload-1',
        uploadUrl: '/api/v1/uploads/upload-1',
        uploadToken: 'super-secret-token',
      ),
    ]);
    final raw = prefs.getString('dear_baby_upload_tasks_v1_srv_test') ?? '';
    expect(raw, isNotEmpty);
    expect(raw.contains('super-secret-token'), isFalse);
    expect(raw.contains('upload_token'), isFalse);
  });

  test('resumes from persisted offset and completes album creation', () async {
    final api = _FakeTusApi();
    final queue = await buildQueue(api);

    final task = await queue.enqueueAlbumFile(
      babyId: 'baby-1',
      localPath: sample.path,
      filename: 'photo.jpg',
      contentType: 'image/jpeg',
      sizeBytes: 8,
      album: albumMeta(),
      sha256: 'a' * 64,
    );
    await waitUntil(
        () => queue.byId(task.id)!.state == UploadTaskState.completed);

    expect(api.uploaded, <int>[1, 2, 3, 4, 5, 6, 7, 8]);
    expect(api.chunkCalls, 2);
    expect(api.completedCalls, 1);
    expect(api.createdAlbumItems, 1);
    final done = queue.byId(task.id)!;
    expect(done.progress, 1);
    expect(done.albumItemId, isNotEmpty);
    expect(done.storageObjectId, 'object-1');
  });

  test('tenant hash dedup completes without transferring chunks', () async {
    final api = _FakeTusApi(deduplicate: true);
    final queue = await buildQueue(api);

    final task = await queue.enqueueAlbumFile(
      babyId: 'baby-1',
      localPath: sample.path,
      filename: 'photo.jpg',
      contentType: 'image/jpeg',
      sizeBytes: 8,
      album: albumMeta(),
      sha256: 'b' * 64,
    );
    await waitUntil(
        () => queue.byId(task.id)!.state == UploadTaskState.completed);

    expect(api.chunkCalls, 0);
    expect(api.createdAlbumItems, 0);
    expect(queue.byId(task.id)!.albumItemId, 'existing-album');
  });

  test('network failure parks task and resumes after connectivity returns',
      () async {
    final api = _FakeTusApi()..offline = true;
    final queue = await buildQueue(api);

    final task = await queue.enqueueAlbumFile(
      babyId: 'baby-1',
      localPath: sample.path,
      filename: 'photo.jpg',
      contentType: 'image/jpeg',
      sizeBytes: 8,
      album: albumMeta(),
      sha256: 'c' * 64,
    );
    await waitUntil(
        () => queue.byId(task.id)!.state == UploadTaskState.waitingNetwork);

    api.offline = false;
    await queue.resumeWaiting();
    await waitUntil(
        () => queue.byId(task.id)!.state == UploadTaskState.completed);
    expect(api.uploaded.length, 8);
  });

  test('missing local file fails with an explicit reason', () async {
    final api = _FakeTusApi();
    final queue = await buildQueue(api);

    final task = await queue.enqueueAlbumFile(
      babyId: 'baby-1',
      localPath: '${tempDir.path}/gone.jpg',
      filename: 'gone.jpg',
      contentType: 'image/jpeg',
      sizeBytes: 8,
      album: albumMeta(),
      sha256: 'd' * 64,
    );
    await waitUntil(() => queue.byId(task.id)!.state == UploadTaskState.failed);
    expect(queue.byId(task.id)!.errorCode, 'FILE_MISSING');
  });

  test('album task without a baby id fails instead of retrying a bad URL',
      () async {
    final api = _FakeTusApi();
    final queue = await buildQueue(api);

    final task = await queue.enqueueAlbumFile(
      babyId: '',
      localPath: sample.path,
      filename: 'photo.jpg',
      contentType: 'image/jpeg',
      sizeBytes: 8,
      album: AlbumUploadMeta(
        babyId: '',
        mediaType: 'image',
        takenAt: _fixedTakenAt,
        metadataSource: 'file',
        locationSource: 'none',
      ),
      sha256: 'f' * 64,
    );
    await waitUntil(() => queue.byId(task.id)!.state == UploadTaskState.failed);
    expect(queue.byId(task.id)!.errorCode, 'MISSING_BABY');
    expect(api.chunkCalls, 0);
  });

  test('back-to-back enqueues persist every task without interleaving saves',
      () async {
    final api = _FakeTusApi();
    final queue = await buildQueue(api);
    final second = File('${tempDir.path}/photo2.jpg')
      ..writeAsBytesSync(<int>[8, 7, 6, 5, 4, 3, 2, 1]);

    final tasks = await Future.wait(<Future<UploadTask>>[
      queue.enqueueAlbumFile(
        babyId: 'baby-1',
        localPath: sample.path,
        filename: 'photo.jpg',
        contentType: 'image/jpeg',
        sizeBytes: 8,
        album: albumMeta(),
        sha256: 'g' * 64,
      ),
      queue.enqueueAlbumFile(
        babyId: 'baby-1',
        localPath: second.path,
        filename: 'photo2.jpg',
        contentType: 'image/jpeg',
        sizeBytes: 8,
        album: albumMeta(),
        sha256: 'h' * 64,
      ),
    ]);

    await waitUntil(() => tasks.every(
        (task) => queue.byId(task.id)!.state == UploadTaskState.completed));
    expect(queue.tasks.length, 2);
  });

  test('paused task does not transfer until resumed', () async {
    final api = _FakeTusApi();
    final queue = await buildQueue(api);

    final task = await queue.enqueueAlbumFile(
      babyId: 'baby-1',
      localPath: sample.path,
      filename: 'photo.jpg',
      contentType: 'image/jpeg',
      sizeBytes: 8,
      album: albumMeta(),
      sha256: 'e' * 64,
    );
    await queue.pause(task.id);
    await Future<void>.delayed(const Duration(milliseconds: 60));
    expect(queue.byId(task.id)!.state, UploadTaskState.paused);

    await queue.resume(task.id);
    await waitUntil(
        () => queue.byId(task.id)!.state == UploadTaskState.completed);
  });

  test('persisted task is demoted from uploading to waiting network on init',
      () async {
    final api = _FakeTusApi();
    await buildQueue(api);
    final task = UploadTask(
      id: 't1',
      serverId: 'srv_test',
      purpose: 'baby_album',
      filename: 'photo.jpg',
      contentType: 'image/jpeg',
      sizeBytes: 8,
      sha256: 'f' * 64,
      localPath: sample.path,
      album: albumMeta(),
      createdAt: DateTime.now(),
      state: UploadTaskState.uploading,
    );
    final prefs = await SharedPreferences.getInstance();
    await UploadTaskStore(prefs, serverId: 'srv_test').save(<UploadTask>[task]);

    final reloaded = await buildQueue(api);
    expect(reloaded.byId('t1')!.state, UploadTaskState.waitingNetwork);
  });
}
