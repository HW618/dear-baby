import 'dart:io';
import 'dart:typed_data';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/storage/media_cache.dart';
import 'package:dear_baby/core/storage/session_storage.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/features/care/feeding_sheet.dart';
import 'package:dear_baby/features/family/family_page.dart';
import 'package:dear_baby/features/home/home_page.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  group('AvatarCacheManager', () {
    test('ignores presigned query params and reuses cached file across refreshes',
        () async {
      SharedPreferences.setMockInitialValues({});
      final prefs = await SharedPreferences.getInstance();
      final session = SessionStorage(prefs);
      final tempRoot = await Directory.systemTemp.createTemp('avatar_cache_test_');
      addTearDown(() async {
        if (await tempRoot.exists()) {
          await tempRoot.delete(recursive: true);
        }
      });

      var downloads = 0;
      final cache = AvatarCacheManager(
        session: session,
        dirProvider: () async => tempRoot,
        downloader: (url) async {
          downloads++;
          return Uint8List.fromList([1, 2, 3, downloads]);
        },
      );
      cache.attachSession(session);

      const url1 =
          'https://s3.example.com/dear-baby/families/f1/babies/b1/avatar-111.png?X-Amz-Signature=sigA&X-Amz-Expires=900';
      const url1Refreshed =
          'https://s3.example.com/dear-baby/families/f1/babies/b1/avatar-111.png?X-Amz-Signature=sigB&X-Amz-Expires=900';
      const url2NewObject =
          'https://s3.example.com/dear-baby/families/f1/babies/b1/avatar-222.png?X-Amz-Signature=sigC&X-Amz-Expires=900';

      final path1 = await cache.syncAvatar('b1', url1);
      expect(path1, isNotNull);
      expect(File(path1!).existsSync(), isTrue);
      expect(downloads, 1);

      // Refreshing presigned query signature must NOT trigger another download.
      final path1Again = await cache.syncAvatar('b1', url1Refreshed);
      expect(path1Again, path1);
      expect(downloads, 1);
      expect(cache.resolveCachedPath('b1', url1Refreshed), path1);

      // New object key downloads once and removes stale file.
      final path2 = await cache.syncAvatar('b1', url2NewObject);
      expect(path2, isNotNull);
      expect(path2, isNot(path1));
      expect(downloads, 2);
      expect(File(path1).existsSync(), isFalse);
      expect(File(path2!).existsSync(), isTrue);

      await cache.clearAll();
      expect(File(path2).existsSync(), isFalse);
    });
  });

  group('HomePage UX refinements', () {
    testWidgets(
        'calendar has centered 今天 button and history date hides quick strip & composer until 添加记录 is tapped without opening keyboard',
        (tester) async {
      tester.view.physicalSize = const Size(1080, 2400);
      tester.view.devicePixelRatio = 3;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      SharedPreferences.setMockInitialValues({});
      final store = AppStore();
      await store.load();
      await store.loginAs(memberName: '妈妈', role: '管理员');

      await tester.pumpWidget(
        StoreProvider(
          store: store,
          child: MaterialApp(
            theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
            home: const HomePage(),
          ),
        ),
      );
      await tester.pumpAndSettle();

      // Today shows composer & quick strip.
      expect(find.text('说点什么…'), findsOneWidget);
      expect(find.text('回到今天'), findsNothing);

      // Open custom calendar sheet.
      await tester.tap(find.byIcon(Icons.calendar_today_rounded));
      await tester.pumpAndSettle();

      final cancelFinder = find.widgetWithText(TextButton, '取消');
      final todayFinder = find.widgetWithText(FilledButton, '今天');
      final confirmFinder = find.widgetWithText(FilledButton, '查看');
      expect(cancelFinder, findsOneWidget);
      expect(todayFinder, findsOneWidget);
      expect(confirmFinder, findsOneWidget);

      // Verify order left-to-right: 取消 -> 今天 (centered) -> 查看.
      final cancelX = tester.getCenter(cancelFinder).dx;
      final todayX = tester.getCenter(todayFinder).dx;
      final confirmX = tester.getCenter(confirmFinder).dx;
      expect(cancelX < todayX && todayX < confirmX, isTrue);

      // Select yesterday in grid, then tap 今天 -> stays open & jumps back to today.
      final yesterday = dateOnly(DateTime.now()).subtract(const Duration(days: 1));
      await tester.tap(find.text('${yesterday.day}').first);
      await tester.pump();
      await tester.tap(todayFinder);
      await tester.pump();
      expect(find.text('选择日期'), findsOneWidget);

      // Pick yesterday and confirm via 查看.
      await tester.tap(find.text('${yesterday.day}').first);
      await tester.pump();
      await tester.tap(confirmFinder);
      await tester.pumpAndSettle();

      // On history date: composer & quick strip are hidden; 回到今天 + 添加记录 appear.
      expect(find.text('回到今天'), findsOneWidget);
      expect(find.text('添加记录'), findsOneWidget);
      expect(find.text('说点什么…'), findsNothing);

      // Tap 添加记录 -> expands quick strip + composer without auto-focusing input.
      await tester.tap(find.text('添加记录'));
      await tester.pumpAndSettle();
      expect(find.text('收起记录'), findsOneWidget);
      expect(find.text('说点什么…'), findsOneWidget);
      expect(FocusManager.instance.primaryFocus?.context?.widget is EditableText,
          isFalse);

      // Tap 回到今天 -> restores today's view.
      await tester.tap(find.text('回到今天'));
      await tester.pumpAndSettle();
      expect(store.selectedDateIsToday, isTrue);
      expect(find.text('添加记录'), findsNothing);

      await tester.pumpWidget(const SizedBox.shrink());
      store.dispose();
    });

    testWidgets('viewer role hides 添加记录 on history dates', (tester) async {
      tester.view.physicalSize = const Size(1080, 2400);
      tester.view.devicePixelRatio = 3;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      SharedPreferences.setMockInitialValues({});
      final store = AppStore();
      await store.load();
      await store.loginAs(memberName: '外公', role: '只读');
      store.selectDate(dateOnly(DateTime.now()).subtract(const Duration(days: 1)));

      await tester.pumpWidget(
        StoreProvider(
          store: store,
          child: MaterialApp(
            theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
            home: const HomePage(),
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('回到今天'), findsOneWidget);
      expect(find.text('添加记录'), findsNothing);
      expect(find.text('说点什么…'), findsNothing);

      await tester.pumpWidget(const SizedBox.shrink());
      store.dispose();
    });

    testWidgets('FeedingSheet bottle vertical drag changes ml inside SheetFrame',
        (tester) async {
      tester.view.physicalSize = const Size(1080, 2400);
      tester.view.devicePixelRatio = 3;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      SharedPreferences.setMockInitialValues({});
      final store = AppStore();
      await store.load();
      await store.loginAs(memberName: '妈妈', role: '管理员');

      await tester.pumpWidget(
        StoreProvider(
          store: store,
          child: MaterialApp(
            theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
            home: const Scaffold(
              body: FeedingSheet(initialMethod: FeedingMethod.formula),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      final bottleHint = find.text('上下拖动奶瓶');
      expect(bottleHint, findsOneWidget);

      // Drag upward above the hint (on the bottle canvas) to increase ml from 120.
      final hintTop = tester.getTopLeft(bottleHint);
      final bottleCenter = Offset(hintTop.dx + 40, hintTop.dy - 90);
      await tester.dragFrom(bottleCenter, const Offset(0, -60));
      await tester.pumpAndSettle();

      // Amount should no longer be 120 (increased toward 240ml).
      expect(find.text('120'), findsNothing);

      await tester.pumpWidget(const SizedBox.shrink());
      store.dispose();
    });

    testWidgets('FamilyPage invite sheet closes cleanly without black screen',
        (tester) async {
      tester.view.physicalSize = const Size(1080, 2400);
      tester.view.devicePixelRatio = 3;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      SharedPreferences.setMockInitialValues({});
      final store = AppStore();
      await store.load();
      await store.loginAs(memberName: '妈妈', role: '管理员');

      await tester.pumpWidget(
        StoreProvider(
          store: store,
          child: MaterialApp(
            theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
            home: const FamilyPage(),
          ),
        ),
      );
      await tester.pumpAndSettle();

      await tester.tap(find.text('邀请家人一起记录'));
      await tester.pumpAndSettle();
      expect(find.text('打开分享面板'), findsOneWidget);

      await tester.tap(find.byIcon(Icons.close_rounded).last);
      await tester.pumpAndSettle();
      expect(find.text('我的家'), findsOneWidget);

      await tester.pumpWidget(const SizedBox.shrink());
      store.dispose();
    });
  });

  test('care record with photos exposes photo count', () {
    final record = CareRecord(
      id: 'x1',
      type: CareType.diaper,
      at: DateTime.utc(2026, 12, 10, 12),
      recorder: '妈妈',
      photos: const [
        MediaAttachment(storageObjectId: 'a'),
        MediaAttachment(storageObjectId: 'b'),
      ],
    );
    expect(record.photos.length, 2);
  });
}
