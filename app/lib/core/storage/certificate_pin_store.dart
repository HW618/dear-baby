import 'dart:convert';

import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/network/server_tls_policy.dart';

/// Persists confirmed `(server_id, endpoint_origin, sha256_fingerprint)`
/// pins in the platform secure store, mirroring [ServerTokenStore]: the
/// secure key/value backend is authoritative on mobile, SharedPreferences is
/// only a fallback where the plugin is unavailable (desktop dev, tests).
/// Fingerprints and certificate facts are public verification data, never
/// private keys or credentials.
class CertificatePinStore {
  CertificatePinStore(
    this._prefs, {
    FlutterSecureStorage? secureStorage,
  }) : _secure = secureStorage ?? const FlutterSecureStorage();

  static const _key = 'dear_baby_cert_pins_v1';
  static const _fallbackKey = 'dear_baby_cert_pins_fallback_v1';

  final SharedPreferences _prefs;
  final FlutterSecureStorage _secure;

  Future<List<CertificatePin>> loadAll() async {
    // The fallback is written only when the secure-store write fails, and is
    // cleared whenever a secure-store write succeeds, so a present fallback is
    // newer than whatever older value the secure store still holds.
    String? raw = _prefs.getString(_fallbackKey);
    if (raw == null || raw.isEmpty) {
      try {
        raw = await _secure.read(key: _key);
      } catch (_) {
        raw = null;
      }
    }
    if (raw == null || raw.isEmpty) return const [];
    try {
      final list = (jsonDecode(raw) as List).whereType<Map>();
      return list
          .map((item) {
            // One corrupt record (e.g. from an older app version restored
            // from backup) must not discard every other pin.
            try {
              return CertificatePin.fromJson(item.cast<String, dynamic>());
            } catch (_) {
              return null;
            }
          })
          .whereType<CertificatePin>()
          .where((pin) =>
              pin.serverId.isNotEmpty &&
              pin.endpointOrigin.isNotEmpty &&
              pin.fingerprint.isNotEmpty)
          .toList(growable: false);
    } catch (_) {
      return const [];
    }
  }

  Future<void> saveAll(List<CertificatePin> pins) async {
    final raw = jsonEncode(pins.map((pin) => pin.toJson()).toList());
    try {
      await _secure.write(key: _key, value: raw);
      await _prefs.remove(_fallbackKey);
    } catch (_) {
      await _prefs.setString(_fallbackKey, raw);
    }
  }
}
