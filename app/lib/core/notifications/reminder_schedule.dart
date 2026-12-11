/// 纯函数调度计算，便于单元测试；不含任何平台插件调用。
List<DateTime> vaccineReminderTimes({
  required DateTime now,
  required DateTime scheduledDate,
  DateTime? overdueUntil,
}) {
  final day = DateTime(
    scheduledDate.year,
    scheduledDate.month,
    scheduledDate.day,
  );
  final times = <DateTime>[
    day.subtract(const Duration(days: 3)).add(const Duration(hours: 9)),
    day.add(const Duration(hours: 9)),
  ];
  if (overdueUntil != null) {
    var cursor = day.add(const Duration(days: 9));
    while (!cursor.isAfter(overdueUntil)) {
      times.add(cursor);
      cursor = cursor.add(const Duration(days: 7));
    }
  }
  return times.where((t) => t.isAfter(now)).toList();
}

DateTime foodObservationReminderTime({required DateTime watchUntil}) {
  if (watchUntil.hour >= 22) {
    return DateTime(watchUntil.year, watchUntil.month, watchUntil.day)
        .add(const Duration(days: 1, hours: 8));
  }
  if (watchUntil.hour < 8) {
    return DateTime(watchUntil.year, watchUntil.month, watchUntil.day, 8);
  }
  return watchUntil;
}

DateTime breastSideReminderTime({
  required DateTime sideStartedAt,
  required int maxMinutes,
}) =>
    sideStartedAt.add(Duration(minutes: maxMinutes));

/// Remaining wall-clock time until the accumulated side time reaches the
/// per-device limit. Uses already-elapsed seconds so pausing and resuming does
/// not restart the countdown.
DateTime breastSideReminderTimeFromAccumulated({
  required DateTime now,
  required int accumulatedSeconds,
  required int maxMinutes,
}) {
  final remaining = maxMinutes * 60 - accumulatedSeconds;
  return now.add(Duration(seconds: remaining <= 0 ? 1 : remaining));
}
