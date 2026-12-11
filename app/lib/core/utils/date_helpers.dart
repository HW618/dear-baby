import 'package:dear_baby/core/models/models.dart';

/// Date-only helpers shared by the dashboard, status pages and tests.
DateTime dateOnly(DateTime value) => DateTime(value.year, value.month, value.day);

bool isSameDate(DateTime a, DateTime b) =>
    a.year == b.year && a.month == b.month && a.day == b.day;

bool isToday(DateTime value) => isSameDate(value, DateTime.now());

int calendarDaysBetween(DateTime from, DateTime to) =>
    dateOnly(to).difference(dateOnly(from)).inDays;

int daysUntil(DateTime target) => calendarDaysBetween(DateTime.now(), target);

const List<String> weekdayLabels = ['周一', '周二', '周三', '周四', '周五', '周六', '周日'];

String twoDigits(int value) => value.toString().padLeft(2, '0');

String formatClock(DateTime value) =>
    '${twoDigits(value.hour)}:${twoDigits(value.minute)}';

String formatTime(DateTime value) => formatClock(value);

String formatMonthDay(DateTime value) => '${value.month}月${value.day}日';

/// Stable YYYY-MM-DD key used for local persistence and banner silencing.
String dateKey(DateTime value) =>
    '${value.year}-${twoDigits(value.month)}-${twoDigits(value.day)}';

/// Returns a server-accepted timezone string matching the device's local UTC
/// offset on [reference] (defaulting to now).
///
/// Uses valid IANA names (`UTC` / `Asia/Shanghai` / `Etc/GMT±H`) for whole-hour
/// offsets and `±HH:MM` for fractional-hour offsets so server day boundaries
/// match the client's calendar day across timezones.
String deviceTimeZoneParam([DateTime? reference]) {
  final offset = (reference ?? DateTime.now()).timeZoneOffset;
  final totalMinutes = offset.inMinutes;
  if (totalMinutes == 0) return 'UTC';
  if (totalMinutes % 60 == 0) {
    final hours = totalMinutes ~/ 60;
    if (hours == 8) return 'Asia/Shanghai';
    if (hours >= -12 && hours <= 14) {
      // POSIX Etc/GMT signs are inverted: UTC+9 is Etc/GMT-9, UTC-5 is Etc/GMT+5.
      return hours > 0 ? 'Etc/GMT-$hours' : 'Etc/GMT+${-hours}';
    }
  }
  final sign = totalMinutes >= 0 ? '+' : '-';
  final absMinutes = totalMinutes.abs();
  final hh = twoDigits(absMinutes ~/ 60);
  final mm = twoDigits(absMinutes % 60);
  return '$sign$hh:$mm';
}

String formatFullDate(DateTime value) =>
    '${value.year}年${value.month}月${value.day}日';

String formatDateLabel(DateTime date) {
  if (isToday(date)) return '今天';
  final now = DateTime.now();
  if (isSameDate(date, dateOnly(now).subtract(const Duration(days: 1)))) {
    return '昨天';
  }
  return '${date.month}月${date.day}日';
}

String formatTimer(Duration duration) {
  final seconds = duration.inSeconds.clamp(0, 359999);
  final h = seconds ~/ 3600;
  final m = (seconds % 3600) ~/ 60;
  final s = seconds % 60;
  return '${twoDigits(h)}:${twoDigits(m)}:${twoDigits(s)}';
}

/// `1h 20m` for live cards. `2h15m` in the prototype's arrowless form.
String formatDurationHm(int minutes, {bool compact = true}) {
  final safe = minutes < 0 ? 0 : minutes;
  final h = safe ~/ 60;
  final m = safe % 60;
  if (compact) {
    if (h == 0) return '${m}m';
    return '${h}h${m.toString().padLeft(2, '0')}m';
  }
  if (h == 0) return '$m分钟';
  return '$h小时$m分钟';
}

/// `11.5h` for the today summary cards.
String formatHours(int minutes) {
  final hours = minutes / 60;
  if (hours == 0) return '0h';
  final text = hours.toStringAsFixed(1);
  return '${text.endsWith('.0') ? text.substring(0, text.length - 2) : text}h';
}

String formatAge(DateTime birthday, [DateTime? now]) {
  final today = dateOnly(now ?? DateTime.now());
  final birth = dateOnly(birthday);
  if (today.isBefore(birth)) return '还未出生';

  var months = (today.year - birth.year) * 12 + today.month - birth.month;
  var anchor = DateTime(birth.year, birth.month + months, birth.day);
  if (anchor.isAfter(today)) {
    months -= 1;
    anchor = DateTime(birth.year, birth.month + months, birth.day);
  }
  final days = today.difference(anchor).inDays;

  if (months < 1) return '${today.difference(birth).inDays}天';
  final years = months ~/ 12;
  final restMonths = months % 12;
  if (years >= 1) {
    final buffer = StringBuffer('$years岁');
    if (restMonths > 0) buffer.write('$restMonths个月');
    if (days > 0 && restMonths == 0) buffer.write('$days天');
    return buffer.toString();
  }
  return days > 0 ? '$months个月$days天' : '$months个月';
}

int ageInCompletedMonths(DateTime birthday, [DateTime? now]) {
  final today = dateOnly(now ?? DateTime.now());
  final birth = dateOnly(birthday);
  var months = (today.year - birth.year) * 12 + today.month - birth.month;
  if (DateTime(birth.year, birth.month + months, birth.day).isAfter(today)) {
    months -= 1;
  }
  return months < 0 ? 0 : months;
}

/// A sleep segment belongs entirely to the calendar day of [CareRecord.endAt].
int totalSleepMinutesOn(List<CareRecord> records, DateTime date) {
  return records
      .where((record) =>
          record.type == CareType.sleep &&
          record.endAt != null &&
          isSameDate(record.endAt!, date))
      .fold(0, (sum, record) => sum + record.sleepMinutes);
}

CareRecord? latestFeedOn(List<CareRecord> records, DateTime date) {
  final matches = records
      .where((record) =>
          record.type == CareType.feeding && isSameDate(record.at, date))
      .toList()
    ..sort((a, b) => b.at.compareTo(a.at));
  return matches.isEmpty ? null : matches.first;
}

CareRecord? latestCompletedSleepEndingOn(
    List<CareRecord> records, DateTime date) {
  final matches = records
      .where((record) =>
          record.type == CareType.sleep &&
          record.endAt != null &&
          isSameDate(record.endAt!, date))
      .toList()
    ..sort((a, b) => b.endAt!.compareTo(a.endAt!));
  return matches.isEmpty ? null : matches.first;
}

CareRecord? activeSleep(List<CareRecord> records) {
  for (final record in records) {
    if (record.isSleepInProgress) return record;
  }
  return null;
}

/// Records shown on the home timeline for [date].
/// Completed sleep segments are anchored by [CareRecord.endAt] (100% attributed
/// to the waking calendar day), matching the server `/care-records` query.
/// In-progress sleep records are shown on the live sleep status card only.
List<CareRecord> recordsOnDate(List<CareRecord> records, DateTime date) {
  DateTime anchorOf(CareRecord record) =>
      record.type == CareType.sleep ? (record.endAt ?? record.at) : record.at;

  final matches = records.where((record) {
    if (record.isDeleted) return false;
    if (record.type == CareType.sleep) {
      return record.endAt != null && isSameDate(record.endAt!, date);
    }
    return isSameDate(record.at, date);
  }).toList()
    ..sort((a, b) => anchorOf(b).compareTo(anchorOf(a)));
  return matches;
}

String feedingMethodLabel(FeedingMethod? method) {
  switch (method) {
    case FeedingMethod.formula:
      return '奶粉';
    case FeedingMethod.breast:
      return '亲喂';
    case FeedingMethod.bottle:
      return '母乳(瓶)';
    case FeedingMethod.solids:
      return '辅食/水';
    case null:
      return '喂养';
  }
}

String diaperKindLabel(DiaperKind? kind) {
  switch (kind) {
    case DiaperKind.dry:
      return '干爽';
    case DiaperKind.pee:
      return '嘘嘘';
    case DiaperKind.poop:
      return '便便';
    case DiaperKind.both:
      return '嘘嘘+便便';
    case null:
      return '尿布';
  }
}

String careTypeLabel(CareType type) {
  switch (type) {
    case CareType.feeding:
      return '喂养';
    case CareType.diaper:
      return '尿布';
    case CareType.sleep:
      return '睡眠';
    case CareType.temperature:
      return '体温';
    case CareType.medicine:
      return '吃药';
    case CareType.spitUp:
      return '吐奶';
    case CareType.mood:
      return '情绪';
    case CareType.skin:
      return '皮肤';
    case CareType.illness:
      return '生病';
    case CareType.note:
      return '随手记';
  }
}

String vaccineStatusLabel(VaccineStatus status) {
  switch (status) {
    case VaccineStatus.overdue:
      return '已逾期';
    case VaccineStatus.due:
      return '待接种';
    case VaccineStatus.booked:
      return '已预约';
    case VaccineStatus.done:
      return '已完成';
    case VaccineStatus.skipped:
      return '已跳过';
  }
}
