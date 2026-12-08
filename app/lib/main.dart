import 'package:dear_baby/core/config/app_config.dart';
import 'package:flutter/material.dart';

void main() {
  runApp(const DearBabyApp());
}

class DearBabyApp extends StatelessWidget {
  const DearBabyApp({super.key});

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: '亲亲宝贝',
      theme: ThemeData(
        useMaterial3: true,
        scaffoldBackgroundColor: const Color(0xFFFDF4E8),
        colorScheme: ColorScheme.fromSeed(
          seedColor: const Color(0xFFE9895B),
          surface: const Color(0xFFFFFDF9),
        ),
      ),
      home: const _BootstrapPlaceholderPage(),
    );
  }
}

class _BootstrapPlaceholderPage extends StatelessWidget {
  const _BootstrapPlaceholderPage();

  @override
  Widget build(BuildContext context) {
    return const Scaffold(
      body: Center(
        child: Padding(
          padding: EdgeInsets.all(24),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(
                '亲亲宝贝 (Qinqin Baby)',
                style: TextStyle(fontSize: 22, fontWeight: FontWeight.w700),
              ),
              SizedBox(height: 12),
              Text(
                'API Base URL: ${AppConfig.apiBaseUrl}',
                textAlign: TextAlign.center,
              ),
            ],
          ),
        ),
      ),
    );
  }
}
