import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/features/growth/album_view.dart';

void main() {
  testWidgets('album video detail offers cache-to-device control',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    addTearDown(store.dispose);
    await store.load();

    store.mergeAlbumItems([
      AlbumItem(
        id: 'a1',
        babyId: 'b1',
        uploaderId: 'm1',
        uploaderName: '妈妈',
        storageObjectId: 'so1',
        mediaType: 'video',
        contentType: 'video/mp4',
        sizeBytes: 2048,
        url: 'https://cdn.example/so1.mp4',
        takenAt: DateTime.utc(2026, 12, 11),
        ageLabel: '3个月',
        title: '翻身视频',
      ),
    ]);

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: const Scaffold(
            body: AlbumSegment(canEdit: true),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('翻身视频'), findsOneWidget);
    await tester.tap(find.text('翻身视频'));
    await tester.pumpAndSettle();

    expect(find.text('在线播放'), findsOneWidget);
    expect(find.text('缓存到本机'), findsOneWidget);
  });
}
