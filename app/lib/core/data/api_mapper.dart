import 'package:uuid/uuid.dart';

import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';

/// Bidirectional DTO <-> UI model mapper matching `api/openapi.yaml` and `docs/API-SPEC.md`.
class ApiMapper {
  const ApiMapper._();

  // ------------------------------------------------------------------ Role

  static String roleToUi(String rawRole) {
    switch (rawRole) {
      case 'super_admin':
      case 'admin':
        return '管理员';
      case 'editor':
        return '记录者';
      case 'viewer':
        return '只读';
      default:
        return '记录者';
    }
  }

  static String roleToApi(String uiRole) {
    switch (uiRole) {
      case '管理员':
      case 'admin':
        return 'admin';
      case '只读':
      case 'viewer':
        return 'viewer';
      case '记录者':
      case 'editor':
      default:
        return 'editor';
    }
  }

  // ------------------------------------------------------------------ Family

  static FamilyInfo familyFromApi(
    Map<String, dynamic> familyJson, {
    required String memberName,
    required String memberRole,
  }) {
    return FamilyInfo(
      uuid: familyJson['id'] as String? ?? '',
      id: familyJson['family_code'] as String? ?? '',
      name: familyJson['name'] as String? ?? '',
      role: '$memberName · $memberRole',
      createdAt: _parseDateTime(familyJson['created_at']) ?? DateTime.now(),
      allowMutualEdit: familyJson['allow_mutual_edit'] as bool? ?? false,
    );
  }

  static FamilyMember memberFromApi(
    Map<String, dynamic> json, {
    String? currentMemberId,
    String? inviteUrl,
    String? inviteCode,
    String? initialPassword,
  }) {
    final id = json['id'] as String? ?? '';
    final rawRole = json['role'] as String? ?? 'editor';
    final status = json['status_label'] as String? ??
        ((json['is_active'] as bool? ?? true) ? 'offline' : 'disabled');
    final lastActiveAt = _parseDateTime(json['last_active_at']);
    final String lastActive;
    switch (status) {
      case 'online':
        lastActive = '在线';
        break;
      case 'disabled':
        lastActive = '已停用';
        break;
      case 'pending':
        lastActive = '未登录过';
        break;
      default:
        lastActive = lastActiveAt != null ? formatClock(lastActiveAt) : '离线';
    }
    final name = json['username'] as String? ?? '';
    return FamilyMember(
      id: id,
      name: name,
      role: roleToUi(rawRole),
      status: status,
      lastActive: lastActive,
      isSelf: currentMemberId != null && id == currentMemberId,
      initialPassword: initialPassword,
      customRole:
          !const ['爸爸', '妈妈', '爷爷', '奶奶', '姥姥', '姥爷', '月嫂'].contains(name),
      version: (json['version'] as num?)?.toInt() ?? 1,
      rawRole: rawRole,
      inviteUrl: inviteUrl,
      inviteCode: inviteCode,
    );
  }

  // ------------------------------------------------------------------ Baby

  static String genderToUi(String? raw) {
    switch (raw) {
      case 'boy':
        return '男宝宝';
      case 'girl':
        return '女宝宝';
      default:
        return '未知';
    }
  }

  static String genderToApi(String ui) {
    switch (ui) {
      case '男宝宝':
      case 'boy':
        return 'boy';
      case '女宝宝':
      case 'girl':
        return 'girl';
      default:
        return 'unknown';
    }
  }

  static String feedingModeToUi(String? raw) {
    switch (raw) {
      case 'breast':
        return '纯母乳';
      case 'formula':
        return '配方奶';
      case 'solid_milk':
        return '辅食+奶';
      case 'mixed':
      default:
        return '混合喂养';
    }
  }

  static String feedingModeToApi(String ui) {
    final t = ui.trim();
    if (t.contains('纯母乳') || t == 'breast') return 'breast';
    if (t.contains('配方') || t == 'formula') return 'formula';
    if (t.contains('辅食') || t == 'solid_milk') return 'solid_milk';
    return 'mixed';
  }

  static BabyProfile babyFromApi(Map<String, dynamic> json) {
    final w = (json['birth_weight_kg'] as num?)?.toDouble();
    final l = (json['birth_length_cm'] as num?)?.toDouble();
    return BabyProfile(
      id: json['id'] as String? ?? '',
      name: json['nickname'] as String? ?? '',
      fullName: (json['full_name'] as String?)?.isNotEmpty == true
          ? json['full_name'] as String
          : (json['nickname'] as String? ?? ''),
      birthday: _parseDate(json['birthday']) ?? DateTime.now(),
      expectedBirthday: _parseDate(json['expected_birthday']),
      sex: genderToUi(json['gender'] as String?),
      bloodType: json['blood_type'] as String? ?? '',
      allergy: json['allergies'] as String? ?? '',
      birthWeight: w != null ? '${_fmtNum(w)}kg' : '',
      birthLength: l != null ? '${_fmtNum(l)}cm' : '',
      feeding: feedingModeToUi(json['feeding_mode'] as String?),
      note: json['note'] as String? ?? '',
      avatarPath: json['avatar_url'] as String?,
      version: (json['version'] as num?)?.toInt() ?? 1,
    );
  }

  static Map<String, dynamic> babyUpdatePayload(BabyProfile profile) {
    final map = <String, dynamic>{
      'nickname': profile.name.trim(),
      'full_name': profile.fullName.trim(),
      'gender': genderToApi(profile.sex),
      'birthday': dateKey(profile.birthday),
      'allergies': profile.allergy.trim(),
      'feeding_mode': feedingModeToApi(profile.feeding),
      'note': profile.note.trim(),
    };
    if (profile.expectedBirthday != null) {
      map['expected_birthday'] = dateKey(profile.expectedBirthday!);
    }
    if (profile.bloodType.trim().isNotEmpty) {
      map['blood_type'] = profile.bloodType.trim();
    }
    final weight = _parseLeadingNumber(profile.birthWeight);
    if (weight != null && weight >= 0.3 && weight <= 30.0) {
      map['birth_weight_kg'] = weight;
    } else if (profile.birthWeight.trim().isEmpty) {
      map['birth_weight_kg'] = null;
    }
    final length = _parseLeadingNumber(profile.birthLength);
    if (length != null && length >= 25.0 && length <= 120.0) {
      map['birth_length_cm'] = length;
    } else if (profile.birthLength.trim().isEmpty) {
      map['birth_length_cm'] = null;
    }
    return map;
  }

  // ------------------------------------------------------------------ Care

  static const Map<String, String> _urineAmountApiToUi = {
    'small': '少',
    'medium': '中量',
    'large': '多',
  };
  static const Map<String, String> _urineAmountUiToApi = {
    '少': 'small',
    '中量': 'medium',
    '多': 'large',
  };

  static const Map<String, String> _urineColorApiToUi = {
    'clear': '清澈',
    'light_yellow': '淡黄',
    'dark_yellow': '深黄',
  };
  static const Map<String, String> _urineColorUiToApi = {
    '清澈': 'clear',
    '淡黄': 'light_yellow',
    '深黄': 'dark_yellow',
  };

  static const Map<String, String> _stoolColorApiToUi = {
    'golden_yellow': '金黄',
    'yellow_green': '黄绿',
    'dark_green': '墨绿',
    'gray_white': '灰白',
    'red_blood': '红色',
    'black': '黑色',
  };
  static const Map<String, String> _stoolColorUiToApi = {
    '金黄': 'golden_yellow',
    '黄绿': 'yellow_green',
    '墨绿': 'dark_green',
    '灰白': 'gray_white',
    '红色': 'red_blood',
    '黑色': 'black',
  };

  static const Map<String, String> _consistencyApiToUi = {
    'mushy': '糊状/软便',
    'soft': '糊状/软便',
    'watery': '水样/稀便',
    'formed': '成型软条',
    'hard': '干硬',
    'curds': '带奶瓣',
    'mucus': '带黏液',
    'foamy': '有泡沫',
  };
  static const Map<String, String> _consistencyUiToApi = {
    '糊状/软便': 'mushy',
    '水样/稀便': 'watery',
    '成型软条': 'formed',
    '干硬': 'hard',
    '带奶瓣': 'curds',
    '带黏液': 'mucus',
    '有泡沫': 'foamy',
  };

  static const Map<String, String> _spitApiToUi = {
    'small': '少量',
    'large': '较多',
    'projectile': '喷射性',
  };
  static const Map<String, String> _spitUiToApi = {
    '少量': 'small',
    '较多': 'large',
    '喷射性': 'projectile',
  };

  static const Map<String, String> _moodApiToUi = {
    'happy': '开心',
    'fussy': '烦躁',
    'crying': '哭闹',
    'sleepy': '困倦',
  };
  static const Map<String, String> _moodUiToApi = {
    '开心': 'happy',
    '烦躁': 'fussy',
    '哭闹': 'crying',
    '困倦': 'sleepy',
  };

  static const Map<String, String> _foodUnitApiToUi = {
    'spoon': '勺',
    'g': 'g',
    'ml': 'ml',
  };
  static const Map<String, String> _foodUnitUiToApi = {
    '勺': 'spoon',
    'g': 'g',
    'ml': 'ml',
  };

  static const Map<String, String> _acceptanceApiToUi = {
    'like': '爱吃',
    'neutral': '一般',
    'reject': '抗拒',
  };
  static const Map<String, String> _acceptanceUiToApi = {
    '爱吃': 'like',
    '一般': 'neutral',
    '抗拒': 'reject',
  };

  static CareRecord careRecordFromApi(Map<String, dynamic> json) {
    final category = json['category'] as String? ?? 'status_note';
    final subType = json['sub_type'] as String? ?? 'other';
    final payload =
        (json['detail_payload'] as Map?)?.cast<String, dynamic>() ?? const {};
    final tags =
        (json['tags'] as List?)?.whereType<String>().toList() ?? const [];

    CareType type = CareType.note;
    FeedingMethod? feedingMethod;
    DiaperKind? diaperKind;
    String? sleepKind;

    switch (category) {
      case 'feeding':
        type = CareType.feeding;
        switch (subType) {
          case 'formula':
            feedingMethod = FeedingMethod.formula;
            break;
          case 'breast_direct':
            feedingMethod = FeedingMethod.breast;
            break;
          case 'bottle':
            feedingMethod = FeedingMethod.bottle;
            break;
          case 'food':
            feedingMethod = FeedingMethod.solids;
            break;
        }
        break;
      case 'diaper':
        type = CareType.diaper;
        switch (subType) {
          case 'dry':
            diaperKind = DiaperKind.dry;
            break;
          case 'pee':
            diaperKind = DiaperKind.pee;
            break;
          case 'poop':
            diaperKind = DiaperKind.poop;
            break;
          case 'both':
            diaperKind = DiaperKind.both;
            break;
        }
        break;
      case 'sleep':
        type = CareType.sleep;
        sleepKind = subType == 'night_sleep' ? '夜间睡眠' : '小睡';
        break;
      case 'status_note':
      default:
        switch (subType) {
          case 'temp':
            type = CareType.temperature;
            break;
          case 'med':
            type = CareType.medicine;
            break;
          case 'spit_up':
            type = CareType.spitUp;
            break;
          case 'mood':
            type = CareType.mood;
            break;
          case 'skin':
            type = CareType.skin;
            break;
          case 'illness':
            type = CareType.illness;
            break;
          default:
            type = CareType.note;
        }
    }

    final consistencies = (payload['consistency'] as List?)
            ?.whereType<String>()
            .map((c) => _consistencyApiToUi[c] ?? c)
            .toSet()
            .toList() ??
        const <String>[];

    final foodAmountRaw = payload['amount'];
    final String? foodAmountStr = foodAmountRaw == null
        ? null
        : _fmtNum((foodAmountRaw as num).toDouble());

    final noteText = json['note'] as String? ??
        (subType == 'other' ? payload['text'] as String? : null);

    return CareRecord(
      id: json['id'] as String,
      type: type,
      at: _parseDateTime(json['start_time']) ?? DateTime.now(),
      endAt: _parseDateTime(json['end_time']),
      recorder: json['creator_name'] as String? ?? '家庭成员',
      endedBy: json['ended_by_name'] as String?,
      version: (json['version'] as num?)?.toInt() ?? 1,
      isDeleted: json['is_deleted'] as bool? ?? false,
      isBackfill: json['is_backfill'] as bool? ?? false,
      createdAt: _parseDateTime(json['start_time']) ?? DateTime.now(),
      feedingMethod: feedingMethod,
      amountMl: (payload['amount_ml'] as num?)?.toDouble(),
      leftSeconds: (payload['left_sec'] as num?)?.toInt(),
      rightSeconds: (payload['right_sec'] as num?)?.toInt(),
      formulaBrand: payload['brand'] as String?,
      foodName: payload['food_name'] as String?,
      foodAmount: foodAmountStr,
      foodUnit: _foodUnitApiToUi[payload['unit']] ?? payload['unit'] as String?,
      firstTry: payload['is_first_try'] as bool? ?? false,
      acceptance: _acceptanceApiToUi[payload['acceptance']] ??
          payload['acceptance'] as String?,
      diaperKind: diaperKind,
      urineAmount: _urineAmountApiToUi[payload['pee_amount']] ??
          payload['pee_amount'] as String?,
      urineColor: _urineColorApiToUi[payload['pee_color']] ??
          payload['pee_color'] as String?,
      stoolAmount: _urineAmountApiToUi[payload['poop_amount']] ??
          payload['poop_amount'] as String?,
      stoolColor: _stoolColorApiToUi[payload['stool_color']] ??
          payload['stool_color'] as String?,
      stoolConsistency: consistencies,
      rash: payload['red_butt'] as bool? ?? false,
      barrierCream: payload['diaper_cream'] as bool? ?? false,
      temperatureC: (payload['temp_c'] as num?)?.toDouble(),
      medicineName: payload['medicine_name'] as String?,
      medicineDose: payload['dose'] as String?,
      spitAmount:
          _spitApiToUi[payload['severity']] ?? payload['severity'] as String?,
      mood: _moodApiToUi[payload['mood']] ?? payload['mood'] as String?,
      skinStatus: payload['skin_status'] as String?,
      illnessSymptoms:
          (payload['symptoms'] as List?)?.whereType<String>().toList() ??
              const [],
      illnessTemperatureC: (payload['temperature_c'] as num?)?.toDouble(),
      illnessVisited: payload['visited'] as bool? ?? false,
      illnessNote: payload['note'] as String?,
      note: noteText,
      tags: tags,
      sleepKind: sleepKind,
      photos: (json['photos'] as List?)
              ?.whereType<Map>()
              .map((p) => MediaAttachment.fromJson(p.cast<String, dynamic>()))
              .toList() ??
          const [],
    );
  }

  static CareRecord? careRecordFromVoiceDraft(Map<String, dynamic> draft) {
    if (draft['action'] != 'create_care') return null;
    final category = draft['category'] as String? ?? 'status_note';
    final subType = draft['sub_type'] as String? ?? 'other';
    final now = DateTime.now().toUtc().toIso8601String();
    final rawId = draft['client_record_id'] as String?;
    final id = rawId != null && rawId.isNotEmpty ? rawId : const Uuid().v4();
    final map = <String, dynamic>{
      'id': id,
      'category': category,
      'sub_type': subType,
      'start_time': draft['start_time'] ?? now,
      'end_time': draft['end_time'],
      'status': 'completed',
      'detail_payload': draft['detail_payload'] ?? const <String, dynamic>{},
      'detail_schema_version': 1,
      'note': draft['summary'],
      'tags': const <String>[],
      'is_backfill': false,
      'is_deleted': false,
      'source': 'voice_v11',
      'created_at': now,
      'updated_at': now,
    };
    return careRecordFromApi(map);
  }

  static Map<String, dynamic> careCreatePayload(
    CareRecord record, {
    bool force = false,
  }) {
    final (category, subType, detail) = _extractCategorySubTypePayload(record);
    final body = <String, dynamic>{
      'id': record.id,
      'category': category,
      'sub_type': subType,
      'start_time': record.at.toUtc().toIso8601String(),
      'detail_payload': detail,
      'detail_schema_version': 1,
      'tags': record.tags.take(3).toList(),
      'is_backfill': record.isBackfill,
      'force': force,
    };
    if (record.endAt != null) {
      body['end_time'] = record.endAt!.toUtc().toIso8601String();
    }
    if (record.note != null && record.note!.trim().isNotEmpty) {
      body['note'] = record.note!.trim();
    }
    if (record.photos.isNotEmpty) {
      body['photo_object_ids'] =
          record.photos.take(3).map((p) => p.storageObjectId).toList();
    }
    return body;
  }

  static Map<String, dynamic> careUpdatePayload(CareRecord record) {
    final (_, subType, detail) = _extractCategorySubTypePayload(record);
    final body = <String, dynamic>{
      'sub_type': subType,
      'start_time': record.at.toUtc().toIso8601String(),
      'detail_payload': detail,
      'detail_schema_version': 1,
      'tags': record.tags.take(3).toList(),
    };
    if (record.type == CareType.sleep && record.endAt != null) {
      body['end_time'] = record.endAt!.toUtc().toIso8601String();
    }
    body['note'] = (record.note ?? '').trim();
    body['photo_object_ids'] =
        record.photos.take(3).map((p) => p.storageObjectId).toList();
    return body;
  }

  static (String, String, Map<String, dynamic>) _extractCategorySubTypePayload(
      CareRecord record) {
    switch (record.type) {
      case CareType.feeding:
        switch (record.feedingMethod ?? FeedingMethod.formula) {
          case FeedingMethod.formula:
            final p = <String, dynamic>{
              'amount_ml': (record.amountMl ?? 0).round().clamp(0, 500),
            };
            if (record.formulaBrand != null &&
                record.formulaBrand!.trim().isNotEmpty) {
              p['brand'] = record.formulaBrand!.trim();
            }
            return ('feeding', 'formula', p);
          case FeedingMethod.bottle:
            return (
              'feeding',
              'bottle',
              {'amount_ml': (record.amountMl ?? 0).round().clamp(0, 500)},
            );
          case FeedingMethod.breast:
            var left = record.leftSeconds ?? 0;
            var right = record.rightSeconds ?? 0;
            if (left + right < 1) left = 60;
            final durMin = ((left + right + 30) ~/ 60).clamp(1, 1440);
            return (
              'feeding',
              'breast_direct',
              {
                'left_sec': left,
                'right_sec': right,
                'duration_min': durMin,
                'last_side': right >= left ? 'right' : 'left',
              },
            );
          case FeedingMethod.solids:
            final name = (record.foodName ?? '').trim().isEmpty
                ? '辅食'
                : record.foodName!.trim();
            final foodType = (name.contains('水') || record.foodUnit == 'ml')
                ? 'water'
                : 'solid';
            final p = <String, dynamic>{
              'food_type': foodType,
              'food_name': name,
              'unit': _foodUnitUiToApi[record.foodUnit] ?? 'spoon',
              'is_first_try': record.firstTry,
            };
            final parsedAmt = double.tryParse(record.foodAmount ?? '');
            if (parsedAmt != null && parsedAmt >= 0) {
              p['amount'] = parsedAmt;
            }
            final acc = _acceptanceUiToApi[record.acceptance];
            if (acc != null) {
              p['acceptance'] = acc;
            }
            return ('feeding', 'food', p);
        }

      case CareType.diaper:
        final kind = record.diaperKind ?? DiaperKind.pee;
        final p = <String, dynamic>{
          'red_butt': record.rash,
          'diaper_cream': record.barrierCream,
        };
        if (kind == DiaperKind.dry) {
          return ('diaper', 'dry', p);
        }
        if (kind == DiaperKind.pee || kind == DiaperKind.both) {
          p['pee_amount'] = _urineAmountUiToApi[record.urineAmount] ?? 'medium';
          p['pee_color'] =
              _urineColorUiToApi[record.urineColor] ?? 'light_yellow';
        }
        if (kind == DiaperKind.poop || kind == DiaperKind.both) {
          p['poop_amount'] =
              _urineAmountUiToApi[record.stoolAmount] ?? 'medium';
          p['stool_color'] =
              _stoolColorUiToApi[record.stoolColor] ?? 'golden_yellow';
          final mappedCons = record.stoolConsistency
              .map((c) => _consistencyUiToApi[c] ?? c)
              .toSet()
              .toList();
          p['consistency'] = mappedCons.isEmpty ? const ['mushy'] : mappedCons;
        }
        return ('diaper', kind.name, p);

      case CareType.sleep:
        final isNight = record.sleepKind == '夜间睡眠' ||
            record.at.hour >= 20 ||
            record.at.hour < 6;
        final dur = record.endAt == null
            ? 0
            : record.endAt!.difference(record.at).inMinutes.clamp(0, 1440);
        return (
          'sleep',
          isNight ? 'night_sleep' : 'nap',
          {'duration_min': dur},
        );

      case CareType.temperature:
        return (
          'status_note',
          'temp',
          {
            'temp_c': (record.temperatureC ?? 36.5).clamp(34.0, 43.0),
            'site': 'axillary',
          },
        );

      case CareType.medicine:
        final p = <String, dynamic>{
          'medicine_name': (record.medicineName ?? '').trim().isEmpty
              ? '用药'
              : record.medicineName!.trim(),
        };
        if (record.medicineDose != null &&
            record.medicineDose!.trim().isNotEmpty) {
          p['dose'] = record.medicineDose!.trim();
        }
        return ('status_note', 'med', p);

      case CareType.spitUp:
        return (
          'status_note',
          'spit_up',
          {'severity': _spitUiToApi[record.spitAmount] ?? 'small'},
        );

      case CareType.mood:
        return (
          'status_note',
          'mood',
          {'mood': _moodUiToApi[record.mood] ?? 'happy'},
        );

      case CareType.illness:
        final symptoms = record.illnessSymptoms
            .map((s) => s.trim())
            .where((s) => s.isNotEmpty)
            .take(10)
            .toList();
        final p = <String, dynamic>{};
        if (symptoms.isNotEmpty) p['symptoms'] = symptoms;
        if (record.illnessTemperatureC != null) {
          p['temperature_c'] = record.illnessTemperatureC!.clamp(34.0, 43.0);
        }
        p['visited'] = record.illnessVisited;
        if (record.illnessNote != null &&
            record.illnessNote!.trim().isNotEmpty) {
          p['note'] = record.illnessNote!.trim();
        }
        return ('status_note', 'illness', p);

      case CareType.skin:
        return (
          'status_note',
          'skin',
          {
            'skin_status': (record.skinStatus ?? '').trim().isEmpty
                ? '正常'
                : record.skinStatus!.trim(),
          },
        );

      case CareType.note:
        final text =
            (record.note ?? '').trim().isEmpty ? '随手记' : record.note!.trim();
        return (
          'status_note',
          'other',
          {'text': String.fromCharCodes(text.runes.take(100))},
        );
    }
  }

  // ------------------------------------------------------------------ Vaccine

  static VaccineStatus vaccineStatusFromApi(String? displayStatus) {
    switch (displayStatus) {
      case 'overdue':
        return VaccineStatus.overdue;
      case 'scheduled':
        return VaccineStatus.booked;
      case 'completed':
        return VaccineStatus.done;
      case 'skipped':
        return VaccineStatus.skipped;
      case 'pending':
      default:
        return VaccineStatus.due;
    }
  }

  static VaccineRecord vaccineFromApi(Map<String, dynamic> json) {
    final sched = _parseDate(json['scheduled_date']) ?? DateTime.now();
    final actual = _parseDate(json['actual_date']);
    final status = vaccineStatusFromApi(
      json['display_status'] as String? ?? json['status'] as String?,
    );
    final clinic = json['clinic_name'] as String?;
    final batch = json['batch_number'] as String?;
    final reaction = json['reaction_note'] as String?;
    final noteParts = <String>[
      if (status == VaccineStatus.done && actual != null)
        '${actual.month}月${actual.day}日完成',
      if (status == VaccineStatus.booked) '已预约 ${sched.month}月${sched.day}日',
      if (clinic != null && clinic.isNotEmpty) clinic,
      if (batch != null && batch.isNotEmpty) '批号 $batch',
      if (reaction != null && reaction.isNotEmpty) '反应：$reaction',
    ];
    return VaccineRecord(
      id: json['id'] as String,
      name: json['vaccine_name'] as String? ?? '',
      dose: (json['dose_number'] as num?)?.toInt() ?? 1,
      total: (json['total_doses'] as num?)?.toInt() ?? 1,
      type: (json['is_free'] as bool? ?? true)
          ? VaccineType.free
          : VaccineType.paid,
      status: status,
      dueDate: sched,
      doneAt: actual,
      bookedAt: status == VaccineStatus.booked ? sched : null,
      note: noteParts.join(' · '),
      reminder: json['special_reminder'] as String?,
      clinicName: clinic,
      batchNumber: batch,
      reactionNote: reaction,
    );
  }

  // ------------------------------------------------------------------ Growth

  static GrowthMeasurement growthMeasurementFromApi(Map<String, dynamic> json) {
    return GrowthMeasurement(
      id: json['id'] as String,
      babyId: json['baby_id'] as String? ?? '',
      creatorId: json['creator_id'] as String? ?? '',
      recorder: json['creator_name'] as String? ?? '家庭成员',
      measuredAt: _parseDateTime(json['measured_at']) ?? DateTime.now(),
      weightKg: (json['weight_kg'] as num?)?.toDouble(),
      heightCm: (json['height_cm'] as num?)?.toDouble(),
      headCm: (json['head_cm'] as num?)?.toDouble(),
      weightPercentile: (json['weight_percentile'] as num?)?.toDouble(),
      heightPercentile: (json['height_percentile'] as num?)?.toDouble(),
      headPercentile: (json['head_percentile'] as num?)?.toDouble(),
      note: json['note'] as String?,
      version: (json['version'] as num?)?.toInt() ?? 1,
      isDeleted: json['is_deleted'] as bool? ?? false,
      updatedAt: _parseDateTime(json['updated_at']),
    );
  }

  static Map<String, dynamic> growthCreatePayload(GrowthMeasurement m) {
    return <String, dynamic>{
      'id': m.id,
      'measured_at': m.measuredAt.toUtc().toIso8601String(),
      if (m.weightKg != null) 'weight_kg': m.weightKg,
      if (m.heightCm != null) 'height_cm': m.heightCm,
      if (m.headCm != null) 'head_cm': m.headCm,
      if (m.note != null && m.note!.trim().isNotEmpty) 'note': m.note!.trim(),
    };
  }

  static Map<String, dynamic> growthUpdatePayload(GrowthMeasurement m) {
    return <String, dynamic>{
      'measured_at': m.measuredAt.toUtc().toIso8601String(),
      'weight_kg': m.weightKg,
      'height_cm': m.heightCm,
      'head_cm': m.headCm,
      'note': (m.note ?? '').trim(),
    };
  }

  // ------------------------------------------------------------------ Album & diary

  static AlbumItem albumItemFromApi(Map<String, dynamic> json) {
    return AlbumItem(
      id: json['id'] as String,
      babyId: json['baby_id'] as String? ?? '',
      uploaderId: json['uploader_id'] as String? ?? '',
      uploaderName: json['uploader_name'] as String? ?? '家庭成员',
      storageObjectId: json['storage_object_id'] as String? ?? '',
      mediaType: json['media_type'] as String? ?? 'image',
      contentType: json['content_type'] as String? ?? '',
      sizeBytes: (json['size_bytes'] as num?)?.toInt() ?? 0,
      url: json['url'] as String? ?? '',
      thumbUrl: json['thumb_url'] as String?,
      thumbStatus: json['thumb_status'] as String? ?? 'none',
      takenAt: _parseDateTime(json['taken_at']) ?? DateTime.now(),
      ageLabel: json['age_label_at_taken'] as String? ?? '',
      takenOffsetMinutes: (json['taken_offset_minutes'] as num?)?.toInt(),
      takenMonth: json['taken_month'] as String? ?? '',
      latitude: (json['taken_latitude'] as num?)?.toDouble(),
      longitude: (json['taken_longitude'] as num?)?.toDouble(),
      city: json['location_city'] as String?,
      district: json['location_district'] as String?,
      locationSource: json['location_source'] as String? ?? 'none',
      metadataSource: json['metadata_source'] as String? ?? 'none',
      contentHash: json['content_hash'] as String?,
      width: (json['width'] as num?)?.toInt(),
      height: (json['height'] as num?)?.toInt(),
      durationSec: (json['duration_sec'] as num?)?.toInt(),
      title: json['title'] as String?,
      description: json['description'] as String?,
      message: json['message'] as String?,
      caption: json['caption'] as String?,
      tags: ((json['tags'] as List?) ?? const []).whereType<String>().toList(),
      isFavorite: json['is_favorite'] as bool? ?? false,
      milestoneLinked: json['milestone_linked'] as bool? ?? false,
      version: (json['version'] as num?)?.toInt() ?? 1,
      isDeleted: json['is_deleted'] as bool? ?? false,
      updatedAt: _parseDateTime(json['updated_at']),
    );
  }

  static Map<String, dynamic> albumCreatePayload({
    required String id,
    required String storageObjectId,
    required String mediaType,
    required DateTime takenAt,
    int? takenOffsetMinutes,
    double? latitude,
    double? longitude,
    String? city,
    String? district,
    String locationSource = 'none',
    String metadataSource = 'none',
    String? title,
    String? description,
    String? message,
    List<String> tags = const [],
    int? width,
    int? height,
    int? durationSec,
  }) {
    return <String, dynamic>{
      'id': id,
      'storage_object_id': storageObjectId,
      'media_type': mediaType,
      'taken_at': takenAt.toUtc().toIso8601String(),
      if (takenOffsetMinutes != null)
        'taken_offset_minutes': takenOffsetMinutes,
      if (latitude != null && longitude != null) 'taken_latitude': latitude,
      if (latitude != null && longitude != null) 'taken_longitude': longitude,
      if (city != null && city.trim().isNotEmpty) 'location_city': city.trim(),
      if (district != null && district.trim().isNotEmpty)
        'location_district': district.trim(),
      'location_source': locationSource,
      'metadata_source': metadataSource,
      if (title != null && title.trim().isNotEmpty) 'title': title.trim(),
      if (description != null && description.trim().isNotEmpty)
        'description': description.trim(),
      if (message != null && message.trim().isNotEmpty)
        'message': message.trim(),
      if (tags.isNotEmpty) 'tags': tags,
      if (width != null) 'width': width,
      if (height != null) 'height': height,
      if (durationSec != null) 'duration_sec': durationSec,
    };
  }

  static Map<String, dynamic> albumUpdatePayload({
    required DateTime takenAt,
    int? takenOffsetMinutes,
    String? title,
    String? description,
    String? message,
    List<String>? tags,
    bool? isFavorite,
    String? city,
    String? district,
    String? locationSource,
  }) {
    return <String, dynamic>{
      'taken_at': takenAt.toUtc().toIso8601String(),
      if (takenOffsetMinutes != null)
        'taken_offset_minutes': takenOffsetMinutes,
      if (city != null)
        'location_city': city.trim().isEmpty ? null : city.trim(),
      if (district != null)
        'location_district': district.trim().isEmpty ? null : district.trim(),
      if (locationSource != null) 'location_source': locationSource,
      'title': (title ?? '').trim().isEmpty ? null : title!.trim(),
      'description':
          (description ?? '').trim().isEmpty ? null : description!.trim(),
      'message': (message ?? '').trim().isEmpty ? null : message!.trim(),
      if (tags != null) 'tags': tags,
      if (isFavorite != null) 'is_favorite': isFavorite,
    };
  }

  static DiaryEntry diaryEntryFromApi(Map<String, dynamic> json) {
    final type = (json['entry_type'] as String?) == 'wish'
        ? DiaryEntryType.wish
        : DiaryEntryType.milestone;
    final photos =
        ((json['photos'] as List?) ?? const []).whereType<Map>().map((m) {
      final contentType = m['content_type'] as String? ?? '';
      return DiaryPhoto(
        storageObjectId: m['storage_object_id'] as String? ?? '',
        contentType: contentType,
        url: m['url'] as String? ?? '',
        thumbUrl: m['thumb_url'] as String?,
        thumbStatus: m['thumb_status'] as String? ?? 'none',
        sizeBytes: (m['size_bytes'] as num?)?.toInt(),
        mediaType: m['media_type'] as String? ??
            (contentType.startsWith('video/') ? 'video' : 'image'),
      );
    }).toList();
    return DiaryEntry(
      id: json['id'] as String,
      babyId: json['baby_id'] as String? ?? '',
      creatorId: json['creator_id'] as String? ?? '',
      creatorName: json['creator_name'] as String? ?? '家庭成员',
      entryType: type,
      catalogCode: json['catalog_code'] as String?,
      entryDate: _parseDate(json['entry_date']) ?? DateTime.now(),
      title: json['title'] as String? ?? '',
      content: json['content'] as String?,
      photos: photos,
      albumRefs: ((json['album_refs'] as List?) ?? const [])
          .whereType<String>()
          .toList(),
      version: (json['version'] as num?)?.toInt() ?? 1,
      isDeleted: json['is_deleted'] as bool? ?? false,
      updatedAt: _parseDateTime(json['updated_at']),
    );
  }

  static MilestoneItem milestoneFromApi(Map<String, dynamic> json) {
    return MilestoneItem(
      id: json['id'] as String,
      code: json['code'] as String? ?? '',
      title: json['title'] as String? ?? '',
      stageLabel: json['stage_label'] as String? ?? '',
      minMonth: (json['min_month'] as num?)?.toInt() ?? 0,
      maxMonth: (json['max_month'] as num?)?.toInt() ?? 0,
      description: json['description'] as String?,
      sortOrder: (json['sort_order'] as num?)?.toInt() ?? 0,
      isEnabled: json['is_enabled'] as bool? ?? true,
      achieved: json['achieved'] as bool? ?? false,
      achievedEntryId: json['achieved_entry_id'] as String?,
      achievedDate: _parseDate(json['achieved_date']),
    );
  }

  static Map<String, dynamic> diaryCreatePayload({
    required String id,
    required DiaryEntryType entryType,
    String? catalogCode,
    required DateTime entryDate,
    required String title,
    String? content,
    List<String> photoObjectIds = const [],
    List<String> albumRefs = const [],
  }) {
    return <String, dynamic>{
      'id': id,
      'entry_type': entryType == DiaryEntryType.wish ? 'wish' : 'milestone',
      if (catalogCode != null && catalogCode.isNotEmpty)
        'catalog_code': catalogCode,
      'entry_date': dateKey(entryDate),
      'title': title.trim(),
      if (content != null && content.trim().isNotEmpty)
        'content': content.trim(),
      if (photoObjectIds.isNotEmpty) 'photo_object_ids': photoObjectIds,
      if (albumRefs.isNotEmpty) 'album_refs': albumRefs,
    };
  }

  static Map<String, dynamic> diaryUpdatePayload({
    required DateTime entryDate,
    required String title,
    String? content,
    List<String>? photoObjectIds,
    List<String>? albumRefs,
  }) {
    return <String, dynamic>{
      'entry_date': dateKey(entryDate),
      'title': title.trim(),
      'content': (content ?? '').trim().isEmpty ? null : content!.trim(),
      if (photoObjectIds != null) 'photo_object_ids': photoObjectIds,
      if (albumRefs != null) 'album_refs': albumRefs,
    };
  }

  // ------------------------------------------------------------------ Health archive

  static HealthDocument healthDocumentFromApi(Map<String, dynamic> json) {
    return HealthDocument(
      id: json['id'] as String,
      babyId: json['baby_id'] as String? ?? '',
      creatorId: json['creator_id'] as String? ?? '',
      creatorName: json['creator_name'] as String? ?? '家庭成员',
      docType: healthDocTypeFromApi(json['doc_type'] as String?),
      title: json['title'] as String? ?? '',
      organization: json['organization'] as String?,
      documentDate: _parseDate(json['document_date']) ?? DateTime.now(),
      note: json['note'] as String?,
      files: ((json['files'] as List?) ?? const [])
          .whereType<Map>()
          .map((m) => HealthDocFile(
                storageObjectId: m['storage_object_id'] as String? ?? '',
                contentType: m['content_type'] as String? ?? '',
                sizeBytes: (m['size_bytes'] as num?)?.toInt() ?? 0,
                url: m['url'] as String? ?? '',
                thumbUrl: m['thumb_url'] as String?,
                thumbStatus: m['thumb_status'] as String? ?? 'none',
                mediaKind: m['media_kind'] as String? ?? 'image',
                sortOrder: (m['sort_order'] as num?)?.toInt() ?? 0,
              ))
          .toList(),
      version: (json['version'] as num?)?.toInt() ?? 1,
      isDeleted: json['is_deleted'] as bool? ?? false,
      updatedAt: _parseDateTime(json['updated_at']),
    );
  }

  static HealthDocType healthDocTypeFromApi(String? raw) {
    switch (raw) {
      case 'vaccine_book':
        return HealthDocType.vaccineBook;
      case 'visit_record':
        return HealthDocType.visitRecord;
      case 'other':
        return HealthDocType.other;
      case 'lab_report':
      default:
        return HealthDocType.labReport;
    }
  }

  // ------------------------------------------------------------------ Helpers

  static DateTime? _parseDateTime(Object? raw) {
    if (raw is! String || raw.isEmpty) return null;
    return DateTime.tryParse(raw)?.toLocal();
  }

  static DateTime? _parseDate(Object? raw) {
    if (raw is! String || raw.isEmpty) return null;
    final dt = DateTime.tryParse(raw);
    if (dt == null) return null;
    return DateTime(dt.year, dt.month, dt.day);
  }

  static double? _parseLeadingNumber(String raw) {
    final match = RegExp(r'(\d+(?:\.\d+)?)').firstMatch(raw.trim());
    if (match == null) return null;
    return double.tryParse(match.group(1)!);
  }

  static String _fmtNum(double v) {
    if (v == v.roundToDouble()) return v.toInt().toString();
    return v.toString();
  }
}
