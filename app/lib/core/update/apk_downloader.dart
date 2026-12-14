import 'dart:async';
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:dio/dio.dart';

class ApkDownloadException implements Exception {
  const ApkDownloadException(this.message);
  final String message;
  @override
  String toString() => message;
}

class ApkChecksumException extends ApkDownloadException {
  const ApkChecksumException(super.message);
}

class ApkSizeException extends ApkDownloadException {
  const ApkSizeException(super.message);
}

class ApkDownloader {
  ApkDownloader(this._dio);

  final Dio _dio;

  Future<File> download({
    required Uri uri,
    required Directory directory,
    required String fileName,
    required String sha256,
    required int sizeBytes,
    void Function(int received, int total)? onProgress,
    CancelToken? cancelToken,
  }) async {
    await directory.create(recursive: true);
    final target = File('${directory.path}/$fileName');
    final part = File('${target.path}.part');
    var start = 0;
    if (await part.exists()) {
      start = await part.length();
      if (start > sizeBytes) {
        await part.delete();
        start = 0;
      }
    }
    if (start == sizeBytes && sizeBytes > 0) {
      return _finalize(part, target, sha256, sizeBytes);
    }

    final response = await _dio.get<ResponseBody>(
      uri.toString(),
      options: Options(
        responseType: ResponseType.stream,
        connectTimeout: const Duration(seconds: 20),
        receiveTimeout: const Duration(minutes: 30),
        headers: {
          if (start > 0) 'Range': 'bytes=$start-',
          if (start > 0) 'If-Range': '"sha256:$sha256"',
        },
        validateStatus: (code) => code == 200 || code == 206,
      ),
      cancelToken: cancelToken,
    );
    final body = response.data;
    if (body == null) {
      throw const ApkDownloadException('安装包下载失败，请稍后重试');
    }
    var status = response.statusCode ?? 0;
    if (status == 200) {
      start = 0;
    }
    final sink = await part.open(
      mode: start > 0 && status == 206 ? FileMode.append : FileMode.write,
    );
    var received = start;
    onProgress?.call(received, sizeBytes);
    try {
      await for (final chunk in body.stream) {
        await sink.writeFrom(chunk);
        received += chunk.length;
        onProgress?.call(received, sizeBytes);
      }
    } finally {
      await sink.close();
    }
    if (received != sizeBytes) {
      throw ApkSizeException('安装包大小不完整：$received/$sizeBytes');
    }
    return _finalize(part, target, sha256, sizeBytes);
  }

  Future<File> _finalize(
    File part,
    File target,
    String expectedSha256,
    int sizeBytes,
  ) async {
    final digest = await sha256.bind(part.openRead()).first;
    if (digest.toString().toLowerCase() != expectedSha256.toLowerCase()) {
      if (await part.exists()) await part.delete();
      throw const ApkChecksumException('安装包校验失败，请重新下载');
    }
    if (await target.exists()) await target.delete();
    return part.rename(target.path);
  }
}
