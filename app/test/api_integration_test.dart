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

      final growth = GrowthMeasurement(
        id: '99999999-9999-4999-8999-999999999999',
        babyId: 'b-1',
        recorder: '妈妈',
        measuredAt: DateTime.utc(2026, 12, 9, 9, 5),
        weightKg: 5.92,
        heightCm: 60.8,
        headCm: 39.4,
      );
      final growthPayload = ApiMapper.growthCreatePayload(growth);
      expect(growthPayload['weight_kg'], 5.92);
      expect(growthPayload['height_cm'], 60.8);
      expect(growthPayload['head_cm'], 39.4);
      final growthBack = ApiMapper.growthMeasurementFromApi({
        'id': growth.id,
        'baby_id': 'b-1',
        'creator_id': 'm-1',
        'creator_name': '妈妈',
        'measured_at': '2026-12-09T09:05:00Z',
        'weight_kg': 5.92,
        'height_cm': 60.8,
        'head_cm': 39.4,
        'version': 2,
        'is_deleted': false,
        'updated_at': '2026-12-09T09:05:00Z',
      });
      expect(growthBack.weightKg, 5.92);
      expect(growthBack.heightCm, 60.8);
      expect(growthBack.headCm, 39.4);
      expect(growthBack.version, 2);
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

    test('alignment fixes: clearing payloads, captcha, vaccine reminder, changePassword, offline rollback, date hydration', () async {
      // 1. Mapper payloads
      final noteRec = CareRecord(
        id: '55555555-5555-4555-8555-555555555555',
        type: CareType.note,
        at: DateTime.utc(2026, 12, 9, 8, 0),
        recorder: '妈妈',
        note: List.filled(105, '😀').join(),
      );
      final noteCreate = ApiMapper.careCreatePayload(noteRec);
      expect(
        (noteCreate['detail_payload'] as Map)['text'].toString().runes.length,
        100,
      );
      final clearedNoteUpdate = ApiMapper.careUpdatePayload(
        CareRecord(
          id: '55555555-5555-4555-8555-555555555555',
          type: CareType.note,
          at: DateTime.utc(2026, 12, 9, 8, 0),
          recorder: '妈妈',
          note: null,
        ),
      );
      expect(clearedNoteUpdate.containsKey('note'), isTrue);
      expect(clearedNoteUpdate['note'], '');

      final clearedBaby = ApiMapper.babyUpdatePayload(
        BabyProfile(
          id: 'b-1',
          name: '小橙子',
          fullName: '橙小满',
          birthday: DateTime(2026, 9, 1),
          sex: '女宝',
          birthWeight: '',
          birthLength: '',
        ),
      );
      expect(clearedBaby.containsKey('birth_weight_kg'), isTrue);
      expect(clearedBaby['birth_weight_kg'], isNull);
      expect(clearedBaby.containsKey('birth_length_cm'), isTrue);
      expect(clearedBaby['birth_length_cm'], isNull);

      // 2. End-to-end store behaviors with mock backend
      SharedPreferences.setMockInitialValues({});
      final prefs = await SharedPreferences.getInstance();
      final storage = SessionStorage(prefs);

      var offline = false;
      var loginCalls = 0;
      final requestedPaths = <String>[];
      final dio = Dio();
      dio.httpClientAdapter = _MockAdapter((opts) async {
        requestedPaths.add('${opts.method} ${opts.path}');
        if (offline) {
          throw DioException(
            requestOptions: opts,
            type: DioExceptionType.connectionError,
          );
        }
        if (opts.path == '/api/v1/public/registration-policy') {
          return _jsonResp(200, {
            'registration_enabled': true,
            'email_verify_enabled': false,
            'sms_verify_enabled': false,
            'invite_code_required': false,
          });
        }
        if (opts.path == '/api/v1/public/auth/captcha') {
          return _jsonResp(200, {
            'captcha_id': 'cap-1',
            'image_data_url': 'data:image/png;base64,iVBORw0KGgo=',
            'expires_in_seconds': 300,
          });
        }
        if (opts.path.startsWith('/api/v1/public/invite/')) {
          return _jsonResp(200, {
            'family_name': '联调家',
            'member_username': '奶奶',
            'role': 'recorder',
            'expired': false,
            'used': false,
          });
        }
        if (opts.path == '/api/v1/auth/login/family') {
          loginCalls++;
          final body = (opts.data as Map?)?.cast<String, dynamic>() ?? const {};
          if (loginCalls == 1) {
            return _jsonResp(401, {
              'code': 'CAPTCHA_REQUIRED',
              'message': '请输入图形验证码',
            });
          }
          expect(body['captcha_id'], 'cap-1');
          expect(body['captcha_code'], 'ABCD');
          return _jsonResp(200, {
            'tokens': {
              'access_token': 'acc-2',
              'refresh_token': 'ref-2',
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
        if (opts.path == '/api/v1/family/tags') {
          return _jsonResp(200, {'custom_tags': []});
        }
        if (opts.path == '/api/v1/babies/b-1/vaccines' && opts.method == 'POST') {
          final body = (opts.data as Map).cast<String, dynamic>();
          expect(body['special_reminder'], '留观30分钟');
          return _jsonResp(201, {
            'id': 'v-custom-1',
            'vaccine_name': body['vaccine_name'],
            'dose_number': body['dose_number'],
            'total_doses': body['total_doses'],
            'scheduled_date': body['scheduled_date'],
            'display_status': 'scheduled',
            'is_free': false,
            'is_custom': true,
            'special_reminder': body['special_reminder'],
          });
        }
        if (opts.path == '/api/v1/babies/b-1/vaccines') {
          return _jsonResp(200, {'items': []});
        }
        if (opts.path == '/api/v1/babies/b-1/sync') {
          return _jsonResp(200, {
            'server_time': '2026-12-09T08:00:00Z',
            'next_cursor': 'c-1',
            'has_more': false,
            'care_records': [],
            'tags': [],
            'babies': [],
            'vaccines': [],
          });
        }
        if (opts.path == '/api/v1/babies/b-1/care-records' && opts.method == 'POST') {
          final body = (opts.data as Map).cast<String, dynamic>();
          expect(body['force'], true);
          return _jsonResp(409, {
            'code': 'DUPLICATE_WITHIN_5_MINUTES',
            'message': '5 分钟内重复',
          });
        }
        if (opts.path == '/api/v1/babies/b-1/sleep/start' && opts.method == 'POST') {
          return _jsonResp(409, {
            'code': 'ACTIVE_SLEEP_EXISTS',
            'message': '已有进行中的睡眠',
          });
        }
        if (opts.path == '/api/v1/babies/b-1/care-records' && opts.method == 'GET') {
          final date = opts.queryParameters['date'];
          return _jsonResp(200, {
            'items': date == '2026-11-26'
                ? [
                    {
                      'id': '66666666-6666-4666-8666-666666666666',
                      'category': 'feeding',
                      'sub_type': 'bottle_formula',
                      'start_time': '2026-11-26T08:00:00Z',
                      'status': 'completed',
                      'detail_payload': {'amount_ml': 130},
                      'creator_id': 'm-admin',
                      'creator_name': '妈妈',
                      'tags': [],
                      'is_backfill': false,
                      'is_deleted': false,
                      'version': 1,
                      'updated_at': '2026-11-26T08:00:00Z',
                    }
                  ]
                : [],
          });
        }
        if (opts.path == '/api/v1/auth/password' && opts.method == 'PUT') {
          return _jsonResp(200, {'message': '密码已修改'});
        }
        return _jsonResp(200, {});
      });

      final repo = ApiRepository(
        ApiClient(
          baseUrl: 'http://example.test',
          dio: dio,
          readTokens: () async => storage.readTokens(),
          writeTokens: (t) async => storage.writeTokens(t),
        ),
      );

      // Invite link with Chinese text + trailing slash extracts token cleanly
      await repo.getPublicInvite('点击加入家庭：https://db.test/invite/tok_abc123/ 请查收');
      expect(requestedPaths, contains('GET /api/v1/public/invite/tok_abc123'));

      final store = AppStore(api: repo, enableRemote: true);
      await store.load();

      // Captcha required (even on 401 status) -> fetchPublicCaptcha -> retry succeeds
      await expectLater(
        () => store.loginWithFamily(username: 'm@example.com', password: 'secret123'),
        throwsA(isA<ApiException>().having((e) => e.isCaptchaRequired, 'captcha', isTrue)),
      );
      final cap = await store.fetchPublicCaptcha();
      expect(cap?.captchaId, 'cap-1');
      await store.loginWithFamily(
        username: 'm@example.com',
        password: 'secret123',
        captchaId: cap!.captchaId,
        captchaCode: 'ABCD',
      );
      expect(store.loggedIn, isTrue);

      // Custom vaccine special_reminder round-trip
      final addedVac = await repo.createCustomVaccine(
        'b-1',
        VaccineRecord(
          id: '77777777-7777-4777-8777-777777777777',
          name: '自费针',
          type: VaccineType.paid,
          dose: 1,
          total: 2,
          dueDate: DateTime(2026, 12, 15),
          status: VaccineStatus.due,
          reminder: '留观30分钟',
        ),
      );
      expect(addedVac.reminder, '留观30分钟');

      // Offline createCare(force: true) & startSleep rollback on server 409 conflict
      offline = true;
      await store.addRecord(
        CareRecord(
          id: '88888888-8888-4888-8888-888888888888',
          type: CareType.feeding,
          at: DateTime.now(),
          recorder: '妈妈',
          feedingMethod: FeedingMethod.formula,
          amountMl: 110,
        ),
        force: true,
      );
      await store.startSleep();
      expect(store.records.length, 2);
      expect(store.pendingOfflineCount, 2);

      offline = false;
      await store.flushOfflineQueue();
      expect(store.pendingOfflineCount, 0);
      expect(store.records, isEmpty);
      expect(store.isSleeping, isFalse);

      // Date range hydration loads unvisited historical date for medical export
      await store.ensureDateRangeLoaded(
        DateTime(2026, 11, 25),
        DateTime(2026, 11, 27),
      );
      expect(
        store.records.any((r) => r.id == '66666666-6666-4666-8666-666666666666'),
        isTrue,
      );

      // Password change clears revoked local session cleanly
      await store.changePassword(
        currentPassword: 'secret123',
        newPassword: 'NewPass456',
      );
      expect(store.loggedIn, isFalse);
      expect(storage.readTokens(), isNull);

      store.dispose();
    });

    test('v3.1 custom family code check, conflict suggestions, and growth sync/offline queue',
        () async {
      SharedPreferences.setMockInitialValues({});
      final prefs = await SharedPreferences.getInstance();
      final storage = SessionStorage(prefs);

      var offline = false;
      final dio = Dio(BaseOptions(baseUrl: 'http://example.test'));
      dio.httpClientAdapter = _MockAdapter((opts) async {
        if (offline) {
          throw DioException(
            requestOptions: opts,
            type: DioExceptionType.connectionError,
          );
        }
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
        if (opts.path == '/api/v1/public/auth/family-code-check') {
          final code = (opts.queryParameters['family_code'] as String? ?? '')
              .toLowerCase();
          if (code == 'taken_home') {
            return _jsonResp(200, {
              'available': false,
              'normalized_code': 'taken_home',
              'reason': 'CONFLICT',
              'message': '该家庭 ID 已被占用',
              'suggestions': ['taken_home_26', 'taken_home_88', 'qq_taken'],
            });
          }
          return _jsonResp(200, {
            'available': true,
            'normalized_code': code,
            'reason': null,
            'message': '可用',
            'suggestions': [],
          });
        }
        if (opts.path == '/api/v1/auth/register-family' &&
            opts.method == 'POST') {
          final body = (opts.data as Map).cast<String, dynamic>();
          if (body['family_code'] == 'taken_home') {
            return _jsonResp(409, {
              'code': 'FAMILY_CODE_CONFLICT',
              'message': '该家庭 ID 已被占用',
              'details': {
                'suggestions': ['taken_home_26', 'taken_home_88', 'qq_taken'],
              },
            });
          }
          return _jsonResp(201, {
            'tokens': {
              'access_token': 'tok-reg',
              'refresh_token': 'rt-reg',
              'expires_in_seconds': 7200,
            },
            'member': {
              'id': 'm-admin',
              'username': body['admin_username'],
              'role': 'super_admin',
              'is_active': true,
              'status_label': 'online',
              'version': 1,
            },
            'family': {
              'id': 'f-reg',
              'family_code': body['family_code'],
              'name': body['family_name'],
              'status': 'active',
              'allow_mutual_edit': false,
              'created_at': '2026-12-09T00:00:00Z',
            },
            'babies': [
              {
                'id': 'b-reg',
                'nickname': '小橙子',
                'full_name': '小橙子',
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
              'id': 'f-reg',
              'family_code': 'taken_home_26',
              'name': '橙子之家',
              'status': 'active',
              'allow_mutual_edit': false,
              'created_at': '2026-12-09T00:00:00Z',
            },
            'current_member': {
              'id': 'm-admin',
              'username': '妈妈',
              'role': 'super_admin',
              'is_active': true,
              'status_label': 'online',
              'version': 1,
            },
            'babies': [
              {
                'id': 'b-reg',
                'nickname': '小橙子',
                'full_name': '小橙子',
                'gender': 'girl',
                'birthday': '2026-09-01',
                'feeding_mode': 'mixed',
                'version': 1,
              }
            ],
          });
        }
        if (opts.path == '/api/v1/family/members' ||
            opts.path == '/api/v1/babies/b-reg/vaccines') {
          return _jsonResp(200, {'items': []});
        }
        if (opts.path == '/api/v1/babies/b-reg/sync') {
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
        if (opts.path == '/api/v1/babies/b-reg/growth/sync') {
          return _jsonResp(200, {
            'server_time': '2026-12-09T01:00:00Z',
            'next_since': '2026-12-09T01:00:00Z',
            'next_since_id': '00000000-0000-0000-0000-000000000000',
            'has_more': false,
            'upserted_measurements': [
              {
                'id': 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
                'baby_id': 'b-reg',
                'creator_id': 'm-admin',
                'creator_name': '妈妈',
                'measured_at': '2026-12-09T09:05:00Z',
                'weight_kg': 5.92,
                'height_cm': 60.8,
                'head_cm': 39.4,
                'version': 1,
                'is_deleted': false,
                'updated_at': '2026-12-09T09:05:00Z',
              }
            ],
            'deleted_measurement_ids': [],
            'upserted_diary_entries': [],
            'deleted_diary_entry_ids': [],
          });
        }
        if (opts.path == '/api/v1/babies/b-reg/growth/measurements' &&
            opts.method == 'POST') {
          final body = (opts.data as Map).cast<String, dynamic>();
          return _jsonResp(201, {
            'id': body['id'],
            'baby_id': 'b-reg',
            'creator_id': 'm-admin',
            'creator_name': '妈妈',
            'measured_at': body['measured_at'],
            'weight_kg': body['weight_kg'],
            'height_cm': body['height_cm'],
            'head_cm': body['head_cm'],
            'version': 1,
            'is_deleted': false,
            'updated_at': body['measured_at'],
          });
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

      final check = await store.checkFamilyCode('taken_home');
      expect(check.available, isFalse);
      expect(check.reason, 'CONFLICT');
      expect(check.suggestions, contains('taken_home_26'));

      await expectLater(
        () => store.registerFamily(
          email: 'parent@example.com',
          password: 'password123',
          familyCode: 'taken_home',
          familyName: '橙子之家',
          adminUsername: '妈妈',
          babyNickname: '小橙子',
          babyBirthday: DateTime(2026, 9, 1),
        ),
        throwsA(
          isA<ApiException>()
              .having((e) => e.isFamilyCodeConflict, 'conflict', isTrue)
              .having((e) => e.suggestions, 'suggestions',
                  contains('taken_home_26')),
        ),
      );

      await store.registerFamily(
        email: 'parent@example.com',
        password: 'password123',
        familyCode: 'taken_home_26',
        familyName: '橙子之家',
        adminUsername: '妈妈',
        babyNickname: '小橙子',
        babyBirthday: DateTime(2026, 9, 1),
      );
      expect(store.loggedIn, isTrue);
      expect(store.family.id, 'taken_home_26');
      expect(store.activeGrowthMeasurements.length, 1);

      // Offline growth measurement queuing & flush on reconnect
      offline = true;
      await store.addGrowthMeasurement(
        GrowthMeasurement(
          id: 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb',
          babyId: 'b-reg',
          recorder: '妈妈',
          measuredAt: DateTime.now(),
          weightKg: 6.05,
          heightCm: 61.2,
        ),
      );
      expect(store.pendingOfflineCount, 1);
      expect(store.activeGrowthMeasurements.length, 2);

      offline = false;
      await store.syncNow();
      expect(store.pendingOfflineCount, 0);
      expect(store.activeGrowthMeasurements.length, 2);

      store.dispose();
    });

    test('offline duplicate conflict preservation and update/delete rollback',
        () async {
      SharedPreferences.setMockInitialValues({});
      final prefs = await SharedPreferences.getInstance();
      final storage = SessionStorage(prefs);
      await storage.writeTokens(
        AuthTokenPair(
          accessToken: 'tok-1',
          refreshToken: 'rt-1',
          expiresInSeconds: 7200,
        ),
      );
      await storage.writeAuthMeta(
        AuthMeta(
          familyId: 'f-1',
          familyCode: '628413',
          memberId: 'm-1',
          babyId: 'b-1',
        ),
      );

      var offline = true;
      var allowForceCreate = false;
      final dio = Dio(BaseOptions(baseUrl: 'http://example.test'));
      dio.httpClientAdapter = _MockAdapter((opts) async {
        if (offline) {
          throw DioException(
            requestOptions: opts,
            type: DioExceptionType.connectionError,
          );
        }
        if (opts.path == '/api/v1/babies/b-1/care-records' &&
            opts.method == 'POST') {
          final body = (opts.data as Map).cast<String, dynamic>();
          if (body['force'] != true || !allowForceCreate) {
            return _jsonResp(409, {
              'code': 'DUPLICATE_WITHIN_5_MINUTES',
              'message': '5 分钟内已有同类记录',
              'details': {
                'minutes_ago': 2,
                'previous_record': {'creator_name': '爸爸'},
              },
            });
          }
          return _jsonResp(201, {
            'id': body['id'],
            'category': body['category'],
            'sub_type': body['sub_type'],
            'start_time': body['start_time'],
            'status': 'completed',
            'detail_payload': body['detail_payload'],
            'creator_id': 'm-1',
            'creator_name': '妈妈',
            'tags': body['tags'] ?? [],
            'is_backfill': false,
            'is_deleted': false,
            'version': 1,
            'updated_at': body['start_time'],
          });
        }
        if (opts.path == '/api/v1/babies/b-1/care-records/rec-edit-1' &&
            opts.method == 'PATCH') {
          return _jsonResp(422, {
            'code': 'UNPROCESSABLE',
            'message': '记录校验失败',
          });
        }
        if (opts.path == '/api/v1/babies/b-1/care-records/rec-del-1' &&
            opts.method == 'DELETE') {
          return _jsonResp(403, {
            'code': 'FORBIDDEN',
            'message': '无权删除他人记录',
          });
        }
        return _jsonResp(200, {});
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

      final origEdit = CareRecord(
        id: 'rec-edit-1',
        type: CareType.feeding,
        at: DateTime.utc(2026, 12, 9, 8, 0),
        recorder: '妈妈',
        feedingMethod: FeedingMethod.formula,
        amountMl: 120,
        note: '原始备注',
        version: 3,
      );
      final origDel = CareRecord(
        id: 'rec-del-1',
        type: CareType.diaper,
        at: DateTime.utc(2026, 12, 9, 8, 10),
        recorder: '爸爸',
        diaperKind: DiaperKind.pee,
        version: 2,
      );
      store.records = [origEdit, origDel];

      // 1. Offline unforced create, offline edit, and offline delete
      await store.addRecord(
        CareRecord(
          id: 'rec-dup-1',
          type: CareType.feeding,
          at: DateTime.utc(2026, 12, 9, 8, 20),
          recorder: '妈妈',
          feedingMethod: FeedingMethod.formula,
          amountMl: 100,
        ),
      );
      await store.updateRecord(origEdit.copyWith(note: '离线修改备注'));
      await store.deleteRecord('rec-del-1');
      expect(store.pendingOfflineCount, 3);

      // 2. Reconnect flush:
      // - unforced createCare 409 DUPLICATE_WITHIN_5_MINUTES moves to pendingDuplicateConflicts & stays in records
      // - failed PATCH rolls back note & version (back to 3, not stuck at 4) and adds notice
      // - failed DELETE (403) restores deleted record and adds notice
      offline = false;
      await store.flushOfflineQueue();
      expect(store.pendingOfflineCount, 0);
      expect(store.pendingDuplicateConflicts.length, 1);
      expect(store.pendingDuplicateConflicts.first.creatorName, '爸爸');
      expect(store.records.any((r) => r.id == 'rec-dup-1'), isTrue);

      final rolledBackEdit =
          store.records.firstWhere((r) => r.id == 'rec-edit-1');
      expect(rolledBackEdit.note, '原始备注');
      expect(rolledBackEdit.version, 3);

      expect(store.records.any((r) => r.id == 'rec-del-1'), isTrue);
      expect(store.syncNotices.length, 2);

      // 3. Resolving duplicate conflict with forceSave: true retries and clears conflict
      allowForceCreate = true;
      await store.resolveDuplicateConflict(
        store.pendingDuplicateConflicts.first,
        forceSave: true,
      );
      expect(store.pendingDuplicateConflicts, isEmpty);
      expect(store.records.any((r) => r.id == 'rec-dup-1'), isTrue);

      store.dispose();
    });
  });
}
