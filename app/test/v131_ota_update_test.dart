import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/update/app_release.dart';
import 'package:dear_baby/core/update/update_preferences.dart';

void main() {
  test('compareReleaseVersion prefers build number', () {
    expect(compareReleaseVersion('1.3.0', 4, '1.3.0', 3), greaterThan(0));
    expect(compareReleaseVersion('1.4.0', 3, '1.3.9', 3), greaterThan(0));
    expect(compareReleaseVersion('1.3.0', 3, '1.3.0', 3), 0);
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

  test('UpdatePreferences default to enabled', () async {
    SharedPreferences.setMockInitialValues({});
    final prefs = UpdatePreferences(await SharedPreferences.getInstance());
    expect(prefs.autoCheck, isTrue);
    expect(prefs.wifiOnly, isTrue);
    await prefs.setWifiOnly(false);
    expect(prefs.wifiOnly, isFalse);
  });
}
