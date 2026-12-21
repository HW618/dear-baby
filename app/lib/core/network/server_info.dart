import 'package:flutter/foundation.dart';

import 'package:dear_baby/core/config/app_config.dart';
import 'package:dear_baby/core/config/server_profile.dart';

enum ServerEndpointType { lan, wan }

@immutable
class ServerInfoEndpoint {
  const ServerInfoEndpoint({
    required this.type,
    required this.url,
    required this.priority,
  });

  final ServerEndpointType type;
  final String url;
  final int priority;

  String get normalizedUrl => ServerUrlPolicy.normalize(url) ?? url;

  factory ServerInfoEndpoint.fromJson(Map<String, dynamic> json) {
    final rawType = (json['type'] as String? ?? 'wan').toLowerCase();
    return ServerInfoEndpoint(
      type: rawType == 'lan' ? ServerEndpointType.lan : ServerEndpointType.wan,
      url: json['url'] as String? ?? '',
      priority: (json['priority'] as num?)?.toInt() ?? 100,
    );
  }
}

@immutable
class ServerBackends {
  const ServerBackends({
    this.database = 'sqlite',
    this.cache = 'none',
    this.storage = 'local',
  });

  final String database;
  final String cache;
  final String storage;

  factory ServerBackends.fromJson(Map<String, dynamic>? json) {
    final map = json ?? const <String, dynamic>{};
    return ServerBackends(
      database: map['database'] as String? ?? 'sqlite',
      cache: map['cache'] as String? ?? 'none',
      storage: map['storage'] as String? ?? 'local',
    );
  }
}

@immutable
class ServerCapabilities {
  const ServerCapabilities({
    this.tusUpload = false,
    this.videoAlbum = false,
    this.offlineGeo = false,
    this.lanDiscovery = false,
    this.mediaThumbnails = false,
    this.videoPoster = false,
  });

  final bool tusUpload;
  final bool videoAlbum;
  final bool offlineGeo;
  final bool lanDiscovery;

  /// V1.4: server generates image thumbnails (older servers omit it).
  final bool mediaThumbnails;

  /// V1.4: server host has ffmpeg and can extract video poster frames.
  final bool videoPoster;

  factory ServerCapabilities.fromJson(Map<String, dynamic>? json) {
    final map = json ?? const <String, dynamic>{};
    return ServerCapabilities(
      tusUpload: map['tus_upload'] as bool? ?? false,
      videoAlbum: map['video_album'] as bool? ?? false,
      offlineGeo: map['offline_geo'] as bool? ?? false,
      lanDiscovery: map['lan_discovery'] as bool? ?? false,
      mediaThumbnails: map['media_thumbnails'] as bool? ?? false,
      videoPoster: map['video_poster'] as bool? ?? false,
    );
  }
}

/// Public `/api/v1/public/server-info` payload. Contains no secrets.
@immutable
class ServerInfo {
  const ServerInfo({
    required this.serverId,
    required this.displayName,
    required this.serverVersion,
    required this.apiVersion,
    required this.minAppVersion,
    required this.setupRequired,
    required this.setupUrl,
    required this.backends,
    required this.capabilities,
    required this.endpoints,
  });

  final String serverId;
  final String displayName;
  final String serverVersion;
  final String apiVersion;
  final String minAppVersion;
  final bool setupRequired;
  final String? setupUrl;
  final ServerBackends backends;
  final ServerCapabilities capabilities;
  final List<ServerInfoEndpoint> endpoints;

  bool get isAppVersionSupported =>
      compareAppVersions(minAppVersion, AppConfig.appVersion) <= 0;

  /// Relative `/setup` address when initialization is incomplete.
  String get resolvedSetupUrl {
    final raw = (setupUrl ?? '').trim();
    return raw.isEmpty ? '/setup' : raw;
  }

  factory ServerInfo.fromJson(Map<String, dynamic> json) {
    final endpointList = (json['endpoints'] as List?)
            ?.whereType<Map>()
            .map((item) => ServerInfoEndpoint.fromJson(item.cast<String, dynamic>()))
            .toList(growable: false) ??
        const <ServerInfoEndpoint>[];
    return ServerInfo(
      serverId: (json['server_id'] as String? ?? '').trim(),
      displayName: (json['display_name'] as String? ?? '').trim(),
      serverVersion: (json['server_version'] as String? ?? '').trim(),
      apiVersion: (json['api_version'] as String? ?? '').trim(),
      minAppVersion: (json['min_app_version'] as String? ?? '1.3.0').trim(),
      setupRequired: json['setup_required'] as bool? ?? false,
      setupUrl: json['setup_url'] as String?,
      backends: ServerBackends.fromJson(
        (json['backends'] as Map?)?.cast<String, dynamic>(),
      ),
      capabilities: ServerCapabilities.fromJson(
        (json['capabilities'] as Map?)?.cast<String, dynamic>(),
      ),
      endpoints: endpointList,
    );
  }
}
