import 'dart:async';

import 'package:image_picker/image_picker.dart';

import 'package:dear_baby/core/data/api_repository.dart';
import 'package:dear_baby/core/media/photo_metadata.dart';
import 'package:dear_baby/core/upload/upload_queue.dart';
import 'package:dear_baby/core/upload/upload_task.dart';

enum MissingTimeChoice { fileTime, today, pickDate }

/// Picks mixed image/video media, reads capture metadata, resolves offline
/// places and enqueues resumable uploads.
///
/// Selection is capped at 50 per batch by contract; a 100-item acceptance run
/// is performed as two batches, never one 100-item batch.
class AlbumImportController {
  AlbumImportController({
    required ApiRepository api,
    ImagePicker? picker,
    AlbumMediaMetadataReader reader = const AlbumMediaMetadataReader(),
  })  : _api = api,
        _picker = picker ?? ImagePicker(),
        _reader = reader;

  static const int maxBatchSize = 50;

  final ApiRepository _api;
  final ImagePicker _picker;
  final AlbumMediaMetadataReader _reader;

  /// Files skipped because of an unsupported format (for example HEIC), an
  /// unreadable file or the 50MB ceiling. The UI explains the skip instead of
  /// silently dropping the selection.
  int lastSkippedCount = 0;

  Future<List<AlbumImportItem>> pick({int limit = maxBatchSize}) async {
    final capped = limit.clamp(1, maxBatchSize);
    final files = await _picker.pickMultipleMedia(
      limit: capped,
      requestFullMetadata: true,
    );
    final items = <AlbumImportItem>[];
    final seenHashes = <String>{};
    lastSkippedCount = 0;
    for (final file in files.take(capped)) {
      final item = await _reader.read(file);
      if (item == null) {
        lastSkippedCount++;
        continue;
      }
      if (!seenHashes.add(item.sha256)) continue;
      items.add(item);
    }
    items.sort((a, b) {
      final aTime = a.embeddedTakenAt ?? a.fileTime;
      final bTime = b.embeddedTakenAt ?? b.fileTime;
      return aTime.compareTo(bTime);
    });
    // Location is enrichment only. Resolve it in the background so a slow or
    // unavailable offline geo database never delays the upload queue.
    unawaited(_attachPlaces(items));
    return items;
  }

  Future<void> _attachPlaces(List<AlbumImportItem> items) async {
    final indexes = <int>[];
    final points = <GeoPoint>[];
    for (var i = 0; i < items.length; i++) {
      final item = items[i];
      if (item.latitude == null || item.longitude == null) continue;
      indexes.add(i);
      points.add(GeoPoint(
        latitude: item.latitude!,
        longitude: item.longitude!,
      ));
    }
    if (points.isEmpty) return;
    List<GeoPlace?> places;
    try {
      places = await _api.reverseGeocode(points);
    } catch (_) {
      // Location is enrichment only; import must continue without it.
      places = List<GeoPlace?>.filled(points.length, null);
    }
    for (var i = 0; i < indexes.length; i++) {
      final item = items[indexes[i]];
      final place = i < places.length ? places[i] : null;
      if (place != null) {
        item.city = place.city;
        item.district = place.district;
      }
      // These coordinates came from the media's own EXIF GPS; the offline
      // lookup only turns them into a city label, so the source stays
      // `exif_gps` (design §6.4). `offline_geo` is reserved for coordinates
      // that were not embedded in the media.
    }
  }

  int missingTimeCount(List<AlbumImportItem> items) =>
      items.where((item) => !item.hasEmbeddedTime).length;

  Future<int> enqueue({
    required UploadQueue queue,
    required String babyId,
    required List<AlbumImportItem> items,
    MissingTimeChoice missingTimeChoice = MissingTimeChoice.fileTime,
    DateTime? pickedDate,
  }) async {
    var enqueued = 0;
    for (final item in items) {
      final DateTime takenAt;
      final String metadataSource;
      if (item.embeddedTakenAt != null) {
        takenAt = item.embeddedTakenAt!;
        metadataSource = 'exif';
      } else {
        switch (missingTimeChoice) {
          case MissingTimeChoice.fileTime:
            takenAt = item.fileTime;
            metadataSource = 'file';
            break;
          case MissingTimeChoice.today:
            takenAt = DateTime.now();
            metadataSource = 'manual';
            break;
          case MissingTimeChoice.pickDate:
            final date = pickedDate ?? DateTime.now();
            takenAt = DateTime(
              date.year,
              date.month,
              date.day,
              item.fileTime.hour,
              item.fileTime.minute,
            );
            metadataSource = 'manual';
            break;
        }
      }
      await queue.enqueueAlbumFile(
        babyId: babyId,
        localPath: item.path,
        filename: item.filename,
        contentType: item.contentType,
        sizeBytes: item.sizeBytes,
        sha256: item.sha256,
        album: AlbumUploadMeta(
          babyId: babyId,
          mediaType: item.mediaType,
          takenAt: takenAt,
          takenOffsetMinutes:
              item.embeddedTakenAt != null ? item.takenOffsetMinutes : null,
          latitude: item.latitude,
          longitude: item.longitude,
          city: item.city,
          district: item.district,
          locationSource: item.locationSource,
          metadataSource: metadataSource,
          width: item.width,
          height: item.height,
          durationSec: item.durationSec,
        ),
      );
      enqueued++;
    }
    return enqueued;
  }
}
