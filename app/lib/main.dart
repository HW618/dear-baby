import 'dart:async';
import 'dart:io';

import 'package:flutter/material.dart';

import 'package:dear_baby/app.dart';
import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/network/server_tls_policy.dart';
import 'package:dear_baby/core/notifications/reminder_service.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  // Route every default HttpClient (images, ad-hoc downloads) through the
  // same endpoint-scoped certificate policy as the API client.
  HttpOverrides.global = ServerTlsHttpOverrides();
  final store = AppStore(enableRemote: true);
  // Notification setup and the persisted-store load are independent platform
  // channels; overlap them so neither waits for the other before first frame.
  final reminderInit =
      ReminderService.instance.init().catchError((Object _) {});
  await store.load();
  runApp(DearBabyApp(store: store));
  unawaited(reminderInit);
  // Upload-queue hydration touches secure storage; keep it off the first frame.
  WidgetsBinding.instance.addPostFrameCallback(
    (_) => store.startDeferredStartup(),
  );
}
