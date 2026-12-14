import 'package:shared_preferences/shared_preferences.dart';

class UpdatePreferences {
  UpdatePreferences(this._prefs);

  static const _autoCheckKey = 'update.auto_check';

  final SharedPreferences _prefs;

  bool get autoCheck => _prefs.getBool(_autoCheckKey) ?? true;

  Future<void> setAutoCheck(bool value) => _prefs.setBool(_autoCheckKey, value);
}
