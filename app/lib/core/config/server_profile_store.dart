import 'dart:convert';

import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/config/server_profile.dart';

/// Persists connection profiles and the currently selected profile.
///
/// Profile metadata is not secret (server_id, display name, candidate URLs).
/// Per-server tokens live in [ServerTokenStore].
class ServerProfileStore {
  ServerProfileStore(this._prefs);

  static const _profilesKey = 'dear_baby_server_profiles_v1';
  static const _activeKey = 'dear_baby_server_profile_active_v1';

  final SharedPreferences _prefs;

  List<ServerProfile> _profiles = const [];
  String _activeServerId = '';

  List<ServerProfile> get profiles => List.unmodifiable(_profiles);
  String get activeServerId => _activeServerId;

  ServerProfile? get activeProfile {
    for (final profile in _profiles) {
      if (profile.serverId == _activeServerId) return profile;
    }
    return null;
  }

  Future<void> load() async {
    final raw = _prefs.getString(_profilesKey);
    if (raw == null || raw.isEmpty) {
      _profiles = const [];
    } else {
      try {
        final list = (jsonDecode(raw) as List).whereType<Map>();
        _profiles = list
            .map((item) => ServerProfile.fromJson(item.cast<String, dynamic>()))
            .where((profile) => profile.serverId.isNotEmpty)
            .toList(growable: false);
      } catch (_) {
        _profiles = const [];
      }
    }
    _activeServerId = (_prefs.getString(_activeKey) ?? '').trim();
    if (activeProfile == null) {
      _activeServerId = '';
    }
  }

  Future<void> upsert(ServerProfile profile) async {
    final next = List<ServerProfile>.from(_profiles);
    final index = next.indexWhere((item) => item.serverId == profile.serverId);
    if (index >= 0) {
      next[index] = profile;
    } else {
      next.add(profile);
    }
    _profiles = next;
    await _persistProfiles();
  }

  Future<void> remove(String serverId) async {
    _profiles = _profiles
        .where((profile) => profile.serverId != serverId)
        .toList(growable: false);
    await _persistProfiles();
    if (_activeServerId == serverId) {
      await setActive('');
    }
  }

  Future<void> setActive(String serverId) async {
    final exists = _profiles.any((profile) => profile.serverId == serverId);
    _activeServerId = exists ? serverId : '';
    if (_activeServerId.isEmpty) {
      await _prefs.remove(_activeKey);
    } else {
      await _prefs.setString(_activeKey, _activeServerId);
    }
  }

  ServerProfile? byId(String serverId) {
    for (final profile in _profiles) {
      if (profile.serverId == serverId) return profile;
    }
    return null;
  }

  Future<void> _persistProfiles() async {
    await _prefs.setString(
      _profilesKey,
      jsonEncode(_profiles.map((profile) => profile.toJson()).toList()),
    );
  }
}
