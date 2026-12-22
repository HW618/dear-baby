import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:connectivity_plus/connectivity_plus.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/config/server_profile.dart';
import 'package:dear_baby/core/config/server_profile_store.dart';
import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/network/server_certificate.dart';
import 'package:dear_baby/core/network/server_endpoint_resolver.dart';
import 'package:dear_baby/core/network/server_info.dart';
import 'package:dear_baby/core/network/server_tls_policy.dart';
import 'package:dear_baby/core/storage/certificate_pin_store.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/features/family/settings_page.dart';
import 'package:dear_baby/features/server/server_connect_page.dart';
import 'package:dear_baby/features/server/server_network_page.dart';

const _fpA = 'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA';
const _fpB = 'BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB';
const _lanOrigin = 'https://192.168.1.50:8443';
const _wanOrigin = 'https://baby.example.com';
const _serverId = 'srv_test_000001';

ServerCertificateInfo _certFor(String origin, String fingerprint) {
  final uri = Uri.parse(origin);
  return ServerCertificateInfo(
    host: uri.host,
    port: uri.hasPort ? uri.port : 443,
    endpointOrigin: origin,
    subject: 'CN=baby.local',
    issuer: 'CN=家庭自签 CA',
    notBefore: DateTime(2026, 1, 1),
    notAfter: DateTime(2028, 1, 1),
    fingerprint: normalizeCertificateFingerprint(fingerprint),
    subjectAltNames: const ['baby.local', '192.168.1.50'],
  );
}

ServerInfo _info({bool setupRequired = false}) {
  return ServerInfo(
    serverId: _serverId,
    displayName: '亲亲宝贝家庭服务器',
    serverVersion: '1.5.0',
    apiVersion: 'v1',
    minAppVersion: '1.3.0',
    setupRequired: setupRequired,
    setupUrl: setupRequired ? '/setup' : null,
    backends: const ServerBackends(),
    capabilities: const ServerCapabilities(tusUpload: true, videoAlbum: true),
    endpoints: const [],
  );
}

/// Simulates the OS TLS gate: HTTPS only answers when the policy accepts the
/// presented fingerprint for that exact origin.
class _GateProbe {
  _GateProbe(this.policy);

  final ServerTlsPolicy policy;
  bool setupRequired = false;
  String presentedFingerprint = _fpA;

  Future<ServerInfo> call(String url, Duration _) async {
    if (!url.startsWith('https://')) {
      return _info(setupRequired: setupRequired);
    }
    final cert = _certFor(url, presentedFingerprint);
    if (policy.shouldAccept(origin: url, fingerprint: cert.fingerprint)) {
      return _info(setupRequired: setupRequired);
    }
    throw ServerCertificateUntrustedException(
      certificate: cert,
      endpointOrigin: url,
      expectedFingerprint: policy.pinForOrigin(url)?.fingerprint,
    );
  }
}

Uint8List _tlv(int tag, List<int> content) {
  final out = <int>[tag];
  if (content.length < 128) {
    out.add(content.length);
  } else if (content.length < 256) {
    out.addAll([0x81, content.length]);
  } else {
    out.addAll([0x82, (content.length >> 8) & 0xff, content.length & 0xff]);
  }
  out.addAll(content);
  return Uint8List.fromList(out);
}

Uint8List _seq(List<List<int>> children) =>
    _tlv(0x30, children.expand((c) => c).toList());

/// Advances real async work (platform channels behind secure storage) while
/// pumping frames; pumpAndSettle alone hangs in the fake-async zone.
Future<void> _settle(WidgetTester tester, {int rounds = 30}) async {
  for (var i = 0; i < rounds; i++) {
    await tester.runAsync(
      () => Future<void>.delayed(const Duration(milliseconds: 20)),
    );
    await tester.pump(const Duration(milliseconds: 50));
  }
}

void _usePhoneSurface(WidgetTester tester) {
  tester.view.physicalSize = const Size(1080, 2400);
  tester.view.devicePixelRatio = 3;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);
}

Future<void> _tapVisible(WidgetTester tester, Finder finder) async {
  await tester.ensureVisible(finder);
  await _settle(tester, rounds: 8);
  await tester.tap(finder);
  await _settle(tester);
}

Future<AppStore> _loadedStore({
  required ServerTlsPolicy policy,
  required _GateProbe probe,
}) async {
  final store = AppStore(
    enableRemote: true,
    connectivityStream: const Stream<List<ConnectivityResult>>.empty(),
    serverInfoProbe: probe.call,
    tlsPolicy: policy,
  );
  await store.load();
  return store;
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  group('certificate fingerprint and SAN parsing', () {
    test('formats and normalizes SHA-256 fingerprints', () {
      final hex = certificateFingerprintForDer(utf8.encode('abc'));
      expect(
        hex,
        'BA7816BF8F01CFEA414140DE5DAE2223B00361A396177A9CB410FF61F20015AD',
      );
      final formatted = formatCertificateFingerprint(hex);
      expect(formatted, startsWith('BA:78:16:BF:'));
      expect(normalizeCertificateFingerprint(formatted), hex);
      expect(normalizeCertificateFingerprint('aa-bb cc'), 'AABBCC');
    });

    test('extracts SAN DNS and IP names from DER extensions', () {
      final sanValue = _seq([
        _tlv(0x82, ascii.encode('baby.local')),
        _tlv(0x87, [192, 168, 1, 50]),
      ]);
      final extension = _seq([
        _tlv(0x06, [0x55, 0x1d, 0x11]),
        _tlv(0x04, sanValue),
      ]);
      final extensions = _seq([extension]);
      final tbs = _seq([
        _tlv(0xa0, _tlv(0x02, [1])),
        _tlv(0x02, [7]),
        _seq([]),
        _seq([]),
        _seq([]),
        _seq([]),
        _seq([]),
        _tlv(0xa3, extensions),
      ]);
      final cert = _seq([
        tbs,
        _seq([]),
        _tlv(0x03, [0, 1, 2]),
      ]);
      expect(
        extractCertificateSubjectAltNames(cert),
        ['baby.local', '192.168.1.50'],
      );
      expect(extractCertificateSubjectAltNames([1, 2, 3]), isEmpty);
    });

    test('pins round-trip through JSON without losing endpoint scope', () {
      final pin = CertificatePin(
        serverId: _serverId,
        endpointOrigin: _lanOrigin,
        fingerprint: _fpA,
        certificate: _certFor(_lanOrigin, _fpA),
      );
      final restored = CertificatePin.fromJson(pin.toJson());
      expect(restored.serverId, _serverId);
      expect(restored.endpointOrigin, _lanOrigin);
      expect(restored.fingerprint, _fpA);
      expect(restored.certificate.sanText, contains('baby.local'));
      expect(restored.certificate.formattedFingerprint, startsWith('AA:AA:'));
    });
  });

  group('endpoint-scoped TLS policy', () {
    test('pinning LAN never relaxes WAN validation', () {
      final policy = ServerTlsPolicy();
      policy.addPin(
        CertificatePin(
          serverId: _serverId,
          endpointOrigin: _lanOrigin,
          fingerprint: _fpA,
          certificate: _certFor(_lanOrigin, _fpA),
        ),
      );
      expect(
        policy.shouldAccept(origin: _lanOrigin, fingerprint: _fpA),
        isTrue,
      );
      expect(
        policy.shouldAccept(origin: _lanOrigin, fingerprint: _fpB),
        isFalse,
      );
      // Same server, same fingerprint, different (public) endpoint: blocked.
      expect(
        policy.shouldAccept(origin: _wanOrigin, fingerprint: _fpA),
        isFalse,
      );
      expect(policy.hasPinForServer(_serverId), isTrue);
      expect(policy.pinFor(_serverId, _wanOrigin), isNull);
    });

    test('temporary approval is origin-scoped and in-memory only', () {
      final policy = ServerTlsPolicy();
      policy.setPending(_certFor(_lanOrigin, _fpA));
      expect(
        policy.shouldAccept(origin: _lanOrigin, fingerprint: _fpA),
        isTrue,
      );
      expect(
        policy.shouldAccept(origin: _wanOrigin, fingerprint: _fpA),
        isFalse,
      );
      expect(policy.persistedPins, isEmpty);
      policy.clearPending(_lanOrigin);
      expect(
        policy.shouldAccept(origin: _lanOrigin, fingerprint: _fpA),
        isFalse,
      );
    });

    test('changed detection compares presented vs expected fingerprint', () {
      final changed = ServerCertificateUntrustedException(
        certificate: _certFor(_lanOrigin, _fpB),
        endpointOrigin: _lanOrigin,
        expectedFingerprint: _fpA,
      );
      expect(changed.isFingerprintChanged, isTrue);
      final firstConnect = ServerCertificateUntrustedException(
        certificate: _certFor(_lanOrigin, _fpA),
        endpointOrigin: _lanOrigin,
      );
      expect(firstConnect.isFingerprintChanged, isFalse);
    });

    test('pin store persists pins across store instances', () async {
      SharedPreferences.setMockInitialValues({});
      final prefs = await SharedPreferences.getInstance();
      final pin = CertificatePin(
        serverId: _serverId,
        endpointOrigin: _lanOrigin,
        fingerprint: _fpA,
        certificate: _certFor(_lanOrigin, _fpA),
      );
      await CertificatePinStore(prefs).saveAll([pin]);
      final loaded = await CertificatePinStore(prefs).loadAll();
      expect(loaded.single.fingerprint, _fpA);
      expect(loaded.single.endpointOrigin, _lanOrigin);
    });
  });

  group('resolver certificate surfacing', () {
    ServerProfile profile() => ServerProfile(
          serverId: _serverId,
          displayName: '家',
          lanUrl: _lanOrigin,
          wanUrl: _wanOrigin,
          addedAt: DateTime(2026, 12, 21),
        );

    test('throws the certificate block when no endpoint is healthy', () async {
      final resolver = ServerEndpointResolver(
        probe: (url, _) async => throw ServerCertificateUntrustedException(
          certificate: _certFor(url, _fpA),
          endpointOrigin: url,
        ),
      );
      await expectLater(
        resolver.resolve(profile()),
        throwsA(isA<ServerCertificateUntrustedException>()),
      );
      expect(
        resolver.lastProbes.every((p) => p.certificateError != null),
        isTrue,
      );
    });

    test('fails over to a healthy WAN while keeping the LAN cert block', () async {
      final resolver = ServerEndpointResolver(
        probe: (url, _) async {
          if (url == _lanOrigin) {
            throw ServerCertificateUntrustedException(
              certificate: _certFor(url, _fpB),
              endpointOrigin: url,
              expectedFingerprint: _fpA,
            );
          }
          return _info();
        },
      );
      final resolution = await resolver.resolve(profile());
      expect(resolution.activeBaseUrl, _wanOrigin);
      expect(
        resolution.probes
            .firstWhere((p) => p.candidate.url == _lanOrigin)
            .certificateError
            ?.isFingerprintChanged,
        isTrue,
      );
    });
  });

  group('two-stage first connection in AppStore', () {
    test('temp trust probes setup, pin persists only on save', () async {
      SharedPreferences.setMockInitialValues({});
      final policy = ServerTlsPolicy();
      final gate = _GateProbe(policy);
      final store = await _loadedStore(policy: policy, probe: gate);

      // QR/manual input alone must not create any trust.
      final payload = ServerUrlPolicy.parseServerLink(
        'dearbaby://server?v=1&id=$_serverId'
        '&lan=${Uri.encodeQueryComponent(_lanOrigin)}',
      );
      expect(payload, isNotNull);
      expect(policy.persistedPins, isEmpty);
      expect(policy.pendingFor(_lanOrigin), isNull);

      final draft = const ServerProfileDraft(manualUrl: _lanOrigin);
      ServerCertificateUntrustedException? blocked;
      try {
        await store.probeServer(draft);
        fail('expected certificate block');
      } on ServerCertificateUntrustedException catch (e) {
        blocked = e;
      }
      expect(blocked, isNotNull);
      expect(blocked.isFingerprintChanged, isFalse);
      expect(store.certificateError, blocked);
      expect(policy.persistedPins, isEmpty);
      expect(policy.pendingFor(_lanOrigin), isNull);

      // Stage one: temporary approval only lets server-info through.
      store.trustCertificateTemporarily(blocked.certificate);
      expect(policy.pendingFor(_lanOrigin), isNotNull);
      expect(policy.persistedPins, isEmpty);

      gate.setupRequired = true;
      final setupResolution = await store.probeServer(draft);
      expect(setupResolution.info.setupRequired, isTrue);
      // Initialization gate: nothing pinned before identity + save.
      expect(policy.persistedPins, isEmpty);

      gate.setupRequired = false;
      final resolution = await store.probeServer(draft);
      expect(policy.persistedPins, isEmpty);
      await store.saveServerResolution(
        resolution,
        certificateToPin: blocked.certificate,
      );
      final pin = policy.pinFor(_serverId, _lanOrigin);
      expect(pin?.fingerprint, _fpA);
      expect(policy.pendingFor(_lanOrigin), isNull);
      expect(store.hasUnverifiedCertificateEndpoint, isTrue);
      expect(store.activeCertificatePin?.fingerprint, _fpA);

      final prefs = await SharedPreferences.getInstance();
      final reloaded = await CertificatePinStore(prefs).loadAll();
      expect(reloaded.single.fingerprint, _fpA);
      store.dispose();
    });

    test('rotation blocks, explicit re-trust pins the new fingerprint', () async {
      SharedPreferences.setMockInitialValues({});
      final policy = ServerTlsPolicy();
      final gate = _GateProbe(policy);
      final store = await _loadedStore(policy: policy, probe: gate);
      final draft = const ServerProfileDraft(manualUrl: _lanOrigin);
      late ServerCertificateUntrustedException blocked;
      try {
        await store.probeServer(draft);
      } on ServerCertificateUntrustedException catch (e) {
        blocked = e;
      }
      store.trustCertificateTemporarily(blocked.certificate);
      final resolution = await store.probeServer(draft);
      await store.saveServerResolution(
        resolution,
        certificateToPin: blocked.certificate,
      );

      gate.presentedFingerprint = _fpB;
      await expectLater(
        store.refreshActiveServer(),
        throwsA(
          isA<ServerCertificateUntrustedException>()
              .having((e) => e.isFingerprintChanged, 'changed', isTrue)
              .having((e) => e.expectedFingerprint, 'expected', _fpA)
              .having(
                (e) => e.certificate.fingerprint,
                'presented',
                _fpB,
              ),
        ),
      );
      expect(store.certificateError?.isFingerprintChanged, isTrue);
      expect(store.serverConnectionLabel, contains('证书已变更'));
      // Old pin still in force until the user explicitly re-trusts.
      expect(policy.pinFor(_serverId, _lanOrigin)?.fingerprint, _fpA);

      final refreshed = await store.approveCertificateForActiveServer();
      expect(refreshed, isNotNull);
      expect(policy.pinFor(_serverId, _lanOrigin)?.fingerprint, _fpB);
      expect(store.certificateError, isNull);
      store.dispose();
    });

    test('disabling the pin re-probes and blocks instead of faking trust', () async {
      SharedPreferences.setMockInitialValues({});
      final policy = ServerTlsPolicy();
      final gate = _GateProbe(policy);
      final store = await _loadedStore(policy: policy, probe: gate);
      final draft = const ServerProfileDraft(manualUrl: _lanOrigin);
      late ServerCertificateUntrustedException blocked;
      try {
        await store.probeServer(draft);
      } on ServerCertificateUntrustedException catch (e) {
        blocked = e;
      }
      store.trustCertificateTemporarily(blocked.certificate);
      final resolution = await store.probeServer(draft);
      await store.saveServerResolution(
        resolution,
        certificateToPin: blocked.certificate,
      );
      expect(store.hasUnverifiedCertificateEndpoint, isTrue);

      await expectLater(
        store.disableCertificatePin(_lanOrigin),
        throwsA(
          isA<ServerCertificateUntrustedException>()
              .having((e) => e.isFingerprintChanged, 'changed', isFalse),
        ),
      );
      expect(policy.persistedPins, isEmpty);
      expect(store.hasUnverifiedCertificateEndpoint, isFalse);
      expect(store.certificateError?.isFingerprintChanged, isFalse);
      expect(store.serverConnectionLabel, 'HTTPS 证书不受信任');
      expect(store.serverConnectionLabel, isNot(contains('系统可信')));
      store.dispose();
    });

    test('HTTP endpoints never gain certificate facts', () async {
      SharedPreferences.setMockInitialValues({});
      final policy = ServerTlsPolicy();
      final gate = _GateProbe(policy);
      final store = await _loadedStore(policy: policy, probe: gate);
      expect(store.activeCertificate, isNull);
      final resolution = await store.probeServer(
        const ServerProfileDraft(manualUrl: 'http://192.168.1.50:8080'),
        allowPlainHttp: true,
      );
      expect(resolution.info.serverId, _serverId);
      expect(policy.certificateForOrigin('http://192.168.1.50:8080'), isNull);
      store.dispose();
    });
  });

  group('connect page certificate flow (widget)', () {
    testWidgets('shows cert card, safe-primary order, cancel-focused confirm, '
        'identity before pinning', (tester) async {
      _usePhoneSurface(tester);
      SharedPreferences.setMockInitialValues({});
      final policy = ServerTlsPolicy();
      final gate = _GateProbe(policy);
      late AppStore store;
      await tester.runAsync(() async {
        store = await _loadedStore(policy: policy, probe: gate);
      });

      await tester.pumpWidget(
        StoreProvider(
          store: store,
          child: MaterialApp(
            home: Builder(
              builder: (context) => Scaffold(
                body: TextButton(
                  onPressed: () => Navigator.of(context).push(
                    MaterialPageRoute<void>(
                      builder: (_) => ServerConnectPage(
                        testScanOverride: () async => _lanOrigin,
                      ),
                    ),
                  ),
                  child: const Text('open-connect'),
                ),
              ),
            ),
          ),
        ),
      );
      await tester.tap(find.text('open-connect'));
      await _settle(tester);
      await tester.tap(find.text('扫描连接二维码'));
      await _settle(tester);

      expect(find.text('HTTPS 证书不受信任'), findsOneWidget);
      expect(find.text('返回检查地址'), findsOneWidget);
      expect(find.text('了解风险并继续'), findsOneWidget);
      expect(find.text('复制指纹'), findsOneWidget);
      expect(find.byIcon(Icons.warning_amber_rounded), findsWidgets);
      final primary = tester.getTopLeft(find.text('返回检查地址'));
      final secondary = tester.getTopLeft(find.text('了解风险并继续'));
      expect(primary.dx, lessThan(secondary.dx));
      final primaryButton = tester.getSize(
        find.widgetWithText(FilledButton, '返回检查地址'),
      );
      expect(primaryButton.height, greaterThanOrEqualTo(48));
      final fingerprintFinder = find.byWidgetPredicate(
        (w) =>
            w is SelectableText &&
            w.data == _certFor(_lanOrigin, _fpA).formattedFingerprint,
      );
      expect(fingerprintFinder, findsOneWidget);
      final fingerprintWidget = tester.widget<SelectableText>(fingerprintFinder);
      expect(fingerprintWidget.style?.fontSize, greaterThanOrEqualTo(11));

      await _tapVisible(tester, find.text('了解风险并继续'));
      expect(find.text('跳过 HTTPS 证书校验？'), findsOneWidget);
      expect(find.text('仍然跳过证书校验'), findsOneWidget);
      final cancel = tester.widget<TextButton>(
        find.widgetWithText(TextButton, '取消'),
      );
      expect(cancel.autofocus, isTrue);
      await tester.tap(find.text('取消'));
      await _settle(tester);
      expect(policy.pendingFor(_lanOrigin), isNull);
      expect(policy.persistedPins, isEmpty);

      await _tapVisible(tester, find.text('了解风险并继续'));
      await tester.tap(find.text('仍然跳过证书校验'));
      await _settle(tester);

      expect(find.text('这是你们家的服务器吗？'), findsOneWidget);
      expect(find.textContaining('当前连接未校验证书'), findsWidgets);
      expect(policy.persistedPins, isEmpty);

      await _tapVisible(tester, find.text('保存并继续'));
      expect(find.text('open-connect'), findsOneWidget);
      expect(policy.pinFor(_serverId, _lanOrigin)?.fingerprint, _fpA);
      store.dispose();
    });
  });

  group('server network page states (widget)', () {
    Future<AppStore> seededStore({
      required String lanUrl,
      CertificatePin? pin,
    }) async {
      SharedPreferences.setMockInitialValues({});
      final prefs = await SharedPreferences.getInstance();
      final profileStore = ServerProfileStore(prefs);
      await profileStore.load();
      await profileStore.upsert(
        ServerProfile(
          serverId: _serverId,
          displayName: '家庭服务器',
          lanUrl: lanUrl,
          addedAt: DateTime(2026, 12, 21),
        ),
      );
      await profileStore.setActive(_serverId);
      if (pin != null) {
        await CertificatePinStore(prefs).saveAll([pin]);
      }
      final policy = ServerTlsPolicy();
      final gate = _GateProbe(policy);
      final store = await _loadedStore(policy: policy, probe: gate);
      return store;
    }

    testWidgets('pinned https shows risk strip and exactly one re-detect',
        (tester) async {
      _usePhoneSurface(tester);
      final pin = CertificatePin(
        serverId: _serverId,
        endpointOrigin: _lanOrigin,
        fingerprint: _fpA,
        certificate: _certFor(_lanOrigin, _fpA),
      );
      late AppStore store;
      await tester.runAsync(() async {
        store = await seededStore(lanUrl: _lanOrigin, pin: pin);
      });
      await tester.pumpWidget(
        MaterialApp(
          home: StoreProvider(store: store, child: const ServerNetworkPage()),
        ),
      );
      await _settle(tester);

      expect(
        find.textContaining('当前连接未校验证书 · 仅信任此端点指纹'),
        findsOneWidget,
      );
      expect(find.text('未校验证书'), findsWidgets);
      expect(find.text('查看证书详情'), findsOneWidget);
      expect(find.text('关闭跳过校验'), findsOneWidget);
      expect(find.text('重新检测'), findsOneWidget);
      expect(store.hasUnverifiedCertificateEndpoint, isTrue);

      await _tapVisible(tester, find.text('查看证书详情'));
      expect(find.text('HTTPS 证书详情'), findsOneWidget);
      await tester.tap(find.text('复制指纹'));
      await _settle(tester);
      store.dispose();
    });

    testWidgets('http hides certificate card and detail entry', (tester) async {
      _usePhoneSurface(tester);
      late AppStore store;
      await tester.runAsync(() async {
        store = await seededStore(lanUrl: 'http://192.168.1.50:8080');
      });
      await tester.pumpWidget(
        MaterialApp(
          home: StoreProvider(store: store, child: const ServerNetworkPage()),
        ),
      );
      await _settle(tester);

      expect(find.text('内网直连 · 非加密'), findsOneWidget);
      expect(find.text('查看证书详情'), findsNothing);
      expect(find.textContaining('CN='), findsNothing);
      expect(find.text('HTTPS 证书'), findsNothing);
      store.dispose();
    });

    testWidgets('settings row shows unverified badge when pinned',
        (tester) async {
      _usePhoneSurface(tester);
      final pin = CertificatePin(
        serverId: _serverId,
        endpointOrigin: _lanOrigin,
        fingerprint: _fpA,
        certificate: _certFor(_lanOrigin, _fpA),
      );
      late AppStore store;
      await tester.runAsync(() async {
        store = await seededStore(lanUrl: _lanOrigin, pin: pin);
      });
      await tester.pumpWidget(
        MaterialApp(
          home: StoreProvider(store: store, child: const SettingsPage()),
        ),
      );
      await _settle(tester);
      expect(find.text('未校验证书'), findsOneWidget);
      store.dispose();
    });
  });

  group('client red lines', () {
    test('no backup/export/webdav entries and no user-facing 喂奶', () {
      const forbidden = ['备份中心', '完整导出', '个人 WebDAV', '客户端加密'];
      final files = [
        for (final entity in Directory('lib/features/server').listSync())
          if (entity is File && entity.path.endsWith('.dart')) entity.path,
        'lib/features/family/settings_page.dart',
        'lib/features/auth/login_page.dart',
      ];
      expect(files, isNotEmpty);
      for (final path in files) {
        final source = File(path).readAsStringSync();
        for (final term in forbidden) {
          expect(source.contains(term), isFalse,
              reason: '$term must not appear in $path');
        }
        expect(source.contains('喂奶'), isFalse,
            reason: 'user-facing 喂奶 must not appear in $path');
        expect(source.contains('§6.'), isFalse,
            reason: 'section numbers must not appear in $path');
      }
      // Settings page keeps the parent-facing 喂养 wording.
      final settings = File('lib/features/family/settings_page.dart')
          .readAsStringSync();
      expect(settings.contains('喂养'), isTrue);
    });
  });
}
