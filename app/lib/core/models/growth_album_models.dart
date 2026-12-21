import 'dart:typed_data';

/// A photo or video stored in the baby album. `url` is a short-lived signed URL.
class AlbumItem {
  const AlbumItem({
    required this.id,
    required this.babyId,
    required this.uploaderId,
    required this.uploaderName,
    required this.storageObjectId,
    required this.mediaType,
    required this.contentType,
    required this.sizeBytes,
    required this.url,
    this.thumbUrl,
    this.thumbStatus = 'none',
    required this.takenAt,
    required this.ageLabel,
    this.takenOffsetMinutes,
    this.takenMonth = '',
    this.latitude,
    this.longitude,
    this.city,
    this.district,
    this.locationSource = 'none',
    this.metadataSource = 'none',
    this.contentHash,
    this.width,
    this.height,
    this.durationSec,
    this.title,
    this.description,
    this.message,
    this.caption,
    this.tags = const [],
    this.isFavorite = false,
    this.milestoneLinked = false,
    this.version = 1,
    this.isDeleted = false,
    this.updatedAt,
    this.localBytes,
  });

  final String id;
  final String babyId;
  final String uploaderId;
  final String uploaderName;
  final String storageObjectId;
  final String mediaType;
  final String contentType;
  final int sizeBytes;
  final String url;
  final String? thumbUrl;
  final String thumbStatus;
  final DateTime takenAt;

  /// Best URL for grid/preview thumbnails: server thumbnail when ready,
  /// otherwise falls back to the original URL.
  String get previewUrl =>
      (thumbUrl != null && thumbUrl!.isNotEmpty) ? thumbUrl! : url;

  bool get hasThumb => thumbUrl != null && thumbUrl!.isNotEmpty;
  final String ageLabel;
  final int? takenOffsetMinutes;

  /// Server-computed `YYYY-MM` in the shooting location's time zone. Used for
  /// month grouping so a photo taken abroad is filed under the local month.
  final String takenMonth;
  final double? latitude;
  final double? longitude;
  final String? city;
  final String? district;
  final String locationSource;
  final String metadataSource;
  final String? contentHash;
  final int? width;
  final int? height;
  final int? durationSec;
  final String? title;
  final String? description;
  final String? message;

  /// Deprecated server compatibility field; new copy uses [title]/[description]/[message].
  final String? caption;
  final List<String> tags;
  final bool isFavorite;
  final bool milestoneLinked;
  final int version;
  final bool isDeleted;
  final DateTime? updatedAt;

  /// Only populated for locally pending uploads.
  final Uint8List? localBytes;

  bool get isVideo => mediaType == 'video';

  String get locationLabel {
    final parts = <String>[
      if (city?.trim().isNotEmpty ?? false) city!.trim(),
      if (district?.trim().isNotEmpty ?? false) district!.trim(),
    ];
    return parts.join(' · ');
  }

  String get displayTitle {
    final t = title?.trim() ?? '';
    if (t.isNotEmpty) return t;
    final c = caption?.trim() ?? '';
    if (c.isNotEmpty) return c;
    final d = description?.trim() ?? '';
    if (d.isNotEmpty) return d;
    return isVideo ? '宝宝视频' : '宝宝照片';
  }

  Map<String, dynamic> toJson() => {
        'id': id,
        'babyId': babyId,
        'uploaderId': uploaderId,
        'uploaderName': uploaderName,
        'storageObjectId': storageObjectId,
        'mediaType': mediaType,
        'contentType': contentType,
        'sizeBytes': sizeBytes,
        'url': url,
        'thumbUrl': thumbUrl,
        'thumbStatus': thumbStatus,
        'takenAt': takenAt.toIso8601String(),
        'ageLabel': ageLabel,
        'takenOffsetMinutes': takenOffsetMinutes,
        'takenMonth': takenMonth,
        'latitude': latitude,
        'longitude': longitude,
        'city': city,
        'district': district,
        'locationSource': locationSource,
        'metadataSource': metadataSource,
        'contentHash': contentHash,
        'width': width,
        'height': height,
        'durationSec': durationSec,
        'title': title,
        'description': description,
        'message': message,
        'caption': caption,
        'tags': tags,
        'isFavorite': isFavorite,
        'milestoneLinked': milestoneLinked,
        'version': version,
        'isDeleted': isDeleted,
        'updatedAt': updatedAt?.toIso8601String(),
      };

  factory AlbumItem.fromJson(Map<String, dynamic> json) => AlbumItem(
        id: json['id'] as String? ?? '',
        babyId: json['babyId'] as String? ?? '',
        uploaderId: json['uploaderId'] as String? ?? '',
        uploaderName: json['uploaderName'] as String? ?? '',
        storageObjectId: json['storageObjectId'] as String? ?? '',
        mediaType: json['mediaType'] as String? ?? 'image',
        contentType: json['contentType'] as String? ?? '',
        sizeBytes: (json['sizeBytes'] as num?)?.toInt() ?? 0,
        url: json['url'] as String? ?? '',
        thumbUrl: json['thumbUrl'] as String?,
        thumbStatus: json['thumbStatus'] as String? ?? 'none',
        takenAt: DateTime.tryParse(json['takenAt'] as String? ?? '') ??
            DateTime.fromMillisecondsSinceEpoch(0),
        ageLabel: json['ageLabel'] as String? ?? '',
        takenOffsetMinutes: (json['takenOffsetMinutes'] as num?)?.toInt(),
        takenMonth: json['takenMonth'] as String? ?? '',
        latitude: (json['latitude'] as num?)?.toDouble(),
        longitude: (json['longitude'] as num?)?.toDouble(),
        city: json['city'] as String?,
        district: json['district'] as String?,
        locationSource: json['locationSource'] as String? ?? 'none',
        metadataSource: json['metadataSource'] as String? ?? 'none',
        contentHash: json['contentHash'] as String?,
        width: (json['width'] as num?)?.toInt(),
        height: (json['height'] as num?)?.toInt(),
        durationSec: (json['durationSec'] as num?)?.toInt(),
        title: json['title'] as String?,
        description: json['description'] as String?,
        message: json['message'] as String?,
        caption: json['caption'] as String?,
        tags:
            ((json['tags'] as List?) ?? const []).whereType<String>().toList(),
        isFavorite: json['isFavorite'] as bool? ?? false,
        milestoneLinked: json['milestoneLinked'] as bool? ?? false,
        version: (json['version'] as num?)?.toInt() ?? 1,
        isDeleted: json['isDeleted'] as bool? ?? false,
        updatedAt: DateTime.tryParse(json['updatedAt'] as String? ?? ''),
      );

  AlbumItem copyWith({
    String? title,
    String? description,
    String? message,
    bool clearCopy = false,
    List<String>? tags,
    bool? isFavorite,
    bool? milestoneLinked,
    int? version,
    String? url,
    String? thumbUrl,
    String? thumbStatus,
    bool clearThumbUrl = false,
  }) {
    return AlbumItem(
      id: id,
      babyId: babyId,
      uploaderId: uploaderId,
      uploaderName: uploaderName,
      storageObjectId: storageObjectId,
      mediaType: mediaType,
      contentType: contentType,
      sizeBytes: sizeBytes,
      url: url ?? this.url,
      thumbUrl: clearThumbUrl ? null : (thumbUrl ?? this.thumbUrl),
      thumbStatus: thumbStatus ?? this.thumbStatus,
      takenAt: takenAt,
      ageLabel: ageLabel,
      takenOffsetMinutes: takenOffsetMinutes,
      takenMonth: takenMonth,
      latitude: latitude,
      longitude: longitude,
      city: city,
      district: district,
      locationSource: locationSource,
      metadataSource: metadataSource,
      contentHash: contentHash,
      width: width,
      height: height,
      durationSec: durationSec,
      title: clearCopy ? null : (title ?? this.title),
      description: clearCopy ? null : (description ?? this.description),
      message: clearCopy ? null : (message ?? this.message),
      caption: caption,
      tags: tags ?? this.tags,
      isFavorite: isFavorite ?? this.isFavorite,
      milestoneLinked: milestoneLinked ?? this.milestoneLinked,
      version: version ?? this.version,
      isDeleted: isDeleted,
      updatedAt: updatedAt,
      localBytes: localBytes,
    );
  }
}

enum DiaryEntryType { milestone, wish }

class DiaryEntry {
  const DiaryEntry({
    required this.id,
    required this.babyId,
    required this.creatorId,
    required this.creatorName,
    required this.entryType,
    required this.entryDate,
    required this.title,
    this.catalogCode,
    this.content,
    this.photos = const [],
    this.albumRefs = const [],
    this.version = 1,
    this.isDeleted = false,
    this.updatedAt,
  });

  final String id;
  final String babyId;
  final String creatorId;
  final String creatorName;
  final DiaryEntryType entryType;
  final String? catalogCode;
  final DateTime entryDate;
  final String title;
  final String? content;
  final List<DiaryPhoto> photos;
  final List<String> albumRefs;
  final int version;
  final bool isDeleted;
  final DateTime? updatedAt;

  bool get isMilestone => entryType == DiaryEntryType.milestone;

  DiaryEntry copyWith({
    List<DiaryPhoto>? photos,
    List<String>? albumRefs,
    String? title,
    String? content,
    DateTime? entryDate,
    String? catalogCode,
    int? version,
  }) =>
      DiaryEntry(
        id: id,
        babyId: babyId,
        creatorId: creatorId,
        creatorName: creatorName,
        entryType: entryType,
        catalogCode: catalogCode ?? this.catalogCode,
        entryDate: entryDate ?? this.entryDate,
        title: title ?? this.title,
        content: content ?? this.content,
        photos: photos ?? this.photos,
        albumRefs: albumRefs ?? this.albumRefs,
        version: version ?? this.version,
        isDeleted: isDeleted,
        updatedAt: updatedAt,
      );

  Map<String, dynamic> toJson() => {
        'id': id,
        'babyId': babyId,
        'creatorId': creatorId,
        'creatorName': creatorName,
        'entryType': entryType.name,
        'catalogCode': catalogCode,
        'entryDate': entryDate.toIso8601String(),
        'title': title,
        'content': content,
        'photos': photos.map((p) => p.toJson()).toList(),
        'albumRefs': albumRefs,
        'version': version,
        'isDeleted': isDeleted,
        'updatedAt': updatedAt?.toIso8601String(),
      };

  factory DiaryEntry.fromJson(Map<String, dynamic> json) => DiaryEntry(
        id: json['id'] as String? ?? '',
        babyId: json['babyId'] as String? ?? '',
        creatorId: json['creatorId'] as String? ?? '',
        creatorName: json['creatorName'] as String? ?? '',
        entryType: DiaryEntryType.values.firstWhere(
          (e) => e.name == (json['entryType'] as String?),
          orElse: () => DiaryEntryType.milestone,
        ),
        catalogCode: json['catalogCode'] as String?,
        entryDate: DateTime.tryParse(json['entryDate'] as String? ?? '') ??
            DateTime.fromMillisecondsSinceEpoch(0),
        title: json['title'] as String? ?? '',
        content: json['content'] as String?,
        photos: ((json['photos'] as List?) ?? const [])
            .whereType<Map>()
            .map((m) => DiaryPhoto.fromJson(m.cast<String, dynamic>()))
            .toList(),
        albumRefs: ((json['albumRefs'] as List?) ?? const [])
            .whereType<String>()
            .toList(),
        version: (json['version'] as num?)?.toInt() ?? 1,
        isDeleted: json['isDeleted'] as bool? ?? false,
        updatedAt: DateTime.tryParse(json['updatedAt'] as String? ?? ''),
      );
}

class DiaryPhoto {
  const DiaryPhoto({
    required this.storageObjectId,
    required this.contentType,
    required this.url,
    this.thumbUrl,
    this.thumbStatus = 'none',
    this.sizeBytes,
    this.mediaType = 'image',
  });

  final String storageObjectId;
  final String contentType;
  final String url;
  final String? thumbUrl;
  final String thumbStatus;
  final int? sizeBytes;
  final String mediaType;

  bool get isVideo => mediaType == 'video';

  /// Best URL for list/grid display: server thumbnail, else original.
  String get previewUrl =>
      (thumbUrl != null && thumbUrl!.isNotEmpty) ? thumbUrl! : url;

  bool get hasThumb => thumbUrl != null && thumbUrl!.isNotEmpty;

  Map<String, dynamic> toJson() => {
        'storageObjectId': storageObjectId,
        'contentType': contentType,
        'url': url,
        'thumbUrl': thumbUrl,
        'thumbStatus': thumbStatus,
        'sizeBytes': sizeBytes,
        'mediaType': mediaType,
      };

  factory DiaryPhoto.fromJson(Map<String, dynamic> json) => DiaryPhoto(
        storageObjectId: json['storageObjectId'] as String? ?? '',
        contentType: json['contentType'] as String? ?? '',
        url: json['url'] as String? ?? '',
        thumbUrl: json['thumbUrl'] as String?,
        thumbStatus: json['thumbStatus'] as String? ?? 'none',
        sizeBytes: (json['sizeBytes'] as num?)?.toInt(),
        mediaType: json['mediaType'] as String? ?? 'image',
      );

  DiaryPhoto copyWith({
    String? url,
    String? thumbUrl,
    String? thumbStatus,
    bool clearThumbUrl = false,
  }) {
    return DiaryPhoto(
      storageObjectId: storageObjectId,
      contentType: contentType,
      url: url ?? this.url,
      thumbUrl: clearThumbUrl ? null : (thumbUrl ?? this.thumbUrl),
      thumbStatus: thumbStatus ?? this.thumbStatus,
      sizeBytes: sizeBytes,
      mediaType: mediaType,
    );
  }
}

/// A built-in milestone catalog entry with derived achievement state.
class MilestoneItem {
  const MilestoneItem({
    required this.id,
    required this.code,
    required this.title,
    required this.stageLabel,
    required this.minMonth,
    required this.maxMonth,
    required this.sortOrder,
    required this.isEnabled,
    required this.achieved,
    this.description,
    this.achievedEntryId,
    this.achievedDate,
  });

  final String id;
  final String code;
  final String title;
  final String stageLabel;
  final int minMonth;
  final int maxMonth;
  final String? description;
  final int sortOrder;
  final bool isEnabled;
  final bool achieved;
  final String? achievedEntryId;
  final DateTime? achievedDate;

  MilestoneItem copyWith({
    bool? achieved,
    String? achievedEntryId,
    bool clearAchievedEntryId = false,
    DateTime? achievedDate,
    bool clearAchievedDate = false,
  }) {
    return MilestoneItem(
      id: id,
      code: code,
      title: title,
      stageLabel: stageLabel,
      minMonth: minMonth,
      maxMonth: maxMonth,
      description: description,
      sortOrder: sortOrder,
      isEnabled: isEnabled,
      achieved: achieved ?? this.achieved,
      achievedEntryId: clearAchievedEntryId
          ? null
          : (achievedEntryId ?? this.achievedEntryId),
      achievedDate:
          clearAchievedDate ? null : (achievedDate ?? this.achievedDate),
    );
  }

  Map<String, dynamic> toJson() => {
        'id': id,
        'code': code,
        'title': title,
        'stageLabel': stageLabel,
        'minMonth': minMonth,
        'maxMonth': maxMonth,
        'description': description,
        'sortOrder': sortOrder,
        'isEnabled': isEnabled,
        'achieved': achieved,
        'achievedEntryId': achievedEntryId,
        'achievedDate': achievedDate?.toIso8601String(),
      };

  factory MilestoneItem.fromJson(Map<String, dynamic> json) => MilestoneItem(
        id: json['id'] as String? ?? '',
        code: json['code'] as String? ?? '',
        title: json['title'] as String? ?? '',
        stageLabel: json['stageLabel'] as String? ?? '',
        minMonth: (json['minMonth'] as num?)?.toInt() ?? 0,
        maxMonth: (json['maxMonth'] as num?)?.toInt() ?? 0,
        description: json['description'] as String?,
        sortOrder: (json['sortOrder'] as num?)?.toInt() ?? 0,
        isEnabled: json['isEnabled'] as bool? ?? true,
        achieved: json['achieved'] as bool? ?? false,
        achievedEntryId: json['achievedEntryId'] as String?,
        achievedDate: DateTime.tryParse(json['achievedDate'] as String? ?? ''),
      );
}

class DiaryList {
  const DiaryList({
    this.milestones = const [],
    this.entries = const [],
    this.nextCursor,
  });

  final List<MilestoneItem> milestones;
  final List<DiaryEntry> entries;
  final String? nextCursor;
}

enum HealthDocType { vaccineBook, labReport, visitRecord, other }

extension HealthDocTypeApi on HealthDocType {
  String get apiValue => switch (this) {
        HealthDocType.vaccineBook => 'vaccine_book',
        HealthDocType.labReport => 'lab_report',
        HealthDocType.visitRecord => 'visit_record',
        HealthDocType.other => 'other',
      };

  String get label => switch (this) {
        HealthDocType.vaccineBook => '疫苗本',
        HealthDocType.labReport => '化验单',
        HealthDocType.visitRecord => '就诊记录',
        HealthDocType.other => '其他',
      };
}

class HealthDocFile {
  const HealthDocFile({
    required this.storageObjectId,
    required this.contentType,
    required this.sizeBytes,
    required this.url,
    this.thumbUrl,
    this.thumbStatus = 'none',
    required this.mediaKind,
    required this.sortOrder,
  });

  final String storageObjectId;
  final String contentType;
  final int sizeBytes;
  final String url;
  final String? thumbUrl;
  final String thumbStatus;
  final String mediaKind;
  final int sortOrder;

  bool get isPdf => mediaKind == 'pdf';

  /// Best URL for list/grid display: server thumbnail, else original.
  /// PDF files never carry a thumbnail, so they keep their document URL.
  String get previewUrl =>
      (thumbUrl != null && thumbUrl!.isNotEmpty) ? thumbUrl! : url;

  bool get hasThumb => thumbUrl != null && thumbUrl!.isNotEmpty;
}

class HealthDocument {
  const HealthDocument({
    required this.id,
    required this.babyId,
    required this.creatorId,
    required this.creatorName,
    required this.docType,
    required this.title,
    required this.documentDate,
    this.organization,
    this.note,
    this.files = const [],
    this.version = 1,
    this.isDeleted = false,
    this.updatedAt,
  });

  final String id;
  final String babyId;
  final String creatorId;
  final String creatorName;
  final HealthDocType docType;
  final String title;
  final String? organization;
  final DateTime documentDate;
  final String? note;
  final List<HealthDocFile> files;
  final int version;
  final bool isDeleted;
  final DateTime? updatedAt;

  bool get hasPdf => files.any((f) => f.isPdf);
}

class HealthDocSyncResult {
  const HealthDocSyncResult({
    this.nextSince = '',
    this.nextSinceId = '',
    this.hasMore = false,
    this.upserted = const [],
    this.deletedIds = const [],
  });

  final String nextSince;
  final String nextSinceId;
  final bool hasMore;
  final List<HealthDocument> upserted;
  final List<String> deletedIds;
}
