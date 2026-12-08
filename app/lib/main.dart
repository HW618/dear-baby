import 'package:flutter/material.dart';

import 'package:dear_baby/app.dart';
import 'package:dear_baby/core/data/app_store.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  final store = AppStore();
  await store.load();
  runApp(DearBabyApp(store: store));
}
