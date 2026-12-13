import 'dart:async';
import 'dart:io';

import 'package:dio/dio.dart';
import 'package:path_provider/path_provider.dart';

import 'package:dear_baby/core/update/apk_downloader.dart';
import 'package:dear_baby/core/update/apk_installer.dart';
import 'package:dear_baby/core/update/app_release.dart';
import 'package:dear_baby/core/update/update_preferences.dart';

class UpdateService {
  UpdateService({
    required Dio dio,
    required String Function() baseUrlProvider,
    required UpdatePreferences preferences,
    required AppVersion Function() currentVersion,
    ApkDownloader? downloader,
    ApkInstaller? installer,
    Future<Directory> Function()? updateDirectory,
  })  : _dio = dio,
        _baseUrlProvider = baseUrlProvider,
        _prefs = preferences,
        _currentVersion = currentVersion,
        _downloader = downloader ?? ApkDownloader(dio),
        _installer = installer ?? ApkInstaller(),
        _updateDirectory = updateDirectory ??
            (() async {
              final root = await getApplicationSupportDirectory();
              return Directory('${root.path}/updates');
            });

  final Dio _dio;
  final String Function() _baseUrlProvider;
  final UpdatePreferences _prefs;
  final AppVersion Function() _currentVersion;
  final ApkDownloader _downloader;
  final ApkInstaller _installer;
  final Future<Directory> Function() _updateDirectory;

  UpdatePreferences get preferences => _prefs;

  String _base(String? override) {
    final raw = (override ?? _baseUrlProvider()).trim();
    return raw.replaceAll(RegExp(r'/+$'), '');
  }

  Future<AppReleaseStatus?> check(
      {String? baseUrl, String platform = 'android'}) async {
    final base = _base(baseUrl);
    if (base.isEmpty) return null;
    final current = _currentVersion();
    try {
      final response = await _dio.get<Map<String, dynamic>>(
        '$base/api/v1/public/app-releases/latest',
        queryParameters: {
          'platform': platform,
          'current_version': current.version,
          'current_build': current.buildNumber,
        },
        options: Options(
          receiveTimeout: const Duration(seconds: 8),
          validateStatus: (code) => code == 200,
          headers: const {'Accept': 'application/json'},
        ),
      );
      final data = response.data;
      if (data == null) return null;
      var status = AppReleaseStatus.fromJson(data);
      final latest = status.latest;
      if (latest != null &&
          compareReleaseVersion(latest.version, latest.buildNumber,
                  current.version, current.buildNumber) <=
              0) {
        status = status.copyWith(updateAvailable: false);
      }
      return status;
    } on DioException {
      return null;
    }
  }

  Future<File> download(
    AppReleaseInfo release, {
    void Function(int received, int total)? onProgress,
    CancelToken? cancelToken,
  }) async {
    final base = _base(null);
    final raw = release.downloadUrl;
    final uri = Uri.parse(raw.startsWith('http') ? raw : '$base$raw');
    final dir = await _updateDirectory();
    final fileName = 'dear-baby-${release.version}+${release.buildNumber}.apk';
    return _downloader.download(
      uri: uri,
      directory: dir,
      fileName: fileName,
      sha256: release.sha256,
      sizeBytes: release.sizeBytes,
      onProgress: onProgress,
      cancelToken: cancelToken,
    );
  }

  Future<void> install(File apk) => _installer.install(apk);

  Future<void> openStore(String url) => _installer.openStore(url);
}
