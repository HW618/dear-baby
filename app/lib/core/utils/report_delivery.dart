import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:path_provider/path_provider.dart';

enum ReportExportFormat { png, pdf, html }

class ReportDeliveryResult {
  const ReportDeliveryResult({
    required this.filePath,
    required this.savedLocation,
    required this.shared,
  });

  final String filePath;
  final String savedLocation;
  final bool shared;
}

typedef ReportDeliveryHandler = Future<ReportDeliveryResult> Function({
  required ReportExportFormat format,
  required Uint8List bytes,
  required String babyName,
  required bool openShare,
});

class ReportDeliveryService {
  static const MethodChannel _channel =
      MethodChannel('com.dearbaby.dear_baby/export');

  @visibleForTesting
  static ReportDeliveryHandler? overrideForTest;

  static Future<ReportDeliveryResult> deliver({
    required ReportExportFormat format,
    required Uint8List bytes,
    required String babyName,
    bool openShare = true,
    String fileSuffix = '就医报告',
    String shareTitle = '分享就医报告',
  }) async {
    final override = overrideForTest;
    if (override != null) {
      return override(
        format: format,
        bytes: bytes,
        babyName: babyName,
        openShare: openShare,
      );
    }

    final fileName = _buildFileName(babyName, format, fileSuffix: fileSuffix);
    final dir = await _resolveWorkingDir();
    final file = File('${dir.path}/$fileName');
    await file.writeAsBytes(bytes, flush: true);

    if (Platform.isAndroid) {
      try {
        final raw = await _channel.invokeMapMethod<String, dynamic>(
          'deliverReport',
          {
            'path': file.path,
            'fileName': fileName,
            'mimeType': _mimeType(format),
            'kind': format.name,
            'openShare': openShare,
            'shareTitle': shareTitle,
          },
        );
        final savedLocation = (raw?['savedLocation'] as String?)?.trim();
        final shared = raw?['shared'] as bool? ?? false;
        return ReportDeliveryResult(
          filePath: file.path,
          savedLocation: (savedLocation != null && savedLocation.isNotEmpty)
              ? savedLocation
              : fileName,
          shared: shared,
        );
      } on MissingPluginException {
        // Fallback for headless tests.
      }
    }

    return ReportDeliveryResult(
      filePath: file.path,
      savedLocation: fileName,
      shared: false,
    );
  }

  static Future<Directory> _resolveWorkingDir() async {
    try {
      final dir = await getTemporaryDirectory();
      final reportDir = Directory('${dir.path}/reports');
      if (!await reportDir.exists()) {
        await reportDir.create(recursive: true);
      }
      return reportDir;
    } catch (_) {
      return Directory.systemTemp.createTemp('dear_baby_report_');
    }
  }

  static String _sanitizeFilePart(String value, {required String fallback}) {
    final safe = value
        .trim()
        .replaceAll(RegExp(r'[\\/:*?"<>|\s]+'), '_')
        .replaceAll(RegExp(r'^_+|_+$'), '');
    return safe.isEmpty ? fallback : safe;
  }

  static String _buildFileName(
    String babyName,
    ReportExportFormat format, {
    String fileSuffix = '就医报告',
  }) {
    final prefix = _sanitizeFilePart(babyName, fallback: 'baby');
    final suffix = _sanitizeFilePart(fileSuffix, fallback: 'export');
    final now = DateTime.now();
    final stamp =
        '${now.year}${_two(now.month)}${_two(now.day)}_${_two(now.hour)}${_two(now.minute)}${_two(now.second)}';
    final ext = switch (format) {
      ReportExportFormat.png => 'png',
      ReportExportFormat.pdf => 'pdf',
      ReportExportFormat.html => 'html',
    };
    return '${prefix}_${suffix}_$stamp.$ext';
  }

  static String _mimeType(ReportExportFormat format) {
    switch (format) {
      case ReportExportFormat.png:
        return 'image/png';
      case ReportExportFormat.pdf:
        return 'application/pdf';
      case ReportExportFormat.html:
        return 'text/html';
    }
  }

  static String _two(int v) => v.toString().padLeft(2, '0');
}
