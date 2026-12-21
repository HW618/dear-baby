import 'dart:convert';
import 'dart:typed_data';

/// Health record categories supported by the V1.0 client.
enum CareType { feeding, diaper, sleep, temperature, medicine, spitUp, mood, skin, illness, note }

enum FeedingMethod { formula, breast, bottle, solids }

enum DiaperKind { dry, pee, poop, both }

enum VaccineType { free, paid }

enum VaccineStatus { overdue, due, booked, done, skipped }

enum ThemePreference { system, scheduled, on, off }

enum VolumeUnit { ml, oz }

enum TemperatureUnit { celsius, fahrenheit }

enum FeedPreference { choose, last }

enum GrowthWeightUnit { kg, jin }

enum GrowthTrendRange { all, days90, days30 }

/// One care record. Feeding, diaper, sleep and daily-condition records share
/// this container so the local store can persist a single JSON list.
class MediaAttachment {
  const MediaAttachment({
    required this.storageObjectId,
    this.url,
    this.thumbUrl,
    this.thumbStatus = 'none',
    this.contentType,
    this.sizeBytes,
    this.localBytes,
    this.localPath,
    this.mediaType,
  });

  final String storageObjectId;
  final String? url;

  /// Server thumbnail relative path (V1.4 `thumb_url`, ready only).
  final String? thumbUrl;

  /// `none|pending|ready|failed|unavailable` (V1.4 `thumb_status`).
  final String thumbStatus;

  final String? contentType;
  final int? sizeBytes;

  /// Best URL for list/grid display: server thumbnail, else original.
  String get previewUrl =>
      (thumbUrl != null && thumbUrl!.isNotEmpty) ? thumbUrl! : (url ?? '');

  bool get hasThumb => thumbUrl != null && thumbUrl!.isNotEmpty;

  /// 媒体类型；图片或视频。
  final String? mediaType;

  /// 仅用于保存前的本地预览，不写入本地快照。
  final Uint8List? localBytes;

  /// 上传完成前的本地落盘路径，用于重启后恢复预览。
  final String? localPath;

  bool get isVideo =>
      mediaType == 'video' ||
      (contentType?.startsWith('video/') ?? false);

  Map<String, dynamic> toJson() => {
        'storage_object_id': storageObjectId,
        if (url != null) 'url': url,
        if (thumbUrl != null) 'thumb_url': thumbUrl,
        'thumb_status': thumbStatus,
        if (contentType != null) 'content_type': contentType,
        if (sizeBytes != null) 'size_bytes': sizeBytes,
        if (mediaType != null) 'media_type': mediaType,
        if (localPath != null) 'local_path': localPath,
        if (url == null && localPath == null && localBytes != null)
          'local_bytes': base64Encode(localBytes!),
      };

  static MediaAttachment fromJson(Map<String, dynamic> json) {
    final rawBytes = json['local_bytes'] as String?;
    return MediaAttachment(
      storageObjectId: json['storage_object_id'] as String? ?? '',
      url: json['url'] as String?,
      thumbUrl: json['thumb_url'] as String?,
      thumbStatus: json['thumb_status'] as String? ?? 'none',
      contentType: json['content_type'] as String?,
      sizeBytes: (json['size_bytes'] as num?)?.toInt(),
      mediaType: json['media_type'] as String?,
      localPath: json['local_path'] as String?,
      localBytes: rawBytes == null ? null : base64Decode(rawBytes),
    );
  }

  MediaAttachment copyWith({
    String? url,
    String? thumbUrl,
    String? thumbStatus,
  }) {
    return MediaAttachment(
      storageObjectId: storageObjectId,
      url: url ?? this.url,
      thumbUrl: thumbUrl ?? this.thumbUrl,
      thumbStatus: thumbStatus ?? this.thumbStatus,
      contentType: contentType,
      sizeBytes: sizeBytes,
      localBytes: localBytes,
      localPath: localPath,
      mediaType: mediaType,
    );
  }
}

class CareRecord {
  CareRecord({
    required this.id,
    required this.type,
    required this.at,
    required this.recorder,
    this.endAt,
    this.endedBy,
    this.version = 1,
    this.isDeleted = false,
    this.isBackfill = false,
    DateTime? createdAt,
    this.feedingMethod,
    this.amountMl,
    this.leftSeconds,
    this.rightSeconds,
    this.formulaBrand,
    this.foodName,
    this.foodAmount,
    this.foodUnit,
    this.firstTry = false,
    this.acceptance,
    this.diaperKind,
    this.urineAmount,
    this.urineColor,
    this.stoolAmount,
    this.stoolColor,
    this.stoolConsistency = const [],
    this.rash = false,
    this.barrierCream = false,
    this.temperatureC,
    this.medicineName,
    this.medicineDose,
    this.spitAmount,
    this.mood,
    this.skinStatus,
    this.illnessSymptoms = const [],
    this.illnessTemperatureC,
    this.illnessVisited = false,
    this.illnessNote,
    this.note,
    this.tags = const [],
    this.sleepKind,
    this.photos = const [],
  }) : createdAt = createdAt ?? at;

  final String id;
  final CareType type;
  final DateTime at;
  final String recorder;

  /// Sleep end time. `null` for an in-progress sleep record.
  final DateTime? endAt;
  final String? endedBy;
  final int version;
  final bool isDeleted;
  final bool isBackfill;
  final DateTime createdAt;

  // Feeding
  final FeedingMethod? feedingMethod;
  final double? amountMl;
  final int? leftSeconds;
  final int? rightSeconds;
  final String? formulaBrand;
  final String? foodName;
  final String? foodAmount;
  final String? foodUnit;
  final bool firstTry;
  final String? acceptance;

  // Diaper
  final DiaperKind? diaperKind;
  final String? urineAmount;
  final String? urineColor;
  final String? stoolAmount;
  final String? stoolColor;
  final List<String> stoolConsistency;
  final bool rash;
  final bool barrierCream;

  // Daily condition
  final double? temperatureC;
  final String? medicineName;
  final String? medicineDose;
  final String? spitAmount;
  final String? mood;
  final String? skinStatus;

  // Illness (status_note/illness)
  final List<String> illnessSymptoms;
  final double? illnessTemperatureC;
  final bool illnessVisited;
  final String? illnessNote;

  // Shared
  final String? note;
  final List<String> tags;
  final String? sleepKind;
  final List<MediaAttachment> photos;

  bool get isSleepInProgress =>
      type == CareType.sleep && endAt == null && !isDeleted;

  int get sleepMinutes {
    final end = endAt;
    if (type != CareType.sleep || end == null) return 0;
    return end.difference(at).inMinutes;
  }

  CareRecord copyWith({
    DateTime? at,
    DateTime? endAt,
    String? endedBy,
    int? version,
    bool? isDeleted,
    bool? isBackfill,
    FeedingMethod? feedingMethod,
    double? amountMl,
    int? leftSeconds,
    int? rightSeconds,
    String? formulaBrand,
    String? foodName,
    String? foodAmount,
    String? foodUnit,
    bool? firstTry,
    String? acceptance,
    DiaperKind? diaperKind,
    String? urineAmount,
    String? urineColor,
    String? stoolAmount,
    String? stoolColor,
    List<String>? stoolConsistency,
    bool? rash,
    bool? barrierCream,
    double? temperatureC,
    String? medicineName,
    String? medicineDose,
    String? spitAmount,
    String? mood,
    String? skinStatus,
    List<String>? illnessSymptoms,
    double? illnessTemperatureC,
    bool? illnessVisited,
    String? illnessNote,
    String? note,
    List<String>? tags,
    String? sleepKind,
    List<MediaAttachment>? photos,
  }) {
    return CareRecord(
      id: id,
      type: type,
      at: at ?? this.at,
      recorder: recorder,
      endAt: endAt ?? this.endAt,
      endedBy: endedBy ?? this.endedBy,
      version: version ?? this.version,
      isDeleted: isDeleted ?? this.isDeleted,
      isBackfill: isBackfill ?? this.isBackfill,
      createdAt: createdAt,
      feedingMethod: feedingMethod ?? this.feedingMethod,
      amountMl: amountMl ?? this.amountMl,
      leftSeconds: leftSeconds ?? this.leftSeconds,
      rightSeconds: rightSeconds ?? this.rightSeconds,
      formulaBrand: formulaBrand ?? this.formulaBrand,
      foodName: foodName ?? this.foodName,
      foodAmount: foodAmount ?? this.foodAmount,
      foodUnit: foodUnit ?? this.foodUnit,
      firstTry: firstTry ?? this.firstTry,
      acceptance: acceptance ?? this.acceptance,
      diaperKind: diaperKind ?? this.diaperKind,
      urineAmount: urineAmount ?? this.urineAmount,
      urineColor: urineColor ?? this.urineColor,
      stoolAmount: stoolAmount ?? this.stoolAmount,
      stoolColor: stoolColor ?? this.stoolColor,
      stoolConsistency: stoolConsistency ?? this.stoolConsistency,
      rash: rash ?? this.rash,
      barrierCream: barrierCream ?? this.barrierCream,
      temperatureC: temperatureC ?? this.temperatureC,
      medicineName: medicineName ?? this.medicineName,
      medicineDose: medicineDose ?? this.medicineDose,
      spitAmount: spitAmount ?? this.spitAmount,
      mood: mood ?? this.mood,
      skinStatus: skinStatus ?? this.skinStatus,
      illnessSymptoms: illnessSymptoms ?? this.illnessSymptoms,
      illnessTemperatureC: illnessTemperatureC ?? this.illnessTemperatureC,
      illnessVisited: illnessVisited ?? this.illnessVisited,
      illnessNote: illnessNote ?? this.illnessNote,
      note: note ?? this.note,
      tags: tags ?? this.tags,
      sleepKind: sleepKind ?? this.sleepKind,
      photos: photos ?? this.photos,
    );
  }

  Map<String, dynamic> toJson() => {
        'id': id,
        'type': type.name,
        'at': at.toIso8601String(),
        'endAt': endAt?.toIso8601String(),
        'endedBy': endedBy,
        'version': version,
        'isDeleted': isDeleted,
        'isBackfill': isBackfill,
        'createdAt': createdAt.toIso8601String(),
        'recorder': recorder,
        'feedingMethod': feedingMethod?.name,
        'amountMl': amountMl,
        'leftSeconds': leftSeconds,
        'rightSeconds': rightSeconds,
        'formulaBrand': formulaBrand,
        'foodName': foodName,
        'foodAmount': foodAmount,
        'foodUnit': foodUnit,
        'firstTry': firstTry,
        'acceptance': acceptance,
        'diaperKind': diaperKind?.name,
        'urineAmount': urineAmount,
        'urineColor': urineColor,
        'stoolAmount': stoolAmount,
        'stoolColor': stoolColor,
        'stoolConsistency': stoolConsistency,
        'rash': rash,
        'barrierCream': barrierCream,
        'temperatureC': temperatureC,
        'medicineName': medicineName,
        'medicineDose': medicineDose,
        'spitAmount': spitAmount,
        'mood': mood,
        'skinStatus': skinStatus,
        'illnessSymptoms': illnessSymptoms,
        'illnessTemperatureC': illnessTemperatureC,
        'illnessVisited': illnessVisited,
        'illnessNote': illnessNote,
        'note': note,
        'tags': tags,
        'sleepKind': sleepKind,
        'photos': photos.map((p) => p.toJson()).toList(),
      };

  static CareRecord fromJson(Map<String, dynamic> json) {
    return CareRecord(
      id: json['id'] as String,
      type: _enumByName(CareType.values, json['type']) ?? CareType.note,
      at: DateTime.parse(json['at'] as String),
      endAt: _dateOrNull(json['endAt']),
      endedBy: json['endedBy'] as String?,
      version: (json['version'] as num?)?.toInt() ?? 1,
      isDeleted: json['isDeleted'] as bool? ?? false,
      isBackfill: json['isBackfill'] as bool? ?? false,
      createdAt: _dateOrNull(json['createdAt']),
      recorder: json['recorder'] as String? ?? '妈妈',
      feedingMethod: _enumByName(FeedingMethod.values, json['feedingMethod']),
      amountMl: (json['amountMl'] as num?)?.toDouble(),
      leftSeconds: (json['leftSeconds'] as num?)?.toInt(),
      rightSeconds: (json['rightSeconds'] as num?)?.toInt(),
      formulaBrand: json['formulaBrand'] as String?,
      foodName: json['foodName'] as String?,
      foodAmount: json['foodAmount'] as String?,
      foodUnit: json['foodUnit'] as String?,
      firstTry: json['firstTry'] as bool? ?? false,
      acceptance: json['acceptance'] as String?,
      diaperKind: _enumByName(DiaperKind.values, json['diaperKind']),
      urineAmount: json['urineAmount'] as String?,
      urineColor: json['urineColor'] as String?,
      stoolAmount: json['stoolAmount'] as String?,
      stoolColor: json['stoolColor'] as String?,
      stoolConsistency: (json['stoolConsistency'] as List?)
              ?.whereType<String>()
              .toList() ??
          const [],
      rash: json['rash'] as bool? ?? false,
      barrierCream: json['barrierCream'] as bool? ?? false,
      temperatureC: (json['temperatureC'] as num?)?.toDouble(),
      medicineName: json['medicineName'] as String?,
      medicineDose: json['medicineDose'] as String?,
      spitAmount: json['spitAmount'] as String?,
      mood: json['mood'] as String?,
      skinStatus: json['skinStatus'] as String?,
      illnessSymptoms:
          (json['illnessSymptoms'] as List?)?.whereType<String>().toList() ??
              const [],
      illnessTemperatureC: (json['illnessTemperatureC'] as num?)?.toDouble(),
      illnessVisited: json['illnessVisited'] as bool? ?? false,
      illnessNote: json['illnessNote'] as String?,
      note: json['note'] as String?,
      tags: (json['tags'] as List?)?.whereType<String>().toList() ?? const [],
      sleepKind: json['sleepKind'] as String?,
      photos: (json['photos'] as List?)
              ?.whereType<Map>()
              .map((p) => MediaAttachment.fromJson(p.cast<String, dynamic>()))
              .toList() ??
          const [],
    );
  }
}

class BabyProfile {
  BabyProfile({
    this.id = '',
    required this.name,
    required this.fullName,
    required this.birthday,
    required this.sex,
    this.allergy = '',
    this.birthWeight = '',
    this.birthLength = '',
    this.feeding = '混合喂养',
    this.note = '',
    this.avatarPath,
    this.expectedBirthday,
    this.bloodType = '',
    this.version = 1,
  });

  final String id;
  final String name;
  final String fullName;
  final DateTime birthday;
  final String sex;
  final String allergy;
  final String birthWeight;
  final String birthLength;
  final String feeding;
  final String note;
  final String? avatarPath;
  final DateTime? expectedBirthday;
  final String bloodType;
  final int version;

  BabyProfile copyWith({
    String? id,
    String? name,
    String? fullName,
    DateTime? birthday,
    String? sex,
    String? allergy,
    String? birthWeight,
    String? birthLength,
    String? feeding,
    String? note,
    String? avatarPath,
    bool clearAvatar = false,
    DateTime? expectedBirthday,
    String? bloodType,
    int? version,
  }) {
    return BabyProfile(
      id: id ?? this.id,
      name: name ?? this.name,
      fullName: fullName ?? this.fullName,
      birthday: birthday ?? this.birthday,
      sex: sex ?? this.sex,
      allergy: allergy ?? this.allergy,
      birthWeight: birthWeight ?? this.birthWeight,
      birthLength: birthLength ?? this.birthLength,
      feeding: feeding ?? this.feeding,
      note: note ?? this.note,
      avatarPath: clearAvatar ? null : (avatarPath ?? this.avatarPath),
      expectedBirthday: expectedBirthday ?? this.expectedBirthday,
      bloodType: bloodType ?? this.bloodType,
      version: version ?? this.version,
    );
  }

  Map<String, dynamic> toJson() => {
        'id': id,
        'name': name,
        'fullName': fullName,
        'birthday': birthday.toIso8601String(),
        'sex': sex,
        'allergy': allergy,
        'birthWeight': birthWeight,
        'birthLength': birthLength,
        'feeding': feeding,
        'note': note,
        'avatarPath': avatarPath,
        'expectedBirthday': expectedBirthday?.toIso8601String(),
        'bloodType': bloodType,
        'version': version,
      };

  static BabyProfile fromJson(Map<String, dynamic> json) => BabyProfile(
        id: json['id'] as String? ?? '',
        name: json['name'] as String? ?? '小橙子',
        fullName: json['fullName'] as String? ?? '橙小满',
        birthday: DateTime.parse(json['birthday'] as String),
        sex: json['sex'] as String? ?? '女宝宝',
        allergy: json['allergy'] as String? ?? '',
        birthWeight: json['birthWeight'] as String? ?? '',
        birthLength: json['birthLength'] as String? ?? '',
        feeding: json['feeding'] as String? ?? '混合喂养',
        note: json['note'] as String? ?? '',
        avatarPath: json['avatarPath'] as String?,
        expectedBirthday: _dateOrNull(json['expectedBirthday']),
        bloodType: json['bloodType'] as String? ?? '',
        version: (json['version'] as num?)?.toInt() ?? 1,
      );
}

class FamilyInfo {
  FamilyInfo({
    this.uuid = '',
    required this.name,
    required this.id,
    required this.role,
    required this.createdAt,
    this.allowMutualEdit = false,
  });

  final String uuid;
  final String name;
  final String id;
  final String role;
  final DateTime createdAt;
  final bool allowMutualEdit;

  FamilyInfo copyWith({
    String? uuid,
    String? name,
    String? id,
    String? role,
    DateTime? createdAt,
    bool? allowMutualEdit,
  }) {
    return FamilyInfo(
      uuid: uuid ?? this.uuid,
      name: name ?? this.name,
      id: id ?? this.id,
      role: role ?? this.role,
      createdAt: createdAt ?? this.createdAt,
      allowMutualEdit: allowMutualEdit ?? this.allowMutualEdit,
    );
  }

  Map<String, dynamic> toJson() => {
        'uuid': uuid,
        'name': name,
        'id': id,
        'role': role,
        'createdAt': createdAt.toIso8601String(),
        'allowMutualEdit': allowMutualEdit,
      };

  static FamilyInfo fromJson(Map<String, dynamic> json) => FamilyInfo(
        uuid: json['uuid'] as String? ?? '',
        name: json['name'] as String? ?? '橙子之家',
        id: json['id'] as String? ?? '628413',
        role: json['role'] as String? ?? '妈妈 · 管理员',
        createdAt: _dateOrNull(json['createdAt']) ?? DateTime.now(),
        allowMutualEdit: json['allowMutualEdit'] as bool? ?? false,
      );
}

class FamilyMember {
  FamilyMember({
    required this.id,
    required this.name,
    required this.role,
    required this.status,
    required this.lastActive,
    this.isSelf = false,
    this.initialPassword,
    this.customRole = false,
    this.version = 1,
    this.rawRole,
    this.inviteUrl,
    this.inviteCode,
  });

  final String id;
  final String name;

  /// 管理员 / 记录者 / 只读
  final String role;

  /// online / offline / pending / disabled
  final String status;
  final String lastActive;
  final bool isSelf;
  final String? initialPassword;
  final bool customRole;
  final int version;
  final String? rawRole;
  final String? inviteUrl;
  final String? inviteCode;

  FamilyMember copyWith({
    String? name,
    String? role,
    String? status,
    String? lastActive,
    bool? isSelf,
    String? initialPassword,
    bool clearInitialPassword = false,
    bool? customRole,
    int? version,
    String? rawRole,
    String? inviteUrl,
    String? inviteCode,
  }) {
    return FamilyMember(
      id: id,
      name: name ?? this.name,
      role: role ?? this.role,
      status: status ?? this.status,
      lastActive: lastActive ?? this.lastActive,
      isSelf: isSelf ?? this.isSelf,
      initialPassword: clearInitialPassword
          ? null
          : (initialPassword ?? this.initialPassword),
      customRole: customRole ?? this.customRole,
      version: version ?? this.version,
      rawRole: rawRole ?? this.rawRole,
      inviteUrl: inviteUrl ?? this.inviteUrl,
      inviteCode: inviteCode ?? this.inviteCode,
    );
  }

  Map<String, dynamic> toJson() => {
        'id': id,
        'name': name,
        'role': role,
        'status': status,
        'lastActive': lastActive,
        'isSelf': isSelf,
        'initialPassword': initialPassword,
        'customRole': customRole,
        'version': version,
        'rawRole': rawRole,
        'inviteUrl': inviteUrl,
        'inviteCode': inviteCode,
      };

  static FamilyMember fromJson(Map<String, dynamic> json) => FamilyMember(
        id: json['id'] as String,
        name: json['name'] as String? ?? '',
        role: json['role'] as String? ?? '记录者',
        status: json['status'] as String? ?? 'offline',
        lastActive: json['lastActive'] as String? ?? '',
        isSelf: json['isSelf'] as bool? ?? false,
        initialPassword: json['initialPassword'] as String?,
        customRole: json['customRole'] as bool? ?? false,
        version: (json['version'] as num?)?.toInt() ?? 1,
        rawRole: json['rawRole'] as String?,
        inviteUrl: json['inviteUrl'] as String?,
        inviteCode: json['inviteCode'] as String?,
      );
}

class VaccineRecord {
  VaccineRecord({
    required this.id,
    required this.name,
    required this.dose,
    required this.total,
    required this.type,
    required this.status,
    required this.dueDate,
    this.note = '',
    this.doneAt,
    this.bookedAt,
    this.reminder,
    this.clinicName,
    this.batchNumber,
    this.reactionNote,
  });

  final String id;
  final String name;
  final int dose;
  final int total;
  final VaccineType type;
  final VaccineStatus status;
  final DateTime dueDate;
  final String note;
  final DateTime? doneAt;
  final DateTime? bookedAt;
  final String? reminder;
  final String? clinicName;
  final String? batchNumber;
  final String? reactionNote;

  VaccineRecord copyWith({
    VaccineStatus? status,
    DateTime? dueDate,
    String? note,
    DateTime? doneAt,
    DateTime? bookedAt,
    String? clinicName,
    String? batchNumber,
    String? reactionNote,
  }) {
    return VaccineRecord(
      id: id,
      name: name,
      dose: dose,
      total: total,
      type: type,
      status: status ?? this.status,
      dueDate: dueDate ?? this.dueDate,
      note: note ?? this.note,
      doneAt: doneAt ?? this.doneAt,
      bookedAt: bookedAt ?? this.bookedAt,
      reminder: reminder,
      clinicName: clinicName ?? this.clinicName,
      batchNumber: batchNumber ?? this.batchNumber,
      reactionNote: reactionNote ?? this.reactionNote,
    );
  }

  Map<String, dynamic> toJson() => {
        'id': id,
        'name': name,
        'dose': dose,
        'total': total,
        'type': type.name,
        'status': status.name,
        'dueDate': dueDate.toIso8601String(),
        'note': note,
        'doneAt': doneAt?.toIso8601String(),
        'bookedAt': bookedAt?.toIso8601String(),
        'reminder': reminder,
      };

  static VaccineRecord fromJson(Map<String, dynamic> json) => VaccineRecord(
        id: json['id'] as String,
        name: json['name'] as String? ?? '',
        dose: (json['dose'] as num?)?.toInt() ?? 1,
        total: (json['total'] as num?)?.toInt() ?? 1,
        type: _enumByName(VaccineType.values, json['type']) ?? VaccineType.free,
        status:
            _enumByName(VaccineStatus.values, json['status']) ?? VaccineStatus.due,
        dueDate: DateTime.parse(json['dueDate'] as String),
        note: json['note'] as String? ?? '',
        doneAt: _dateOrNull(json['doneAt']),
        bookedAt: _dateOrNull(json['bookedAt']),
        reminder: json['reminder'] as String?,
      );
}

class AppSettings {
  AppSettings({
    this.themePreference = ThemePreference.off,
    this.elderMode = false,
    this.volumeUnit = VolumeUnit.ml,
    this.temperatureUnit = TemperatureUnit.celsius,
    this.weightUnit = GrowthWeightUnit.kg,
    this.quickMain = const ['diaper', 'feed', 'sleep'],
    this.quickExtras = const ['health', 'temp', 'medicine', 'skin', 'mood'],
    this.feedPreference = FeedPreference.choose,
    this.lastFeedingMethod,
    this.bannerMutedUntil,
    this.bannerDismissedOn,
    this.bannerDismissedIds = const [],
    this.quickStripHintSeen = false,
    this.foodHintSeen = false,
    this.customTags = const [],
    this.customSymptomsByBaby = const {},
    this.nightStartHour = 19,
    this.nightEndHour = 7,
    this.breastSideLimitMin = 15,
    this.remindersEnabled = false,
    this.vaccineReminders = false,
    this.breastSideReminders = false,
    this.foodObservationReminders = false,
    this.voicePrivacyAccepted = false,
    this.voiceAsrProvider = 'system',
    this.healthArchivePrivacySeen = false,
    this.reminderIntervalSec = 5,
    this.cellularVideoReminder = true,
  });

  final ThemePreference themePreference;
  final bool elderMode;
  final VolumeUnit volumeUnit;
  final TemperatureUnit temperatureUnit;
  final GrowthWeightUnit weightUnit;
  final List<String> quickMain;
  final List<String> quickExtras;
  final FeedPreference feedPreference;
  final FeedingMethod? lastFeedingMethod;
  final DateTime? bannerMutedUntil;
  final String? bannerDismissedOn;
  final List<String> bannerDismissedIds;
  final bool quickStripHintSeen;
  final bool foodHintSeen;
  final List<String> customTags;

  /// 本机自定义症状候选词库，按 `baby.id` 隔离，仅保留最近 20 个；不同步。
  final Map<String, List<String>> customSymptomsByBaby;
  final int nightStartHour;
  final int nightEndHour;

  /// Per-device local reminder threshold (in minutes) for a single breast
  /// side during live breastfeeding timing. `0` disables the reminder.
  final int breastSideLimitMin;

  /// 本机通知总开关与分项开关（不同步其他成员）。
  final bool remindersEnabled;
  final bool vaccineReminders;
  final bool breastSideReminders;
  final bool foodObservationReminders;

  /// 本机一次性语音隐私说明确认状态。
  final bool voicePrivacyAccepted;

  /// 语音识别模式：`system`（默认，本机转写）或 `server`（上传音频转写）。
  final String voiceAsrProvider;

  /// 健康档案首次进入的隐私提示是否已确认。
  final bool healthArchivePrivacySeen;

  /// 首页通知叠放自动翻页间隔（秒），可选 3 / 5 / 8 / 10，默认 5。
  final int reminderIntervalSec;

  /// 移动网络下在线播放视频前的流量提醒（本机偏好，默认开启，不同步）。
  final bool cellularVideoReminder;

  AppSettings copyWith({
    ThemePreference? themePreference,
    bool? elderMode,
    VolumeUnit? volumeUnit,
    TemperatureUnit? temperatureUnit,
    GrowthWeightUnit? weightUnit,
    List<String>? quickMain,
    List<String>? quickExtras,
    FeedPreference? feedPreference,
    FeedingMethod? lastFeedingMethod,
    DateTime? bannerMutedUntil,
    bool clearBannerMute = false,
    String? bannerDismissedOn,
    List<String>? bannerDismissedIds,
    bool? quickStripHintSeen,
    bool? foodHintSeen,
    List<String>? customTags,
    Map<String, List<String>>? customSymptomsByBaby,
    int? nightStartHour,
    int? nightEndHour,
    int? breastSideLimitMin,
    bool? remindersEnabled,
    bool? vaccineReminders,
    bool? breastSideReminders,
    bool? foodObservationReminders,
    bool? voicePrivacyAccepted,
    String? voiceAsrProvider,
    bool? healthArchivePrivacySeen,
    int? reminderIntervalSec,
    bool? cellularVideoReminder,
  }) {
    return AppSettings(
      themePreference: themePreference ?? this.themePreference,
      elderMode: elderMode ?? this.elderMode,
      volumeUnit: volumeUnit ?? this.volumeUnit,
      temperatureUnit: temperatureUnit ?? this.temperatureUnit,
      weightUnit: weightUnit ?? this.weightUnit,
      quickMain: quickMain ?? this.quickMain,
      quickExtras: quickExtras ?? this.quickExtras,
      feedPreference: feedPreference ?? this.feedPreference,
      lastFeedingMethod: lastFeedingMethod ?? this.lastFeedingMethod,
      bannerMutedUntil:
          clearBannerMute ? null : (bannerMutedUntil ?? this.bannerMutedUntil),
      bannerDismissedOn: bannerDismissedOn ?? this.bannerDismissedOn,
      bannerDismissedIds: bannerDismissedIds ?? this.bannerDismissedIds,
      quickStripHintSeen: quickStripHintSeen ?? this.quickStripHintSeen,
      foodHintSeen: foodHintSeen ?? this.foodHintSeen,
      customTags: customTags ?? this.customTags,
      customSymptomsByBaby:
          customSymptomsByBaby ?? this.customSymptomsByBaby,
      nightStartHour: nightStartHour ?? this.nightStartHour,
      nightEndHour: nightEndHour ?? this.nightEndHour,
      breastSideLimitMin: breastSideLimitMin ?? this.breastSideLimitMin,
      remindersEnabled: remindersEnabled ?? this.remindersEnabled,
      vaccineReminders: vaccineReminders ?? this.vaccineReminders,
      breastSideReminders: breastSideReminders ?? this.breastSideReminders,
      foodObservationReminders:
          foodObservationReminders ?? this.foodObservationReminders,
      voicePrivacyAccepted:
          voicePrivacyAccepted ?? this.voicePrivacyAccepted,
      voiceAsrProvider: voiceAsrProvider ?? this.voiceAsrProvider,
      healthArchivePrivacySeen:
          healthArchivePrivacySeen ?? this.healthArchivePrivacySeen,
      reminderIntervalSec: reminderIntervalSec ?? this.reminderIntervalSec,
      cellularVideoReminder:
          cellularVideoReminder ?? this.cellularVideoReminder,
    );
  }

  Map<String, dynamic> toJson() => {
        'themePreference': themePreference.name,
        'elderMode': elderMode,
        'volumeUnit': volumeUnit.name,
        'temperatureUnit': temperatureUnit.name,
        'weightUnit': weightUnit.name,
        'quickMain': quickMain,
        'quickExtras': quickExtras,
        'feedPreference': feedPreference.name,
        'lastFeedingMethod': lastFeedingMethod?.name,
        'bannerMutedUntil': bannerMutedUntil?.toIso8601String(),
        'bannerDismissedOn': bannerDismissedOn,
        'bannerDismissedIds': bannerDismissedIds,
        'quickStripHintSeen': quickStripHintSeen,
        'foodHintSeen': foodHintSeen,
        'customTags': customTags,
        'customSymptomsByBaby': customSymptomsByBaby,
        'nightStartHour': nightStartHour,
        'nightEndHour': nightEndHour,
        'breastSideLimitMin': breastSideLimitMin,
        'remindersEnabled': remindersEnabled,
        'vaccineReminders': vaccineReminders,
        'breastSideReminders': breastSideReminders,
        'foodObservationReminders': foodObservationReminders,
        'voicePrivacyAccepted': voicePrivacyAccepted,
        'voiceAsrProvider': voiceAsrProvider,
        'healthArchivePrivacySeen': healthArchivePrivacySeen,
        'reminderIntervalSec': reminderIntervalSec,
        'cellularVideoReminder': cellularVideoReminder,
      };

  static AppSettings fromJson(Map<String, dynamic> json) {
    final rawLimit = (json['breastSideLimitMin'] as num?)?.toInt();
    final sideLimit =
        rawLimit != null && rawLimit >= 0 && rawLimit <= 60 ? rawLimit : 15;
    final rawCustomSymptoms = json['customSymptomsByBaby'];
    final customSymptomsByBaby = rawCustomSymptoms is Map
        ? <String, List<String>>{
            for (final entry in rawCustomSymptoms.entries)
              entry.key.toString(): (entry.value as List?)
                      ?.whereType<String>()
                      .toList() ??
                  const <String>[],
          }
        : const <String, List<String>>{};
    final rawInterval = (json['reminderIntervalSec'] as num?)?.toInt();
    final reminderIntervalSec =
        const [3, 5, 8, 10].contains(rawInterval) ? rawInterval! : 5;
    return AppSettings(
        themePreference:
            _enumByName(ThemePreference.values, json['themePreference']) ??
                ThemePreference.off,
        elderMode: json['elderMode'] as bool? ?? false,
        volumeUnit:
            _enumByName(VolumeUnit.values, json['volumeUnit']) ?? VolumeUnit.ml,
        temperatureUnit:
            _enumByName(TemperatureUnit.values, json['temperatureUnit']) ??
                TemperatureUnit.celsius,
        weightUnit: _enumByName(GrowthWeightUnit.values, json['weightUnit']) ??
            GrowthWeightUnit.kg,
        quickMain: (json['quickMain'] as List?)?.whereType<String>().toList() ??
            const ['diaper', 'feed', 'sleep'],
        quickExtras: _migrateQuickExtras(json['quickExtras']),
        feedPreference:
            _enumByName(FeedPreference.values, json['feedPreference']) ??
                FeedPreference.choose,
        lastFeedingMethod:
            _enumByName(FeedingMethod.values, json['lastFeedingMethod']),
        bannerMutedUntil: _dateOrNull(json['bannerMutedUntil']),
        bannerDismissedOn: json['bannerDismissedOn'] as String?,
        bannerDismissedIds: (json['bannerDismissedIds'] as List?)
                ?.whereType<String>()
                .toList() ??
            const [],
        quickStripHintSeen: json['quickStripHintSeen'] as bool? ?? false,
        foodHintSeen: json['foodHintSeen'] as bool? ?? false,
        customTags:
            (json['customTags'] as List?)?.whereType<String>().toList() ??
                const [],
        customSymptomsByBaby: customSymptomsByBaby,
        nightStartHour: (json['nightStartHour'] as num?)?.toInt() ?? 19,
        nightEndHour: (json['nightEndHour'] as num?)?.toInt() ?? 7,
        breastSideLimitMin: sideLimit,
        remindersEnabled: json['remindersEnabled'] as bool? ?? false,
        vaccineReminders: json['vaccineReminders'] as bool? ?? false,
        breastSideReminders: json['breastSideReminders'] as bool? ?? false,
        foodObservationReminders:
            json['foodObservationReminders'] as bool? ?? false,
        voicePrivacyAccepted: json['voicePrivacyAccepted'] as bool? ?? false,
        voiceAsrProvider: json['voiceAsrProvider'] == 'server' ? 'server' : 'system',
        healthArchivePrivacySeen:
            json['healthArchivePrivacySeen'] as bool? ?? false,
        reminderIntervalSec: reminderIntervalSec,
        cellularVideoReminder: json['cellularVideoReminder'] as bool? ?? true,
      );
  }
}

List<String> _migrateQuickExtras(Object? raw) {
  const defaults = ['health', 'temp', 'medicine', 'skin', 'mood'];
  if (raw is! List) return const ['health', 'temp', 'medicine', 'skin', 'mood'];
  final seen = <String>{};
  final result = <String>[];
  for (final item in raw.whereType<String>()) {
    if (item == 'growth' || item == 'vaccine') continue;
    if (item == 'spit') continue;
    if (seen.add(item)) result.add(item);
  }
  if (!seen.contains('health')) {
    result.insert(0, 'health');
  }
  return result.isEmpty ? defaults : result;
}

class GrowthMeasurement {
  GrowthMeasurement({
    required this.id,
    this.babyId = '',
    this.creatorId = '',
    required this.recorder,
    required this.measuredAt,
    this.weightKg,
    this.heightCm,
    this.headCm,
    this.weightPercentile,
    this.heightPercentile,
    this.headPercentile,
    this.note,
    this.version = 1,
    this.isDeleted = false,
    DateTime? updatedAt,
  }) : updatedAt = updatedAt ?? measuredAt;

  final String id;
  final String babyId;
  final String creatorId;
  final String recorder;
  final DateTime measuredAt;
  final double? weightKg;
  final double? heightCm;
  final double? headCm;

  /// WHO percentile (0.1..99.9) evaluated by the server at measurement time.
  final double? weightPercentile;
  final double? heightPercentile;
  final double? headPercentile;
  final String? note;
  final int version;
  final bool isDeleted;
  final DateTime updatedAt;

  GrowthMeasurement copyWith({
    String? babyId,
    String? creatorId,
    String? recorder,
    DateTime? measuredAt,
    double? weightKg,
    bool clearWeight = false,
    double? heightCm,
    bool clearHeight = false,
    double? headCm,
    bool clearHead = false,
    double? weightPercentile,
    double? heightPercentile,
    double? headPercentile,
    String? note,
    bool clearNote = false,
    int? version,
    bool? isDeleted,
    DateTime? updatedAt,
  }) {
    return GrowthMeasurement(
      id: id,
      babyId: babyId ?? this.babyId,
      creatorId: creatorId ?? this.creatorId,
      recorder: recorder ?? this.recorder,
      measuredAt: measuredAt ?? this.measuredAt,
      weightKg: clearWeight ? null : (weightKg ?? this.weightKg),
      heightCm: clearHeight ? null : (heightCm ?? this.heightCm),
      headCm: clearHead ? null : (headCm ?? this.headCm),
      weightPercentile: weightPercentile ?? this.weightPercentile,
      heightPercentile: heightPercentile ?? this.heightPercentile,
      headPercentile: headPercentile ?? this.headPercentile,
      note: clearNote ? null : (note ?? this.note),
      version: version ?? this.version,
      isDeleted: isDeleted ?? this.isDeleted,
      updatedAt: updatedAt ?? this.updatedAt,
    );
  }

  Map<String, dynamic> toJson() => {
        'id': id,
        'babyId': babyId,
        'creatorId': creatorId,
        'recorder': recorder,
        'measuredAt': measuredAt.toIso8601String(),
        'weightKg': weightKg,
        'heightCm': heightCm,
        'headCm': headCm,
        'weightPercentile': weightPercentile,
        'heightPercentile': heightPercentile,
        'headPercentile': headPercentile,
        'note': note,
        'version': version,
        'isDeleted': isDeleted,
        'updatedAt': updatedAt.toIso8601String(),
      };

  static GrowthMeasurement fromJson(Map<String, dynamic> json) =>
      GrowthMeasurement(
        id: json['id'] as String,
        babyId: json['babyId'] as String? ?? '',
        creatorId: json['creatorId'] as String? ?? '',
        recorder: json['recorder'] as String? ?? '妈妈',
        measuredAt: DateTime.parse(json['measuredAt'] as String),
        weightKg: (json['weightKg'] as num?)?.toDouble(),
        heightCm: (json['heightCm'] as num?)?.toDouble(),
        headCm: (json['headCm'] as num?)?.toDouble(),
        weightPercentile: (json['weightPercentile'] as num?)?.toDouble(),
        heightPercentile: (json['heightPercentile'] as num?)?.toDouble(),
        headPercentile: (json['headPercentile'] as num?)?.toDouble(),
        note: json['note'] as String?,
        version: (json['version'] as num?)?.toInt() ?? 1,
        isDeleted: json['isDeleted'] as bool? ?? false,
        updatedAt: _dateOrNull(json['updatedAt']),
      );
}

class AppSnapshot {
  AppSnapshot({
    required this.loggedIn,
    required this.currentMemberId,
    required this.settings,
    required this.family,
    required this.baby,
    required this.members,
    required this.records,
    this.growthMeasurements = const [],
    required this.vaccines,
    required this.lastWakeAt,
  });

  final bool loggedIn;
  final String currentMemberId;
  final AppSettings settings;
  final FamilyInfo family;
  final BabyProfile baby;
  final List<FamilyMember> members;
  final List<CareRecord> records;
  final List<GrowthMeasurement> growthMeasurements;
  final List<VaccineRecord> vaccines;
  final DateTime? lastWakeAt;

  Map<String, dynamic> toJson() => {
        'loggedIn': loggedIn,
        'currentMemberId': currentMemberId,
        'settings': settings.toJson(),
        'family': family.toJson(),
        'baby': baby.toJson(),
        'members': members.map((m) => m.toJson()).toList(),
        'records': records.map((r) => r.toJson()).toList(),
        'growthMeasurements':
            growthMeasurements.map((g) => g.toJson()).toList(),
        'vaccines': vaccines.map((v) => v.toJson()).toList(),
        'lastWakeAt': lastWakeAt?.toIso8601String(),
      };

  static AppSnapshot fromJson(Map<String, dynamic> json) => AppSnapshot(
        loggedIn: json['loggedIn'] as bool? ?? false,
        currentMemberId: json['currentMemberId'] as String? ?? 'm1',
        settings: AppSettings.fromJson(
            (json['settings'] as Map?)?.cast<String, dynamic>() ?? const {}),
        family: FamilyInfo.fromJson(
            (json['family'] as Map?)?.cast<String, dynamic>() ?? const {}),
        baby: BabyProfile.fromJson(
            (json['baby'] as Map?)?.cast<String, dynamic>() ?? const {}),
        members: ((json['members'] as List?) ?? const [])
            .whereType<Map>()
            .map((m) => FamilyMember.fromJson(m.cast<String, dynamic>()))
            .toList(),
        records: ((json['records'] as List?) ?? const [])
            .whereType<Map>()
            .map((r) => CareRecord.fromJson(r.cast<String, dynamic>()))
            .where((r) => !r.isDeleted)
            .toList(),
        growthMeasurements: ((json['growthMeasurements'] as List?) ?? const [])
            .whereType<Map>()
            .map((g) => GrowthMeasurement.fromJson(g.cast<String, dynamic>()))
            .where((g) => !g.isDeleted)
            .toList(),
        vaccines: ((json['vaccines'] as List?) ?? const [])
            .whereType<Map>()
            .map((v) => VaccineRecord.fromJson(v.cast<String, dynamic>()))
            .toList(),
        lastWakeAt: _dateOrNull(json['lastWakeAt']),
      );
}

T? _enumByName<T extends Enum>(List<T> values, Object? name) {
  if (name is! String) return null;
  for (final value in values) {
    if (value.name == name) return value;
  }
  return null;
}

DateTime? _dateOrNull(Object? value) {
  if (value is! String || value.isEmpty) return null;
  return DateTime.tryParse(value);
}

String encodeSnapshot(AppSnapshot snapshot) => jsonEncode(snapshot.toJson());

class PublicRegistrationPolicy {
  const PublicRegistrationPolicy({
    required this.openRegistration,
    required this.closedTip,
    required this.keepIssuedInvites,
    required this.keepJoinEntry,
    required this.emailVerifyEnabled,
    required this.smsVerifyEnabled,
  });

  final bool openRegistration;
  final String closedTip;
  final bool keepIssuedInvites;
  final bool keepJoinEntry;
  final bool emailVerifyEnabled;
  final bool smsVerifyEnabled;

  factory PublicRegistrationPolicy.fromJson(Map<String, dynamic> json) =>
      PublicRegistrationPolicy(
        openRegistration: json['open_registration'] as bool? ?? true,
        closedTip: json['closed_tip'] as String? ?? '当前仅限邀请注册，请联系客服获取链接',
        keepIssuedInvites: json['keep_issued_invites'] as bool? ?? true,
        keepJoinEntry: json['keep_join_entry'] as bool? ?? true,
        emailVerifyEnabled: json['email_verify_enabled'] as bool? ?? false,
        smsVerifyEnabled: json['sms_verify_enabled'] as bool? ?? false,
      );
}

class PublicInvitePreview {
  const PublicInvitePreview({
    required this.familyName,
    required this.inviterLabel,
    required this.memberUsername,
    this.memberRole,
    required this.babyNickname,
    required this.babyAgeLabel,
    required this.expiresAt,
  });

  final String familyName;
  final String inviterLabel;
  final String memberUsername;
  final String? memberRole;
  final String babyNickname;
  final String babyAgeLabel;
  final DateTime? expiresAt;

  factory PublicInvitePreview.fromJson(Map<String, dynamic> json) =>
      PublicInvitePreview(
        familyName: json['family_name'] as String? ?? '',
        inviterLabel: json['inviter_label'] as String? ?? '',
        memberUsername: json['member_username'] as String? ?? '',
        memberRole: json['member_role'] as String?,
        babyNickname: json['baby_nickname'] as String? ?? '',
        babyAgeLabel: json['baby_age_label'] as String? ?? '',
        expiresAt: _dateOrNull(json['expires_at']),
      );
}

class FamilyCodeCheckResult {
  const FamilyCodeCheckResult({
    required this.available,
    required this.normalizedCode,
    this.reason,
    this.message = '',
    this.suggestions = const [],
  });

  final bool available;
  final String normalizedCode;
  final String? reason;
  final String message;
  final List<String> suggestions;

  factory FamilyCodeCheckResult.fromJson(Map<String, dynamic> json) =>
      FamilyCodeCheckResult(
        available: json['available'] as bool? ?? false,
        normalizedCode: json['normalized_code'] as String? ?? '',
        reason: json['reason'] as String?,
        message: json['message'] as String? ?? '',
        suggestions: ((json['suggestions'] as List?) ?? const [])
            .whereType<String>()
            .toList(),
      );
}
