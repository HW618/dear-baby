import 'package:dear_baby/core/data/api_mapper.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/models/voice_models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('CareRecord survives a JSON round trip', () {
    final record = CareRecord(
      id: 'rec-1',
      type: CareType.diaper,
      at: DateTime(2026, 12, 8, 20, 5),
      recorder: '奶奶',
      diaperKind: DiaperKind.both,
      urineAmount: '中量',
      urineColor: '淡黄',
      stoolAmount: '中量',
      stoolColor: '金黄',
      stoolConsistency: const ['软便'],
      rash: true,
      barrierCream: true,
      note: '换完涂了护臀膏',
      tags: const ['皮肤'],
      version: 3,
    );

    final restored = CareRecord.fromJson(record.toJson());

    expect(restored.id, record.id);
    expect(restored.type, CareType.diaper);
    expect(restored.at, record.at);
    expect(restored.diaperKind, DiaperKind.both);
    expect(restored.stoolConsistency, ['软便']);
    expect(restored.rash, isTrue);
    expect(restored.barrierCream, isTrue);
    expect(restored.tags, ['皮肤']);
    expect(restored.version, 3);
  });

  test('Feeding and sleep fields survive serialization', () {
    final feeding = CareRecord(
      id: 'feed-1',
      type: CareType.feeding,
      at: DateTime(2026, 12, 8, 19, 37),
      recorder: '妈妈',
      feedingMethod: FeedingMethod.formula,
      amountMl: 120,
      formulaBrand: '爱他美 1 段',
    );
    final sleep = CareRecord(
      id: 'sleep-1',
      type: CareType.sleep,
      at: DateTime(2026, 12, 7, 21),
      endAt: DateTime(2026, 12, 8, 6, 30),
      recorder: '妈妈',
      endedBy: '爸爸',
      sleepKind: '夜间睡眠',
    );

    final restoredFeed = CareRecord.fromJson(feeding.toJson());
    final restoredSleep = CareRecord.fromJson(sleep.toJson());

    expect(restoredFeed.feedingMethod, FeedingMethod.formula);
    expect(restoredFeed.amountMl, 120);
    expect(restoredFeed.formulaBrand, '爱他美 1 段');
    expect(restoredSleep.sleepMinutes, 570);
    expect(restoredSleep.endedBy, '爸爸');
    expect(restoredSleep.sleepKind, '夜间睡眠');
  });

  test('AppSettings defaults match the PRD', () {
    final settings = AppSettings();
    expect(settings.volumeUnit, VolumeUnit.ml);
    expect(settings.temperatureUnit, TemperatureUnit.celsius);
    expect(settings.weightUnit, GrowthWeightUnit.kg);
    expect(settings.quickMain, ['diaper', 'feed', 'sleep']);
    expect(settings.quickExtras, ['growth', 'temp', 'medicine', 'vaccine', 'skin']);
    expect(settings.feedPreference, FeedPreference.choose);
    expect(settings.elderMode, isFalse);
  });

  test('BabyProfile serialization keeps the avatar path', () {
    final baby = BabyProfile(
      name: '小橙子',
      fullName: '橙小满',
      birthday: DateTime(2026, 8, 26),
      sex: '女宝宝',
      allergy: '牛奶蛋白过敏',
      avatarPath: '/tmp/avatar.png',
    );
    final restored = BabyProfile.fromJson(baby.toJson());
    expect(restored.name, '小橙子');
    expect(restored.birthday, DateTime(2026, 8, 26));
    expect(restored.avatarPath, '/tmp/avatar.png');
  });

  test('CareRecord round-trips photo attachments', () {
    final record = CareRecord(
      id: 'r1',
      type: CareType.diaper,
      at: DateTime.utc(2026, 12, 10, 9),
      recorder: '妈妈',
      photos: const [
        MediaAttachment(
          storageObjectId: 'obj-1',
          url: 'https://example.test/1.jpg',
          contentType: 'image/jpeg',
          sizeBytes: 1024,
        ),
      ],
    );
    final restored = CareRecord.fromJson(record.toJson());
    expect(restored.photos, hasLength(1));
    expect(restored.photos.first.storageObjectId, 'obj-1');
    expect(restored.photos.first.url, 'https://example.test/1.jpg');
  });

  test('careCreatePayload includes photo_object_ids', () {
    final record = CareRecord(
      id: 'r2',
      type: CareType.skin,
      at: DateTime.utc(2026, 12, 10, 10),
      recorder: '妈妈',
      skinStatus: '红疹',
      photos: const [MediaAttachment(storageObjectId: 'obj-9')],
    );
    final body = ApiMapper.careCreatePayload(record);
    expect(body['photo_object_ids'], ['obj-9']);
  });

  test('voice result parses saved records and pending drafts', () {
    final result = VoiceQuickRecordResult.fromJson({
      'transcript': '奶粉120毫升',
      'provider': 'builtin_rules',
      'saved_records': [
        {
          'id': 'v1',
          'category': 'feeding',
          'sub_type': 'formula',
          'start_time': '2026-12-10T09:00:00Z',
          'status': 'completed',
          'detail_payload': {'amount_ml': 120},
          'tags': [],
        }
      ],
      'pending_drafts': [],
    });
    expect(result.transcript, '奶粉120毫升');
    expect(result.savedRecordIds, ['v1']);
  });
}
