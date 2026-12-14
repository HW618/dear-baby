import 'dart:io';
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
import 'package:exif/exif.dart';
import 'package:image_picker/image_picker.dart';

/// A picked file with the metadata needed for the V1.3 album import.
class AlbumImportItem {
  AlbumImportItem({
    required this.path,
    required this.filename,
    required this.contentType,
    required this.mediaType,
    required this.sizeBytes,
    required this.sha256,
    required this.embeddedTakenAt,
    required this.fileTime,
    this.takenOffsetMinutes,
    this.latitude,
    this.longitude,
    this.width,
    this.height,
    this.durationSec,
    this.city,
    this.district,
    this.locationSource = 'none',
  });

  final String path;
  final String filename;
  final String contentType;
  final String mediaType;
  final int sizeBytes;
  final String sha256;

  /// Non-null only when the file itself carries a capture time.
  final DateTime? embeddedTakenAt;
  final DateTime fileTime;
  final int? takenOffsetMinutes;
  final double? latitude;
  final double? longitude;
  final int? width;
  final int? height;
  final int? durationSec;

  String? city;
  String? district;
  String locationSource;

  bool get hasEmbeddedTime => embeddedTakenAt != null;
  bool get isVideo => mediaType == 'video';

  DateTime effectiveTakenAt({required bool useToday}) {
    if (embeddedTakenAt != null) return embeddedTakenAt!;
    return useToday ? DateTime.now() : fileTime;
  }

  String get metadataSource {
    if (embeddedTakenAt != null) return 'exif';
    return 'file';
  }
}

/// Reads EXIF / MP4 `mvhd` metadata without any network call.
class AlbumMediaMetadataReader {
  const AlbumMediaMetadataReader();

  static const int _maxBytes = 50 * 1024 * 1024;

  /// The V1.3 contract accepts JPEG/PNG/WebP images and MP4/QuickTime video.
  /// HEIC is deliberately rejected here because the server cannot store it;
  /// sending it would fail after a full upload.
  static const Set<String> _supportedContentTypes = {
    'image/jpeg',
    'image/png',
    'image/webp',
    'video/mp4',
    'video/quicktime',
  };

  static String _normalizeContentType(String raw) {
    final lower = raw.trim().toLowerCase();
    if (lower == 'image/jpg') return 'image/jpeg';
    return lower;
  }

  Future<AlbumImportItem?> read(XFile file) async {
    final size = await file.length();
    if (size <= 0 || size > _maxBytes) return null;
    final name = file.name.isEmpty
        ? file.path.split(Platform.pathSeparator).last
        : file.name;
    final contentType = _normalizeContentType(
      file.mimeType ?? guessContentType(name),
    );
    if (!_supportedContentTypes.contains(contentType)) return null;
    final mediaType = contentType.startsWith('video/') ? 'video' : 'image';
    final fileTime = await _safeFileTime(file.path);
    final hash = await _sha256File(file.path);
    if (hash == null) return null;

    DateTime? embedded;
    int? offsetMinutes;
    double? lat;
    double? lng;
    int? width;
    int? height;
    int? durationSec;

    if (mediaType == 'image') {
      final exif = await _readExif(file.path);
      final exifWallClock = _exifDateTime(exif);
      if (exifWallClock != null) {
        // Without OffsetTime, interpret the EXIF wall clock in the device's
        // local zone and record that offset so the server can derive the
        // shooting month in the same zone.
        offsetMinutes = _exifOffsetMinutes(exif) ??
            deviceOffsetMinutesForWallClock(exifWallClock);
        embedded = exifCapturedAtUtc(
          exifWallClock,
          offsetMinutes: offsetMinutes,
        );
      }
      lat = _exifCoordinate(
        exif.tags['GPS GPSLatitude'],
        exif.tags['GPS GPSLatitudeRef']?.printable,
      );
      lng = _exifCoordinate(
        exif.tags['GPS GPSLongitude'],
        exif.tags['GPS GPSLongitudeRef']?.printable,
      );
      width = _exifInt(exif, 'EXIF ExifImageWidth') ??
          _exifInt(exif, 'EXIF PixelXDimension');
      height = _exifInt(exif, 'EXIF ExifImageLength') ??
          _exifInt(exif, 'EXIF PixelYDimension');
    } else {
      final video = await _readMp4(file.path);
      embedded = video.creationTime;
      // MP4 `mvhd` creation time is a UTC instant with no zone attached. The
      // UI shows it in the device's local zone, so record that same offset —
      // otherwise `taken_month` is derived in UTC and a video shot near
      // midnight on the last day of a month lands in the wrong month.
      offsetMinutes = embedded?.toLocal().timeZoneOffset.inMinutes;
      width = video.width;
      height = video.height;
      durationSec = video.durationSec;
    }

    return AlbumImportItem(
      path: file.path,
      filename: name,
      contentType: contentType,
      mediaType: mediaType,
      sizeBytes: size,
      sha256: hash,
      embeddedTakenAt: embedded,
      fileTime: fileTime,
      takenOffsetMinutes: offsetMinutes,
      latitude: lat,
      longitude: lng,
      width: width,
      height: height,
      durationSec: durationSec,
      locationSource: (lat != null && lng != null) ? 'exif_gps' : 'none',
    );
  }

  static String guessContentType(String name) {
    final lower = name.toLowerCase();
    if (lower.endsWith('.png')) return 'image/png';
    if (lower.endsWith('.webp')) return 'image/webp';
    if (lower.endsWith('.mov')) return 'video/quicktime';
    if (lower.endsWith('.mp4')) return 'video/mp4';
    if (lower.endsWith('.heic')) return 'image/heic';
    if (lower.endsWith('.heif')) return 'image/heif';
    if (lower.endsWith('.gif')) return 'image/gif';
    return 'image/jpeg';
  }

  Future<DateTime> _safeFileTime(String path) async {
    try {
      return await File(path).lastModified();
    } catch (_) {
      return DateTime.now();
    }
  }

  Future<ExifData> _readExif(String path) async {
    try {
      final raf = await File(path).open();
      try {
        // EXIF lives near the start for JPEG; 4MB covers all normal files.
        final bytes = await raf.read(4 * 1024 * 1024);
        final tags = await readExifFromBytes(bytes);
        return ExifData(tags, const []);
      } finally {
        await raf.close();
      }
    } catch (_) {
      return ExifData.withWarning('exif unavailable');
    }
  }

  /// Converts an EXIF wall clock (a UTC-typed [DateTime] whose fields are the
  /// photographed local time) into the real UTC instant.
  ///
  /// EXIF stores local time plus an optional UTC offset. Subtracting the offset
  /// exactly once yields UTC; doing it again in [DateTime.toUtc] would shift the
  /// instant by the device time zone.
  static DateTime exifCapturedAtUtc(
    DateTime exifWallClock, {
    required int offsetMinutes,
  }) =>
      exifWallClock.subtract(Duration(minutes: offsetMinutes));

  /// Resolves the device's UTC offset for the date carried by an EXIF wall
  /// clock. Used when the file has no `OffsetTimeOriginal`.
  static int deviceOffsetMinutesForWallClock(DateTime exifWallClock) {
    final local = DateTime(
      exifWallClock.year,
      exifWallClock.month,
      exifWallClock.day,
      exifWallClock.hour,
      exifWallClock.minute,
      exifWallClock.second,
    );
    return local.timeZoneOffset.inMinutes;
  }

  DateTime? _exifDateTime(ExifData data) {
    final raw = data.tags['EXIF DateTimeOriginal']?.printable ??
        data.tags['Image DateTime']?.printable;
    if (raw == null) return null;
    final match = RegExp(r'(\d{4}):(\d{2}):(\d{2})[ T](\d{2}):(\d{2}):(\d{2})')
        .firstMatch(raw);
    if (match == null) return null;
    // UTC-typed on purpose: the fields are a wall clock, not an instant.
    return DateTime.utc(
      int.parse(match.group(1)!),
      int.parse(match.group(2)!),
      int.parse(match.group(3)!),
      int.parse(match.group(4)!),
      int.parse(match.group(5)!),
      int.parse(match.group(6)!),
    );
  }

  int? _exifOffsetMinutes(ExifData data) {
    final raw = data.tags['EXIF OffsetTimeOriginal']?.printable ??
        data.tags['EXIF OffsetTime']?.printable;
    if (raw == null) return null;
    final match = RegExp(r'([+-])(\d{2}):?(\d{2})').firstMatch(raw.trim());
    if (match == null) return null;
    final sign = match.group(1) == '-' ? -1 : 1;
    final hours = int.parse(match.group(2)!);
    final minutes = int.parse(match.group(3)!);
    return sign * (hours * 60 + minutes);
  }

  int? _exifInt(ExifData data, String key) {
    final value = data.tags[key];
    if (value == null) return null;
    final list = value.values.toList();
    if (list.isEmpty) return null;
    final first = list.first;
    if (first is int) return first;
    try {
      return int.tryParse(value.printable);
    } catch (_) {
      return null;
    }
  }

  double? _exifCoordinate(IfdTag? tag, String? ref) {
    if (tag == null) return null;
    final values = tag.values.toList();
    if (values.length < 3) return null;
    double part(int index) {
      final value = values[index];
      if (value is Ratio) {
        if (value.denominator == 0) return 0;
        return value.numerator / value.denominator;
      }
      if (value is int) return value.toDouble();
      return 0;
    }

    var result = part(0) + part(1) / 60 + part(2) / 3600;
    final direction = (ref ?? '').trim().toUpperCase();
    if (direction == 'S' || direction == 'W') result = -result;
    if (result == 0) return null;
    return result;
  }

  Future<String?> _sha256File(String path) async {
    try {
      final digest = await sha256.bind(File(path).openRead()).first;
      return digest.toString();
    } catch (_) {
      return null;
    }
  }

  Future<_Mp4Info> _readMp4(String path) async {
    final raf = await File(path).open();
    try {
      final length = await raf.length();
      var position = 0;
      while (position + 8 <= length) {
        await raf.setPosition(position);
        final header = await raf.read(8);
        if (header.length < 8) break;
        var size = ByteData.sublistView(header).getUint32(0);
        final type = String.fromCharCodes(header.sublist(4, 8));
        var headerSize = 8;
        if (size == 1) {
          final extended = await raf.read(8);
          if (extended.length < 8) break;
          size = ByteData.sublistView(extended).getUint64(0);
          headerSize = 16;
        } else if (size == 0) {
          size = length - position;
        }
        if (size < headerSize) break;
        if (type == 'moov') {
          final payloadLength = (size - headerSize).clamp(0, 32 * 1024 * 1024);
          await raf.setPosition(position + headerSize);
          final payload = await raf.read(payloadLength);
          return _parseMoov(payload);
        }
        position += size;
      }
    } finally {
      await raf.close();
    }
    return const _Mp4Info();
  }

  _Mp4Info _parseMoov(Uint8List payload) {
    var offset = 0;
    DateTime? creation;
    int? width;
    int? height;
    int? durationSec;
    while (offset + 8 <= payload.length) {
      final view = ByteData.sublistView(payload, offset);
      var size = view.getUint32(0);
      final type =
          String.fromCharCodes(payload.sublist(offset + 4, offset + 8));
      var headerSize = 8;
      if (size == 1) {
        if (offset + 16 > payload.length) break;
        size = view.getUint64(8);
        headerSize = 16;
      } else if (size == 0) {
        size = payload.length - offset;
      }
      if (size < headerSize || offset + size > payload.length) break;
      final body = Uint8List.sublistView(
        payload,
        offset + headerSize,
        offset + size,
      );
      if (type == 'mvhd') {
        final info = _parseMvhd(body);
        creation ??= info.creationTime;
        durationSec ??= info.durationSec;
      } else if (type == 'trak') {
        final dims = _parseTrak(body);
        width ??= dims.width;
        height ??= dims.height;
      }
      offset += size;
    }
    return _Mp4Info(
      creationTime: creation,
      width: width,
      height: height,
      durationSec: durationSec,
    );
  }

  _Mp4Info _parseMvhd(Uint8List body) {
    if (body.length < 4) return const _Mp4Info();
    final version = body[0];
    final view = ByteData.sublistView(body);
    int creation;
    int timescale;
    int duration;
    if (version == 1) {
      if (body.length < 32) return const _Mp4Info();
      creation = view.getUint64(4);
      timescale = view.getUint32(20);
      duration = view.getUint64(24);
    } else {
      if (body.length < 20) return const _Mp4Info();
      creation = view.getUint32(4);
      timescale = view.getUint32(12);
      duration = view.getUint32(16);
    }
    return _Mp4Info(
      creationTime: _mp4Epoch(creation),
      durationSec: timescale > 0 && duration > 0 ? duration ~/ timescale : null,
    );
  }

  _Mp4Info _parseTrak(Uint8List body) {
    var offset = 0;
    while (offset + 8 <= body.length) {
      final view = ByteData.sublistView(body, offset);
      var size = view.getUint32(0);
      final type = String.fromCharCodes(body.sublist(offset + 4, offset + 8));
      var headerSize = 8;
      if (size == 1) {
        if (offset + 16 > body.length) break;
        size = view.getUint64(8);
        headerSize = 16;
      } else if (size == 0) {
        size = body.length - offset;
      }
      if (size < headerSize || offset + size > body.length) break;
      if (type == 'tkhd') {
        final payload =
            Uint8List.sublistView(body, offset + headerSize, offset + size);
        final dims = _parseTkhd(payload);
        return _Mp4Info(width: dims.width, height: dims.height);
      }
      offset += size;
    }
    return const _Mp4Info();
  }

  _Mp4Info _parseTkhd(Uint8List payload) {
    if (payload.length < 4) return const _Mp4Info();
    final version = payload[0];
    final view = ByteData.sublistView(payload);
    final base = version == 1 ? 88 : 76;
    if (payload.length < base + 8) return const _Mp4Info();
    final width = view.getUint32(base) ~/ 65536;
    final height = view.getUint32(base + 4) ~/ 65536;
    return _Mp4Info(
      width: width > 0 ? width : null,
      height: height > 0 ? height : null,
    );
  }

  DateTime? _mp4Epoch(int seconds) {
    if (seconds <= 0) return null;
    // MP4 uses 1904-01-01 UTC; convert to the Unix epoch.
    final unix = seconds - 2082844800;
    if (unix <= 0) return null;
    return DateTime.fromMillisecondsSinceEpoch(unix * 1000, isUtc: true);
  }
}

class _Mp4Info {
  const _Mp4Info({
    this.creationTime,
    this.width,
    this.height,
    this.durationSec,
  });

  final DateTime? creationTime;
  final int? width;
  final int? height;
  final int? durationSec;
}
