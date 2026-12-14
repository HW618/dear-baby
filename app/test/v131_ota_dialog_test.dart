import 'dart:io';

import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/update/apk_downloader.dart';
import 'package:dear_baby/core/update/app_release.dart';
import 'package:dear_baby/core/update/update_preferences.dart';
import 'package:dear_baby/core/update/update_service.dart';
import 'package:dear_baby/features/update/update_dialog.dart';

class _FakeUpdateService extends UpdateService {
  _FakeUpdateService(
    UpdatePreferences prefs, {
    this.failDownload = false,
  }) : super(
          dio: Dio(),
          baseUrlProvider: () => 'http://127.0.0.1:1',
          preferences: prefs,
          currentVersion: () => const AppVersion('1.3.0', 3),
        );

  final bool failDownload;
  bool installed = false;
  bool storeOpened = false;

  @override
  Future<File> download(
    AppReleaseInfo release, {
    void Function(int received, int total)? onProgress,
    CancelToken? cancelToken,
  }) async {
    if (failDownload) {
      throw const ApkChecksumException('安装包校验失败，请重新下载');
    }
    onProgress?.call(release.sizeBytes, release.sizeBytes);
    return File('${Directory.systemTemp.path}/fake-update.apk');
  }

  @override
  Future<void> install(File apk) async {
    installed = true;
  }

  @override
  Future<void> openStore(String url) async {
    storeOpened = true;
  }
}

AppReleaseStatus _status({
  required String platform,
  bool mandatory = false,
  String externalUrl = '',
}) {
  return AppReleaseStatus(
    platform: platform,
    channel: 'stable',
    minSupportedVersion: '1.3.0',
    mandatory: mandatory,
    updateAvailable: true,
    latest: AppReleaseInfo(
      id: 'r1',
      version: '1.3.1',
      buildNumber: 4,
      sizeBytes: 10,
      sha256: 'a',
      releaseNotes: '修复上传',
      publishedAt: '2026-12-13T00:00:00Z',
      downloadUrl: '/x',
      externalUrl: externalUrl,
    ),
  );
}

Future<void> _openDialog(
  WidgetTester tester,
  UpdateService service,
  AppReleaseStatus status,
) async {
  await tester.pumpWidget(MaterialApp(
    home: Builder(
      builder: (context) => Scaffold(
        body: ElevatedButton(
          onPressed: () => showUpdateDialog(
            context,
            service: service,
            status: status,
          ),
          child: const Text('open'),
        ),
      ),
    ),
  ));
  await tester.tap(find.text('open'));
  await tester.pumpAndSettle();
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('normal dialog shows version and notes', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final service = _FakeUpdateService(
      UpdatePreferences(await SharedPreferences.getInstance()),
    );
    await _openDialog(tester, service, _status(platform: 'android'));
    expect(find.textContaining('1.3.1'), findsOneWidget);
    expect(find.textContaining('修复上传'), findsOneWidget);
    expect(find.text('稍后'), findsOneWidget);
  });

  testWidgets('successful download closes the update dialog and installs',
      (tester) async {
    SharedPreferences.setMockInitialValues({});
    final service = _FakeUpdateService(
      UpdatePreferences(await SharedPreferences.getInstance()),
    );
    await _openDialog(tester, service, _status(platform: 'android'));

    await tester.tap(find.text('立即更新'));
    await tester.pumpAndSettle();

    expect(service.installed, isTrue);
    expect(find.textContaining('发现新版本'), findsNothing);
    expect(find.text('正在下载安装包'), findsNothing);
  });

  testWidgets('failed download keeps the dialog open for a retry',
      (tester) async {
    SharedPreferences.setMockInitialValues({});
    final service = _FakeUpdateService(
      UpdatePreferences(await SharedPreferences.getInstance()),
      failDownload: true,
    );
    await _openDialog(tester, service, _status(platform: 'android'));

    await tester.tap(find.text('立即更新'));
    await tester.pumpAndSettle();

    expect(service.installed, isFalse);
    expect(find.textContaining('发现新版本'), findsOneWidget);
    expect(find.textContaining('安装包校验失败'), findsOneWidget);
  });

  testWidgets('ios opens the store and closes the dialog', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final service = _FakeUpdateService(
      UpdatePreferences(await SharedPreferences.getInstance()),
    );
    await _openDialog(
      tester,
      service,
      _status(platform: 'ios', externalUrl: 'https://example.com/app'),
    );

    await tester.tap(find.text('立即更新'));
    await tester.pumpAndSettle();

    expect(service.storeOpened, isTrue);
    expect(find.textContaining('发现新版本'), findsNothing);
  });
}
