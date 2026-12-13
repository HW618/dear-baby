import 'package:shared_preferences/shared_preferences.dart';

class UpdatePreferences {
  UpdatePreferences(this._prefs);

  static const _autoCheckKey = 'update.auto_check';
  static const _wifiOnlyKey = 'update.wifi_only';

  final SharedPreferences _prefs;

  bool get autoCheck => _prefs.getBool(_autoCheckKey) ?? true;
  bool get wifiOnly => _prefs.getBool(_wifiOnlyKey) ?? true;

  Future<void> setAutoCheck(bool value) => _prefs.setBool(_autoCheckKey, value);
  Future<void> setWifiOnly(bool value) => _prefs.setBool(_wifiOnlyKey, value);
}
