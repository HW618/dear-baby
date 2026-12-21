import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:dear_baby/core/data/api_mapper.dart';
import 'package:dear_baby/core/data/api_repository.dart';
import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/network/server_info.dart';
import 'package:dear_baby/core/storage/media_cache.dart';
import 'package:dear_baby/core/upload/tus_client.dart';

void main() {
  group('V1.4 thumbnail fields on media models', () {
    test('MediaAttachment parses thumb_url/status and prefers preview', () {
      final parsed = MediaAttachment.fromJson({
        'storage_object_id': 'obj-1',
        'url': '/api/v1/media/obj-1?exp=1&sig=a',
        'thumb_url': '/api/v1/media/obj-1?exp=1&sig=b&variant=thumb',
        'thumb_status': 'ready',
        'content_type': 'image/jpeg',
        'media_type': 'image',
      });
      expect(parsed.thumbUrl, contains('variant=thumb'));
      expect(parsed.thumbStatus, 'ready');
      expect(parsed.hasThumb, isTrue);
      expect(parsed.previewUrl, parsed.thumbUrl);

      final pending = MediaAttachment.fromJson({
        'storage_object_id': 'obj-2',
        'url': '/api/v1/media/obj-2?exp=1&sig=a',
        'thumb_status': 'pending',
      });
      expect(pending.hasThumb, isFalse);
      expect(pending.previewUrl, pending.url);

      final json = parsed.toJson();
      expect(json['thumb_url'], parsed.thumbUrl);
      expect(json['thumb_status'], 'ready');
      final roundTrip = MediaAttachment.fromJson(json);
      expect(roundTrip.thumbUrl, parsed.thumbUrl);
      expect(roundTrip.thumbStatus, 'ready');
    });

    test('DiaryPhoto round-trips thumbnail and copyWith can clear it', () {
      const photo = DiaryPhoto(
        storageObjectId: 'd1',
        contentType: 'video/mp4',
        url: '/api/v1/media/d1?exp=1&sig=a',
        thumbUrl: '/api/v1/media/d1?exp=1&sig=b&variant=thumb',
        thumbStatus: 'ready',
        mediaType: 'video',
      );
      expect(photo.hasThumb, isTrue);
      expect(photo.previewUrl, photo.thumbUrl);
      expect(photo.isVideo, isTrue);

      final back = DiaryPhoto.fromJson(
        (jsonDecode(jsonEncode(photo.toJson())) as Map).cast<String, dynamic>(),
      );
      expect(back.thumbUrl, photo.thumbUrl);
      expect(back.thumbStatus, 'ready');

      final cleared = photo.copyWith(clearThumbUrl: true, thumbStatus: 'none');
      expect(cleared.thumbUrl, isNull);
      expect(cleared.hasThumb, isFalse);
      expect(cleared.previewUrl, cleared.url);
    });

    test('HealthDocFile preview prefers thumbnail, PDF keeps document url', () {
      const image = HealthDocFile(
        storageObjectId: 'h1',
        contentType: 'image/jpeg',
        sizeBytes: 1234,
        url: '/api/v1/media/h1?exp=1&sig=a',
        thumbUrl: '/api/v1/media/h1?exp=1&sig=b&variant=thumb',
        thumbStatus: 'ready',
        mediaKind: 'image',
        sortOrder: 0,
      );
      expect(image.previewUrl, image.thumbUrl);
      expect(image.hasThumb, isTrue);
      expect(image.isPdf, isFalse);

      const pdf = HealthDocFile(
        storageObjectId: 'h2',
        contentType: 'application/pdf',
        sizeBytes: 1234,
        url: '/api/v1/media/h2?exp=1&sig=a',
        thumbStatus: 'unavailable',
        mediaKind: 'pdf',
        sortOrder: 0,
      );
      expect(pdf.hasThumb, isFalse);
      expect(pdf.previewUrl, pdf.url);
      expect(pdf.isPdf, isTrue);
    });

    test('AlbumItem preview and clearThumbUrl semantics', () {
      final item = AlbumItem(
        id: 'a1',
        babyId: 'b1',
        uploaderId: 'm1',
        uploaderName: '妈妈',
        storageObjectId: 'so-1',
        mediaType: 'image',
        contentType: 'image/jpeg',
        sizeBytes: 2048,
        url: '/api/v1/media/so-1?exp=1&sig=a',
        thumbUrl: '/api/v1/media/so-1?exp=1&sig=b&variant=thumb',
        thumbStatus: 'ready',
        takenAt: DateTime.utc(2026, 12, 11),
        ageLabel: '3个月',
        updatedAt: DateTime.utc(2026, 12, 11),
      );
      expect(item.previewUrl, item.thumbUrl);
      final cleared = item.copyWith(clearThumbUrl: true, thumbStatus: 'none');
      expect(cleared.thumbUrl, isNull);
      expect(cleared.previewUrl, cleared.url);
    });
  });

  group('V1.4 API parsing', () {
    test('ApiMapper parses diary and health thumbnails', () {
      final entry = ApiMapper.diaryEntryFromApi({
        'id': 'd1',
        'entry_type': 'milestone',
        'entry_date': '2026-12-11',
        'title': '第一次',
        'photos': [
          {
            'storage_object_id': 'p1',
            'content_type': 'video/mp4',
            'url': '/api/v1/media/p1?exp=1&sig=a',
            'thumb_url': '/api/v1/media/p1?exp=1&sig=b&variant=thumb',
            'thumb_status': 'ready',
            'media_type': 'video',
          },
        ],
      });
      expect(entry.photos.single.hasThumb, isTrue);
      expect(entry.photos.single.thumbStatus, 'ready');
      expect(entry.photos.single.isVideo, isTrue);

      final doc = ApiMapper.healthDocumentFromApi({
        'id': 'hd1',
        'baby_id': 'b1',
        'creator_id': 'm1',
        'doc_type': 'lab_report',
        'title': '化验单',
        'document_date': '2026-12-11',
        'files': [
          {
            'storage_object_id': 'hf1',
            'content_type': 'image/jpeg',
            'size_bytes': 99,
            'url': '/api/v1/media/hf1?exp=1&sig=a',
            'thumb_url': '/api/v1/media/hf1?exp=1&sig=b&variant=thumb',
            'thumb_status': 'ready',
            'media_kind': 'image',
            'sort_order': 0,
          },
        ],
      });
      expect(doc.files.single.hasThumb, isTrue);
      expect(doc.files.single.previewUrl, doc.files.single.thumbUrl);
    });

    test('BatchMediaUrl and UploadCompleteResult parse thumbnail pair', () {
      final batch = BatchMediaUrl.fromJson({
        'storage_object_id': 'so-1',
        'url': '/api/v1/media/so-1?exp=1&sig=a',
        'thumb_url': '/api/v1/media/so-1?exp=1&sig=b&variant=thumb',
        'thumb_status': 'ready',
        'expires_in_seconds': 300,
      });
      expect(batch.url, contains('sig=a'));
      expect(batch.thumbUrl, contains('variant=thumb'));
      expect(batch.thumbStatus, 'ready');

      final complete = UploadCompleteResult.fromJson({
        'storage_object_id': 'so-2',
        'content_type': 'video/mp4',
        'size_bytes': 42,
        'sha256': 'a' * 64,
        'thumb_status': 'unavailable',
      });
      expect(complete.thumbUrl, isNull);
      expect(complete.thumbStatus, 'unavailable');

      final legacy = UploadCompleteResult.fromJson({
        'storage_object_id': 'so-3',
        'content_type': 'image/jpeg',
        'size_bytes': 42,
        'sha256': 'b' * 64,
      });
      expect(legacy.thumbStatus, 'none');
    });

    test('ServerCapabilities reads V1.4 flags and defaults off for old servers',
        () {
      final current = ServerCapabilities.fromJson(const {
        'tus_upload': true,
        'video_album': true,
        'offline_geo': false,
        'lan_discovery': true,
        'media_thumbnails': true,
        'video_poster': false,
      });
      expect(current.mediaThumbnails, isTrue);
      expect(current.videoPoster, isFalse);

      final legacy = ServerCapabilities.fromJson(const {
        'tus_upload': true,
      });
      expect(legacy.mediaThumbnails, isFalse);
      expect(legacy.videoPoster, isFalse);
    });

    test('cellular video reminder defaults on and survives round-trip', () {
      final settings = AppSettings();
      expect(settings.cellularVideoReminder, isTrue);
      expect(AppSettings.fromJson(const {}).cellularVideoReminder, isTrue);

      final off = settings.copyWith(cellularVideoReminder: false);
      expect(off.cellularVideoReminder, isFalse);
      final restored = AppSettings.fromJson(
        (jsonDecode(jsonEncode(off.toJson())) as Map).cast<String, dynamic>(),
      );
      expect(restored.cellularVideoReminder, isFalse);
    });
  });

  group('V1.4 partitioned media cache', () {
    test('thumb and original partitions stay separate for one object',
        () async {
      final tmp = await Directory.systemTemp.createTemp('v14_cache_test');
      addTearDown(() async {
        if (await tmp.exists()) await tmp.delete(recursive: true);
      });
      final manager = MediaCacheManager(
        downloader: (url) async => Uint8List.fromList(const [1, 2, 3, 4, 5]),
        dirProvider: () async => tmp,
      );

      const original = 'https://srv.example/api/v1/media/obj1?exp=1&sig=a';
      const thumb =
          'https://srv.example/api/v1/media/obj1?exp=1&sig=b&variant=thumb';
      final thumbPath = await manager.cacheImage(
        'baby1',
        thumb,
        partition: MediaCacheManager.partitionThumb,
      );
      final originalPath = await manager.cacheImage(
        'baby1',
        original,
        partition: MediaCacheManager.partitionOriginal,
      );
      expect(thumbPath, isNotNull);
      expect(originalPath, isNotNull);
      expect(thumbPath, isNot(originalPath));
      expect(
          await manager.partitionBytes(
              'baby1', MediaCacheManager.partitionThumb),
          5);
      expect(
        await manager.partitionBytes(
            'baby1', MediaCacheManager.partitionOriginal),
        5,
      );

      // Partition stats self-heal against actual file lengths (index drift).
      await File(originalPath!).writeAsBytes(
        Uint8List.fromList([9, 9, 9]),
        mode: FileMode.append,
      );
      expect(
        await manager.partitionBytes(
            'baby1', MediaCacheManager.partitionOriginal),
        8,
      );

      await manager.clearPartition('baby1', MediaCacheManager.partitionThumb);
      expect(
        await manager.partitionBytes('baby1', MediaCacheManager.partitionThumb),
        0,
      );
      expect(
        await manager.partitionBytes(
            'baby1', MediaCacheManager.partitionOriginal),
        8,
      );
      expect(
          manager.resolveCachedImage(
              'baby1', thumb, MediaCacheManager.partitionThumb),
          isNull);
      expect(
        manager.resolveCachedImage(
            'baby1', original, MediaCacheManager.partitionOriginal),
        originalPath,
      );
    });

    test('a cancelled original download is discarded, not indexed', () async {
      final tmp = await Directory.systemTemp.createTemp('v14_cache_cancel');
      addTearDown(() async {
        if (await tmp.exists()) await tmp.delete(recursive: true);
      });
      final manager = MediaCacheManager(
        downloader: (url) async => Uint8List.fromList(const [1, 2, 3]),
        dirProvider: () async => tmp,
      );
      final token = CancelToken()..cancel('swiped away');
      final path = await manager.cacheImage(
        'baby1',
        'https://srv.example/api/v1/media/obj2?exp=1&sig=a',
        partition: MediaCacheManager.partitionOriginal,
        cancelToken: token,
      );
      expect(path, isNull);
      expect(
        await manager.partitionBytes(
            'baby1', MediaCacheManager.partitionOriginal),
        0,
      );
    });

    test('partition caps match the V1.4 limits', () {
      expect(MediaCacheManager.thumbCapBytes, 200 * 1024 * 1024);
      expect(MediaCacheManager.originalCapBytes, 500 * 1024 * 1024);
    });
  });
}
