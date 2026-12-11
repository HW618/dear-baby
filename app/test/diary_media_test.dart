import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/data/api_mapper.dart';
import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/features/growth/growth_center_page.dart';

void main() {
  test('DiaryPhoto media_type maps from API and falls back to content type', () {
    final entry = ApiMapper.diaryEntryFromApi({
      'id': 'd1',
      'entry_type': 'wish',
      'entry_date': '2026-12-11',
      'title': '测试',
      'photos': [
        {
          'storage_object_id': '1',
          'content_type': 'image/png',
          'url': 'https://example.com/1.png',
        },
        {
          'storage_object_id': '2',
          'content_type': 'video/mp4',
          'url': 'https://example.com/2.mp4',
        },
        {
          'storage_object_id': '3',
          'content_type': 'image/png',
          'url': 'https://example.com/3.png',
          'media_type': 'video',
        },
      ],
    });

    expect(entry.photos[0].mediaType, 'image');
    expect(entry.photos[0].isVideo, isFalse);
    expect(entry.photos[1].mediaType, 'video');
    expect(entry.photos[1].isVideo, isTrue);
    expect(entry.photos[2].mediaType, 'video');
    expect(entry.photos[2].isVideo, isTrue);
  });

  test('MediaAttachment media_type round-trips and detects video', () {
    const video = MediaAttachment(
      storageObjectId: 'obj-1',
      contentType: 'video/mp4',
      mediaType: 'video',
    );
    expect(video.isVideo, isTrue);

    const legacy = MediaAttachment(
      storageObjectId: 'obj-2',
      contentType: 'video/quicktime',
    );
    expect(legacy.isVideo, isTrue);
    expect(legacy.toJson().containsKey('media_type'), isFalse);

    const image = MediaAttachment(
      storageObjectId: 'obj-3',
      contentType: 'image/png',
      mediaType: 'image',
    );
    expect(image.isVideo, isFalse);
    expect(image.toJson()['media_type'], 'image');

    final restored = MediaAttachment.fromJson(video.toJson());
    expect(restored.mediaType, 'video');
    expect(restored.contentType, 'video/mp4');
    expect(restored.isVideo, isTrue);
  });

  testWidgets('diary editor exposes camera, video, album entries and counters',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    addTearDown(store.dispose);
    await store.load();
    await store.loginAs(memberName: '妈妈', role: '管理员');

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: const Scaffold(
            body: SingleChildScrollView(
              child: DiaryEditorSheet(milestones: []),
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('拍照'), findsOneWidget);
    expect(find.text('拍视频'), findsOneWidget);
    expect(find.text('从相册上传'), findsOneWidget);
    expect(find.text('图片 0/3 · 视频 0/1'), findsOneWidget);
  });

  testWidgets('diary editor counts existing images and video', (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    addTearDown(store.dispose);
    await store.load();
    await store.loginAs(memberName: '妈妈', role: '管理员');

    final existing = DiaryEntry(
      id: 'd1',
      babyId: 'b1',
      creatorId: 'm1',
      creatorName: '妈妈',
      entryType: DiaryEntryType.wish,
      entryDate: DateTime(2026, 12, 11),
      title: '三图一视频',
      photos: const [
        DiaryPhoto(
          storageObjectId: '1',
          contentType: 'image/png',
          url: 'https://example.com/1.png',
        ),
        DiaryPhoto(
          storageObjectId: '2',
          contentType: 'video/mp4',
          url: 'https://example.com/2.mp4',
          mediaType: 'video',
        ),
      ],
    );

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: Scaffold(
            body: SingleChildScrollView(
              child: DiaryEditorSheet(milestones: const [], existing: existing),
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('图片 1/3 · 视频 1/1'), findsOneWidget);
    expect(find.text('视频'), findsOneWidget);
  });
}
