import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_localizations/flutter_localizations.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/features/auth/login_page.dart';
import 'package:dear_baby/features/home/home_shell.dart';

class DearBabyApp extends StatefulWidget {
  const DearBabyApp({super.key, required this.store});

  final AppStore store;

  @override
  State<DearBabyApp> createState() => _DearBabyAppState();
}

class _DearBabyAppState extends State<DearBabyApp> with WidgetsBindingObserver {
  // ThemeData depends only on the palette, so build each brightness once
  // instead of on every store notification.
  static final _lightTheme =
      buildAppTheme(AppPalette.light, brightness: Brightness.light);
  static final _darkTheme =
      buildAppTheme(AppPalette.dark, brightness: Brightness.dark);

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) {
      unawaited(widget.store.onAppResumed());
    }
  }

  @override
  Widget build(BuildContext context) {
    final store = widget.store;
    return StoreProvider(
      store: store,
      child: AnimatedBuilder(
        animation: store,
        builder: (context, _) {
          return MaterialApp(
            title: '亲亲宝贝',
            debugShowCheckedModeBanner: false,
            theme: _lightTheme,
            darkTheme: _darkTheme,
            themeMode: store.themeMode,
            locale: const Locale('zh', 'CN'),
            supportedLocales: const [Locale('zh', 'CN'), Locale('en')],
            localizationsDelegates: const [
              GlobalMaterialLocalizations.delegate,
              GlobalWidgetsLocalizations.delegate,
              GlobalCupertinoLocalizations.delegate,
            ],
            builder: (context, child) {
              final media = MediaQuery.of(context);
              final scale = store.settings.elderMode ? 1.14 : 1.0;
              return MediaQuery(
                data: media.copyWith(
                  textScaler: TextScaler.linear(scale),
                ),
                child: child ?? const SizedBox.shrink(),
              );
            },
            home: store.loggedIn ? const HomeShell() : const LoginPage(),
          );
        },
      ),
    );
  }
}
