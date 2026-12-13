import 'dart:async';

import 'package:package_info_plus/package_info_plus.dart';

/// `AppStore.load()` reads the installed version through package_info_plus.
/// Without a platform host the method-channel call never resolves under
/// `flutter test`, so every test executable starts with the version mocked.
Future<void> testExecutable(FutureOr<void> Function() testMain) async {
  PackageInfo.setMockInitialValues(
    appName: '亲亲宝贝',
    packageName: 'com.dearbaby.app',
    version: '1.3.0',
    buildNumber: '3',
    buildSignature: '',
  );
  await testMain();
}
