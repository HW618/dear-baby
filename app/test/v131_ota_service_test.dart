import 'dart:convert';
import 'dart:io';

import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/update/app_release.dart';
import 'package:dear_baby/core/update/update_preferences.dart';
import 'package:dear_baby/core/update/update_service.dart';

void main() {
  late HttpServer server;
  late String baseUrl;

  setUp(() async {
    server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    baseUrl = 'http://127.0.0.1:${server.port}';
    server.listen((request) async {
      request.response.headers.contentType = ContentType.json;
      request.response.write(jsonEncode({
        'platform': 'android',
        'channel': 'stable',
        'min_supported_version': '1.3.0',
        'mandatory': false,
        'update_available': true,
        'latest': {
          'id': 'r1',
          'version': '1.3.1',
          'build_number': 4,
          'size_bytes': 10,
          'sha256': List.filled(64, 'a').join(),
          'release_notes': 'notes',
          'published_at': '2026-12-13T00:00:00Z',
          'download_url': '/api/v1/public/app-releases/r1/download',
        },
      }));
      await request.response.close();
    });
  });

  tearDown(() async => server.close(force: true));

  test('check parses server manifest', () async {
    SharedPreferences.setMockInitialValues({});
    final svc = UpdateService(
      dio: Dio(),
      baseUrlProvider: () => baseUrl,
      preferences: UpdatePreferences(await SharedPreferences.getInstance()),
      currentVersion: () => const AppVersion('1.3.0', 3),
    );
    final status = await svc.check();
    expect(status, isNotNull);
    expect(status!.updateAvailable, isTrue);
    expect(status.latest!.buildNumber, 4);
  });
}
