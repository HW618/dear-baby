import 'dart:io';

import 'package:open_filex/open_filex.dart';
import 'package:url_launcher/url_launcher.dart';

class ApkInstallException implements Exception {
  const ApkInstallException(this.message);
  final String message;
  @override
  String toString() => message;
}

class ApkInstaller {
  Future<void> install(File apk) async {
    if (!Platform.isAndroid) {
      throw const ApkInstallException('当前平台不支持应用内安装');
    }
    final result = await OpenFilex.open(
      apk.path,
      type: 'application/vnd.android.package-archive',
    );
    if (result.type != ResultType.done) {
      throw ApkInstallException(
          result.message.isEmpty ? '无法启动系统安装器' : result.message);
    }
  }

  Future<void> openStore(String url) async {
    final uri = Uri.tryParse(url);
    if (uri == null ||
        !await launchUrl(uri, mode: LaunchMode.externalApplication)) {
      throw const ApkInstallException('无法打开商店链接');
    }
  }
}
