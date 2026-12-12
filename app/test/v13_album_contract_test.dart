import 'package:flutter_test/flutter_test.dart';

import 'package:dear_baby/core/data/api_mapper.dart';
import 'package:dear_baby/core/models/growth_album_models.dart';

void main() {
  test('maps V1.3 album metadata and keeps it across the local cache', () {
    final item = ApiMapper.albumItemFromApi({
      'id': 'a1',
      'baby_id': 'b1',
      'uploader_id': 'm1',
      'uploader_name': '妈妈',
      'storage_object_id': 'o1',
      'media_type': 'image',
      'content_type': 'image/jpeg',
      'size_bytes': 1024,
      'url': '/api/v1/media/o1?exp=1&sig=x',
      'taken_at': '2026-12-01T00:30:00Z',
      'taken_offset_minutes': 480,
      'taken_month': '2026-12',
      'age_label_at_taken': '6 个月',
      'taken_latitude': 30.27,
      'taken_longitude': 120.15,
      'location_city': '杭州',
      'location_district': '西湖区',
      'location_source': 'offline_geo',
      'metadata_source': 'exif',
      'content_hash': 'a' * 64,
      'width': 1920,
      'height': 1080,
      'duration_sec': 0,
      'tags': const [],
      'is_favorite': false,
      'milestone_linked': false,
      'version': 1,
      'is_deleted': false,
      'updated_at': '2026-12-01T00:31:00Z',
    });

    expect(item.takenMonth, '2026-12');
    expect(item.takenOffsetMinutes, 480);
    expect(item.city, '杭州');
    expect(item.district, '西湖区');
    expect(item.locationSource, 'offline_geo');
    expect(item.metadataSource, 'exif');
    expect(item.locationLabel, '杭州 · 西湖区');

    final cached = AlbumItem.fromJson(item.toJson());
    expect(cached.takenMonth, '2026-12');
    expect(cached.latitude, closeTo(30.27, 0.0001));
    expect(cached.locationLabel, '杭州 · 西湖区');
    expect(cached.contentHash, 'a' * 64);
  });
}
