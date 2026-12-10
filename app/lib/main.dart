import 'package:flutter/material.dart';

import 'package:dear_baby/app.dart';
import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/notifications/reminder_service.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  await ReminderService.instance.init();
  final store = AppStore(enableRemote: true);
  await store.load();
  runApp(DearBabyApp(store: store));
}
