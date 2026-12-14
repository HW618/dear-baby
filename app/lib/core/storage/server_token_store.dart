import 'dart:convert';

import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/network/api_client.dart';

/// Stores per-server auth tokens in the platform secure store.
///
/// Tokens are keyed by the stable `server_id`, never by a mutable base URL, so
/// switching LAN/WAN endpoints does not lose the session. On platforms where
/// the secure-storage plugin is unavailable (desktop dev, widget tests) the
/// value falls back to SharedPreferences so the app remains usable; production
/// mobile builds use the Keychain/Keystore path.
class ServerTokenStore {
  ServerTokenStore(
    this._prefs, {
    FlutterSecureStorage? secureStorage,
  }) : _secure = secureStorage ?? const FlutterSecureStorage();

  final SharedPreferences _prefs;
  final FlutterSecureStorage _secure;

  static String _key(String serverId) => 'dear_baby_server_tokens_$serverId';
  static String _fallbackKey(String serverId) =>
      'dear_baby_server_tokens_fallback_$serverId';

  Future<AuthTokenPair?> read(String serverId) async {
    if (serverId.isEmpty) return null;
    String? raw;
    try {
      raw = await _secure.read(key: _key(serverId));
    } catch (_) {
      raw = null;
    }
    raw ??= _prefs.getString(_fallbackKey(serverId));
    if (raw == null || raw.isEmpty) return null;
    try {
      final map = (jsonDecode(raw) as Map).cast<String, dynamic>();
      final access = map['access_token'] as String? ?? '';
      final refresh = map['refresh_token'] as String? ?? '';
      if (access.isEmpty || refresh.isEmpty) return null;
      return AuthTokenPair(
        accessToken: access,
        refreshToken: refresh,
        expiresInSeconds: (map['expires_in_seconds'] as num?)?.toInt() ?? 7200,
      );
    } catch (_) {
      return null;
    }
  }

  Future<void> write(String serverId, AuthTokenPair? tokens) async {
    if (serverId.isEmpty) return;
    final key = _key(serverId);
    final fallbackKey = _fallbackKey(serverId);
    if (tokens == null) {
      try {
        await _secure.delete(key: key);
      } catch (_) {}
      await _prefs.remove(fallbackKey);
      return;
    }
    final raw = jsonEncode({
      'access_token': tokens.accessToken,
      'refresh_token': tokens.refreshToken,
      'expires_in_seconds': tokens.expiresInSeconds,
    });
    try {
      await _secure.write(key: key, value: raw);
      await _prefs.remove(fallbackKey);
    } catch (_) {
      await _prefs.setString(fallbackKey, raw);
    }
  }

  Future<void> clear(String serverId) => write(serverId, null);
}
