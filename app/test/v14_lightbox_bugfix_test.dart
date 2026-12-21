import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/storage/media_cache.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/features/growth/album_view.dart';

final _png = base64Decode(
    'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==');

AlbumItem _photo(int i) => AlbumItem(
      id: 'p$i',
      babyId: 'b1',
      uploaderId: 'm1',
      uploaderName: '妈妈',
      storageObjectId: 'so$i',
      mediaType: 'image',
      contentType: 'image/png',
      sizeBytes: 64,
      url: 'https://srv.example/api/v1/media/so$i?exp=1&sig=a',
      takenAt: DateTime.utc(2026, 12, 10 + i),
      ageLabel: '3个月',
      title: '照片$i',
    );

Future<void> _settleIo(WidgetTester tester) async {
  for (var i = 0; i < 30; i++) {
    await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 20)));
    await tester.pump();
  }
}

Future<void> _openLightbox(WidgetTester tester) async {
  tester.view.physicalSize = const Size(1080, 2400);
  tester.view.devicePixelRatio = 3;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);

  final dir = Directory.systemTemp.createTempSync('v14_lightbox');
  addTearDown(() => dir.deleteSync(recursive: true));
  SharedPreferences.setMockInitialValues({});
  final store = AppStore(
    mediaCache: MediaCacheManager(
      downloader: (_) async => _png,
      dirProvider: () async => dir,
    ),
  );
  addTearDown(store.dispose);
  await tester.runAsync(store.load);
  store.mergeAlbumItems([_photo(1), _photo(2), _photo(3)]);

  await tester.pumpWidget(
    StoreProvider(
      store: store,
      child: MaterialApp(
        theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
        home: const Scaffold(body: AlbumSegment(canEdit: true)),
      ),
    ),
  );
  await _settleIo(tester);
  await tester.tap(find.text('照片3'));
  await _settleIo(tester);
  expect(find.text('1 / 3'), findsOneWidget);
}

Finder get _photoInLightbox => find.descendant(
      of: find.byType(InteractiveViewer),
      matching: find.byType(Image),
    );

void main() {
  testWidgets('a zoomed photo stays put when panned and then swiped',
      (tester) async {
    await _openLightbox(tester);

    final photo = tester.getCenter(_photoInLightbox.first);
    await tester.tapAt(photo);
    await tester.pump(const Duration(milliseconds: 50));
    await tester.tapAt(photo);
    await tester.pumpAndSettle();

    await tester.dragFrom(photo, const Offset(40, 0));
    await tester.pumpAndSettle();
    await tester.drag(find.byType(PageView), const Offset(-500, 0));
    await tester.pumpAndSettle();

    expect(find.text('1 / 3'), findsOneWidget);
  });

  testWidgets('tapping the black area around a photo toggles immersive mode',
      (tester) async {
    await _openLightbox(tester);
    final pageView = tester.getRect(find.byType(PageView));

    await tester.tapAt(pageView.topLeft + const Offset(20, 20));
    await tester.pumpAndSettle();
    expect(find.text('1 / 3'), findsNothing);
    expect(find.byIcon(Icons.chevron_left_rounded), findsNothing);

    await tester.tapAt(pageView.topLeft + const Offset(20, 20));
    await tester.pumpAndSettle();
    expect(find.text('1 / 3'), findsOneWidget);
  });
}
