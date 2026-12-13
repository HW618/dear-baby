import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/config/server_profile.dart';
import 'package:dear_baby/core/config/server_profile_store.dart';
import 'package:dear_baby/core/network/api_client.dart';
import 'package:dear_baby/core/network/server_endpoint_resolver.dart';
import 'package:dear_baby/core/network/server_info.dart';
import 'package:dear_baby/core/storage/session_storage.dart';

ServerInfo _info({
  String serverId = 'srv_test_000001',
  String displayName = '亲亲宝贝家庭服务器',
  String minAppVersion = '1.3.0',
  bool setupRequired = false,
  List<ServerInfoEndpoint> endpoints = const [],
}) {
  return ServerInfo(
    serverId: serverId,
    displayName: displayName,
    serverVersion: '1.3.0',
    apiVersion: 'v1',
    minAppVersion: minAppVersion,
    setupRequired: setupRequired,
    setupUrl: setupRequired ? '/setup' : null,
    backends: const ServerBackends(),
    capabilities: const ServerCapabilities(tusUpload: true, videoAlbum: true),
    endpoints: endpoints,
  );
}

ServerProfile _profile({
  String serverId = 'srv_test_000001',
  String lan = 'http://192.168.1.50:8080',
  String wan = 'https://baby.example.com',
}) {
  return ServerProfile(
    serverId: serverId,
    displayName: '家',
    lanUrl: lan,
    wanUrl: wan,
    addedAt: DateTime(2026, 12, 12),
  );
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  group('ServerUrlPolicy', () {
    test('normalizes host:port, https paths and rejects unsupported schemes',
        () {
      expect(
        ServerUrlPolicy.normalize('192.168.1.50:8080'),
        'http://192.168.1.50:8080',
      );
      expect(
        ServerUrlPolicy.normalize('https://baby.example.com/path?x=1'),
        'https://baby.example.com',
      );
      expect(ServerUrlPolicy.normalize('ftp://baby.example.com'), isNull);
      expect(ServerUrlPolicy.normalize('   '), isNull);
    });

    test('recognizes RFC1918 and .local as private but not public hosts', () {
      expect(ServerUrlPolicy.isPrivateHost('10.0.0.2'), isTrue);
      expect(ServerUrlPolicy.isPrivateHost('172.16.3.4'), isTrue);
      expect(ServerUrlPolicy.isPrivateHost('172.32.3.4'), isFalse);
      expect(ServerUrlPolicy.isPrivateHost('192.168.1.2'), isTrue);
      expect(ServerUrlPolicy.isPrivateHost('baby.local'), isTrue);
      expect(ServerUrlPolicy.isPrivateHost('baby.example.com'), isFalse);
      expect(
        ServerUrlPolicy.isPublicPlainHttp('http://baby.example.com'),
        isTrue,
      );
      expect(
        ServerUrlPolicy.isPublicPlainHttp('http://192.168.1.50:8080'),
        isFalse,
      );
    });

    test('parses the dearbaby server deep link', () {
      final payload = ServerUrlPolicy.parseServerLink(
        'dearbaby://server?v=1&id=srv_abc_12345678&name=%E5%AE%B6%E5%BA%AD'
        '&lan=http%3A%2F%2F192.168.1.50%3A8080'
        '&wan=https%3A%2F%2Fbaby.example.com',
      );
      expect(payload, isNotNull);
      expect(payload!.serverId, 'srv_abc_12345678');
      expect(payload.displayName, '家庭');
      expect(payload.lanUrl, 'http://192.168.1.50:8080');
      expect(payload.wanUrl, 'https://baby.example.com');
      expect(ServerUrlPolicy.parseServerLink('dearbaby://server?v=1'), isNull);
    });

    test('compares dotted versions numerically', () {
      expect(compareAppVersions('1.3.0', '1.3.0'), 0);
      expect(compareAppVersions('1.3.0', '1.2.9'), greaterThan(0));
      expect(compareAppVersions('1.2.9', '1.3.0'), lessThan(0));
      expect(compareAppVersions('1.3', '1.3.0'), 0);
      expect(compareAppVersions('v1.3.0', '1.2.9'), greaterThan(0));
      expect(compareAppVersions('V1.3.0', '1.3.0'), 0);
    });
  });

  group('ServerProfile', () {
    test('round-trips JSON and deduplicates candidates in priority order', () {
      final profile = _profile().copyWith(
        lastGoodUrl: 'https://baby.example.com',
        manualUrl: ' http://192.168.1.50:8080 ',
      );
      final restored = ServerProfile.fromJson(profile.toJson());
      expect(restored.serverId, profile.serverId);
      expect(restored.displayName, profile.displayName);
      expect(restored.addedAt, profile.addedAt);

      final candidates = restored.candidates;
      // lastGood duplicates the WAN URL, so deduplication keeps it once under
      // the higher-priority `lastGood` kind.
      expect(candidates.map((c) => c.kind).toList(), [
        ServerEndpointKind.lan,
        ServerEndpointKind.lastGood,
      ]);
      expect(candidates.first.url, 'http://192.168.1.50:8080');
      expect(candidates.last.url, 'https://baby.example.com');
    });
  });

  group('ServerEndpointResolver', () {
    test('prefers a reachable LAN endpoint over WAN', () async {
      final calls = <String>[];
      final resolver = ServerEndpointResolver(
        probe: (url) async {
          calls.add(url);
          return _info();
        },
      );
      final resolution = await resolver.resolve(_profile());
      expect(resolution.activeBaseUrl, 'http://192.168.1.50:8080');
      expect(
          calls,
          containsAll([
            'http://192.168.1.50:8080',
            'https://baby.example.com',
          ]));
      expect(resolution.probes.length, 2);
      expect(resolution.info.serverId, 'srv_test_000001');
    });

    test('falls back to WAN when LAN is unreachable', () async {
      final resolver = ServerEndpointResolver(
        probe: (url) async {
          if (url.startsWith('http://192.168')) {
            throw Exception('timeout');
          }
          return _info();
        },
      );
      final resolution = await resolver.resolve(_profile());
      expect(resolution.activeBaseUrl, 'https://baby.example.com');
    });

    test('blocks the switch when a reachable endpoint has another server_id',
        () async {
      final resolver = ServerEndpointResolver(
        probe: (url) async {
          if (url.startsWith('http://192.168')) {
            return _info(serverId: 'srv_other_999999');
          }
          return _info();
        },
      );
      await expectLater(
        resolver.resolve(_profile()),
        throwsA(isA<ServerIdMismatchException>()),
      );
    });

    test('throws unreachable when no candidate answers', () async {
      final resolver = ServerEndpointResolver(
        probe: (url) async => throw Exception('offline'),
      );
      await expectLater(
        resolver.resolve(_profile()),
        throwsA(isA<ServerUnreachableException>()),
      );
    });

    test('adopts the server_id for a first manual connection', () async {
      final resolver = ServerEndpointResolver(
        probe: (url) async => _info(serverId: 'srv_manual_123456'),
      );
      final resolution = await resolver.resolve(
        ServerProfile(
          serverId: '',
          displayName: '',
          manualUrl: 'http://192.168.1.77:8080',
          addedAt: DateTime(2026, 12, 12),
        ),
      );
      expect(resolution.profile.serverId, 'srv_manual_123456');
      expect(resolver.activeBaseUrl, 'http://192.168.1.77:8080');
    });

    test('does not change the active endpoint when adopt is false', () async {
      final resolver = ServerEndpointResolver(
        probe: (url) async => _info(),
        profile: _profile(lan: 'http://10.0.0.9:8080'),
      );
      expect(resolver.activeBaseUrl, 'http://10.0.0.9:8080');
      await resolver.resolve(_profile(lan: 'http://10.0.0.10:8080'),
          adopt: false);
      expect(resolver.activeBaseUrl, 'http://10.0.0.9:8080');
    });

    test('rejects a server that requires a newer app version', () async {
      final resolver = ServerEndpointResolver(
        probe: (url) async => _info(minAppVersion: '9.0.0'),
      );
      await expectLater(
        resolver.resolve(_profile()),
        throwsA(isA<ServerAppVersionException>()),
      );
    });

    test('parses setup_required and backend values from server-info', () {
      final info = ServerInfo.fromJson(const {
        'server_id': 'srv_abc',
        'display_name': '家庭服务器',
        'server_version': '1.3.0',
        'api_version': 'v1',
        'min_app_version': '1.3.0',
        'setup_required': true,
        'setup_url': '/setup',
        'backends': {
          'database': 'sqlite',
          'cache': 'none',
          'storage': 'local',
        },
        'capabilities': {
          'tus_upload': true,
          'video_album': true,
          'offline_geo': false,
          'lan_discovery': false,
        },
        'endpoints': [
          {'type': 'lan', 'url': 'http://192.168.1.2:8080', 'priority': 1},
        ],
      });
      expect(info.setupRequired, isTrue);
      expect(info.resolvedSetupUrl, '/setup');
      expect(info.backends.database, 'sqlite');
      expect(info.backends.cache, 'none');
      expect(info.capabilities.lanDiscovery, isFalse);
      expect(info.endpoints.single.type, ServerEndpointType.lan);
    });
  });

  group('ServerProfileStore', () {
    test('persists profiles and the active selection', () async {
      SharedPreferences.setMockInitialValues({});
      final prefs = await SharedPreferences.getInstance();
      final store = ServerProfileStore(prefs);
      await store.load();
      expect(store.profiles, isEmpty);

      await store.upsert(_profile(serverId: 'srv_a'));
      await store.upsert(_profile(serverId: 'srv_b'));
      await store.setActive('srv_b');
      expect(store.activeProfile?.serverId, 'srv_b');

      final reloaded = ServerProfileStore(prefs);
      await reloaded.load();
      expect(reloaded.profiles.length, 2);
      expect(reloaded.activeProfile?.serverId, 'srv_b');

      await reloaded.remove('srv_b');
      expect(reloaded.activeProfile, isNull);
      expect(reloaded.profiles.single.serverId, 'srv_a');
    });
  });

  group('SessionStorage per-server isolation', () {
    test('tokens and cursors do not leak across server namespaces', () async {
      SharedPreferences.setMockInitialValues({});
      final prefs = await SharedPreferences.getInstance();
      final serverA = SessionStorage(prefs, serverId: 'srv_a');
      final serverB = SessionStorage(prefs, serverId: 'srv_b');
      final legacy = SessionStorage(prefs);

      await serverA.writeTokens(
        AuthTokenPair(
          accessToken: 'access-a',
          refreshToken: 'refresh-a',
          expiresInSeconds: 7200,
        ),
      );
      await serverB.writeTokens(
        AuthTokenPair(
          accessToken: 'access-b',
          refreshToken: 'refresh-b',
          expiresInSeconds: 7200,
        ),
      );
      await serverA
          .writeSyncCursor(SyncCursor(since: '2026-12-12', sinceId: 'r1'));

      expect(serverA.readTokens()?.accessToken, 'access-a');
      expect(serverB.readTokens()?.accessToken, 'access-b');
      expect(legacy.readTokens(), isNull);
      expect(serverA.readSyncCursor()?.sinceId, 'r1');
      expect(serverB.readSyncCursor(), isNull);

      await serverA.clearSession();
      expect(serverA.readTokens(), isNull);
      expect(serverB.readTokens()?.accessToken, 'access-b');
    });
  });
}
