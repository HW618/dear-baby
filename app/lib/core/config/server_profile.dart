import 'package:flutter/foundation.dart';

/// Where a server candidate address came from.
enum ServerEndpointKind { lan, wan, lastGood, manual }

extension ServerEndpointKindLabel on ServerEndpointKind {
  String get shortLabel => switch (this) {
        ServerEndpointKind.lan => 'LAN',
        ServerEndpointKind.wan => 'WAN',
        ServerEndpointKind.lastGood => '最近可用',
        ServerEndpointKind.manual => '手动地址',
      };

  String get description => switch (this) {
        ServerEndpointKind.lan => '家庭局域网 · 优先使用',
        ServerEndpointKind.wan => '公网连接 · 自动回退',
        ServerEndpointKind.lastGood => '最近一次连接成功的地址',
        ServerEndpointKind.manual => '手动输入的地址',
      };
}

@immutable
class ServerCandidate {
  const ServerCandidate({required this.kind, required this.url});

  final ServerEndpointKind kind;
  final String url;

  @override
  bool operator ==(Object other) =>
      other is ServerCandidate && other.kind == kind && other.url == url;

  @override
  int get hashCode => Object.hash(kind, url);
}

/// A locally stored connection profile.
///
/// `serverId` is the stable fingerprint issued by the server and is the only
/// key used for token/cache isolation. The profile never stores absolute
/// secrets or upload URLs.
@immutable
class ServerProfile {
  const ServerProfile({
    required this.serverId,
    required this.displayName,
    this.lanUrl = '',
    this.wanUrl = '',
    this.manualUrl = '',
    this.lastGoodUrl = '',
    required this.addedAt,
  });

  final String serverId;
  final String displayName;
  final String lanUrl;
  final String wanUrl;
  final String manualUrl;
  final String lastGoodUrl;
  final DateTime addedAt;

  /// Candidate addresses in the order the client should probe them.
  List<ServerCandidate> get candidates {
    final seen = <String>{};
    final out = <ServerCandidate>[];
    void add(ServerEndpointKind kind, String raw) {
      final normalized = ServerUrlPolicy.normalize(raw);
      if (normalized == null || !seen.add(normalized)) return;
      out.add(ServerCandidate(kind: kind, url: normalized));
    }

    add(ServerEndpointKind.lan, lanUrl);
    add(ServerEndpointKind.lastGood, lastGoodUrl);
    add(ServerEndpointKind.wan, wanUrl);
    add(ServerEndpointKind.manual, manualUrl);
    return out;
  }

  /// Provisional address used before the first probe finishes.
  String get preferredUrl {
    final list = candidates;
    return list.isEmpty ? '' : list.first.url;
  }

  ServerProfile copyWith({
    String? serverId,
    String? displayName,
    String? lanUrl,
    String? wanUrl,
    String? manualUrl,
    String? lastGoodUrl,
    DateTime? addedAt,
  }) {
    return ServerProfile(
      serverId: serverId ?? this.serverId,
      displayName: displayName ?? this.displayName,
      lanUrl: lanUrl ?? this.lanUrl,
      wanUrl: wanUrl ?? this.wanUrl,
      manualUrl: manualUrl ?? this.manualUrl,
      lastGoodUrl: lastGoodUrl ?? this.lastGoodUrl,
      addedAt: addedAt ?? this.addedAt,
    );
  }

  Map<String, dynamic> toJson() => {
        'server_id': serverId,
        'display_name': displayName,
        'lan_url': lanUrl,
        'wan_url': wanUrl,
        'manual_url': manualUrl,
        'last_good_url': lastGoodUrl,
        'added_at': addedAt.toIso8601String(),
      };

  factory ServerProfile.fromJson(Map<String, dynamic> json) {
    return ServerProfile(
      serverId: (json['server_id'] as String? ?? '').trim(),
      displayName: (json['display_name'] as String? ?? '').trim(),
      lanUrl: (json['lan_url'] as String? ?? '').trim(),
      wanUrl: (json['wan_url'] as String? ?? '').trim(),
      manualUrl: (json['manual_url'] as String? ?? '').trim(),
      lastGoodUrl: (json['last_good_url'] as String? ?? '').trim(),
      addedAt: DateTime.tryParse(json['added_at'] as String? ?? '') ??
          DateTime.now(),
    );
  }
}

/// Input collected by the connection page before the server identity is known.
@immutable
class ServerProfileDraft {
  const ServerProfileDraft({
    this.serverId = '',
    this.displayName = '',
    this.lanUrl = '',
    this.wanUrl = '',
    this.manualUrl = '',
  });

  final String serverId;
  final String displayName;
  final String lanUrl;
  final String wanUrl;
  final String manualUrl;

  bool get isEmpty =>
      ServerUrlPolicy.normalize(lanUrl) == null &&
      ServerUrlPolicy.normalize(wanUrl) == null &&
      ServerUrlPolicy.normalize(manualUrl) == null;

  ServerProfile toProvisionalProfile() => ServerProfile(
        serverId: serverId,
        displayName: displayName,
        lanUrl: lanUrl,
        wanUrl: wanUrl,
        manualUrl: manualUrl,
        addedAt: DateTime.now(),
      );
}

/// Parsed `dearbaby://server?v=1&id=...&name=...&lan=...&wan=...` payload.
@immutable
class ServerLinkPayload {
  const ServerLinkPayload({
    required this.version,
    required this.serverId,
    required this.displayName,
    required this.lanUrl,
    required this.wanUrl,
  });

  final String version;
  final String serverId;
  final String displayName;
  final String lanUrl;
  final String wanUrl;
}

class ServerUrlPolicy {
  const ServerUrlPolicy._();

  /// Normalizes a user-entered address to `scheme://host[:port]`.
  ///
  /// Returns `null` for empty, malformed, or non-HTTP(S) input. Paths, queries
  /// and fragments are dropped because the app always appends API paths itself.
  static String? normalize(String raw) {
    var value = raw.trim();
    if (value.isEmpty) return null;
    if (value.startsWith('dearbaby://')) {
      final payload = parseServerLink(value);
      if (payload == null) return null;
      value = payload.lanUrl.isNotEmpty ? payload.lanUrl : payload.wanUrl;
      if (value.isEmpty) return null;
    }
    if (!value.contains('://')) {
      value = 'http://$value';
    }
    final uri = Uri.tryParse(value);
    if (uri == null || uri.host.isEmpty) return null;
    if (uri.scheme != 'http' && uri.scheme != 'https') return null;
    final port = uri.hasPort ? ':${uri.port}' : '';
    final host = uri.host.toLowerCase();
    // Uri.host strips IPv6 brackets; origin strings must keep them.
    final hostPart = host.contains(':') ? '[$host]' : host;
    return '${uri.scheme}://$hostPart$port';
  }

  /// RFC1918 private IPv4, loopback, `.local`, and IPv6 ULA/link-local.
  static bool isPrivateHost(String host) {
    final h = host.trim().toLowerCase();
    if (h.isEmpty) return false;
    if (h == 'localhost' ||
        h.endsWith('.local') ||
        h.endsWith('.localhost') ||
        h == '::1') {
      return true;
    }
    if (!h.contains('.')) {
      // IPv6 literals are returned by Uri without brackets.
      return h.startsWith('fc') ||
          h.startsWith('fd') ||
          h.startsWith('fe80') ||
          h.startsWith('::ffff:');
    }
    final parts = h.split('.');
    if (parts.length != 4) return false;
    final nums = <int>[];
    for (final part in parts) {
      final n = int.tryParse(part);
      if (n == null || n < 0 || n > 255) return false;
      nums.add(n);
    }
    final a = nums[0];
    final b = nums[1];
    return a == 10 ||
        a == 127 ||
        (a == 172 && b >= 16 && b <= 31) ||
        (a == 192 && b == 168) ||
        (a == 169 && b == 254);
  }

  /// Public addresses must use HTTPS; plain HTTP is only accepted on a private
  /// network after an explicit confirmation.
  static bool isPlainHttp(String url) {
    final uri = Uri.tryParse(url);
    return uri != null && uri.scheme == 'http';
  }

  static bool isPublicPlainHttp(String url) {
    final uri = Uri.tryParse(url);
    if (uri == null || uri.scheme != 'http') return false;
    return !isPrivateHost(uri.host);
  }

  static bool isServerLink(String raw) =>
      raw.trim().toLowerCase().startsWith('dearbaby://server');

  /// Parses the management console QR payload. Never contains secrets.
  static ServerLinkPayload? parseServerLink(String raw) {
    final uri = Uri.tryParse(raw.trim());
    if (uri == null || uri.scheme != 'dearbaby' || uri.host != 'server') {
      return null;
    }
    final params = uri.queryParameters;
    final serverId = (params['id'] ?? '').trim();
    if (serverId.isEmpty) return null;
    String normalizeOptional(String? value) {
      final normalized = normalize(value ?? '');
      return normalized ?? '';
    }

    return ServerLinkPayload(
      version: (params['v'] ?? '1').trim(),
      serverId: serverId,
      displayName: (params['name'] ?? '').trim(),
      lanUrl: normalizeOptional(params['lan']),
      wanUrl: normalizeOptional(params['wan']),
    );
  }
}

/// Compares dotted numeric versions. Returns `<0`, `0`, or `>0`.
int compareAppVersions(String a, String b) {
  List<int> parse(String value) {
    final core = value
        .trim()
        .replaceFirst(RegExp(r'^[vV]'), '')
        .split('-')
        .first
        .split('+')
        .first;
    return core
        .split('.')
        .map((part) => int.tryParse(part.trim()) ?? 0)
        .toList(growable: false);
  }

  final left = parse(a);
  final right = parse(b);
  final len = left.length > right.length ? left.length : right.length;
  for (var i = 0; i < len; i++) {
    final l = i < left.length ? left[i] : 0;
    final r = i < right.length ? right[i] : 0;
    if (l != r) return l.compareTo(r);
  }
  return 0;
}
