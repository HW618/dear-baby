/// Runtime configuration injected via `--dart-define`.
///
/// Example (LAN integration with the Go server):
/// `flutter run --dart-define=API_BASE_URL=http://192.168.1.100:8080`
class AppConfig {
  const AppConfig._();

  static const String apiBaseUrl = String.fromEnvironment(
    'API_BASE_URL',
    defaultValue: 'http://localhost:8080',
  );

  static const String env = String.fromEnvironment(
    'APP_ENV',
    defaultValue: 'development',
  );
}
