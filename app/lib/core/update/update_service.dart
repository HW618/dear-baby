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

  Future<AppReleaseStatus?> check({
    String? baseUrl,
    String? platform,
  }) async {
    final base = _base(baseUrl);
    if (base.isEmpty) return null;
    final target = platform ?? (Platform.isIOS ? 'ios' : 'android');
    final current = _currentVersion();
    try {
      final response = await _dio.get<Map<String, dynamic>>(
        '$base/api/v1/public/app-releases/latest',
        queryParameters: {
          'platform': target,
          'current_version': current.version,
          'current_build': current.buildNumber,
        },
        options: Options(
          connectTimeout: const Duration(seconds: 8),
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
          compareReleaseVersionFor(
                target,
                latest.version,
                latest.buildNumber,
                current.version,
                current.buildNumber,
              ) <=
              0) {
        status = status.copyWith(updateAvailable: false);
      }
      return status;
    } catch (_) {
      // A malformed manifest, timeout, or plugin error must degrade to "no
      // update" instead of crashing the settings action.
      return null;
    }
  }

  Future<File> download(
    AppReleaseInfo release, {
    void Function(int received, int total)? onProgress,
    CancelToken? cancelToken,
  }) async {
    final base = _base(null);
    final raw = release.downloadUrl.trim();
    if (raw.isEmpty) {
      throw const ApkDownloadException('服务器未提供安装包地址');
    }
    final Uri? uri;
    if (raw.startsWith('http://') || raw.startsWith('https://')) {
      uri = Uri.tryParse(raw);
    } else if (base.isNotEmpty) {
      uri = Uri.parse('$base/').resolve(raw);
    } else {
      uri = null;
    }
    if (uri == null ||
        uri.host.isEmpty ||
        (uri.scheme != 'http' && uri.scheme != 'https')) {
      throw const ApkDownloadException('安装包地址无效，请稍后重试');
    }
    if (release.sizeBytes <= 0 || release.sha256.isEmpty) {
      throw const ApkDownloadException('安装包信息不完整，请刷新后重试');
    }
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
