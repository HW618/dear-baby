import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:dear_baby/core/update/apk_downloader.dart';

void main() {
  late HttpServer server;
  late Uri uri;
  late List<int> payload;

  setUp(() async {
    payload = List<int>.generate(64, (i) => i);
    server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    uri = Uri.parse('http://127.0.0.1:${server.port}/app.apk');
    server.listen((request) async {
      final range = request.headers.value('range');
      var start = 0;
      if (range != null && range.startsWith('bytes=')) {
        final spec = range.substring(6);
        final dash = spec.indexOf('-');
        start = int.parse(spec.substring(0, dash));
        request.response.statusCode = HttpStatus.partialContent;
        request.response.headers.set(
          'Content-Range',
          'bytes $start-${payload.length - 1}/${payload.length}',
        );
      }
      request.response.headers
          .set('ETag', '"sha256:${sha256.convert(payload)}"');
      request.response.headers.contentType = ContentType.binary;
      request.response.add(payload.sublist(start));
      await request.response.close();
    });
  });

  tearDown(() async {
    await server.close(force: true);
  });

  test('resumes a partial download and verifies hash', () async {
    final dir = await Directory.systemTemp.createTemp('ota-test-');
    final hash = sha256.convert(payload).toString();
    final part = File('${dir.path}/app.apk.part');
    await part.writeAsBytes(payload.sublist(0, 16));

    final downloader = ApkDownloader(Dio());
    final file = await downloader.download(
      uri: uri,
      directory: dir,
      fileName: 'app.apk',
      sha256: hash,
      sizeBytes: payload.length,
    );
    expect(await file.readAsBytes(), payload);
    expect(await part.exists(), isFalse);
  });

  test('deletes a corrupt partial download', () async {
    final dir = await Directory.systemTemp.createTemp('ota-test-');
    final downloader = ApkDownloader(Dio());
    await expectLater(
      downloader.download(
        uri: uri,
        directory: dir,
        fileName: 'app.apk',
        sha256: List.filled(64, 'b').join(),
        sizeBytes: payload.length,
      ),
      throwsA(isA<ApkChecksumException>()),
    );
  });
}
