import 'dart:convert';
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:flutter/foundation.dart';

import 'package:dear_baby/core/config/server_profile.dart';

/// Normalizes a SHA-256 fingerprint to uppercase hex without separators.
String normalizeCertificateFingerprint(String raw) {
  final cleaned = raw
      .replaceAll(RegExp(r'[^0-9a-fA-F]'), '')
      .toUpperCase();
  return cleaned;
}

/// Formats a normalized fingerprint as colon-separated byte pairs.
String formatCertificateFingerprint(String raw) {
  final hex = normalizeCertificateFingerprint(raw);
  if (hex.isEmpty) return '';
  final buffer = StringBuffer();
  for (var i = 0; i < hex.length; i += 2) {
    if (i > 0) buffer.write(':');
    buffer.write(hex.substring(i, i + 2 > hex.length ? hex.length : i + 2));
  }
  return buffer.toString();
}

/// SHA-256 fingerprint (normalized hex) of a DER-encoded certificate.
String certificateFingerprintForDer(List<int> der) {
  final digest = sha256.convert(der);
  return normalizeCertificateFingerprint(digest.toString());
}

/// Origin (`scheme://host[:port]`) for a TLS peer, normalized exactly like
/// stored server candidate URLs so pin keys always line up.
String tlsEndpointOriginForHostPort(String host, int port) {
  final trimmed = host.trim();
  final uriHost = trimmed.contains(':') && !trimmed.startsWith('[')
      ? '[$trimmed]'
      : trimmed;
  final normalized =
      ServerUrlPolicy.normalize('https://$uriHost:$port');
  return normalized ?? 'https://$uriHost:$port';
}

class _Tlv {
  const _Tlv(this.tag, this.contentStart, this.contentLength);

  final int tag;
  final int contentStart;
  final int contentLength;

  int get end => contentStart + contentLength;
}

_Tlv? _readTlv(Uint8List bytes, int offset, int limit) {
  if (offset < 0 || offset + 2 > limit || offset + 2 > bytes.length) {
    return null;
  }
  final tag = bytes[offset];
  final firstLength = bytes[offset + 1];
  var cursor = offset + 2;
  int length;
  if (firstLength < 0x80) {
    length = firstLength;
  } else {
    final count = firstLength & 0x7f;
    if (count == 0 || count > 4 || cursor + count > limit) return null;
    length = 0;
    for (var i = 0; i < count; i++) {
      length = (length << 8) | bytes[cursor++];
    }
  }
  if (cursor + length > limit) return null;
  return _Tlv(tag, cursor, length);
}

List<_Tlv> _children(Uint8List bytes, int start, int end) {
  final out = <_Tlv>[];
  var cursor = start;
  while (cursor < end) {
    final tlv = _readTlv(bytes, cursor, end);
    if (tlv == null || tlv.end <= cursor) break;
    out.add(tlv);
    cursor = tlv.end;
  }
  return out;
}

bool _bytesEqual(Uint8List bytes, _Tlv tlv, List<int> expected) {
  if (tlv.contentLength != expected.length) return false;
  for (var i = 0; i < expected.length; i++) {
    if (bytes[tlv.contentStart + i] != expected[i]) return false;
  }
  return true;
}

/// Extracts Subject Alternative Names (DNS / IP / email / URI) from a DER
/// certificate by walking the extensions of the TBSCertificate. Returns an
/// empty list for malformed input instead of throwing: certificate display
/// must never crash the connection flow.
List<String> extractCertificateSubjectAltNames(List<int> derBytes) {
  try {
    final bytes = derBytes is Uint8List ? derBytes : Uint8List.fromList(derBytes);
    final top = _readTlv(bytes, 0, bytes.length);
    if (top == null || top.tag != 0x30) return const [];
    final topChildren = _children(bytes, top.contentStart, top.end);
    if (topChildren.isEmpty || topChildren.first.tag != 0x30) {
      return const [];
    }
    final tbs = topChildren.first;
    final tbsChildren = _children(bytes, tbs.contentStart, tbs.end);
    _Tlv? extensionsWrapper;
    for (final child in tbsChildren) {
      if (child.tag == 0xa3) {
        extensionsWrapper = child;
        break;
      }
    }
    if (extensionsWrapper == null) return const [];
    final wrapperChildren = _children(
      bytes,
      extensionsWrapper.contentStart,
      extensionsWrapper.end,
    );
    if (wrapperChildren.isEmpty || wrapperChildren.first.tag != 0x30) {
      return const [];
    }
    final extensions = wrapperChildren.first;
    // SAN extension OID 2.5.29.17 == 55 1D 11.
    const sanOid = [0x55, 0x1d, 0x11];
    for (final extension
        in _children(bytes, extensions.contentStart, extensions.end)) {
      if (extension.tag != 0x30) continue;
      final parts =
          _children(bytes, extension.contentStart, extension.end);
      if (parts.isEmpty || !_bytesEqual(bytes, parts.first, sanOid)) {
        continue;
      }
      _Tlv? value;
      for (final part in parts.skip(1)) {
        if (part.tag == 0x04) value = part;
      }
      if (value == null) return const [];
      final sequence = _readTlv(bytes, value.contentStart, value.end);
      if (sequence == null || sequence.tag != 0x30) return const [];
      final names = <String>[];
      for (final generalName
          in _children(bytes, sequence.contentStart, sequence.end)) {
        final content = bytes.sublist(
          generalName.contentStart,
          generalName.end,
        );
        switch (generalName.tag) {
          case 0x82: // dNSName (IA5String)
            final name = ascii.decode(content, allowInvalid: true).trim();
            if (name.isNotEmpty) names.add(name);
          case 0x87: // iPAddress
            try {
              final address = InternetAddress.fromRawAddress(content);
              names.add(address.address);
            } catch (_) {
              // Keep raw bytes out of the UI; an unreadable SAN is skipped.
            }
          case 0x81: // rfc822Name
          case 0x86: // uniformResourceIdentifier
            final name = ascii.decode(content, allowInvalid: true).trim();
            if (name.isNotEmpty) names.add(name);
        }
      }
      return names;
    }
    return const [];
  } catch (_) {
    return const [];
  }
}

/// Public, non-secret facts about the certificate a server presented during
/// the TLS handshake. Safe to display and to persist with a pin.
@immutable
class ServerCertificateInfo {
  const ServerCertificateInfo({
    required this.host,
    required this.port,
    required this.endpointOrigin,
    required this.subject,
    required this.issuer,
    required this.notBefore,
    required this.notAfter,
    required this.fingerprint,
    this.subjectAltNames = const [],
  });

  final String host;
  final int port;
  final String endpointOrigin;
  final String subject;
  final String issuer;
  final DateTime notBefore;
  final DateTime notAfter;

  /// Normalized uppercase hex SHA-256 fingerprint (no separators).
  final String fingerprint;
  final List<String> subjectAltNames;

  String get formattedFingerprint => formatCertificateFingerprint(fingerprint);

  String get sanText =>
      subjectAltNames.isEmpty ? '未包含' : subjectAltNames.join('、');

  String get hostPortLabel => port > 0 ? '$host:$port' : host;

  String get validityLabel {
    String two(int value) => value.toString().padLeft(2, '0');
    String day(DateTime d) => '${d.year}-${two(d.month)}-${two(d.day)}';
    return '${day(notBefore)} 至 ${day(notAfter)}';
  }

  factory ServerCertificateInfo.fromX509(
    X509Certificate cert,
    String host,
    int port,
  ) {
    return ServerCertificateInfo.fromDer(
      cert.der,
      host: host,
      port: port,
      subject: cert.subject,
      issuer: cert.issuer,
      notBefore: cert.startValidity,
      notAfter: cert.endValidity,
    );
  }

  factory ServerCertificateInfo.fromDer(
    List<int> der, {
    required String host,
    required int port,
    String subject = '',
    String issuer = '',
    DateTime? notBefore,
    DateTime? notAfter,
  }) {
    return ServerCertificateInfo(
      host: host,
      port: port,
      endpointOrigin: tlsEndpointOriginForHostPort(host, port),
      subject: subject,
      issuer: issuer,
      notBefore: notBefore ?? DateTime.fromMillisecondsSinceEpoch(0),
      notAfter: notAfter ?? DateTime.fromMillisecondsSinceEpoch(0),
      fingerprint: certificateFingerprintForDer(der),
      subjectAltNames: extractCertificateSubjectAltNames(der),
    );
  }

  Map<String, dynamic> toJson() => {
        'host': host,
        'port': port,
        'endpoint_origin': endpointOrigin,
        'subject': subject,
        'issuer': issuer,
        'san': subjectAltNames,
        'not_before': notBefore.toIso8601String(),
        'not_after': notAfter.toIso8601String(),
        'fingerprint': fingerprint,
      };

  factory ServerCertificateInfo.fromJson(Map<String, dynamic> json) {
    final host = (json['host'] as String? ?? '').trim();
    final port = (json['port'] as num?)?.toInt() ?? 0;
    final origin = (json['endpoint_origin'] as String? ?? '').trim();
    return ServerCertificateInfo(
      host: host,
      port: port,
      endpointOrigin: origin.isNotEmpty
          ? origin
          : tlsEndpointOriginForHostPort(host, port),
      subject: (json['subject'] as String? ?? '').trim(),
      issuer: (json['issuer'] as String? ?? '').trim(),
      subjectAltNames:
          ((json['san'] as List?) ?? const []).whereType<String>().toList(),
      notBefore:
          DateTime.tryParse(json['not_before'] as String? ?? '') ??
              DateTime.fromMillisecondsSinceEpoch(0),
      notAfter: DateTime.tryParse(json['not_after'] as String? ?? '') ??
          DateTime.fromMillisecondsSinceEpoch(0),
      fingerprint:
          normalizeCertificateFingerprint(json['fingerprint'] as String? ?? ''),
    );
  }
}

/// Raised when TLS validation rejects a certificate and no explicit,
/// endpoint-scoped trust covers the presented fingerprint. Carries the
/// presented certificate so the UI can show it for manual verification;
/// [expectedFingerprint] is set when a stored pin exists for the endpoint
/// and the presented fingerprint differs (certificate rotated / MITM).
class ServerCertificateUntrustedException implements Exception {
  const ServerCertificateUntrustedException({
    required this.certificate,
    required this.endpointOrigin,
    this.expectedFingerprint,
  });

  final ServerCertificateInfo certificate;
  final String endpointOrigin;

  /// Previously pinned fingerprint for this endpoint, when one exists.
  final String? expectedFingerprint;

  bool get isFingerprintChanged =>
      expectedFingerprint != null &&
      expectedFingerprint!.isNotEmpty &&
      normalizeCertificateFingerprint(expectedFingerprint!) !=
          certificate.fingerprint;

  @override
  String toString() =>
      'ServerCertificateUntrustedException(origin: $endpointOrigin, changed: $isFingerprintChanged)';
}
