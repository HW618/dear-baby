import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';

import 'package:dear_baby/core/data/api_repository.dart';
import 'package:dear_baby/core/network/api_client.dart';

class _Seen {
  _Seen(this.method, this.path, this.headers, this.body);

  final String method;
  final String path;
  final Map<String, String> headers;
  final String body;

  Map<String, dynamic> get json => body.isEmpty
      ? const {}
      : (jsonDecode(body) as Map).cast<String, dynamic>();
}

void main() {
  late HttpServer server;
  late ApiRepository api;
  late List<_Seen> seen;
  var uploadSeq = 0;

  setUp(() async {
    seen = [];
    uploadSeq = 0;
    server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    server.listen((request) async {
      final body = await utf8.decoder.bind(request).join();
      final headers = <String, String>{};
      request.headers.forEach((name, values) {
        headers[name.toLowerCase()] = values.join(',');
      });
      seen.add(_Seen(request.method, request.uri.path, headers, body));

      final response = request.response;
      response.headers.contentType = ContentType.json;
      if (request.method == 'POST' && request.uri.path.endsWith('/uploads')) {
        uploadSeq++;
        response.statusCode = 201;
        response.write(jsonEncode({
          'upload_id': 'u$uploadSeq',
          'upload_url': '/api/v1/uploads/u$uploadSeq',
          'upload_token': 'secret-token-u$uploadSeq',
          'offset_bytes': 0,
          'size_bytes': 8,
          'chunk_size_bytes': 4,
          'expires_at': '2026-12-20T00:00:00Z',
          'already_exists': false,
        }));
      } else if (request.method == 'PATCH') {
        final offset = int.tryParse(headers['upload-offset'] ?? '0') ?? 0;
        response.statusCode = 204;
        response.headers.set('upload-offset', '${offset + 4}');
      } else if (request.uri.path.endsWith('/complete')) {
        final parts = request.uri.path.split('/');
        final id = parts[parts.length - 2];
        response.write(jsonEncode({
          'storage_object_id': 'obj-$id',
          'content_type': 'image/jpeg',
          'size_bytes': 8,
          'sha256': 'a' * 64,
        }));
      } else if (request.uri.path.endsWith('/babies/b1/avatar')) {
        response.write(jsonEncode({
          'id': 'b1',
          'nickname': '宝宝',
          'birthday': '2026-01-01',
          'avatar_url': '/api/v1/media/avatar-1?exp=1&sig=x',
          'version': 2,
        }));
      } else if (request.method == 'POST' &&
          request.uri.path.endsWith('/babies/b1/album')) {
        response.statusCode = 201;
        response.write(jsonEncode({
          'id': 'a1',
          'baby_id': 'b1',
          'uploader_id': 'm1',
          'uploader_name': '妈妈',
          'storage_object_id': 'obj-u1',
          'media_type': 'image',
          'content_type': 'image/png',
          'size_bytes': 8,
          'url': '/api/v1/media/obj-u1?exp=1&sig=x',
          'taken_at': '2026-10-02T02:30:00Z',
          'taken_month': '2026-10',
          'location_source': 'none',
          'metadata_source': 'none',
          'tags': <String>[],
          'is_favorite': false,
          'version': 1,
          'is_deleted': false,
          'updated_at': '2026-10-02T02:30:00Z',
        }));
      } else {
        response.statusCode = 201;
        response.write('{}');
      }
      await response.close();
    });
    api = ApiRepository(ApiClient(baseUrl: 'http://127.0.0.1:${server.port}'));
  });

  tearDown(() async {
    await server.close(force: true);
  });

  test('avatar uploads with TUS and binds storage_object_id', () async {
    final baby = await api.uploadBabyAvatar(
      babyId: 'b1',
      bytes: Uint8List.fromList(List.filled(8, 1)),
      contentType: 'image/png',
    );
    expect(baby.id, 'b1');

    final create = seen.firstWhere(
      (r) => r.method == 'POST' && r.path.endsWith('/babies/b1/uploads'),
    );
    expect(create.json['purpose'], 'baby_avatar');
    expect(create.headers.containsKey('authorization'), isFalse);

    final patches = seen.where((r) => r.method == 'PATCH').toList();
    expect(patches.length, 2);
    expect(patches.first.headers['tus-resumable'], '1.0.0');
    expect(patches.first.headers['upload-token'], 'secret-token-u1');
    expect(patches.first.headers['content-type'],
        'application/offset+octet-stream');
    expect(patches.first.headers['content-length'], '4');

    final bind = seen.lastWhere(
      (r) => r.method == 'PUT' && r.path.endsWith('/babies/b1/avatar'),
    );
    expect(bind.json['storage_object_id'], 'obj-u1');
    expect(bind.json.containsKey('object_key'), isFalse);
    expect(
      seen.where((r) => r.path.endsWith('/avatar/upload-url')),
      isEmpty,
    );
  });

  test('album uploads send the capture offset for month grouping', () async {
    final takenAt = DateTime(2026, 10, 2, 10, 30);
    final item = await api.uploadAlbumItem(
      babyId: 'b1',
      bytes: Uint8List.fromList(List.filled(8, 1)),
      contentType: 'image/png',
      mediaType: 'image',
      takenAt: takenAt,
    );
    expect(item.id, 'a1');

    final create = seen.lastWhere(
      (r) => r.method == 'POST' && r.path.endsWith('/babies/b1/album'),
    );
    expect(create.json['taken_offset_minutes'], takenAt.timeZoneOffset.inMinutes);
    expect(create.json['taken_at'], takenAt.toUtc().toIso8601String());
    expect(create.json['storage_object_id'], 'obj-u1');
  });

  test('care, diary, health and feedback all use TUS purposes', () async {
    final bytes = Uint8List.fromList(List.filled(8, 1));
    await api.uploadCarePhoto(
      babyId: 'b1',
      category: 'diaper',
      bytes: bytes,
      contentType: 'image/jpeg',
    );
    await api.uploadCarePhoto(
      babyId: 'b1',
      category: 'status_note',
      bytes: bytes,
      contentType: 'image/jpeg',
    );
    await api.uploadDiaryPhoto(
      babyId: 'b1',
      bytes: bytes,
      contentType: 'image/jpeg',
    );
    await api.uploadHealthDocumentFile(
      babyId: 'b1',
      bytes: bytes,
      contentType: 'application/pdf',
    );
    await api.uploadFeedbackScreenshot(
      bytes: bytes,
      contentType: 'image/png',
    );

    final creates = seen
        .where((r) => r.method == 'POST' && r.path.endsWith('/uploads'))
        .map((r) => r.json['purpose'])
        .toList();
    expect(creates, [
      'diaper_photo',
      'health_photo',
      'diary_photo',
      'health_document',
      'feedback_screenshot',
    ]);
    final feedbackCreate = seen.firstWhere(
      (r) => r.method == 'POST' && r.path == '/api/v1/uploads',
    );
    expect(feedbackCreate.json['purpose'], 'feedback_screenshot');
    expect(
      seen.where((r) => r.path.contains('upload-url')),
      isEmpty,
    );
  });
}
