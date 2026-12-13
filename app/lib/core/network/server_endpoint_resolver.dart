import 'dart:async';

import 'package:dear_baby/core/config/app_config.dart';
import 'package:dear_baby/core/config/server_profile.dart';
import 'package:dear_baby/core/network/server_info.dart';

/// Probes a candidate base URL and returns its public `server-info`.
typedef ServerInfoProbe = Future<ServerInfo> Function(String baseUrl);

class ServerProbeResult {
  const ServerProbeResult({
    required this.candidate,
    required this.reachable,
    this.info,
    this.error,
    this.latencyMs = 0,
  });

  final ServerCandidate candidate;
  final bool reachable;
  final ServerInfo? info;
  final String? error;
  final int latencyMs;

  bool matches(String serverId) =>
      reachable && info != null && info!.serverId == serverId;
}

class ServerResolution {
  const ServerResolution({
    required this.profile,
    required this.info,
    required this.activeBaseUrl,
    required this.probes,
  });

  final ServerProfile profile;
  final ServerInfo info;
  final String activeBaseUrl;
  final List<ServerProbeResult> probes;

  ServerProbeResult? get activeProbe {
    for (final probe in probes) {
      if (probe.candidate.url == activeBaseUrl) return probe;
    }
    return probes.isEmpty ? null : probes.first;
  }
}

class ServerIdMismatchException implements Exception {
  const ServerIdMismatchException({
    required this.expectedServerId,
    required this.actualServerId,
    this.url = '',
  });

  final String expectedServerId;
  final String actualServerId;
  final String url;

  @override
  String toString() =>
      'ServerIdMismatchException(expected: $expectedServerId, actual: $actualServerId)';
}

class ServerUnreachableException implements Exception {
  const ServerUnreachableException(this.probes);

  final List<ServerProbeResult> probes;

  @override
  String toString() => 'ServerUnreachableException(${probes.length} candidates)';
}

class ServerAppVersionException implements Exception {
  const ServerAppVersionException({
    required this.requiredVersion,
    required this.currentVersion,
  });

  final String requiredVersion;
  final String currentVersion;
}

class ServerPlainHttpConsentRequiredException implements Exception {
  const ServerPlainHttpConsentRequiredException(this.url);

  final String url;
}

class ServerInsecureUrlException implements Exception {
  const ServerInsecureUrlException(this.url);

  final String url;
}

/// Resolves LAN/WAN candidates into one active base URL.
///
/// Safety rule: a reachable endpoint whose `server_id` differs from the stored
/// profile blocks the whole switch. We never silently pick another endpoint
/// after seeing a mismatched identity.
class ServerEndpointResolver {
  ServerEndpointResolver({
    required this.probe,
    ServerProfile? profile,
    this.timeout = const Duration(milliseconds: 1200),
  })  : _profile = profile,
        _activeBaseUrl = profile?.preferredUrl ?? '';

  ServerInfoProbe probe;
  final Duration timeout;

  ServerProfile? _profile;
  String _activeBaseUrl;
  ServerInfo? _activeInfo;
  List<ServerProbeResult> _lastProbes = const [];

  ServerProfile? get profile => _profile;
  String get activeBaseUrl => _activeBaseUrl;
  ServerInfo? get activeInfo => _activeInfo;
  List<ServerProbeResult> get lastProbes => List.unmodifiable(_lastProbes);

  void useProfile(ServerProfile? profile) {
    _profile = profile;
    _activeBaseUrl = profile?.preferredUrl ?? '';
    _activeInfo = null;
    _lastProbes = const [];
  }

  void adopt(ServerResolution resolution) {
    _profile = resolution.profile;
    _activeBaseUrl = resolution.activeBaseUrl;
    _activeInfo = resolution.info;
    _lastProbes = resolution.probes;
  }

  /// Probes every candidate concurrently and returns the preferred reachable
  /// one. LAN wins over last-good, then WAN, then a manual address.
  ///
  /// With [adopt] false the active endpoint is left untouched, which lets the
  /// connection page preview a server before the user saves it.
  Future<ServerResolution> resolve(
    ServerProfile profile, {
    bool adopt = true,
  }) async {
    final candidates = profile.candidates;
    if (candidates.isEmpty) {
      throw const ServerUnreachableException(<ServerProbeResult>[]);
    }

    final probes = await Future.wait(
      candidates.map((candidate) => _probeCandidate(candidate)),
    );

    final mismatched = probes
        .where((probe) =>
            probe.reachable &&
            probe.info != null &&
            profile.serverId.isNotEmpty &&
            probe.info!.serverId != profile.serverId)
        .toList(growable: false);
    if (mismatched.isNotEmpty) {
      throw ServerIdMismatchException(
        expectedServerId: profile.serverId,
        actualServerId: mismatched.first.info!.serverId,
        url: mismatched.first.candidate.url,
      );
    }

    final matched = probes
        .where((probe) =>
            probe.reachable &&
            probe.info != null &&
            (profile.serverId.isEmpty ||
                probe.info!.serverId == profile.serverId))
        .toList(growable: false);

    if (matched.isEmpty) {
      throw ServerUnreachableException(probes);
    }

    // When the profile has no identity yet (manual first connection), all
    // reachable endpoints must agree on the same server_id.
    if (profile.serverId.isEmpty) {
      final ids = matched.map((probe) => probe.info!.serverId).toSet();
      if (ids.length > 1) {
        throw ServerIdMismatchException(
          expectedServerId: ids.first,
          actualServerId: ids.last,
          url: matched.last.candidate.url,
        );
      }
    }

    matched.sort((a, b) {
      final byPriority =
          _kindPriority(a.candidate.kind).compareTo(_kindPriority(b.candidate.kind));
      if (byPriority != 0) return byPriority;
      return a.latencyMs.compareTo(b.latencyMs);
    });

    final preferred = matched.first;
    final info = preferred.info!;
    if (!info.isAppVersionSupported) {
      throw ServerAppVersionException(
        requiredVersion: info.minAppVersion,
        currentVersion: AppConfig.appVersion,
      );
    }

    final effectiveProfile = profile.serverId.isEmpty
        ? profile.copyWith(serverId: info.serverId)
        : profile;

    _lastProbes = probes;
    if (adopt) {
      _profile = effectiveProfile;
      _activeBaseUrl = preferred.candidate.url;
      _activeInfo = info;
    }

    return ServerResolution(
      profile: effectiveProfile,
      info: info,
      activeBaseUrl: preferred.candidate.url,
      probes: probes,
    );
  }

  Future<ServerProbeResult> _probeCandidate(ServerCandidate candidate) async {
    final stopwatch = Stopwatch()..start();
    try {
      final info = await probe(candidate.url).timeout(timeout);
      return ServerProbeResult(
        candidate: candidate,
        reachable: true,
        info: info,
        latencyMs: stopwatch.elapsedMilliseconds,
      );
    } catch (error) {
      return ServerProbeResult(
        candidate: candidate,
        reachable: false,
        error: _probeErrorLabel(error),
        latencyMs: stopwatch.elapsedMilliseconds,
      );
    }
  }

  int _kindPriority(ServerEndpointKind kind) {
    return switch (kind) {
      ServerEndpointKind.lan => 0,
      ServerEndpointKind.lastGood => 1,
      ServerEndpointKind.wan => 2,
      ServerEndpointKind.manual => 3,
    };
  }

  String _probeErrorLabel(Object error) {
    if (error is TimeoutException) return '连接超时';
    final text = error.toString().toLowerCase();
    if (text.contains('certificate') || text.contains('tls')) {
      return 'TLS 证书校验失败';
    }
    if (text.contains('not found') || text.contains('nodename')) {
      return '地址解析失败';
    }
    return '无法连接';
  }
}
