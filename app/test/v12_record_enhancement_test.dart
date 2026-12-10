import 'dart:typed_data';

import 'package:dear_baby/core/data/api_mapper.dart';
import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/notifications/reminder_schedule.dart';
import 'package:dear_baby/core/notifications/reminder_sync.dart';
import 'package:dear_baby/core/widgets/photo_attachment_picker.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
// ignore: depend_on_referenced_packages
import 'package:image_picker_platform_interface/image_picker_platform_interface.dart';
// ignore: depend_on_referenced_packages
import 'package:plugin_platform_interface/plugin_platform_interface.dart';

class _FakePicker extends ImagePickerPlatform with MockPlatformInterfaceMixin {
  _FakePicker(this.count);

  final int count;

  @override
  Future<List<XFile>> getMultiImageWithOptions({
    MultiImagePickerOptions options = const MultiImagePickerOptions(),
  }) async =>
      List.generate(
        count,
        (i) => XFile.fromData(
          Uint8List.fromList(const [1, 2, 3]),
          name: 'a$i.jpg',
          mimeType: 'image/jpeg',
        ),
      );
}

Future<List<MediaAttachment>> _pickFromGallery(
  WidgetTester tester, {
  required int remaining,
  required Future<MediaAttachment> Function({
    required String babyId,
    required String category,
    required Uint8List bytes,
    required String contentType,
  }) upload,
}) async {
  late BuildContext context;
  await tester.pumpWidget(MaterialApp(
    home: Builder(builder: (ctx) {
      context = ctx;
      return const Scaffold(body: SizedBox.shrink());
    }),
  ));
  final future = pickAndUploadCarePhotos(
    context: context,
    babyId: 'b',
    category: 'diaper',
    remaining: remaining,
    upload: upload,
  );
  await tester.pumpAndSettle();
  await tester.tap(find.text('从相册选择'));
  await tester.pumpAndSettle();
  return future;
}

void main() {
  testWidgets('picker clamps returned photos to the remaining slots',
      (tester) async {
    ImagePickerPlatform.instance = _FakePicker(4);
    final picked = await _pickFromGallery(
      tester,
      remaining: 2,
      upload: ({
        required String babyId,
        required String category,
        required Uint8List bytes,
        required String contentType,
      }) async =>
          MediaAttachment(storageObjectId: 'x', localBytes: bytes),
    );
    expect(picked.length, 2);
  });

  testWidgets('upload failure surfaces a friendly picker error',
      (tester) async {
    ImagePickerPlatform.instance = _FakePicker(1);
    late BuildContext context;
    await tester.pumpWidget(MaterialApp(
      home: Builder(builder: (ctx) {
        context = ctx;
        return const Scaffold(body: SizedBox.shrink());
      }),
    ));
    final future = pickAndUploadCarePhotos(
      context: context,
      babyId: 'b',
      category: 'diaper',
      remaining: 3,
      upload: ({
        required String babyId,
        required String category,
        required Uint8List bytes,
        required String contentType,
      }) async =>
          throw ApiException(
        statusCode: 400,
        code: 'PHOTO_INVALID',
        message: '照片格式不支持',
      ),
    );
    final expectation = expectLater(
      future,
      throwsA(isA<CarePhotoException>()
          .having((e) => e.message, 'message', '照片格式不支持')),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text('从相册选择'));
    await tester.pumpAndSettle();
    await expectation;
  });

  test('voice drafts reuse the server-issued client_record_id', () {
    const id = '11111111-1111-4111-8111-111111111111';
    final record = ApiMapper.careRecordFromVoiceDraft({
      'action': 'create_care',
      'client_record_id': id,
      'category': 'feeding',
      'sub_type': 'formula',
      'start_time': '2026-12-10T02:00:00Z',
      'detail_payload': {'amount_ml': 120},
      'summary': '奶粉 120ml',
    });
    expect(record?.id, id);
  });

  test('pending photo bytes survive snapshot serialization', () {
    final bytes = Uint8List.fromList(const [9, 8, 7]);
    final restored = MediaAttachment.fromJson(
      MediaAttachment(storageObjectId: 's1', localBytes: bytes).toJson(),
    );
    expect(restored.localBytes, bytes);
  });

  test('voice privacy acknowledgement defaults to false and round-trips', () {
    expect(AppSettings.fromJson(const {}).voicePrivacyAccepted, isFalse);
    final settings = AppSettings().copyWith(voicePrivacyAccepted: true);
    expect(
        AppSettings.fromJson(settings.toJson()).voicePrivacyAccepted, isTrue);
  });

  test('breast reminder counts time already spent on the side', () {
    final at = breastSideReminderTimeFromAccumulated(
      now: DateTime(2026, 12, 11, 10),
      accumulatedSeconds: 5 * 60,
      maxMinutes: 15,
    );
    expect(at, DateTime(2026, 12, 11, 10, 10));
    final overdue = breastSideReminderTimeFromAccumulated(
      now: DateTime(2026, 12, 11, 10),
      accumulatedSeconds: 20 * 60,
      maxMinutes: 15,
    );
    expect(overdue.difference(DateTime(2026, 12, 11, 10)).inSeconds, 1);
  });

  test('vaccine reminders share stable IDs across schedule and cancel', () {
    final vaccine = VaccineRecord(
      id: 'aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee',
      name: '乙肝疫苗',
      dose: 1,
      total: 3,
      type: VaccineType.free,
      status: VaccineStatus.due,
      dueDate: DateTime(2027, 1, 1),
    );
    final first = vaccineReminderIds(vaccine);
    final second = vaccineReminderIds(vaccine);
    expect(first, second);
    expect(first.toSet().length, first.length);
    expect(vaccineReminderBaseId(vaccine), greaterThanOrEqualTo(100000));
  });

  test('illness care record maps symptoms, temperature, visit and note', () {
    final record = ApiMapper.careRecordFromApi({
      'id': '11111111-1111-4111-8111-111111111111',
      'baby_id': 'b1',
      'category': 'status_note',
      'sub_type': 'illness',
      'start_time': '2026-12-11T02:00:00Z',
      'detail_payload': {
        'symptoms': ['发热', '咳嗽'],
        'temperature_c': 38.4,
        'visited': true,
        'note': '下午开始低烧',
      },
      'tags': const [],
      'recorder_name': '妈妈',
    });
    expect(record.type, CareType.illness);
    expect(record.illnessSymptoms, ['发热', '咳嗽']);
    expect(record.illnessTemperatureC, 38.4);
    expect(record.illnessVisited, isTrue);
    expect(record.illnessNote, '下午开始低烧');
    expect(CareRecord.fromJson(record.toJson()).illnessSymptoms,
        ['发热', '咳嗽']);
  });

  test('old quick extras migrate to the health entry', () {
    final settings = AppSettings.fromJson(const {
      'quickExtras': ['growth', 'vaccine', 'spit', 'temp', 'temp'],
    });
    expect(settings.quickExtras.first, 'health');
    expect(settings.quickExtras, isNot(contains('growth')));
    expect(settings.quickExtras, isNot(contains('vaccine')));
    expect(settings.quickExtras, isNot(contains('spit')));
    expect(settings.quickExtras.where((e) => e == 'temp').length, 1);
  });

  test('album copy fields and milestone linkage map from the API', () {
    final item = ApiMapper.albumItemFromApi({
      'id': 'album-1',
      'baby_id': 'b1',
      'uploader_id': 'u1',
      'uploader_name': '爸爸',
      'storage_object_id': 's1',
      'media_type': 'image',
      'content_type': 'image/jpeg',
      'size_bytes': 1024,
      'url': 'https://example.com/a.jpg',
      'taken_at': '2026-12-11T02:00:00Z',
      'age_label_at_taken': '3个月',
      'title': '第一次去公园',
      'description': '趴在草地上看树叶',
      'message': '愿你永远好奇',
      'milestone_linked': true,
      'tags': const [],
      'version': 2,
    });
    expect(item.title, '第一次去公园');
    expect(item.description, '趴在草地上看树叶');
    expect(item.message, '愿你永远好奇');
    expect(item.milestoneLinked, isTrue);
    expect(item.version, 2);
  });

  test('diary entries map album refs and achieved milestones', () {
    final entry = ApiMapper.diaryEntryFromApi({
      'id': 'diary-1',
      'baby_id': 'b1',
      'creator_id': 'u1',
      'creator_name': '妈妈',
      'entry_type': 'milestone',
      'catalog_code': 'first_smile',
      'entry_date': '2026-12-11',
      'title': '第一次微笑',
      'content': '早上醒来时笑了',
      'album_refs': ['album-1'],
      'version': 1,
    });
    expect(entry.entryType, DiaryEntryType.milestone);
    expect(entry.albumRefs, ['album-1']);
    final milestone = ApiMapper.milestoneFromApi({
      'id': 'm1',
      'code': 'first_smile',
      'title': '第一次微笑',
      'stage_label': '0-3个月',
      'min_month': 0,
      'max_month': 3,
      'sort_order': 1,
      'achieved': true,
      'achieved_entry_id': 'diary-1',
    });
    expect(milestone.achieved, isTrue);
    expect(milestone.achievedEntryId, 'diary-1');
  });

  test('health document PDF attachment maps its type and files', () {
    final doc = ApiMapper.healthDocumentFromApi({
      'id': 'doc-1',
      'baby_id': 'b1',
      'creator_id': 'u1',
      'creator_name': '妈妈',
      'doc_type': 'lab_report',
      'title': '6月龄血常规',
      'organization': '市妇幼保健院',
      'document_date': '2026-12-01',
      'note': '下次复查',
      'files': [
        {
          'storage_object_id': 's1',
          'content_type': 'application/pdf',
          'size_bytes': 4096,
          'url': 'https://example.com/a.pdf',
          'media_kind': 'pdf',
          'sort_order': 0,
        },
      ],
      'version': 3,
    });
    expect(doc.docType, HealthDocType.labReport);
    expect(doc.hasPdf, isTrue);
    expect(doc.files.single.isPdf, isTrue);
    expect(doc.organization, '市妇幼保健院');
    expect(doc.version, 3);
  });

  test('voice ASR provider defaults to the offline system engine', () {
    expect(AppSettings.fromJson(const {}).voiceAsrProvider, 'system');
    expect(
      AppSettings.fromJson(const {'voiceAsrProvider': 'server'})
          .voiceAsrProvider,
      'server',
    );
    expect(AppSettings().healthArchivePrivacySeen, isFalse);
  });
}
