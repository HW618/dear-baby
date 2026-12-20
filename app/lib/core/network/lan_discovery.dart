import 'dart:async';
import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:nsd/nsd.dart' as nsd;

import 'package:dear_baby/core/config/server_profile.dart';

/// mDNS/DNS-SD service type advertised by the Go server on the home LAN.
const String kDearBabyMdnsServiceType = '_dearbaby._tcp';

/// A server candidate discovered on the local network via mDNS.
///
/// Discovery is only a hint: the client must still call
/// `/api/v1/public/server-info` and verify `server_id` before trusting or
/// saving the endpoint.
@immutable
class DiscoveredServer {
  const DiscoveredServer({
    required this.name,
    required this.host,
    required this.port,
    this.serverId = '',
    this.serverVersion = '',
  });

  final String name;
  final String host;
  final int port;
  final String serverId;
  final String serverVersion;

  /// Normalized `http://host[:port]` URL suitable for `server-info` probing.
  String get baseUrl {
    final cleanHost = host.endsWith('.') ? host.substring(0, host.length - 1) : host;
    final formattedHost = cleanHost.contains(':') && !cleanHost.startsWith('[')
        ? '[$cleanHost]'
        : cleanHost;
    final raw = 'http://$formattedHost:$port';
    return ServerUrlPolicy.normalize(raw) ?? raw;
  }

  /// Stable deduplication key across repeated mDNS announcements.
  String get key => serverId.isNotEmpty ? 'id:$serverId' : 'url:$baseUrl';

  @override
  bool operator ==(Object other) =>
      other is DiscoveredServer &&
      other.name == name &&
      other.host == host &&
      other.port == port &&
      other.serverId == serverId &&
      other.serverVersion == serverVersion;

  @override
  int get hashCode => Object.hash(name, host, port, serverId, serverVersion);
}

/// Scans the local Wi-Fi network for `_dearbaby._tcp` servers.
abstract class LanDiscoveryScanner {
  Stream<List<DiscoveredServer>> scan({
    Duration timeout = const Duration(seconds: 6),
  });
}

/// Default mDNS scanner backed by platform NSD (Android NsdManager / iOS Bonjour).
class NsdLanDiscoveryScanner implements LanDiscoveryScanner {
  const NsdLanDiscoveryScanner();

  @override
  Stream<List<DiscoveredServer>> scan({
    Duration timeout = const Duration(seconds: 6),
  }) {
    late final StreamController<List<DiscoveredServer>> controller;
    nsd.Discovery? discovery;
    Timer? timer;
    final found = <String, DiscoveredServer>{};
    var closed = false;

    Future<void> cleanup() async {
      if (closed) return;
      closed = true;
      timer?.cancel();
      timer = null;
      final active = discovery;
      discovery = null;
      if (active != null) {
        try {
          await nsd.stopDiscovery(active);
        } catch (_) {}
      }
      if (!controller.isClosed) {
        await controller.close();
      }
    }

    controller = StreamController<List<DiscoveredServer>>(
      onListen: () async {
        timer = Timer(timeout, () => unawaited(cleanup()));
        try {
          discovery = await nsd.startDiscovery(
            kDearBabyMdnsServiceType,
            ipLookupType: nsd.IpLookupType.v4,
          );
          if (closed) {
            await cleanup();
            return;
          }
          discovery!.addServiceListener((service, status) {
            if (closed) return;
            final parsed = parseNsdService(service);
            if (parsed == null) return;
            if (status == nsd.ServiceStatus.found) {
              found[parsed.key] = parsed;
            } else if (status == nsd.ServiceStatus.lost) {
              found.remove(parsed.key);
            }
            if (!controller.isClosed) {
              controller.add(List.unmodifiable(found.values));
            }
          });
        } catch (error, stackTrace) {
          if (!controller.isClosed) {
            controller.addError(error, stackTrace);
          }
          await cleanup();
        }
      },
      onCancel: () => unawaited(cleanup()),
    );

    return controller.stream;
  }
}

/// Converts a resolved `nsd.Service` into a [DiscoveredServer], or returns
/// `null` when host/port are missing.
DiscoveredServer? parseNsdService(nsd.Service service) {
  final port = service.port ?? 0;
  if (port <= 0) return null;

  String host = '';
  final addresses = service.addresses;
  if (addresses != null && addresses.isNotEmpty) {
    host = addresses.first.address;
  } else {
    host = (service.host ?? '').trim();
  }
  if (host.isEmpty) return null;

  final txt = service.txt ?? const <String, Uint8List?>{};
  String readTxt(String key) {
    final bytes = txt[key];
    if (bytes == null || bytes.isEmpty) return '';
    return utf8.decode(bytes, allowMalformed: true).trim();
  }

  final txtName = readTxt('name');
  final displayName = txtName.isNotEmpty
      ? txtName
      : (service.name ?? '').trim().isNotEmpty
          ? service.name!.trim()
          : '亲亲宝贝家庭服务器';

  return DiscoveredServer(
    name: displayName,
    host: host,
    port: port,
    serverId: readTxt('id'),
    serverVersion: readTxt('ver'),
  );
}
