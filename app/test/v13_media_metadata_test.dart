import 'dart:io';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:image_picker/image_picker.dart';

import 'package:dear_baby/core/media/photo_metadata.dart';

Uint8List _box(String type, List<int> payload) {
  final size = 8 + payload.length;
  final out = Uint8List(size);
  final view = ByteData.sublistView(out);
  view.setUint32(0, size);
  out.setRange(4, 8, type.codeUnits);
  out.setRange(8, size, payload);
  return out;
}

Uint8List _mvhdPayload({
  required int creationSeconds,
  required int timescale,
  required int duration,
}) {
  final payload = Uint8List(100);
  final view = ByteData.sublistView(payload);
  payload[0] = 0; // version 0
  view.setUint32(4, creationSeconds);
  view.setUint32(8, creationSeconds);
  view.setUint32(12, timescale);
  view.setUint32(16, duration);
  return payload;
}

Uint8List _tkhdPayload({required int width, required int height}) {
  final payload = Uint8List(84);
  payload[0] = 0; // version 0
  final view = ByteData.sublistView(payload);
  view.setUint32(76, width * 65536);
  view.setUint32(80, height * 65536);
  return payload;
}

void main() {
  late Directory tempDir;

  setUp(() async {
    tempDir = await Directory.systemTemp.createTemp('dear_baby_media_test');
  });

  tearDown(() async {
    if (await tempDir.exists()) {
      await tempDir.delete(recursive: true);
    }
  });

  test('reads MP4 mvhd creation time, duration and tkhd dimensions', () async {
    // 2026-12-01T00:00:00Z in the 1904 epoch.
    final unix = DateTime.utc(2026, 12, 1).millisecondsSinceEpoch ~/ 1000;
    final creation = unix + 2082844800;

    final moov = _box('moov', <int>[
      ..._box(
        'mvhd',
        _mvhdPayload(
          creationSeconds: creation,
          timescale: 1000,
          duration: 5000,
        ),
      ),
      ..._box(
        'trak',
        _box('tkhd', _tkhdPayload(width: 1920, height: 1080)),
      ),
    ]);
    final file = File('${tempDir.path}/clip.mp4')
      ..writeAsBytesSync(<int>[
        ..._box('ftyp', 'isom'.codeUnits),
        ...moov,
      ]);

    final item = await const AlbumMediaMetadataReader()
        .read(XFile(file.path, name: 'clip.mp4'));

    expect(item, isNotNull);
    expect(item!.mediaType, 'video');
    expect(item.contentType, 'video/mp4');
    expect(item.durationSec, 5);
    expect(item.width, 1920);
    expect(item.height, 1080);
    expect(item.embeddedTakenAt, DateTime.utc(2026, 12, 1));
    expect(item.hasEmbeddedTime, isTrue);
    // mvhd time is UTC; the recorded offset must match how the UI renders it
    // locally so the server derives the same shooting month.
    expect(
      item.takenOffsetMinutes,
      DateTime.utc(2026, 12, 1).toLocal().timeZoneOffset.inMinutes,
    );
    expect(item.sha256, hasLength(64));
  });

  test('video without mvhd falls back to file time and flags missing time',
      () async {
    final file = File('${tempDir.path}/plain.mov')
      ..writeAsBytesSync(<int>[
        ..._box('ftyp', 'qt  '.codeUnits),
        ..._box('mdat', List<int>.filled(16, 0)),
      ]);

    final item = await const AlbumMediaMetadataReader()
        .read(XFile(file.path, name: 'plain.mov'));

    expect(item, isNotNull);
    expect(item!.mediaType, 'video');
    expect(item.contentType, 'video/quicktime');
    expect(item.embeddedTakenAt, isNull);
    expect(item.hasEmbeddedTime, isFalse);
    expect(item.fileTime.year, greaterThanOrEqualTo(2020));
  });

  test('converts EXIF wall clock + offset to UTC exactly once', () {
    final wall = DateTime.utc(2026, 12, 1, 8, 30);
    expect(
      AlbumMediaMetadataReader.exifCapturedAtUtc(
        wall,
        offsetMinutes: 480,
      ),
      DateTime.utc(2026, 12, 1, 0, 30),
    );
    expect(
      AlbumMediaMetadataReader.exifCapturedAtUtc(
        wall,
        offsetMinutes: -300,
      ),
      DateTime.utc(2026, 12, 1, 13, 30),
    );
  });

  test('guesses image and video content types', () {
    expect(AlbumMediaMetadataReader.guessContentType('a.JPG'), 'image/jpeg');
    expect(AlbumMediaMetadataReader.guessContentType('a.png'), 'image/png');
    expect(AlbumMediaMetadataReader.guessContentType('a.webp'), 'image/webp');
    expect(
        AlbumMediaMetadataReader.guessContentType('a.mov'), 'video/quicktime');
    expect(AlbumMediaMetadataReader.guessContentType('a.mp4'), 'video/mp4');
  });
}
