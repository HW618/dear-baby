import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/storage/media_cache.dart';

AlbumItem _album(String id, DateTime takenAt, {String? title}) => AlbumItem(
      id: id,
      babyId: 'b1',
      uploaderId: 'm1',
      uploaderName: '妈妈',
      storageObjectId: 'so-$id',
      mediaType: 'video',
      contentType: 'video/mp4',
      sizeBytes: 1024,
      url: 'https://cdn.example/so-$id.mp4',
      takenAt: takenAt,
      ageLabel: '3个月',
      title: title,
      description: '描述',
      message: '寄语',
      tags: const ['第一次'],
      isFavorite: true,
      version: 2,
      updatedAt: takenAt,
    );

DiaryEntry _diary(String id, DateTime date, {String? content}) => DiaryEntry(
      id: id,
      babyId: 'b1',
      creatorId: 'm1',
      creatorName: '妈妈',
      entryType: DiaryEntryType.milestone,
      catalogCode: 'roll_over',
      entryDate: date,
      title: '第一次翻身',
      content: content,
      photos: const [
        DiaryPhoto(
          storageObjectId: 'so-p1',
          contentType: 'video/mp4',
          url: 'https://cdn.example/so-p1.mp4',
          sizeBytes: 2048,
          mediaType: 'video',
        ),
      ],
      albumRefs: const ['a1'],
      version: 3,
      updatedAt: date,
    );

void main() {
  test('AlbumItem JSON round-trip keeps mediaType and copy fields', () {
    final item = _album('a1', DateTime.utc(2026, 12, 11));
    final back = AlbumItem.fromJson(
      (jsonDecode(jsonEncode(item.toJson())) as Map).cast<String, dynamic>(),
    );
    expect(back.id, 'a1');
    expect(back.mediaType, 'video');
    expect(back.isVideo, isTrue);
    expect(back.title, isNull);
    expect(back.description, '描述');
    expect(back.message, '寄语');
    expect(back.tags, ['第一次']);
    expect(back.isFavorite, isTrue);
    expect(back.version, 2);
    expect(back.takenAt, item.takenAt);
  });

  test('DiaryEntry JSON round-trip keeps entryType and photo mediaType', () {
    final entry = _diary('d1', DateTime.utc(2026, 12, 11));
    final back = DiaryEntry.fromJson(
      (jsonDecode(jsonEncode(entry.toJson())) as Map).cast<String, dynamic>(),
    );
    expect(back.entryType, DiaryEntryType.milestone);
    expect(back.catalogCode, 'roll_over');
    expect(back.photos, hasLength(1));
    expect(back.photos.single.mediaType, 'video');
    expect(back.photos.single.isVideo, isTrue);
    expect(back.albumRefs, ['a1']);
    expect(back.version, 3);
  });

  test('fromJson tolerates missing fields', () {
    final album = AlbumItem.fromJson(const {});
    expect(album.id, '');
    expect(album.mediaType, 'image');
    final diary = DiaryEntry.fromJson(const {});
    expect(diary.entryType, DiaryEntryType.milestone);
    expect(diary.photos, isEmpty);
  });

  test('mergeDiaryEntries upserts, removes tombstones and sorts', () {
    final store = AppStore();
    addTearDown(store.dispose);

    final older = _diary('d1', DateTime.utc(2026, 12, 9));
    final newer = _diary('d2', DateTime.utc(2026, 12, 11));
    store.mergeDiaryEntries([older, newer]);
    expect(store.diaryEntries.map((e) => e.id), ['d2', 'd1']);

    store.mergeDiaryEntries([_diary('d1', DateTime.utc(2026, 12, 9), content: '更新')]);
    expect(store.diaryEntries, hasLength(2));
    expect(store.diaryEntries.last.content, '更新');

    final removed = DiaryEntry(
      id: 'd2',
      babyId: 'b1',
      creatorId: 'm1',
      creatorName: '妈妈',
      entryType: DiaryEntryType.wish,
      entryDate: newer.entryDate,
      title: '',
      isDeleted: true,
    );
    store.mergeDiaryEntries([removed]);
    expect(store.diaryEntries.map((e) => e.id), ['d1']);
    expect(store.hasDiaryCache, isTrue);
  });

  test('mergeAlbumItems upserts, removes tombstones and sorts by takenAt', () {
    final store = AppStore();
    addTearDown(store.dispose);

    final older = _album('a1', DateTime.utc(2026, 11, 1), title: '旧');
    final newer = _album('a2', DateTime.utc(2026, 12, 1), title: '新');
    store.mergeAlbumItems([older, newer]);
    expect(store.albumItems.map((e) => e.id), ['a2', 'a1']);

    store.mergeAlbumItems([_album('a1', DateTime.utc(2026, 11, 1), title: '改名')]);
    expect(store.albumItems, hasLength(2));
    expect(store.albumItems.last.title, '改名');

    final removed = _album('a2', DateTime.utc(2026, 12, 1));
    final tombstone = AlbumItem(
      id: removed.id,
      babyId: removed.babyId,
      uploaderId: removed.uploaderId,
      uploaderName: removed.uploaderName,
      storageObjectId: removed.storageObjectId,
      mediaType: removed.mediaType,
      contentType: removed.contentType,
      sizeBytes: removed.sizeBytes,
      url: removed.url,
      takenAt: removed.takenAt,
      ageLabel: removed.ageLabel,
      isDeleted: true,
    );
    store.mergeAlbumItems([tombstone]);
    expect(store.albumItems.map((e) => e.id), ['a1']);
    expect(store.hasAlbumCache, isTrue);
  });

  test('MediaCacheManager caches, resolves re-signed URLs and clears', () async {
    final tmp = await Directory.systemTemp.createTemp('media_cache_test');
    addTearDown(() async {
      if (await tmp.exists()) await tmp.delete(recursive: true);
    });
    final manager = MediaCacheManager(
      downloader: (url) async => Uint8List.fromList([1, 2, 3, 4]),
      dirProvider: () async => tmp,
    );

    const first = 'https://cdn.example/bucket/obj.mp4?X-Amz-Signature=abc';
    final path = await manager.cacheMedia('baby1', first, contentType: 'video/mp4');
    expect(path, isNotNull);
    expect(await File(path!).exists(), isTrue);
    expect(path.endsWith('.mp4'), isTrue);

    // A refreshed presigned query resolves to the same cached file.
    const resigned = 'https://cdn.example/bucket/obj.mp4?X-Amz-Signature=def';
    expect(manager.resolveCachedPath('baby1', resigned), path);
    expect(manager.resolveCachedPath('other', resigned), isNull);
    expect(await manager.totalBytes('baby1'), 4);
    expect(await manager.totalBytes('other'), 0);

    await manager.removeMedia('baby1', resigned);
    expect(manager.resolveCachedPath('baby1', first), isNull);
    expect(await manager.totalBytes('baby1'), 0);
    expect(await File(path).exists(), isFalse);

    final second =
        await manager.cacheMedia('baby1', 'https://cdn.example/bucket/b.mov');
    expect(second, isNotNull);
    await manager.clearAll();
    expect(await File(second!).exists(), isFalse);
    expect(await manager.totalBytes('baby1'), 0);
  });
}
