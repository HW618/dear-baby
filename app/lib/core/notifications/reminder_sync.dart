import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/notifications/reminder_schedule.dart';
import 'package:dear_baby/core/notifications/reminder_service.dart';

/// Notification IDs must stay stable across app restarts so a later cancel
/// targets the same request the OS already holds.
int stableReminderId(String raw) {
  final hex = raw.replaceAll('-', '');
  final head = hex.length >= 8 ? hex.substring(0, 8) : hex.padRight(8, '0');
  final parsed = int.tryParse(head, radix: 16);
  if (parsed != null) return parsed % 100000;
  return raw.hashCode.abs() % 100000;
}

int vaccineReminderBaseId(VaccineRecord vaccine) =>
    100000 + stableReminderId(vaccine.id);

List<int> vaccineReminderIds(VaccineRecord vaccine) {
  final base = vaccineReminderBaseId(vaccine);
  return [for (var i = 0; i < 3; i++) base * 10 + i];
}

const breastSideReminderId = 200001;
const foodObservationReminderId = 300001;

Future<void> cancelVaccineReminders(AppStore store) async {
  for (final vaccine in store.vaccines) {
    for (final id in vaccineReminderIds(vaccine)) {
      await ReminderService.instance.cancel(id);
    }
  }
}

Future<void> syncVaccineReminders(AppStore store) async {
  await cancelVaccineReminders(store);
  if (!store.settings.remindersEnabled || !store.settings.vaccineReminders) {
    return;
  }
  final now = DateTime.now();
  for (final vaccine in store.vaccines) {
    if (vaccine.status == VaccineStatus.done ||
        vaccine.status == VaccineStatus.skipped) {
      continue;
    }
    final times =
        vaccineReminderTimes(now: now, scheduledDate: vaccine.dueDate);
    final ids = vaccineReminderIds(vaccine);
    for (var i = 0; i < times.length && i < ids.length; i++) {
      await ReminderService.instance.schedule(
        id: ids[i],
        title: '疫苗接种提醒',
        body: '${vaccine.name} · 第${vaccine.dose}剂，请提前安排',
        at: times[i],
      );
    }
  }
}
