import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/update/apk_downloader.dart';
import 'package:dear_baby/core/update/app_release.dart';
import 'package:dear_baby/core/update/update_preferences.dart';
import 'package:dear_baby/core/update/update_service.dart';

class _JsonAdapter implements HttpClientAdapter {
  _JsonAdapter(this.body);

  final String body;
  RequestOptions? last;

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    last = options;
    return ResponseBody.fromString(body, 200, headers: {
      Headers.contentTypeHeader: [Headers.jsonContentType],
    });
  }

  @override
  void close({bool force = false}) {}
}

class _RecordingDownloader extends ApkDownloader {
  _RecordingDownloader() : super(Dio());

  Uri? uri;

  @override
  Future<File> download({
    required Uri uri,
    required Directory directory,
    required String fileName,
    required String sha256,
    required int sizeBytes,
    void Function(int received, int total)? onProgress,
    CancelToken? cancelToken,
  }) async {
    this.uri = uri;
    return File('${directory.path}/$fileName');
  }
}

AppReleaseInfo _release({String downloadUrl = '/x'}) => AppReleaseInfo(
      id: 'r1',
      version: '1.3.1',
      buildNumber: 4,
      sizeBytes: 100,
      sha256: List.filled(64, 'a').join(),
      releaseNotes: 'notes',
      publishedAt: '2026-12-13T00:00:00Z',
      downloadUrl: downloadUrl,
    );

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('compareReleaseVersion prefers build number', () {
    expect(compareReleaseVersion('1.3.0', 4, '1.3.0', 3), greaterThan(0));
    expect(compareReleaseVersion('1.4.0', 3, '1.3.9', 3), greaterThan(0));
    expect(compareReleaseVersion('1.3.0', 3, '1.3.0', 3), 0);
  });

  test('iOS compares by semantic version, Android by build number', () {
    expect(
      compareReleaseVersionFor('ios', '1.3.1', 1, '1.3.0', 5),
      greaterThan(0),
    );
    expect(
      compareReleaseVersionFor('android', '1.3.1', 1, '1.3.0', 5),
      lessThan(0),
    );
  });

  test('AppReleaseStatus parses manifest', () {
    final status = AppReleaseStatus.fromJson({
      'platform': 'android',
      'channel': 'stable',
      'min_supported_version': '1.3.0',
      'mandatory': false,
      'update_available': true,
      'latest': {
        'id': 'r1',
        'version': '1.3.1',
        'build_number': 4,
        'size_bytes': 100,
        'sha256': List.filled(64, 'a').join(),
        'release_notes': 'notes',
        'published_at': '2026-12-13T00:00:00Z',
        'download_url': '/api/v1/public/app-releases/r1/download',
      },
    });
    expect(status.updateAvailable, isTrue);
    expect(status.latest!.version, '1.3.1');
    expect(status.latest!.sizeBytes, 100);
  });

  test('UpdatePreferences default to auto check enabled', () async {
    SharedPreferences.setMockInitialValues({});
    final prefs = UpdatePreferences(await SharedPreferences.getInstance());
    expect(prefs.autoCheck, isTrue);
    await prefs.setAutoCheck(false);
    expect(prefs.autoCheck, isFalse);
  });

  test('check sends the requested platform and parses the manifest', () async {
    SharedPreferences.setMockInitialValues({});
    final dio = Dio();
    final adapter = _JsonAdapter(jsonEncode({
      'platform': 'ios',
      'channel': 'stable',
      'min_supported_version': '1.3.0',
      'mandatory': false,
      'update_available': true,
      'latest': {
        'id': 'r2',
        'version': '1.3.1',
        'build_number': 4,
        'release_notes': 'notes',
        'published_at': '2026-12-13T00:00:00Z',
        'external_url': 'https://example.com/app',
      },
    }));
    dio.httpClientAdapter = adapter;
    final service = UpdateService(
      dio: dio,
      baseUrlProvider: () => 'http://server:8080',
      preferences: UpdatePreferences(await SharedPreferences.getInstance()),
      currentVersion: () => const AppVersion('1.3.0', 3),
    );

    final status = await service.check(platform: 'ios');

    expect(status?.platform, 'ios');
    expect(adapter.last!.uri.path, '/api/v1/public/app-releases/latest');
    expect(adapter.last!.queryParameters['platform'], 'ios');
    expect(adapter.last!.queryParameters['current_version'], '1.3.0');
    expect(adapter.last!.queryParameters['current_build'], 3);
  });

  test('check degrades to null on a malformed manifest', () async {
    SharedPreferences.setMockInitialValues({});
    final dio = Dio()..httpClientAdapter = _JsonAdapter('{not json');
    final service = UpdateService(
      dio: dio,
      baseUrlProvider: () => 'http://server:8080',
      preferences: UpdatePreferences(await SharedPreferences.getInstance()),
      currentVersion: () => const AppVersion('1.3.0', 3),
    );

    expect(await service.check(), isNull);
  });

  test('download resolves the manifest path against the active server',
      () async {
    SharedPreferences.setMockInitialValues({});
    final downloader = _RecordingDownloader();
    final service = UpdateService(
      dio: Dio(),
      baseUrlProvider: () => 'http://server:8080',
      preferences: UpdatePreferences(await SharedPreferences.getInstance()),
      currentVersion: () => const AppVersion('1.3.0', 3),
      downloader: downloader,
      updateDirectory: () async => Directory.systemTemp,
    );

    await service.download(
      _release(downloadUrl: '/api/v1/public/app-releases/r1/download'),
    );

    expect(
      downloader.uri.toString(),
      'http://server:8080/api/v1/public/app-releases/r1/download',
    );
  });

  test('download rejects an empty manifest URL before touching the network',
      () async {
    SharedPreferences.setMockInitialValues({});
    final downloader = _RecordingDownloader();
    final service = UpdateService(
      dio: Dio(),
      baseUrlProvider: () => 'http://server:8080',
      preferences: UpdatePreferences(await SharedPreferences.getInstance()),
      currentVersion: () => const AppVersion('1.3.0', 3),
      downloader: downloader,
      updateDirectory: () async => Directory.systemTemp,
    );

    await expectLater(
      service.download(_release(downloadUrl: '')),
      throwsA(isA<ApkDownloadException>()),
    );
    expect(downloader.uri, isNull);
  });
}
