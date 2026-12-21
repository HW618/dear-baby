import 'dart:io';

import 'package:flutter/services.dart';
import 'package:url_launcher/url_launcher.dart';

/// Opens this app's page in the OS settings so the user can grant a
/// previously denied permission (e.g. photo library). Returns false when the
/// platform cannot open it.
Future<bool> openAppSystemSettings() async {
  try {
    if (Platform.isIOS) {
      return await launchUrl(Uri.parse('app-settings:'));
    }
    if (Platform.isAndroid) {
      const channel = MethodChannel('com.dearbaby.dear_baby/system');
      return await channel.invokeMethod<bool>('openAppSettings') ?? false;
    }
  } catch (_) {}
  return false;
}
