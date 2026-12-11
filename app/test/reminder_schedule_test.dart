import 'package:dear_baby/core/notifications/reminder_schedule.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('vaccine reminder schedules T-3 and T at 09:00', () {
    final now = DateTime(2026, 12, 10, 8);
    final times = vaccineReminderTimes(
      now: now,
      scheduledDate: DateTime(2026, 12, 20),
    );
    expect(times, contains(DateTime(2026, 12, 17, 9)));
    expect(times, contains(DateTime(2026, 12, 20, 9)));
  });

  test('food observation moves quiet-hour end to 08:00', () {
    final at = foodObservationReminderTime(
      watchUntil: DateTime(2026, 12, 11, 23, 30),
    );
    expect(at, DateTime(2026, 12, 12, 8));
  });

  test('breast side reminder uses configured minutes', () {
    final at = DateTime(2026, 12, 10, 10);
    expect(breastSideReminderTime(sideStartedAt: at, maxMinutes: 15),
        DateTime(2026, 12, 10, 10, 15));
  });
}
