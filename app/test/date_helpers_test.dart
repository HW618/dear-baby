import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:flutter_test/flutter_test.dart';

CareRecord sleepRecord({
  required DateTime start,
  required DateTime end,
  String id = 'sleep',
}) {
  return CareRecord(
    id: id,
    type: CareType.sleep,
    at: start,
    endAt: end,
    recorder: '妈妈',
  );
}

void main() {
  group('age label', () {
    test('renders months and days from birth date', () {
      final birthday = DateTime(2026, 8, 26);
      expect(formatAge(birthday, DateTime(2026, 12, 8)), '3个月12天');
    });

    test('renders years when older than one year', () {
      final birthday = DateTime(2024, 1, 10);
      expect(formatAge(birthday, DateTime(2026, 3, 15)), '2岁2个月');
    });

    test('renders days before one month', () {
      final birthday = DateTime(2026, 11, 30);
      expect(formatAge(birthday, DateTime(2026, 12, 8)), '8天');
    });

    test('completed months reflect the current day', () {
      expect(
        ageInCompletedMonths(DateTime(2026, 8, 26), DateTime(2026, 12, 8)),
        3,
      );
      expect(
        ageInCompletedMonths(DateTime(2026, 8, 26), DateTime(2026, 11, 25)),
        2,
      );
    });
  });

  group('sleep attribution', () {
    test('cross-midnight sleep belongs entirely to the waking day', () {
      final record = sleepRecord(
        start: DateTime(2026, 12, 7, 21, 0),
        end: DateTime(2026, 12, 8, 6, 30),
      );
      expect(
        totalSleepMinutesOn([record], DateTime(2026, 12, 8)),
        570,
      );
      expect(totalSleepMinutesOn([record], DateTime(2026, 12, 7)), 0);
      expect(record.sleepMinutes, 570);
    });

    test('in-progress sleep is not counted', () {
      final record = CareRecord(
        id: 'active',
        type: CareType.sleep,
        at: DateTime(2026, 12, 8, 21, 0),
        recorder: '妈妈',
      );
      expect(totalSleepMinutesOn([record], DateTime(2026, 12, 8)), 0);
      expect(record.isSleepInProgress, isTrue);
    });

    test('only completed segments are sorted for the last nap', () {
      final first = sleepRecord(
        start: DateTime(2026, 12, 8, 9, 30),
        end: DateTime(2026, 12, 8, 10, 20),
        id: 'a',
      );
      final second = sleepRecord(
        start: DateTime(2026, 12, 8, 12, 30),
        end: DateTime(2026, 12, 8, 14, 5),
        id: 'b',
      );
      final last = latestCompletedSleepEndingOn(
          [first, second], DateTime(2026, 12, 8));
      expect(last?.id, 'b');
    });
  });

  group('records on a date', () {
    test('timeline is sorted newest first', () {
      final records = [
        CareRecord(
          id: 'a',
          type: CareType.feeding,
          at: DateTime(2026, 12, 8, 9),
          recorder: '妈妈',
        ),
        CareRecord(
          id: 'b',
          type: CareType.diaper,
          at: DateTime(2026, 12, 8, 15),
          recorder: '爸爸',
          diaperKind: DiaperKind.pee,
        ),
      ];
      final result = recordsOnDate(records, DateTime(2026, 12, 8));
      expect(result.map((record) => record.id), ['b', 'a']);
    });

    test('overnight sleep appears on waking day timeline only', () {
      final overnight = sleepRecord(
        id: 'sleep-overnight',
        start: DateTime(2026, 12, 7, 22, 30),
        end: DateTime(2026, 12, 8, 6, 30),
      );
      final inProgress = CareRecord(
        id: 'sleep-live',
        type: CareType.sleep,
        at: DateTime(2026, 12, 8, 21, 0),
        recorder: '妈妈',
      );
      expect(recordsOnDate([overnight, inProgress], DateTime(2026, 12, 7)), isEmpty);
      expect(
        recordsOnDate([overnight, inProgress], DateTime(2026, 12, 8)).map((r) => r.id),
        ['sleep-overnight'],
      );
    });
  });

  group('formatting', () {
    test('hours are compacted to one decimal', () {
      expect(formatHours(645), '10.8h');
      expect(formatHours(600), '10h');
      expect(formatHours(0), '0h');
    });

    test('duration and timer formatting', () {
      expect(formatDurationHm(135), '2h15m');
      expect(formatDurationHm(95, compact: false), '1小时35分钟');
      expect(formatTimer(const Duration(seconds: 3661)), '01:01:01');
    });

    test('deviceTimeZoneParam formats UTC and local offsets cleanly', () {
      expect(deviceTimeZoneParam(DateTime.utc(2026, 12, 8, 12)), 'UTC');
      final localTz = deviceTimeZoneParam(DateTime(2026, 12, 8, 12));
      expect(localTz, isNotEmpty);
      expect(
        localTz == 'UTC' ||
            localTz == 'Asia/Shanghai' ||
            localTz.startsWith('Etc/GMT') ||
            RegExp(r'^[+-]\d{2}:\d{2}$').hasMatch(localTz),
        isTrue,
      );
    });
  });
}
