import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/config/app_config.dart';
import 'package:dear_baby/core/config/server_profile.dart';
import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/network/api_client.dart';
import 'package:dear_baby/core/network/server_tls_policy.dart';
import 'package:dear_baby/core/storage/certificate_pin_store.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  tearDown(() {
    debugDefaultTargetPlatformOverride = null;
  });

  group('AppConfig.apiBaseUrl platform default', () {
    test('Android without define uses the emulator host alias', () {
      debugDefaultTargetPlatformOverride = TargetPlatform.android;
      expect(AppConfig.apiBaseUrl, 'http://10.0.2.2:8080');
    });

    test('iOS without define keeps localhost', () {
      debugDefaultTargetPlatformOverride = TargetPlatform.iOS;
      expect(AppConfig.apiBaseUrl, 'http://localhost:8080');
    });
  });

  group('ServerUrlPolicy.normalize', () {
    test('keeps IPv6 brackets in the origin', () {
      expect(
        ServerUrlPolicy.normalize('http://[::1]:8443'),
        'http://[::1]:8443',
      );
      expect(
        ServerUrlPolicy.normalize('[::1]:8443'),
        'http://[::1]:8443',
      );
    });
  });

  group('CertificatePinStore.loadAll', () {
    test('one corrupt record does not discard the other pins', () async {
      SharedPreferences.setMockInitialValues({});
      final prefs = await SharedPreferences.getInstance();
      final good = {
        'server_id': 'srv_good',
        'endpoint_origin': 'https://baby.example.com',
        'fingerprint':
            'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA',
        'certificate': {
          'host': 'baby.example.com',
          'port': 443,
          'endpoint_origin': 'https://baby.example.com',
          'subject': 'CN=baby.example.com',
          'issuer': 'CN=test',
          'san': ['baby.example.com'],
          'not_before': '2026-01-01T00:00:00.000',
          'not_after': '2028-01-01T00:00:00.000',
          'fingerprint':
              'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA',
        },
      };
      final corrupt = {
        'server_id': 'srv_bad',
        'endpoint_origin': 'https://bad.example.com',
        'fingerprint':
            'BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB',
        'certificate': {
          'host': 'bad.example.com',
          // A restored older payload can carry the wrong JSON type here;
          // ServerCertificateInfo.fromJson throws on the cast.
          'port': '443',
          'endpoint_origin': 'https://bad.example.com',
          'subject': 'CN=bad.example.com',
          'issuer': 'CN=test',
          'san': <String>[],
          'not_before': '2026-01-01T00:00:00.000',
          'not_after': '2028-01-01T00:00:00.000',
          'fingerprint':
              'BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB',
        },
      };
      await prefs.setString(
        'dear_baby_cert_pins_fallback_v1',
        jsonEncode([corrupt, good]),
      );

      final pins = await CertificatePinStore(prefs).loadAll();

      expect(pins, hasLength(1));
      expect(pins.single.serverId, 'srv_good');
      expect(pins.single, isA<CertificatePin>());
    });
  });

  group('endpoint fallback without a saved profile', () {
    test('AppStore resolves media against the compile-time base URL', () async {
      debugDefaultTargetPlatformOverride = TargetPlatform.android;
      SharedPreferences.setMockInitialValues({});
      final store = AppStore();
      await store.load();

      expect(store.activeServerBaseUrl, AppConfig.apiBaseUrl);
      expect(
        store.resolveMediaUrl('/api/v1/media/babies/a.jpg'),
        '${AppConfig.apiBaseUrl}/api/v1/media/babies/a.jpg',
      );
    });

    test('ApiClient empty base URL falls back to AppConfig', () {
      debugDefaultTargetPlatformOverride = TargetPlatform.android;
      expect(ApiClient(baseUrl: '').baseUrl, AppConfig.apiBaseUrl);
      expect(ApiClient(baseUrl: '  ').baseUrl, AppConfig.apiBaseUrl);
    });
  });
}
