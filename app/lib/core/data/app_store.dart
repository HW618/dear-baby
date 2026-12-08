import 'dart:async';
import 'dart:convert';
import 'dart:math';

import 'package:flutter/material.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:uuid/uuid.dart';

import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/data/demo_data.dart';

const _storageKey = 'dear_baby_state_v1';
const _uuid = Uuid();

/// In-memory application state with local-first persistence. The Go service is
/// still contract-only, so this store owns the demo family and all records;
/// swapping in a repository backed by `/api/v1` later keeps the widget layer
/// untouched.
class AppStore extends ChangeNotifier {
  SharedPreferences? _prefs;
  Timer? _ticker;
  bool _loading = true;

  bool loggedIn = false;
  String currentMemberId = 'm1';
  late AppSettings settings;
  late FamilyInfo family;
  late BabyProfile baby;
  late List<FamilyMember> members;
  late List<CareRecord> records;
  late List<VaccineRecord> vaccines;
  DateTime? lastWakeAt;
  DateTime selectedDate = dateOnly(DateTime.now());

  bool get loading => _loading;

  Future<void> load() async {
    _prefs = await SharedPreferences.getInstance();
    final raw = _prefs?.getString(_storageKey);
    if (raw != null) {
      try {
        _apply(AppSnapshot.fromJson(
            (jsonDecode(raw) as Map).cast<String, dynamic>()));
      } catch (_) {
        _apply(buildDemoSnapshot());
        await _persist();
      }
    } else {
      _apply(buildDemoSnapshot());
      await _persist();
    }
    _loading = false;
    _ticker ??= Timer.periodic(const Duration(seconds: 1), (_) {
      if (activeSleepRecord != null || settings.themePreference == ThemePreference.scheduled) {
        notifyListeners();
      }
    });
    notifyListeners();
  }

  void _apply(AppSnapshot snapshot) {
    loggedIn = snapshot.loggedIn;
    currentMemberId = snapshot.currentMemberId;
    settings = snapshot.settings;
    family = snapshot.family;
    baby = snapshot.baby;
    members = snapshot.members.isEmpty
        ? [
            FamilyMember(
              id: 'm1',
              name: '妈妈',
              role: '管理员',
              status: 'online',
              lastActive: '在线',
              isSelf: true,
            )
          ]
        : snapshot.members;
    records = snapshot.records;
    vaccines = snapshot.vaccines;
    lastWakeAt = snapshot.lastWakeAt;
    selectedDate = dateOnly(DateTime.now());
    if (!members.any((member) => member.id == currentMemberId)) {
      currentMemberId = members.first.id;
    }
  }

  AppSnapshot get snapshot => AppSnapshot(
        loggedIn: loggedIn,
        currentMemberId: currentMemberId,
        settings: settings,
        family: family,
        baby: baby,
        members: members,
        records: records,
        vaccines: vaccines,
        lastWakeAt: lastWakeAt,
      );

  Future<void> _persist() async {
    await _prefs?.setString(_storageKey, encodeSnapshot(snapshot));
  }

  Future<void> save() async {
    await _persist();
    notifyListeners();
  }

  // ---------------------------------------------------------------- identity

  FamilyMember get currentMember => members.firstWhere(
        (member) => member.id == currentMemberId,
        orElse: () => members.first,
      );

  String get currentMemberName => currentMember.name;

  String get currentRole => currentMember.role;

  bool get isAdmin => currentMember.role == '管理员';

  bool get canRecord => currentMember.role != '只读';

  bool canModifyRecord(CareRecord record) =>
      canRecord && (isAdmin || record.recorder == currentMemberName);

  /// Preferred side (1 = left, 2 = right) to highlight as "推荐先喂" on the
  /// next breastfeeding session, alternating from the last recorded side.
  int recommendedBreastSide = 1;

  int get babyAgeMonths => ageInCompletedMonths(baby.birthday);

  bool get solidsVisible => babyAgeMonths >= 6;

  int get daysWithFamily => calendarDaysBetween(family.createdAt, DateTime.now()) + 1;

  Future<void> loginAs({
    required String memberName,
    String role = '管理员',
  }) async {
    final existing = members.where((member) => member.name == memberName);
    if (existing.isNotEmpty) {
      currentMemberId = existing.first.id;
    } else {
      members = [
        ...members,
        FamilyMember(
          id: _uuid.v4(),
          name: memberName,
          role: role,
          status: 'online',
          lastActive: '在线',
          isSelf: true,
        ),
      ];
      currentMemberId = members.last.id;
    }
    currentMemberId = members.firstWhere((member) => member.name == memberName).id;
    for (final member in members) {
      final isCurrent = member.id == currentMemberId;
      final update = member.copyWith(
        isSelf: isCurrent,
        status: isCurrent ? 'online' : member.status,
        lastActive: isCurrent ? '在线' : member.lastActive,
      );
      replaceMember(update, notify: false);
    }
    loggedIn = true;
    family = family.copyWith(role: '$memberName · $role');
    await save();
  }

  Future<void> logout() async {
    loggedIn = false;
    await save();
  }

  // ------------------------------------------------------------------- dates

  void selectDate(DateTime date) {
    final first = dateOnly(baby.birthday);
    final last = dateOnly(DateTime.now());
    var next = dateOnly(date);
    if (next.isBefore(first)) next = first;
    if (next.isAfter(last)) next = last;
    selectedDate = next;
    notifyListeners();
  }

  void goToToday() {
    selectedDate = dateOnly(DateTime.now());
    notifyListeners();
  }

  bool get selectedDateIsToday => isSameDate(selectedDate, DateTime.now());

  // ---------------------------------------------------------------- summaries

  List<CareRecord> get activeRecords =>
      records.where((record) => !record.isDeleted).toList();

  List<CareRecord> recordsOn(DateTime date) =>
      recordsOnDate(activeRecords, date);

  CareRecord? get activeSleepRecord => activeSleep(activeRecords);

  bool get isSleeping => activeSleepRecord != null;

  DateTime? get sleepStartedAt => activeSleepRecord?.at;

  CareRecord? lastFeedOn(DateTime date) => latestFeedOn(activeRecords, date);

  CareRecord? lastCompletedSleepEndingOn(DateTime date) =>
      latestCompletedSleepEndingOn(activeRecords, date);

  CareRecord? lastCompletedSleepOverall() {
    final completed = activeRecords
        .where((record) => record.type == CareType.sleep && record.endAt != null)
        .toList()
      ..sort((a, b) => b.endAt!.compareTo(a.endAt!));
    return completed.isEmpty ? null : completed.first;
  }

  DateTime? get effectiveLastWakeAt {
    final latest = lastCompletedSleepOverall()?.endAt;
    if (latest != null) return latest;
    return lastWakeAt;
  }

  String? get lastFormulaBrand {
    final formulas = activeRecords
        .where((record) =>
            record.type == CareType.feeding &&
            record.feedingMethod == FeedingMethod.formula &&
            record.formulaBrand != null &&
            record.formulaBrand!.trim().isNotEmpty)
        .toList()
      ..sort((a, b) => b.at.compareTo(a.at));
    return formulas.isEmpty ? null : formulas.first.formulaBrand!.trim();
  }

  int milkMlOn(DateTime date) => activeRecords
      .where((record) =>
          record.type == CareType.feeding &&
          isSameDate(record.at, date) &&
          (record.feedingMethod == FeedingMethod.formula ||
              record.feedingMethod == FeedingMethod.bottle) &&
          record.amountMl != null)
      .fold<double>(0, (sum, record) => sum + record.amountMl!)
      .round();

  int feedingCountOn(DateTime date) => activeRecords
      .where((record) =>
          record.type == CareType.feeding && isSameDate(record.at, date))
      .length;

  int bottleFeedingCountOn(DateTime date) => activeRecords
      .where((record) =>
          record.type == CareType.feeding &&
          isSameDate(record.at, date) &&
          (record.feedingMethod == FeedingMethod.formula ||
              record.feedingMethod == FeedingMethod.bottle))
      .length;

  int peeCountOn(DateTime date) => activeRecords
      .where((record) =>
          record.type == CareType.diaper &&
          isSameDate(record.at, date) &&
          (record.diaperKind == DiaperKind.pee ||
              record.diaperKind == DiaperKind.both))
      .length;

  int poopCountOn(DateTime date) => activeRecords
      .where((record) =>
          record.type == CareType.diaper &&
          isSameDate(record.at, date) &&
          (record.diaperKind == DiaperKind.poop ||
              record.diaperKind == DiaperKind.both))
      .length;

  int sleepMinutesOn(DateTime date) =>
      totalSleepMinutesOn(activeRecords, date);

  List<CareRecord> feedingRecordsOn(DateTime date) => activeRecords
      .where((record) =>
          record.type == CareType.feeding &&
          isSameDate(record.at, date) &&
          record.feedingMethod != FeedingMethod.breast &&
          record.feedingMethod != FeedingMethod.solids)
      .toList()
    ..sort((a, b) => b.at.compareTo(a.at));

  List<CareRecord> diaperRecordsOn(DateTime date, {required bool pee}) =>
      activeRecords
          .where((record) =>
              record.type == CareType.diaper &&
              isSameDate(record.at, date) &&
              (pee
                  ? record.diaperKind == DiaperKind.pee ||
                      record.diaperKind == DiaperKind.both
                  : record.diaperKind == DiaperKind.poop ||
                      record.diaperKind == DiaperKind.both))
          .toList()
        ..sort((a, b) => b.at.compareTo(a.at));

  List<CareRecord> sleepRecordsOn(DateTime date) => activeRecords
      .where((record) =>
          record.type == CareType.sleep &&
          record.endAt != null &&
          isSameDate(record.endAt!, date))
      .toList()
    ..sort((a, b) => b.endAt!.compareTo(a.endAt!));

  // ------------------------------------------------------------------ writing

  CareRecord? findRecentDuplicate(CareType type, DateTime at) {
    if (type != CareType.feeding && type != CareType.diaper) return null;
    CareRecord? candidate;
    for (final record in activeRecords) {
      if (record.type != type) continue;
      final delta = at.difference(record.at).inSeconds.abs();
      if (delta <= 300) {
        if (candidate == null || record.at.isAfter(candidate.at)) {
          candidate = record;
        }
      }
    }
    return candidate;
  }

  Future<CareRecord> addRecord(CareRecord record, {int? endedBreastSide}) async {
    records = [...records, record];
    if (record.type == CareType.feeding && record.feedingMethod != null) {
      settings = settings.copyWith(lastFeedingMethod: record.feedingMethod);
      if (record.feedingMethod == FeedingMethod.breast) {
        if (endedBreastSide != null) {
          recommendedBreastSide = endedBreastSide == 1 ? 2 : 1;
        } else if ((record.rightSeconds ?? 0) > 0) {
          recommendedBreastSide = 1;
        } else if ((record.leftSeconds ?? 0) > 0) {
          recommendedBreastSide = 2;
        }
      }
    }
    await save();
    return record;
  }

  Future<void> updateRecord(CareRecord record) async {
    records = [
      for (final existing in records)
        if (existing.id == record.id)
          record.copyWith(version: existing.version + 1)
        else
          existing,
    ];
    if (record.type == CareType.sleep) {
      lastWakeAt = lastCompletedSleepOverall()?.endAt ?? lastWakeAt;
    }
    await save();
  }

  Future<void> deleteRecord(String id) async {
    final target = records.where((r) => r.id == id).toList();
    records = records.where((record) => record.id != id).toList();
    if (target.isNotEmpty && target.first.type == CareType.sleep) {
      lastWakeAt = lastCompletedSleepOverall()?.endAt;
    }
    await save();
  }

  Future<void> startSleep({DateTime? at}) async {
    if (isSleeping) return;
    final start = at ?? DateTime.now();
    final night = start.hour >= 18 || start.hour < 6;
    final record = CareRecord(
      id: _uuid.v4(),
      type: CareType.sleep,
      at: start,
      recorder: currentMemberName,
      isBackfill: at != null,
      sleepKind: night ? '夜间睡眠' : '小睡',
    );
    records = [...records, record];
    await save();
  }

  Future<void> stopSleep({required bool keep, DateTime? endAt}) async {
    final active = activeSleepRecord;
    if (active == null) return;
    final end = endAt ?? DateTime.now();
    if (!keep) {
      records = records.where((record) => record.id != active.id).toList();
    } else {
      records = [
        for (final record in records)
          if (record.id == active.id)
            record.copyWith(endAt: end, endedBy: currentMemberName)
          else
            record,
      ];
    }
    lastWakeAt = end;
    await save();
  }

  Future<void> addCompletedSleep(CareRecord record) async {
    records = [...records, record];
    lastWakeAt = record.endAt ?? record.at;
    await save();
  }

  // ------------------------------------------------------------------ members

  void replaceMember(FamilyMember member, {bool notify = true}) {
    members = [
      for (final existing in members)
        if (existing.id == member.id) member else existing,
    ];
    if (notify) notifyListeners();
  }

  Future<FamilyMember> addMember({
    required String name,
    required String role,
    bool customRole = false,
  }) async {
    final password = (100000 + Random().nextInt(900000)).toString();
    final member = FamilyMember(
      id: _uuid.v4(),
      name: name,
      role: role,
      status: 'pending',
      lastActive: '未登录过',
      initialPassword: password,
      customRole: customRole,
    );
    members = [...members, member];
    await save();
    return member;
  }

  Future<void> updateMember(FamilyMember member) async {
    replaceMember(member, notify: false);
    await save();
  }

  Future<void> removeMember(String id) async {
    if (id == currentMemberId) return;
    members = members.where((member) => member.id != id).toList();
    await save();
  }

  Future<String> resetMemberPassword(String id) async {
    final password = (100000 + Random().nextInt(900000)).toString();
    members = [
      for (final member in members)
        if (member.id == id)
          member.copyWith(initialPassword: password, status: 'pending')
        else
          member,
    ];
    await save();
    return password;
  }

  // ------------------------------------------------------------------ vaccines

  Future<VaccineRecord> addVaccine(VaccineRecord vaccine) async {
    vaccines = [...vaccines, vaccine];
    await save();
    return vaccine;
  }

  Future<void> updateVaccine(VaccineRecord vaccine) async {
    vaccines = [
      for (final existing in vaccines)
        if (existing.id == vaccine.id) vaccine else existing,
    ];
    await save();
  }

  VaccineRecord? get bannerVaccine {
    final muted = settings.bannerMutedUntil;
    if (muted != null && muted.isAfter(DateTime.now())) return null;
    if (settings.bannerDismissedOn == dateKey(DateTime.now())) return null;
    final candidates = vaccines
        .where((vaccine) =>
            vaccine.status == VaccineStatus.due ||
            vaccine.status == VaccineStatus.overdue)
        .toList()
      ..sort((a, b) => a.dueDate.compareTo(b.dueDate));
    return candidates.isEmpty ? null : candidates.first;
  }

  CareRecord? get firstTryObservation {
    final cutoff = DateTime.now().subtract(const Duration(hours: 72));
    final candidates = activeRecords
        .where((record) =>
            record.type == CareType.feeding &&
            record.firstTry &&
            record.at.isAfter(cutoff))
        .toList()
      ..sort((a, b) => b.at.compareTo(a.at));
    return candidates.isEmpty ? null : candidates.first;
  }

  bool get bannerVisible =>
      bannerVaccine != null || firstTryObservation != null;

  Future<void> dismissBanner({required bool forOneWeek}) async {
    settings = settings.copyWith(
      bannerDismissedOn: dateKey(DateTime.now()),
      bannerMutedUntil: forOneWeek
          ? DateTime.now().add(const Duration(days: 7))
          : null,
    );
    await save();
  }

  // -------------------------------------------------------------------- baby

  Future<void> updateBaby(BabyProfile profile) async {
    baby = profile;
    await save();
  }

  Future<void> setAvatar(String? path) async {
    baby = baby.copyWith(avatarPath: path, clearAvatar: path == null);
    await save();
  }

  // ---------------------------------------------------------------- settings

  Future<void> setThemePreference(ThemePreference preference) async {
    settings = settings.copyWith(themePreference: preference);
    await save();
  }

  Future<void> toggleNightMode() async {
    final isDark = _isDarkNow;
    await setThemePreference(
        isDark ? ThemePreference.off : ThemePreference.on);
  }

  bool get _isDarkNow {
    switch (settings.themePreference) {
      case ThemePreference.on:
        return true;
      case ThemePreference.off:
        return false;
      case ThemePreference.system:
        final brightness =
            WidgetsBinding.instance.platformDispatcher.platformBrightness;
        return brightness == Brightness.dark;
      case ThemePreference.scheduled:
        final now = DateTime.now().hour;
        final start = settings.nightStartHour;
        final end = settings.nightEndHour;
        if (start <= end) return now >= start && now < end;
        return now >= start || now < end;
    }
  }

  ThemeMode get themeMode {
    switch (settings.themePreference) {
      case ThemePreference.system:
        return ThemeMode.system;
      case ThemePreference.on:
        return ThemeMode.dark;
      case ThemePreference.off:
        return ThemeMode.light;
      case ThemePreference.scheduled:
        return _isDarkNow ? ThemeMode.dark : ThemeMode.light;
    }
  }

  bool get isDarkNow => _isDarkNow;

  Future<void> setElderMode(bool enabled) async {
    settings = settings.copyWith(elderMode: enabled);
    await save();
  }

  Future<void> setVolumeUnit(VolumeUnit unit) async {
    settings = settings.copyWith(volumeUnit: unit);
    await save();
  }

  Future<void> setTemperatureUnit(TemperatureUnit unit) async {
    settings = settings.copyWith(temperatureUnit: unit);
    await save();
  }

  Future<void> setFeedPreference(FeedPreference preference) async {
    settings = settings.copyWith(feedPreference: preference);
    await save();
  }

  Future<void> setQuickActions({
    required List<String> main,
    required List<String> extras,
  }) async {
    settings = settings.copyWith(quickMain: main, quickExtras: extras);
    await save();
  }

  Future<void> markQuickStripHintSeen() async {
    if (settings.quickStripHintSeen) return;
    settings = settings.copyWith(quickStripHintSeen: true);
    await save();
  }

  Future<void> markFoodHintSeen() async {
    if (settings.foodHintSeen) return;
    settings = settings.copyWith(foodHintSeen: true);
    await save();
  }

  Future<void> addCustomTag(String raw) async {
    final tag = raw.trim();
    if (tag.isEmpty || tag.length > 8) {
      throw ArgumentError('标签需为 1–8 个字');
    }
    if (settings.customTags.contains(tag) ||
        defaultCareTags.contains(tag)) {
      throw ArgumentError('该标签已存在');
    }
    if (settings.customTags.length >= 20) {
      throw ArgumentError('自定义标签最多 20 个');
    }
    settings = settings.copyWith(
      customTags: [...settings.customTags, tag],
    );
    await save();
  }

  Future<void> removeCustomTag(String tag) async {
    settings = settings.copyWith(
      customTags: settings.customTags.where((item) => item != tag).toList(),
    );
    await save();
  }

  @override
  void dispose() {
    _ticker?.cancel();
    super.dispose();
  }
}

const List<String> defaultCareTags = [
  '随手记',
  '吐奶',
  '体温',
  '吃药',
  '情绪',
  '皮肤',
  '其他',
];
