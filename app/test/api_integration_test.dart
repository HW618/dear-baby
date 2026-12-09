import 'dart:convert';
import 'dart:typed_data';

import 'package:dear_baby/core/data/api_mapper.dart';
import 'package:dear_baby/core/data/api_repository.dart';
import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/network/api_client.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/storage/session_storage.dart';
import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

class _MockAdapter implements HttpClientAdapter {
  _MockAdapter(this.handler);

  final Future<ResponseBody> Function(RequestOptions options) handler;
  final List<RequestOptions> requests = [];

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    requests.add(options);
    return handler(options);
  }

  @override
  void close({bool force = false}) {}
}

ResponseBody _jsonResp(int status, Object body) => ResponseBody.fromString(
      jsonEncode(body),
      status,
      headers: {
        Headers.contentTypeHeader: ['application/json; charset=utf-8'],
      },
    );

void main() {
  group('ApiMapper', () {
    test('maps feeding, diaper, and daily records bidirectionally', () {
      final feed = CareRecord(
        id: '11111111-1111-4111-8111-111111111111',
        type: CareType.feeding,
        at: DateTime.utc(2026, 12, 8, 10, 0),
        recorder: '妈妈',
        feedingMethod: FeedingMethod.formula,
        amountMl: 120,
        formulaBrand: '爱他美',
        tags: const ['吐奶'],
      );
      final payload = ApiMapper.careCreatePayload(feed);
      expect(payload['category'], 'feeding');
      expect(payload['sub_type'], 'formula');
      expect(payload['detail_payload']['amount_ml'], 120);
      expect(payload['detail_payload']['brand'], '爱他美');

      final mapped = ApiMapper.careRecordFromApi({
        'id': feed.id,
        'creator_name': '妈妈',
        'category': 'feeding',
        'sub_type': 'formula',
        'start_time': '2026-12-08T10:00:00Z',
        'detail_payload': {'amount_ml': 120, 'brand': '爱他美'},
        'tags': ['吐奶'],
        'version': 2,
      });
      expect(mapped.type, CareType.feeding);
      expect(mapped.feedingMethod, FeedingMethod.formula);
      expect(mapped.amountMl, 120);
      expect(mapped.formulaBrand, '爱他美');
      expect(mapped.version, 2);

      final poop = CareRecord(
        id: '22222222-2222-4222-8222-222222222222',
        type: CareType.diaper,
        at: DateTime.utc(2026, 12, 8, 11, 0),
        recorder: '爸爸',
        diaperKind: DiaperKind.both,
        urineAmount: '中量',
        urineColor: '清澈',
        stoolAmount: '多',
        stoolColor: '灰白',
        stoolConsistency: const ['糊状/软便', '带奶瓣'],
        rash: true,
        barrierCream: true,
      );
      final diaperPayload = ApiMapper.careCreatePayload(poop);
      expect(diaperPayload['sub_type'], 'both');
      expect(diaperPayload['detail_payload']['pee_color'], 'clear');
      expect(diaperPayload['detail_payload']['stool_color'], 'gray_white');
      expect(diaperPayload['detail_payload']['consistency'], ['mushy', 'curds']);
      expect(diaperPayload['detail_payload']['red_butt'], true);

      final poopBack = ApiMapper.careRecordFromApi({
        'id': poop.id,
        'creator_name': '爸爸',
        'category': 'diaper',
        'sub_type': 'both',
        'start_time': '2026-12-08T11:00:00Z',
        'detail_payload': diaperPayload['detail_payload'],
        'version': 1,
      });
      expect(poopBack.urineColor, '清澈');
      expect(poopBack.stoolColor, '灰白');
      expect(poopBack.stoolConsistency, containsAll(['糊状/软便', '带奶瓣']));
      expect(poopBack.rash, isTrue);
    });
  });

  group('ApiClient', () {
    test('refreshes token on 401 and retries request once', () async {
      var tokens = AuthTokenPair(
        accessToken: 'expired-tok',
        refreshToken: 'rt-1',
        expiresInSeconds: 7200,
      );
      final dio = Dio(BaseOptions(baseUrl: 'http://example.test'));
      final adapter = _MockAdapter((opts) async {
        if (opts.path == '/api/v1/auth/refresh') {
          return _jsonResp(200, {
            'access_token': 'fresh-tok',
            'refresh_token': 'rt-2',
            'expires_in_seconds': 7200,
          });
        }
        if (opts.headers['Authorization'] == 'Bearer expired-tok') {
          return _jsonResp(401, {'code': 'UNAUTHORIZED', 'message': 'expired'});
        }
        return _jsonResp(200, {'ok': true});
      });
      dio.httpClientAdapter = adapter;

      final client = ApiClient(
        baseUrl: 'http://example.test',
        dio: dio,
        readTokens: () async => tokens,
        writeTokens: (next) async {
          if (next != null) tokens = next;
        },
      );

      final res = await client.getJson('/api/v1/family');
      expect(res['ok'], isTrue);
      expect(tokens.accessToken, 'fresh-tok');
      expect(tokens.refreshToken, 'rt-2');
    });
  });

  group('AppStore online sync & offline queue', () {
    test('handles 409 duplicate, offline queue flush, and logout cleanup',
        () async {
      SharedPreferences.setMockInitialValues({});
      final prefs = await SharedPreferences.getInstance();
      final storage = SessionStorage(prefs);

      var offline = false;
      var dupRejectedOnce = false;
      final dio = Dio(BaseOptions(baseUrl: 'http://example.test'));
      dio.httpClientAdapter = _MockAdapter((opts) async {
        if (opts.path == '/api/v1/public/registration-policy') {
          return _jsonResp(200, {
            'open_registration': true,
            'closed_tip': '',
            'keep_issued_invites': true,
            'keep_join_entry': true,
            'email_verify_enabled': false,
            'sms_verify_enabled': false,
          });
        }
        if (opts.path == '/api/v1/auth/login/family') {
          return _jsonResp(200, {
            'tokens': {
              'access_token': 'tok-1',
              'refresh_token': 'rt-1',
              'expires_in_seconds': 7200,
            },
            'member': {
              'id': 'm-admin',
              'username': '妈妈',
              'role': 'super_admin',
              'is_active': true,
              'status_label': 'online',
              'tone': 'coral',
              'version': 1,
              'updated_at': '2026-12-09T00:00:00Z',
            },
            'family': {
              'id': 'f-1',
              'family_code': '628413',
              'name': '联调家',
              'status': 'active',
              'allow_mutual_edit': false,
              'created_at': '2026-12-01T00:00:00Z',
            },
            'babies': [
              {
                'id': 'b-1',
                'nickname': '小橙子',
                'full_name': '橙小满',
                'gender': 'girl',
                'birthday': '2026-09-01',
                'feeding_mode': 'mixed',
                'version': 1,
              }
            ],
            'must_change_password': false,
          });
        }
        if (opts.path == '/api/v1/family') {
          return _jsonResp(200, {
            'family': {
              'id': 'f-1',
              'family_code': '628413',
              'name': '联调家',
              'status': 'active',
              'allow_mutual_edit': false,
              'created_at': '2026-12-01T00:00:00Z',
            },
            'current_member': {
              'id': 'm-admin',
              'username': '妈妈',
              'role': 'super_admin',
              'is_active': true,
              'status_label': 'online',
              'tone': 'coral',
              'version': 1,
              'updated_at': '2026-12-09T00:00:00Z',
            },
            'babies': [
              {
                'id': 'b-1',
                'nickname': '小橙子',
                'full_name': '橙小满',
                'gender': 'girl',
                'birthday': '2026-09-01',
                'feeding_mode': 'mixed',
                'version': 1,
              }
            ],
            'members_count': 1,
          });
        }
        if (opts.path == '/api/v1/family/members') {
          return _jsonResp(200, {'items': []});
        }
        if (opts.path == '/api/v1/babies/b-1/vaccines') {
          return _jsonResp(200, {'items': []});
        }
        if (opts.path == '/api/v1/babies/b-1/sync') {
          return _jsonResp(200, {
            'server_time': '2026-12-09T01:00:00Z',
            'next_since': '2026-12-09T01:00:00Z',
            'next_since_id': '00000000-0000-0000-0000-000000000000',
            'has_more': false,
            'upserted_records': [],
            'deleted_record_ids': [],
            'custom_tags': [],
          });
        }
        if (opts.path == '/api/v1/babies/b-1/care-records' &&
            opts.method == 'POST') {
          if (offline) {
            throw DioException(
              requestOptions: opts,
              type: DioExceptionType.connectionError,
            );
          }
          final body = opts.data as Map<String, dynamic>;
          if (body['force'] != true && !dupRejectedOnce) {
            dupRejectedOnce = true;
            return _jsonResp(409, {
              'code': 'DUPLICATE_WITHIN_5_MINUTES',
              'message': '2分钟前【爸爸】刚记录过一次同类操作，是否仍要保存？',
              'details': {
                'minutes_ago': 2,
                'previous_record': {'creator_name': '爸爸'},
              },
            });
          }
          return _jsonResp(201, {
            'id': body['id'],
            'creator_name': '妈妈',
            'category': body['category'],
            'sub_type': body['sub_type'],
            'start_time': body['start_time'],
            'detail_payload': body['detail_payload'],
            'tags': body['tags'],
            'version': 1,
          });
        }
        if (opts.path == '/api/v1/auth/logout') {
          return _jsonResp(200, {'message': '已退出登录'});
        }
        return _jsonResp(404, {'code': 'NOT_FOUND', 'message': 'not found'});
      });

      final repo = ApiRepository(
        ApiClient(
          baseUrl: 'http://example.test',
          dio: dio,
          readTokens: () async => storage.readTokens(),
          writeTokens: (t) async => storage.writeTokens(t),
        ),
      );
      final store = AppStore(api: repo, enableRemote: true);
      await store.load();
      await store.setElderMode(true);

      await store.loginWithFamily(username: 'm@example.com', password: 'secret123');
      expect(store.loggedIn, isTrue);
      expect(store.family.id, '628413');
      expect(store.baby.id, 'b-1');

      // 409 DUPLICATE_WITHIN_5_MINUTES throws ApiException, then force:true succeeds
      final rec1 = CareRecord(
        id: '33333333-3333-4333-8333-333333333333',
        type: CareType.feeding,
        at: DateTime.now(),
        recorder: '妈妈',
        feedingMethod: FeedingMethod.formula,
        amountMl: 100,
      );
      await expectLater(
        () => store.addRecord(rec1),
        throwsA(isA<ApiException>().having((e) => e.isDuplicateWithin5Min, 'dup', isTrue)),
      );
      await store.addRecord(rec1, force: true);
      expect(store.records.length, 1);

      // Offline queuing & flush on reconnect
      offline = true;
      final rec2 = CareRecord(
        id: '44444444-4444-4444-8444-444444444444',
        type: CareType.diaper,
        at: DateTime.now(),
        recorder: '妈妈',
        diaperKind: DiaperKind.pee,
        urineAmount: '中量',
        urineColor: '淡黄',
      );
      await store.addRecord(rec2);
      expect(store.pendingOfflineCount, 1);
      expect(store.records.length, 2);

      offline = false;
      await store.syncNow();
      expect(store.pendingOfflineCount, 0);

      // Logout clears session, family data, and resets local UI preferences
      await store.logout();
      expect(store.loggedIn, isFalse);
      expect(storage.readTokens(), isNull);
      expect(store.settings.elderMode, isFalse);

      store.dispose();
    });
  });
}
