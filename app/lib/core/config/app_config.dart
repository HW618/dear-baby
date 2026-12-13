/// Runtime configuration injected via `--dart-define`.
///
/// Example (LAN integration with the Go server):
/// `flutter run --dart-define=API_BASE_URL=http://192.168.1.100:8080`
class AppConfig {
  const AppConfig._();

  /// Client version reported to `server-info` and used for `min_app_version`.
  static const String appVersion = '1.3.0';

  /// Fallback base URL used only before a runtime server profile is selected
  /// (development / `--dart-define=API_BASE_URL=...`).
  static const String apiBaseUrl = String.fromEnvironment(
    'API_BASE_URL',
    defaultValue: 'http://localhost:8080',
  );

  static const String env = String.fromEnvironment(
    'APP_ENV',
    defaultValue: 'development',
  );
}
