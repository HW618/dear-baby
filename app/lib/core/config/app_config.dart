import 'package:flutter/foundation.dart';

/// Runtime configuration injected via `--dart-define`.
///
/// Example (LAN integration with the Go server):
/// `flutter run --dart-define=API_BASE_URL=http://192.168.1.100:8080`
class AppConfig {
  const AppConfig._();

  /// Client version reported to `server-info` and used for `min_app_version`.
  static const String appVersion = '1.5.0';

  /// Fallback base URL used only before a runtime server profile is selected
  /// (development / `--dart-define=API_BASE_URL=...`).
  ///
  /// On Android the host machine is reachable from an emulator only via
  /// `10.0.2.2` (`localhost` is the emulator itself), so debug Android
  /// builds default to the emulator alias. Release builds keep the
  /// loopback default: `10.0.2.2` is a routable RFC1918 address on real
  /// networks and must never become a silent cleartext endpoint there.
  /// Real deployments still go through the server-connection flow or an
  /// explicit define.
  static String get apiBaseUrl {
    const configured = String.fromEnvironment('API_BASE_URL', defaultValue: '');
    if (configured.isNotEmpty) return configured;
    if (!kIsWeb &&
        kDebugMode &&
        defaultTargetPlatform == TargetPlatform.android) {
      return 'http://10.0.2.2:8080';
    }
    return 'http://localhost:8080';
  }

  static const String env = String.fromEnvironment(
    'APP_ENV',
    defaultValue: 'development',
  );
}
