import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:dear_baby/core/data/api_repository.dart';
import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/network/api_client.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/report_delivery.dart';
import 'package:dear_baby/features/auth/login_page.dart';
import 'package:dear_baby/features/auth/qr_invite_scanner.dart';
import 'package:dear_baby/features/care/feeding_sheet.dart';
import 'package:dear_baby/features/family/family_page.dart';
import 'package:dear_baby/features/family/invite_share_dialog.dart';
import 'package:dear_baby/features/family/members_page.dart';
import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:qr_flutter/qr_flutter.dart';
import 'package:shared_preferences/shared_preferences.dart';

class _MockAdapter implements HttpClientAdapter {
  _MockAdapter(this.handler);

  final Future<ResponseBody> Function(RequestOptions options) handler;

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) =>
      handler(options);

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

void main() {
  test('ApiRepository.extractInviteToken parses invite URLs, deep links, and rejects non-invites',
      () {
    expect(
      ApiRepository.extractInviteToken('https://dearbaby.app/invite/INV-ABC123'),
      'INV-ABC123',
    );
    expect(
      ApiRepository.extractInviteToken('dearbaby://invite/INV-DEEP99'),
      'INV-DEEP99',
    );
    expect(
      ApiRepository.extractInviteToken('https://dearbaby.app/join/CODE99?token=INV-Q12345'),
      'INV-Q12345',
    );
    expect(
      ApiRepository.extractInviteToken('请打开亲亲宝贝，口令：INV-TEXT88'),
      'INV-TEXT88',
    );
    expect(ApiRepository.extractInviteToken('INV-BARE77'), 'INV-BARE77');

    expect(
      ApiRepository.extractInviteToken('https://example.com/not-invite'),
      isNull,
    );
    expect(
      ApiRepository.extractInviteToken('WIFI:S:HomeNet;T:WPA;P:secret;;'),
      isNull,
    );
    expect(ApiRepository.extractInviteToken(''), isNull);
  });

  test('AppSettings persists breastSideLimitMin locally across AppStore reload',
      () async {
    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();
    expect(store.settings.breastSideLimitMin, 15);

    await store.setBreastSideLimitMin(10);
    expect(store.settings.breastSideLimitMin, 10);
    store.dispose();

    final reloaded = AppStore();
    await reloaded.load();
    expect(reloaded.settings.breastSideLimitMin, 10);

    await reloaded.setBreastSideLimitMin(0);
    expect(reloaded.settings.breastSideLimitMin, 0);
    reloaded.dispose();
  });

  testWidgets(
      'FeedingSheet breastfeeding: no recommendation, local side limit settings, single-side reminder, no 90-min alert',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();
    await store.loginAs(memberName: '妈妈', role: '管理员');

    var fakeNow = DateTime(2026, 12, 10, 10, 0, 0);

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: Scaffold(
            body: FeedingSheet(
              initialMethod: FeedingMethod.breast,
              nowProvider: () => fakeNow,
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    // No "推荐先喂" badge.
    expect(find.text('推荐先喂'), findsNothing);
    expect(find.text('单边最长时长'), findsOneWidget);
    expect(find.text('15 分钟'), findsOneWidget);

    // Pause and switch buttons start disabled.
    final pauseBtn = tester.widget<OutlinedButton>(
      find.widgetWithText(OutlinedButton, '暂停'),
    );
    expect(pauseBtn.onPressed, isNull);
    expect(find.text('切换侧别'), findsOneWidget);

    // Open single-side limit settings and choose 10 minutes.
    await tester.tap(find.text('单边最长时长'));
    await tester.pumpAndSettle();
    expect(find.text('设置单边最长时长'), findsOneWidget);
    await tester.tap(find.text('10 分钟'));
    await tester.tap(find.text('保存设置'));
    await tester.pumpAndSettle();

    expect(store.settings.breastSideLimitMin, 10);
    expect(find.text('10 分钟'), findsOneWidget);

    // Start left side and advance to 10 minutes -> reminder fires once.
    await tester.tap(find.text('左侧'));
    await tester.pump();
    fakeNow = fakeNow.add(const Duration(minutes: 10));
    await tester.pump(const Duration(seconds: 1));
    await tester.pumpAndSettle();

    expect(find.text('左侧已到 10 分钟'), findsOneWidget);
    expect(find.text('继续计时'), findsOneWidget);
    expect(find.text('结束左侧'), findsOneWidget);

    // "继续计时" keeps left timer running.
    await tester.tap(find.text('继续计时'));
    await tester.pumpAndSettle();

    // Advance past 95 minutes -> NO legacy 90-minute alert, and left does not re-alert.
    fakeNow = fakeNow.add(const Duration(minutes: 85));
    await tester.pump(const Duration(seconds: 1));
    await tester.pumpAndSettle();
    expect(find.text('亲喂计时较久'), findsNothing);
    expect(find.text('左侧已到 10 分钟'), findsNothing);

    // Switch to right side and advance 10 minutes -> right side alerts, "结束右侧" pauses.
    await tester.tap(find.text('切换到右侧'));
    await tester.pump();
    fakeNow = fakeNow.add(const Duration(minutes: 10));
    await tester.pump(const Duration(seconds: 1));
    await tester.pumpAndSettle();

    expect(find.text('右侧已到 10 分钟'), findsOneWidget);
    await tester.tap(find.text('结束右侧'));
    await tester.pumpAndSettle();
    expect(find.text('切换侧别'), findsOneWidget);

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets(
      'MembersPage and FamilyPage open 3-tab share dialog and clear initial password after closing',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    ReportExportFormat? deliveredFormat;
    bool? deliveredOpenShare;
    ReportDeliveryService.overrideForTest = ({
      required format,
      required bytes,
      required babyName,
      required openShare,
    }) async {
      deliveredFormat = format;
      deliveredOpenShare = openShare;
      return const ReportDeliveryResult(
        filePath: '/mock/qr.png',
        savedLocation: '相册（Pictures/亲亲宝贝）',
        shared: true,
      );
    };
    addTearDown(() => ReportDeliveryService.overrideForTest = null);

    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();
    await store.loginAs(memberName: '妈妈', role: '管理员');

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: const MembersPage(),
        ),
      ),
    );
    await tester.pumpAndSettle();

    // Add member "小姨".
    await tester.tap(find.text('新增'));
    await tester.pumpAndSettle();
    await tester.enterText(
      find.widgetWithText(TextField, '输入称呼，或从下方选择'),
      '小姨',
    );
    await tester.tap(find.text('创建成员'));
    await tester.pumpAndSettle();

    // 3-tab share dialog opens with QR tab active.
    expect(find.text('分享家庭邀请'), findsOneWidget);
    expect(find.text('扫码加入'), findsOneWidget);
    expect(find.text('链接邀请'), findsOneWidget);
    expect(find.text('账号密码'), findsOneWidget);
    expect(find.byType(QrImageView), findsOneWidget);

    // Save QR PNG.
    await tester.ensureVisible(find.text('保存二维码'));
    await tester.runAsync(() async {
      await tester.tap(find.text('保存二维码'));
      await Future<void>.delayed(const Duration(milliseconds: 120));
    });
    await tester.pumpAndSettle();
    expect(deliveredFormat, ReportExportFormat.png);
    expect(deliveredOpenShare, isFalse);

    // Switch to link tab.
    await tester.ensureVisible(find.text('链接邀请'));
    await tester.tap(find.text('链接邀请'));
    await tester.pumpAndSettle();
    expect(find.text('邀请链接'), findsOneWidget);
    expect(find.text('一次性口令'), findsOneWidget);

    // Switch to account tab -> initial password shown once.
    await tester.ensureVisible(find.text('账号密码'));
    await tester.tap(find.text('账号密码'));
    await tester.pumpAndSettle();
    expect(find.text('家庭 ID'), findsOneWidget);
    expect(find.text('登录称呼'), findsOneWidget);
    expect(find.text('初始密码'), findsOneWidget);
    expect(find.text('仅创建或重置密码时展示一次'), findsNothing);

    await tester.tap(find.text('完成'));
    await tester.pumpAndSettle();

    // Initial password is cleared after closing.
    final created = store.members.firstWhere((m) => m.name == '小姨');
    expect(created.initialPassword, isNull);

    // Reopen via FamilyPage "邀请家人一起记录" -> member picker -> 3-tab share dialog.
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
    await tester.tap(find.text('小姨 · 记录者'));
    await tester.tap(find.text('打开分享面板'));
    await tester.pumpAndSettle();

    expect(find.text('分享家庭邀请'), findsOneWidget);
    await tester.tap(find.text('账号密码'));
    await tester.pumpAndSettle();
    expect(find.text('仅创建或重置密码时展示一次'), findsOneWidget);

    await tester.tap(find.text('完成'));
    await tester.pumpAndSettle();

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets('LoginPage demo QR scan flow previews, shows errors, and joins family',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: const LoginPage(),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('扫描家庭邀请，直接加入'), findsOneWidget);
    expect(find.text('管理员'), findsOneWidget);
    expect(find.text('去扫码'), findsOneWidget);

    // Open scan dialog and test expired QR error.
    await tester.tap(find.text('扫描家庭邀请，直接加入'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));
    expect(find.text('扫描家庭邀请'), findsOneWidget);

    await tester.tap(find.text('演示：二维码已过期'));
    await tester.pumpAndSettle();
    expect(find.text('二维码已失效'), findsOneWidget);

    // Retry -> invalid QR error -> retry -> valid demo scan.
    await tester.tap(find.text('重新扫描'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));
    await tester.tap(find.text('演示：非家庭邀请'));
    await tester.pumpAndSettle();
    expect(find.text('不是家庭邀请'), findsOneWidget);

    await tester.tap(find.text('重新扫描'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));
    await tester.tap(find.text('模拟扫码'));
    await tester.pumpAndSettle();

    expect(find.text('确认加入家庭'), findsOneWidget);
    expect(find.text('小姨'), findsOneWidget);
    expect(find.text('记录者'), findsOneWidget);

    await tester.tap(find.text('确认加入'));
    await tester.pumpAndSettle();
    expect(store.loggedIn, isTrue);
    expect(store.currentMemberName, '小姨');

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets(
      'Online QR invite flow parses PublicInvitePreview.member_role and logs in via /auth/login/invite',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    final adapter = _MockAdapter((options) async {
      if (options.path == '/api/v1/public/invite/INV-REAL99') {
        return _jsonResp(200, {
          'family_name': '橙子之家',
          'inviter_label': '妈妈',
          'member_username': '外婆',
          'member_role': 'viewer',
          'baby_nickname': '小橙子',
          'baby_age_label': '3个月12天',
          'expires_at': '2026-12-13T10:00:00Z',
        });
      }
      if (options.path == '/api/v1/auth/login/invite') {
        return _jsonResp(200, {
          'tokens': {
            'access_token': 'acc-1',
            'refresh_token': 'ref-1',
            'expires_in_seconds': 7200,
          },
          'member': {
            'id': 'm-waipo',
            'username': '外婆',
            'role': 'viewer',
            'is_active': true,
            'status_label': 'online',
            'tone': 'sage',
            'version': 1,
            'updated_at': '2026-12-10T10:00:00Z',
          },
          'family': {
            'id': 'fam-1',
            'family_code': '628413',
            'name': '橙子之家',
            'status': 'active',
            'allow_mutual_edit': false,
          },
          'babies': [
            {
              'id': 'baby-1',
              'family_id': 'fam-1',
              'nickname': '小橙子',
              'gender': 'girl',
              'birthday': '2026-08-29',
              'age_months': 3,
              'age_label': '3个月12天',
              'version': 1,
              'updated_at': '2026-12-10T10:00:00Z',
            }
          ],
          'must_change_password': false,
        });
      }
      return _jsonResp(404, {'code': 'NOT_FOUND', 'message': 'not found'});
    });

    final client = ApiClient(
      baseUrl: 'http://127.0.0.1:8080',
      dio: Dio(BaseOptions(baseUrl: 'http://127.0.0.1:8080'))
        ..httpClientAdapter = adapter,
    );
    SharedPreferences.setMockInitialValues({});
    final store = AppStore(api: ApiRepository(client), enableRemote: true);
    await store.load();

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: Builder(
            builder: (context) => Scaffold(
              body: Center(
                child: FilledButton(
                  onPressed: () => showQrInviteJoinFlow(
                    context,
                    store: store,
                    testScanOverride: () async =>
                        'https://dearbaby.app/invite/INV-REAL99',
                  ),
                  child: const Text('开始扫码'),
                ),
              ),
            ),
          ),
        ),
      ),
    );

    await tester.tap(find.text('开始扫码'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));
    await tester.tap(find.text('模拟扫码'));
    await tester.pumpAndSettle();

    expect(find.text('确认加入家庭'), findsOneWidget);
    expect(find.text('外婆'), findsOneWidget);
    expect(find.text('只读'), findsOneWidget);
    expect(find.text('小橙子 · 3个月12天'), findsOneWidget);

    await tester.tap(find.text('确认加入'));
    await tester.pumpAndSettle();

    expect(store.loggedIn, isTrue);
    expect(store.currentMemberName, '外婆');
    expect(store.currentRole, '只读');

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets(
      'FeedingSheet previewing side-limit reminder does not pause active breastfeeding timer',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    SharedPreferences.setMockInitialValues({});
    final store = AppStore();
    await store.load();
    await store.loginAs(memberName: '妈妈', role: '管理员');

    var fakeNow = DateTime(2026, 12, 10, 10, 0, 0);

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: Scaffold(
            body: FeedingSheet(
              initialMethod: FeedingMethod.breast,
              nowProvider: () => fakeNow,
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    // Start left side timer and tick 5 seconds.
    await tester.tap(find.text('左侧'));
    await tester.pump();
    fakeNow = fakeNow.add(const Duration(seconds: 5));
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('正在计时 · 轻触暂停'), findsOneWidget);

    // Open single-side limit settings -> preview reminder -> tap "结束左侧".
    await tester.tap(find.text('单边最长时长'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('预览提醒对话框'));
    await tester.pumpAndSettle();
    expect(find.text('左侧已到 15 分钟'), findsOneWidget);

    await tester.tap(find.text('结束左侧'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('取消'));
    await tester.pumpAndSettle();

    // Active left timer must still be running and continue advancing.
    fakeNow = fakeNow.add(const Duration(seconds: 5));
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('正在计时 · 轻触暂停'), findsOneWidget);
    expect(find.text('00:00:10'), findsOneWidget);

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets(
      'InviteShareDialog and credentials dialog block barrier dismiss and preserve password until confirmed',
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
          home: const MembersPage(),
        ),
      ),
    );
    await tester.pumpAndSettle();

    // Create member "小姨".
    await tester.tap(find.text('新增'));
    await tester.pumpAndSettle();
    await tester.enterText(
      find.widgetWithText(TextField, '输入称呼，或从下方选择'),
      '小姨',
    );
    await tester.tap(find.text('创建成员'));
    await tester.pumpAndSettle();

    expect(find.text('分享家庭邀请'), findsOneWidget);
    final initialPwd =
        store.members.firstWhere((m) => m.name == '小姨').initialPassword;
    expect(initialPwd, isNotNull);

    // Tapping outside barrier must NOT dismiss dialog or clear password.
    await tester.tapAt(const Offset(5, 5));
    await tester.pumpAndSettle();
    expect(find.text('分享家庭邀请'), findsOneWidget);
    expect(
      store.members.firstWhere((m) => m.name == '小姨').initialPassword,
      initialPwd,
    );

    // Closing via X without copying or tapping 完成 preserves password.
    await tester.tap(find.byTooltip('关闭'));
    await tester.pumpAndSettle();
    expect(find.text('分享家庭邀请'), findsNothing);
    expect(
      store.members.firstWhere((m) => m.name == '小姨').initialPassword,
      initialPwd,
    );

    // Reopen 分享家庭邀请 for 小姨 -> password is still visible until 完成.
    await tester.tap(find.byTooltip('成员操作').last);
    await tester.pumpAndSettle();
    await tester.tap(find.text('分享家庭邀请'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('账号密码'));
    await tester.pumpAndSettle();
    expect(find.text(initialPwd!), findsOneWidget);

    await tester.tap(find.text('完成'));
    await tester.pumpAndSettle();
    expect(
      store.members.firstWhere((m) => m.name == '小姨').initialPassword,
      isNull,
    );

    // Reset password dialog also blocks barrier dismiss and clears on 知道了.
    await tester.tap(find.byTooltip('成员操作').last);
    await tester.pumpAndSettle();
    await tester.tap(find.text('重置密码'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('重置'));
    await tester.pumpAndSettle();

    expect(find.text('密码已重置'), findsOneWidget);
    final resetPwd =
        store.members.firstWhere((m) => m.name == '小姨').initialPassword;
    expect(resetPwd, isNotNull);

    await tester.tapAt(const Offset(5, 5));
    await tester.pumpAndSettle();
    expect(find.text('密码已重置'), findsOneWidget);
    expect(
      store.members.firstWhere((m) => m.name == '小姨').initialPassword,
      resetPwd,
    );

    await tester.tap(find.text('知道了'));
    await tester.pumpAndSettle();
    expect(find.text('密码已重置'), findsNothing);
    expect(
      store.members.firstWhere((m) => m.name == '小姨').initialPassword,
      isNull,
    );

    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  testWidgets(
      'InviteShareDialog online mode shows retry placeholder instead of demo fallback when issuing fails',
      (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    var attempts = 0;
    final adapter = _MockAdapter((options) async {
      if (options.path.endsWith('/invite-token')) {
        attempts += 1;
        if (attempts == 1) {
          return _jsonResp(500, {
            'code': 'INTERNAL_ERROR',
            'message': '邀请生成服务暂不可用',
          });
        }
        return _jsonResp(200, {
          'invite_url': 'https://dearbaby.app/invite/INV-ONLINE88',
          'invite_code': 'INV-ONLINE88',
          'expires_at': '2026-12-13T10:00:00Z',
        });
      }
      return _jsonResp(404, {'code': 'NOT_FOUND', 'message': 'not found'});
    });

    final client = ApiClient(
      baseUrl: 'http://127.0.0.1:8080',
      dio: Dio(BaseOptions(baseUrl: 'http://127.0.0.1:8080'))
        ..httpClientAdapter = adapter,
    );
    SharedPreferences.setMockInitialValues({});
    final store = AppStore(api: ApiRepository(client), enableRemote: true);
    await store.load();
    final member = FamilyMember(
      id: 'm-yima',
      name: '小姨',
      role: '记录者',
      status: 'pending',
      lastActive: '未登录过',
    );

    await tester.pumpWidget(
      StoreProvider(
        store: store,
        child: MaterialApp(
          theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
          home: Builder(
            builder: (context) => Scaffold(
              body: Center(
                child: FilledButton(
                  onPressed: () => showInviteShareDialog(
                    context,
                    store: store,
                    member: member,
                  ),
                  child: const Text('打开分享'),
                ),
              ),
            ),
          ),
        ),
      ),
    );

    await tester.tap(find.text('打开分享'));
    await tester.pumpAndSettle();

    expect(find.byType(QrImageView), findsNothing);
    expect(find.textContaining('INV-DEMO72H'), findsNothing);
    expect(
      find.descendant(
        of: find.byType(AlertDialog),
        matching: find.text('邀请生成服务暂不可用'),
      ),
      findsOneWidget,
    );
    expect(find.text('重试'), findsOneWidget);

    final saveBtn = tester.widget<OutlinedButton>(
      find.widgetWithText(OutlinedButton, '保存二维码'),
    );
    expect(saveBtn.onPressed, isNull);

    // Link tab also hides demo fallback and exposes retry action.
    await tester.tap(find.text('链接邀请'));
    await tester.pumpAndSettle();
    expect(find.textContaining('INV-DEMO72H'), findsNothing);
    expect(find.text('重新生成'), findsOneWidget);

    // Retry succeeds and renders real invite link & QR code.
    await tester.tap(find.text('重新生成'));
    await tester.pumpAndSettle();
    expect(find.text('INV-ONLINE88'), findsOneWidget);

    await tester.tap(find.text('扫码加入'));
    await tester.pumpAndSettle();
    expect(find.byType(QrImageView), findsOneWidget);

    await tester.tap(find.text('完成'));
    await tester.pumpAndSettle();
    await tester.pumpWidget(const SizedBox.shrink());
    store.dispose();
  });

  test('ReportDeliveryService sanitizes fileSuffix containing path separators',
      () async {
    ReportDeliveryService.overrideForTest = null;
    final res = await ReportDeliveryService.deliver(
      format: ReportExportFormat.png,
      bytes: Uint8List.fromList([137, 80, 78, 71]),
      babyName: '亲亲宝贝',
      fileSuffix: '家庭邀请_小姨/妈妈:1',
      openShare: false,
    );
    final file = File(res.filePath);
    addTearDown(() async {
      if (await file.exists()) {
        await file.delete();
      }
    });
    expect(await file.exists(), isTrue);
    expect(res.savedLocation, contains('家庭邀请_小姨_妈妈_1'));
    expect(res.savedLocation, isNot(contains('/')));
    expect(res.savedLocation, isNot(contains(':')));
  });
}
