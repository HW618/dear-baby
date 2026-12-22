import 'dart:io';

import 'package:dio/dio.dart';
import 'package:dio/io.dart';
import 'package:flutter/foundation.dart';

import 'package:dear_baby/core/config/server_profile.dart';
import 'package:dear_baby/core/network/server_certificate.dart';

/// A user-confirmed SHA-256 fingerprint pin scoped to exactly one
/// `(server_id, endpoint_origin)` pair. Pinning a LAN self-signed endpoint
/// never relaxes validation for the public WAN endpoint of the same server.
@immutable
class CertificatePin {
  const CertificatePin({
    required this.serverId,
    required this.endpointOrigin,
    required this.fingerprint,
    required this.certificate,
  });

  final String serverId;
  final String endpointOrigin;

  /// Normalized uppercase hex SHA-256 fingerprint.
  final String fingerprint;
  final ServerCertificateInfo certificate;

  CertificatePin copyWith({
    String? serverId,
    String? endpointOrigin,
    String? fingerprint,
    ServerCertificateInfo? certificate,
  }) {
    return CertificatePin(
      serverId: serverId ?? this.serverId,
      endpointOrigin: endpointOrigin ?? this.endpointOrigin,
      fingerprint: fingerprint ?? this.fingerprint,
      certificate: certificate ?? this.certificate,
    );
  }

  Map<String, dynamic> toJson() => {
        'server_id': serverId,
        'endpoint_origin': endpointOrigin,
        'fingerprint': fingerprint,
        'certificate': certificate.toJson(),
      };

  factory CertificatePin.fromJson(Map<String, dynamic> json) {
    final certJson =
        (json['certificate'] as Map?)?.cast<String, dynamic>() ?? const {};
    final certificate = ServerCertificateInfo.fromJson(certJson);
    final fingerprint = normalizeCertificateFingerprint(
      (json['fingerprint'] as String? ?? certificate.fingerprint),
    );
    return CertificatePin(
      serverId: (json['server_id'] as String? ?? '').trim(),
      endpointOrigin: (json['endpoint_origin'] as String? ?? '').trim(),
      fingerprint: fingerprint,
      certificate: certificate,
    );
  }
}

/// In-memory endpoint-scoped TLS trust decisions.
///
/// The single [badCertificateCallback] is the only place where an invalid
/// certificate can be accepted, and only when its SHA-256 fingerprint exactly
/// matches either a persisted pin for that origin or an explicit, in-memory
/// temporary approval for the current first-connection flow. Everything else
/// keeps the system validation result (rejected).
class ServerTlsPolicy {
  ServerTlsPolicy();

  static final ServerTlsPolicy instance = ServerTlsPolicy();

  final Map<String, CertificatePin> _pins = {};
  final Map<String, ServerCertificateInfo> _pendingByOrigin = {};
  final Map<String, ServerCertificateInfo> _rejectedByOrigin = {};
  final Map<String, ServerCertificateInfo> _acceptedByOrigin = {};

  static String _key(String serverId, String origin) => '$serverId|$origin';

  static String normalizeOrigin(String origin) =>
      ServerUrlPolicy.normalize(origin) ?? origin.trim();

  void setPersistedPins(List<CertificatePin> pins) {
    _pins.clear();
    for (final pin in pins) {
      if (pin.serverId.isEmpty || pin.endpointOrigin.isEmpty) continue;
      _pins[_key(pin.serverId, normalizeOrigin(pin.endpointOrigin))] =
          pin.copyWith(endpointOrigin: normalizeOrigin(pin.endpointOrigin));
    }
  }

  List<CertificatePin> get persistedPins {
    final pins = _pins.values.toList()
      ..sort((a, b) {
        final byServer = a.serverId.compareTo(b.serverId);
        return byServer != 0
            ? byServer
            : a.endpointOrigin.compareTo(b.endpointOrigin);
      });
    return List.unmodifiable(pins);
  }

  CertificatePin? pinFor(String serverId, String origin) =>
      _pins[_key(serverId.trim(), normalizeOrigin(origin))];

  CertificatePin? pinForOrigin(String origin) {
    final normalized = normalizeOrigin(origin);
    CertificatePin? found;
    for (final pin in _pins.values) {
      if (pin.endpointOrigin == normalized) found = pin;
    }
    return found;
  }

  List<CertificatePin> pinsForServer(String serverId) => _pins.values
      .where((pin) => pin.serverId == serverId.trim())
      .toList(growable: false);

  bool hasPinForServer(String serverId) =>
      pinsForServer(serverId).isNotEmpty;

  void addPin(CertificatePin pin) {
    final normalized = normalizeOrigin(pin.endpointOrigin);
    _pins[_key(pin.serverId.trim(), normalized)] =
        pin.copyWith(endpointOrigin: normalized);
    _acceptedByOrigin[normalized] = pin.certificate;
    _rejectedByOrigin.remove(normalized);
  }

  void removePinFor(String serverId, String origin) {
    final normalized = normalizeOrigin(origin);
    _pins.remove(_key(serverId.trim(), normalized));
    _acceptedByOrigin.remove(normalized);
    _pendingByOrigin.remove(normalized);
  }

  void removePinsForServer(String serverId) {
    final origins = pinsForServer(serverId)
        .map((pin) => pin.endpointOrigin)
        .toList(growable: false);
    _pins.removeWhere((_, pin) => pin.serverId == serverId.trim());
    for (final origin in origins) {
      _acceptedByOrigin.remove(origin);
      _pendingByOrigin.remove(origin);
    }
  }

  /// Temporary first-connection approval: only this origin + fingerprint,
  /// only in memory, dropped as soon as the profile is saved (converted to a
  /// persisted pin) or the user abandons the flow.
  void setPending(ServerCertificateInfo certificate) {
    _pendingByOrigin[certificate.endpointOrigin] = certificate;
  }

  void clearPending(String origin) {
    _pendingByOrigin.remove(normalizeOrigin(origin));
  }

  ServerCertificateInfo? pendingFor(String origin) =>
      _pendingByOrigin[normalizeOrigin(origin)];

  ServerCertificateInfo? rejectedFor(String origin) =>
      _rejectedByOrigin[normalizeOrigin(origin)];

  ServerCertificateInfo? acceptedFor(String origin) =>
      _acceptedByOrigin[normalizeOrigin(origin)];

  bool wasAcceptedViaCallback(String origin, String fingerprint) {
    final accepted = acceptedFor(origin);
    return accepted != null &&
        accepted.fingerprint ==
            normalizeCertificateFingerprint(fingerprint);
  }

  /// Best known certificate facts for display on an origin: a callback-
  /// accepted certificate wins, then a pending approval, then the pinned
  /// snapshot, then the last rejected certificate.
  ServerCertificateInfo? certificateForOrigin(String origin) {
    final normalized = normalizeOrigin(origin);
    return _acceptedByOrigin[normalized] ??
        _pendingByOrigin[normalized] ??
        pinForOrigin(normalized)?.certificate ??
        _rejectedByOrigin[normalized];
  }

  /// Pure trust decision, also used by [badCertificateCallback]. Endpoint
  /// isolation lives here: the origin must match exactly.
  bool shouldAccept({
    required String origin,
    required String fingerprint,
  }) {
    final normalizedOrigin = normalizeOrigin(origin);
    final normalizedFingerprint =
        normalizeCertificateFingerprint(fingerprint);
    if (normalizedFingerprint.isEmpty) return false;
    final pin = pinForOrigin(normalizedOrigin);
    if (pin != null && pin.fingerprint == normalizedFingerprint) {
      return true;
    }
    final pending = _pendingByOrigin[normalizedOrigin];
    if (pending != null && pending.fingerprint == normalizedFingerprint) {
      return true;
    }
    return false;
  }

  bool badCertificateCallback(X509Certificate cert, String host, int port) {
    final ServerCertificateInfo info;
    try {
      info = ServerCertificateInfo.fromX509(cert, host, port);
    } catch (_) {
      return false;
    }
    if (shouldAccept(
      origin: info.endpointOrigin,
      fingerprint: info.fingerprint,
    )) {
      _acceptedByOrigin[info.endpointOrigin] = info;
      _rejectedByOrigin.remove(info.endpointOrigin);
      return true;
    }
    _rejectedByOrigin[info.endpointOrigin] = info;
    return false;
  }

  /// Builds the blocked-state exception for an origin whose last rejected
  /// certificate is known, marking fingerprint rotation when a pin exists.
  ServerCertificateUntrustedException? untrustedFor(String origin) {
    final normalized = normalizeOrigin(origin);
    final rejected = _rejectedByOrigin[normalized];
    if (rejected == null) return null;
    return ServerCertificateUntrustedException(
      certificate: rejected,
      endpointOrigin: normalized,
      expectedFingerprint: pinForOrigin(normalized)?.fingerprint,
    );
  }

  void forgetOrigin(String origin) {
    final normalized = normalizeOrigin(origin);
    _pendingByOrigin.remove(normalized);
    _rejectedByOrigin.remove(normalized);
    _acceptedByOrigin.remove(normalized);
  }

  /// Creates a [Dio] whose TLS decisions all flow through this policy.
  Dio createDio({BaseOptions? options}) {
    final dio = Dio(options ?? BaseOptions());
    dio.httpClientAdapter = IOHttpClientAdapter(
      createHttpClient: () =>
          HttpClient()..badCertificateCallback = badCertificateCallback,
    );
    return dio;
  }
}

/// Applies the shared policy to every default `HttpClient()` in the process
/// (Flutter `Image.network`, ad-hoc Dio instances, downloads). Installed in
/// `main()` only; tests that pump widgets directly keep the default client.
class ServerTlsHttpOverrides extends HttpOverrides {
  @override
  HttpClient createHttpClient(SecurityContext? context) {
    final client = super.createHttpClient(context);
    client.badCertificateCallback =
        ServerTlsPolicy.instance.badCertificateCallback;
    return client;
  }
}
