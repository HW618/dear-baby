import 'dart:convert';

import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
// ignore: depend_on_referenced_packages
import 'package:image_picker_platform_interface/image_picker_platform_interface.dart';
// ignore: depend_on_referenced_packages
import 'package:plugin_platform_interface/plugin_platform_interface.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/data/api_repository.dart';
import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/network/api_client.dart';
import 'package:dear_baby/core/storage/session_storage.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/widgets/photo_attachment_picker.dart';
import 'package:dear_baby/features/care/record_utils.dart';
import 'package:dear_baby/features/family/settings_page.dart';
import 'package:dear_baby/features/growth/growth_center_page.dart';
import 'package:dear_baby/features/home/home_page.dart';
import 'package:dear_baby/features/home/home_shell.dart';

const _png1x1 = <int>[
  0x89,
  0x50,
  0x4E,
  0x47,
  0x0D,
  0x0A,
  0x1A,
  0x0A,
  0x00,
  0x00,
  0x00,
  0x0D,
  0x49,
  0x48,
  0x44,
  0x52,
  0x00,
  0x00,
  0x00,
  0x01,
  0x00,
  0x00,
  0x00,
  0x01,
  0x08,
  0x06,
  0x00,
  0x00,
  0x00,
  0x1F,
  0x15,
  0xC4,
  0x89,
  0x00,
  0x00,
  0x00,
  0x0A,
  0x49,
  0x44,
  0x41,
  0x54,
  0x78,
  0x9C,
  0x63,
  0x00,
  0x01,
  0x00,
  0x00,
  0x05,
  0x00,
  0x01,
  0x0D,
  0x0A,
  0x2D,
  0xB4,
  0x00,
  0x00,
  0x00,
  0x00,
  0x49,
  0x45,
  0x4E,
  0x44,
  0xAE,
  0x42,
  0x60,
  0x82,
];

class _MockAdapter implements HttpClientAdapter {
  _MockAdapter(this.handler);

  final Future<ResponseBody> Function(RequestOptions options) handler;
  final List<String> paths = [];

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    paths.add(options.path);
    return handler(options);
  }

  @override
  void close({bool force = false}) {}
}

ResponseBody _jsonResp(int status, Object body) => ResponseBody.fromString(
      jsonEncode(body),
      status,
      headers: {
        Headers.contentTypeHeader: ['application/json; charset=utf-8'],
      },
    );

class _FakeCameraPicker extends ImagePickerPlatform
    with MockPlatformInterfaceMixin {
  _FakeCameraPicker({this.cameraImage, this.lostData});

  final XFile? cameraImage;
  LostDataResponse? lostData;

  @override
  Future<XFile?> getImageFromSource({
    required ImageSource source,
    ImagePickerOptions options = const ImagePickerOptions(),
  }) async =>
      cameraImage;

  @override
  Future<LostDataResponse> getLostData() async {
    final res = lostData ?? LostDataResponse.empty();
    lostData = null;
    return res;
  }
}

void main() {
  testWidgets(
      'HomePage notification banner auto-cycles on interval and pauses on hold',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();
    await store.loginAs(memberName: '妈妈', role: '管理员');
    await store.setReminderIntervalSec(3);
    await store.addRecord(
      CareRecord(
        id: 'food-carousel-1',
        type: CareType.feeding,
        at: DateTime.now().subtract(const Duration(minutes: 10)),
        recorder: '妈妈',
        feedingMethod: FeedingMethod.solids,
        foodName: '南瓜泥',
        firstTry: true,
      ),
    );

    final reminders = store.activeHomeReminders;
    expect(reminders.length, greaterThanOrEqualTo(2));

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

    expect(find.text('1 / ${reminders.length}'), findsOneWidget);
    expect(find.text(reminders[0].copy), findsOneWidget);

    // Wait 3 seconds -> banner auto-flips to the second reminder.
    await tester.pump(const Duration(seconds: 3));
    await tester.pumpAndSettle();
    expect(find.text('2 / ${reminders.length}'), findsOneWidget);
    expect(find.text(reminders[1].copy), findsOneWidget);

    // Hold pointer down on banner -> timer pauses during hold.
    final gesture = await tester.startGesture(
      tester.getCenter(find.text(reminders[1].copy)),
      kind: PointerDeviceKind.touch,
    );
    await tester.pump(const Duration(seconds: 4));
    expect(find.text('2 / ${reminders.length}'), findsOneWidget);
    await gesture.cancel();
    await tester.pumpAndSettle();

    // After release, next 3-second tick advances again.
    await tester.pump(const Duration(seconds: 3));
    await tester.pumpAndSettle();
    final expectedIdx = 2 % reminders.length;
    expect(
      find.text('${expectedIdx + 1} / ${reminders.length}'),
      findsOneWidget,
    );

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets(
      'SettingsPage uses single dark switch and exposes reminder interval',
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
          home: const SettingsPage(),
        ),
      ),
    );
    await tester.pumpAndSettle();

    // No 4-option radio list for theme anymore.
    expect(find.text('深色护眼主题'), findsOneWidget);
    expect(find.text('跟随系统'), findsNothing);
    expect(find.text('夜间定时'), findsNothing);
    expect(find.text('始终开启'), findsNothing);
    expect(find.text('始终关闭'), findsNothing);

    // Tapping the single dark theme switch toggles store.isDarkNow.
    final switches = find.byType(Switch);
    expect(store.isDarkNow, isFalse);
    await tester.tap(switches.at(1));
    await tester.pumpAndSettle();
    expect(store.isDarkNow, isTrue);

    // Reminder carousel interval selector works.
    await tester.scrollUntilVisible(find.text('8 秒'), 200);
    await tester.tap(find.text('8 秒'));
    await tester.pumpAndSettle();
    expect(store.settings.reminderIntervalSec, 8);

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets(
      'HomePage camera button opens HomePhotoPreviewSheet after capture',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    final prevPicker = ImagePickerPlatform.instance;
    addTearDown(() => ImagePickerPlatform.instance = prevPicker);
    ImagePickerPlatform.instance = _FakeCameraPicker(
      cameraImage: XFile.fromData(
        Uint8List.fromList(_png1x1),
        name: 'shot.png',
        mimeType: 'image/png',
      ),
    );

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

    await tester.tap(find.byTooltip('拍照记录'));
    await tester.pumpAndSettle();

    expect(find.text('拍好了'), findsOneWidget);
    expect(find.text('保存到相册'), findsOneWidget);
    expect(find.text('编辑'), findsOneWidget);
    expect(find.text('重拍'), findsOneWidget);
    expect(find.text('取消'), findsOneWidget);

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets('HomeShell recovers lost Android camera photo on restart',
      (tester) async {
    debugDefaultTargetPlatformOverride = TargetPlatform.android;
    addTearDown(() => debugDefaultTargetPlatformOverride = null);

    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    final prevPicker = ImagePickerPlatform.instance;
    addTearDown(() => ImagePickerPlatform.instance = prevPicker);
    ImagePickerPlatform.instance = _FakeCameraPicker(
      lostData: LostDataResponse(
        file: XFile.fromData(
          Uint8List.fromList(_png1x1),
          name: 'lost_shot.png',
          mimeType: 'image/png',
        ),
        type: RetrieveType.image,
      ),
    );

    SharedPreferences.setMockInitialValues({
      'dear_baby_pending_camera_action_v1': 'home_photo',
    });
    final store = AppStore();
    await store.load();
    await store.loginAs(memberName: '妈妈', role: '管理员');

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: const HomeShell(),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('拍好了'), findsOneWidget);
    expect(find.text('保存到相册'), findsOneWidget);

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets(
      'Album FAB opens circular radial menu with distinct arc positions',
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
          home: const GrowthCenterPage(),
        ),
      ),
    );
    await tester.pumpAndSettle();

    await tester.tap(find.text('相册'));
    await tester.pumpAndSettle();

    final fabCenter = tester.getCenter(find.byType(FloatingActionButton));
    await tester.tap(find.byType(FloatingActionButton));
    await tester.pumpAndSettle();

    final cam = tester.getCenter(find.text('拍照'));
    final vid = tester.getCenter(find.text('拍视频'));
    final gal = tester.getCenter(find.text('从相册上传'));

    // Radial layout: camera is highest, gallery is furthest left, video is diagonal.
    expect(cam.dy, lessThan(vid.dy));
    expect(vid.dy, lessThan(gal.dy));
    expect(gal.dx, lessThan(vid.dx));
    expect(vid.dx, lessThan(cam.dx));
    expect(gal.dx, lessThan(fabCenter.dx));

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets(
      'GrowthCenterPage renders cached data with 0 network calls on switch and syncs on Refresh tap',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    final adapter = _MockAdapter((options) async {
      if (options.path.endsWith('/growth/sync')) {
        return _jsonResp(200, {
          'next_since': '2026-12-11T10:00:00Z',
          'next_since_id': 'd-new',
          'has_more': false,
          'upserted_measurements': const [],
          'deleted_measurement_ids': const [],
          'upserted_diary_entries': [
            {
              'id': 'd-new',
              'baby_id': 'b1',
              'creator_id': 'm1',
              'creator_name': '妈妈',
              'entry_type': 'wish',
              'entry_date': '2026-12-11',
              'title': '服务端新寄语',
              'photos': const [],
              'album_refs': const [],
              'version': 1,
              'is_deleted': false,
              'updated_at': '2026-12-11T10:00:00Z',
            }
          ],
          'deleted_diary_entry_ids': const [],
        });
      }
      if (options.path.endsWith('/album/sync')) {
        return _jsonResp(200, {
          'next_since': '2026-12-11T10:00:00Z',
          'next_since_id': 'a-1',
          'has_more': false,
          'upserted_items': const [],
          'deleted_item_ids': const [],
        });
      }
      if (options.path.endsWith('/diary')) {
        return _jsonResp(200, {
          'milestones': const [],
          'entries': const [],
        });
      }
      if (options.path.endsWith('/media-urls')) {
        return _jsonResp(200, {'urls': const {}});
      }
      return _jsonResp(200, const {});
    });

    final dio = Dio();
    dio.httpClientAdapter = adapter;
    final api = ApiRepository(
      ApiClient(baseUrl: 'http://localhost', dio: dio),
      tusUploadsEnabled: () => false,
    );

    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    final session = SessionStorage(prefs);
    await session.writeTokens(AuthTokenPair(
      accessToken: 'tok',
      refreshToken: 'ref',
      expiresInSeconds: 7200,
    ));
    await session.writeAuthMeta(AuthMeta(
      familyId: 'f1',
      familyCode: 'home01',
      memberId: 'm1',
      babyId: 'b1',
    ));
    await session.writeDiaryCache([
      DiaryEntry(
        id: 'd-cached',
        babyId: 'b1',
        creatorId: 'm1',
        creatorName: '妈妈',
        entryType: DiaryEntryType.wish,
        entryDate: DateTime(2026, 12, 10),
        title: '本地缓存寄语',
      ).toJson(),
    ]);

    final store = AppStore(api: api, enableRemote: true);
    await store.load();
    // Ignore initial background sync from store.load().
    await tester.pump(const Duration(milliseconds: 50));
    adapter.paths.clear();

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: const GrowthCenterPage(),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('本地缓存寄语'), findsOneWidget);
    expect(adapter.paths, isEmpty);

    // Switch across all three segments -> 0 server calls.
    await tester.tap(find.text('测量曲线'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('相册'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('里程碑'));
    await tester.pumpAndSettle();
    expect(adapter.paths, isEmpty);

    // Tap the explicit Refresh button -> syncs with server and shows new entry.
    await tester.tap(find.byTooltip('刷新'));
    await tester.pumpAndSettle();

    expect(adapter.paths, contains('/api/v1/babies/b1/growth/sync'));
    expect(adapter.paths, contains('/api/v1/babies/b1/album/sync'));
    expect(find.text('服务端新寄语'), findsOneWidget);

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });
  testWidgets('Album camera pick stays local until the preview is confirmed',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    final prevPicker = ImagePickerPlatform.instance;
    addTearDown(() => ImagePickerPlatform.instance = prevPicker);
    ImagePickerPlatform.instance = _FakeCameraPicker(
      cameraImage: XFile.fromData(
        Uint8List.fromList(_png1x1),
        name: 'shot.png',
        mimeType: 'image/png',
      ),
    );

    final adapter = _MockAdapter((options) async {
      if (options.path.endsWith('/album/upload-url')) {
        return _jsonResp(200, {
          'upload_url': 'http://localhost/upload/obj1',
          'storage_object_id': 'obj1',
        });
      }
      if (options.path == 'http://localhost/upload/obj1') {
        return _jsonResp(200, const {});
      }
      if (options.path.endsWith('/album')) {
        return _jsonResp(201, {
          'id': 'a-1',
          'baby_id': 'b1',
          'uploader_id': 'm1',
          'uploader_name': '妈妈',
          'storage_object_id': 'obj1',
          'media_type': 'image',
          'content_type': 'image/png',
          'size_bytes': _png1x1.length,
          'url': 'http://localhost/obj1',
          'taken_at': '2026-12-11T10:00:00Z',
          'age_label_at_taken': '',
          'version': 1,
          'is_deleted': false,
        });
      }
      if (options.path.endsWith('/album/sync') ||
          options.path.endsWith('/growth/sync')) {
        return _jsonResp(200, const {
          'has_more': false,
          'upserted_items': [],
          'deleted_item_ids': [],
          'upserted_measurements': [],
          'deleted_measurement_ids': [],
          'upserted_diary_entries': [],
          'deleted_diary_entry_ids': [],
        });
      }
      if (options.path.endsWith('/diary')) {
        return _jsonResp(200, const {'milestones': [], 'entries': []});
      }
      return _jsonResp(200, const {});
    });

    final dio = Dio();
    dio.httpClientAdapter = adapter;
    final api = ApiRepository(
      ApiClient(baseUrl: 'http://localhost', dio: dio),
      tusUploadsEnabled: () => false,
    );

    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    final session = SessionStorage(prefs);
    await session.writeTokens(AuthTokenPair(
      accessToken: 'tok',
      refreshToken: 'ref',
      expiresInSeconds: 7200,
    ));
    await session.writeAuthMeta(AuthMeta(
      familyId: 'f1',
      familyCode: 'home01',
      memberId: 'm1',
      babyId: 'b1',
    ));

    final store = AppStore(api: api, enableRemote: true);
    await store.load();
    await tester.pump(const Duration(milliseconds: 50));
    adapter.paths.clear();

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: const GrowthCenterPage(),
        ),
      ),
    );
    await tester.pumpAndSettle();

    await tester.tap(find.text('相册'));
    await tester.pumpAndSettle();
    await tester.tap(find.byType(FloatingActionButton));
    await tester.pumpAndSettle();
    await tester.tap(find.text('拍照'));
    await tester.pumpAndSettle();

    // The preview is local; no upload endpoint was touched yet.
    expect(find.text('拍好了'), findsOneWidget);
    expect(
      adapter.paths.where((p) => p.contains('upload-url')),
      isEmpty,
    );

    await tester.tap(find.text('保存到相册'));
    await tester.pumpAndSettle();

    expect(
      adapter.paths.where((p) => p.endsWith('/album/upload-url')),
      isNotEmpty,
    );

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets('PhotoAttachmentPicker renders the V1.2 record photo card',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    await tester.pumpWidget(
      MaterialApp(
        theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
        home: Scaffold(
          body: SingleChildScrollView(
            padding: const EdgeInsets.all(16),
            child: PhotoAttachmentPicker(
              photos: const [],
              babyId: 'b1',
              category: 'diaper',
              upload: ({
                required String babyId,
                required String category,
                required Uint8List bytes,
                required String contentType,
              }) async =>
                  throw UnimplementedError(),
              onPhotosChanged: (_) {},
            ),
          ),
        ),
      ),
    );

    expect(find.text('照片附件'), findsOneWidget);
    expect(find.text('0 / 3 张'), findsOneWidget);
    expect(find.text('添加照片'), findsOneWidget);

    await tester.tap(find.text('添加照片'));
    await tester.pumpAndSettle();

    expect(find.text('添加照片附件'), findsOneWidget);
    expect(
      find.text('每条记录最多可附 3 张照片，保存后可在时间轴与详情九宫格中查看。'),
      findsOneWidget,
    );
    expect(find.text('拍照'), findsOneWidget);
    expect(find.text('从相册选择'), findsOneWidget);
    expect(find.text('取消'), findsOneWidget);
  });

  testWidgets('PhotoAttachmentPicker hides the add tile at the limit',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    final photos = [
      for (var i = 0; i < 3; i++)
        MediaAttachment(
          storageObjectId: 'obj-$i',
          contentType: 'image/png',
          localBytes: Uint8List.fromList(_png1x1),
        ),
    ];

    await tester.pumpWidget(
      MaterialApp(
        theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
        home: Scaffold(
          body: SingleChildScrollView(
            padding: const EdgeInsets.all(16),
            child: PhotoAttachmentPicker(
              photos: photos,
              babyId: 'b1',
              category: 'diaper',
              upload: ({
                required String babyId,
                required String category,
                required Uint8List bytes,
                required String contentType,
              }) async =>
                  throw UnimplementedError(),
              onPhotosChanged: (_) {},
            ),
          ),
        ),
      ),
    );

    expect(find.text('3 / 3 张'), findsOneWidget);
    expect(find.text('添加照片'), findsNothing);
  });

  testWidgets('HomeShell tab pills fade coral, never transparent black',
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
          home: const HomeShell(),
        ),
      ),
    );
    await tester.pumpAndSettle();

    final decorations = tester
        .widgetList<AnimatedContainer>(find.byType(AnimatedContainer))
        .map((widget) => widget.decoration)
        .whereType<BoxDecoration>()
        .where((decoration) =>
            decoration.borderRadius == BorderRadius.circular(17))
        .toList();
    expect(decorations.length, 3);
    for (final decoration in decorations) {
      // Both the active and inactive pill keep the coral hue; only alpha
      // animates, so the fade cannot pass through grey.
      expect(
        decoration.color!.withValues(alpha: 1),
        AppPalette.light.coralSoft,
      );
    }

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  test('Sleep record rows label short naps and longer sleep', () async {
    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();
    CareRecord sleep(int minutes) => CareRecord(
          id: 's$minutes',
          type: CareType.sleep,
          at: DateTime(2026, 12, 11, 10),
          endAt: DateTime(2026, 12, 11, 10).add(Duration(minutes: minutes)),
          recorder: '妈妈',
          sleepKind: '夜间睡眠',
        );

    expect(recordHeadline(sleep(29), store), '小睡29分钟');
    expect(recordHeadline(sleep(30), store), '睡眠30分钟');
    expect(recordHeadline(sleep(95), store), '睡眠1小时35分钟');
    expect(
      recordHeadline(
        CareRecord(
          id: 'live',
          type: CareType.sleep,
          at: DateTime(2026, 12, 11, 10),
          recorder: '妈妈',
          sleepKind: '夜间睡眠',
        ),
        store,
      ),
      '正在睡觉',
    );
    store.dispose();
  });
}
