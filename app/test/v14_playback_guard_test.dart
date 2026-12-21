import 'package:connectivity_plus/connectivity_plus.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/features/growth/video_playback_guard.dart';

void main() {
  group('cellular video prompt decision (V1.4 §6.5)', () {
    test('prompts only for remote playback on mobile data', () {
      expect(
        needsCellularVideoPrompt(
          reminderEnabled: true,
          hasLocalCopy: false,
          connectivity: const [ConnectivityResult.mobile],
        ),
        isTrue,
      );
    });

    test('Wi-Fi or ethernet wins over a concurrent mobile link', () {
      for (final link in const [
        ConnectivityResult.wifi,
        ConnectivityResult.ethernet,
      ]) {
        expect(
          needsCellularVideoPrompt(
            reminderEnabled: true,
            hasLocalCopy: false,
            connectivity: [ConnectivityResult.mobile, link],
          ),
          isFalse,
        );
      }
    });

    test('local copy, disabled reminder or no mobile link never prompt', () {
      expect(
        needsCellularVideoPrompt(
          reminderEnabled: true,
          hasLocalCopy: true,
          connectivity: const [ConnectivityResult.mobile],
        ),
        isFalse,
      );
      expect(
        needsCellularVideoPrompt(
          reminderEnabled: false,
          hasLocalCopy: false,
          connectivity: const [ConnectivityResult.mobile],
        ),
        isFalse,
      );
      expect(
        needsCellularVideoPrompt(
          reminderEnabled: true,
          hasLocalCopy: false,
          connectivity: const [ConnectivityResult.none],
        ),
        isFalse,
      );
    });

    test('prompt message includes size only when known', () {
      expect(formatMediaSize(0), '');
      expect(formatMediaSize(512), '512 B');
      expect(formatMediaSize(1023), '1023 B');
      expect(formatMediaSize(1024), '1 KB');
      expect(formatMediaSize(1024 * 1024 - 1), '1.0 MB');
      expect(formatMediaSize(2048), '2 KB');
      expect(formatMediaSize(5 * 1024 * 1024 + 512 * 1024), '5.5 MB');
      expect(cellularVideoPromptMessage(12 * 1024 * 1024), contains('12.0 MB'));
      expect(cellularVideoPromptMessage(0), isNot(contains('约')));
    });
  });

  group('AppStore V1.4 media helpers', () {
    late AppStore store;

    setUp(() async {
      SharedPreferences.setMockInitialValues({});
      store = AppStore();
      await store.load();
    });

    tearDown(() => store.dispose());

    test('albumItemById returns the latest merged copy', () {
      AlbumItem item(String url) => AlbumItem(
            id: 'a1',
            babyId: 'b1',
            uploaderId: 'm1',
            uploaderName: '妈妈',
            storageObjectId: 'so1',
            mediaType: 'image',
            contentType: 'image/jpeg',
            sizeBytes: 2048,
            url: url,
            takenAt: DateTime.utc(2026, 12, 11),
            ageLabel: '3个月',
          );
      store.mergeAlbumItems([item('/api/v1/media/so1?exp=1&sig=old')]);
      store.mergeAlbumItems([item('/api/v1/media/so1?exp=2&sig=new')]);
      expect(store.albumItemById('a1')?.url, contains('sig=new'));
      expect(store.albumItemById('missing'), isNull);
      expect(store.diaryPhotoByObjectId(''), isNull);
    });

    test('forceRefreshMediaURLs is a no-op offline', () async {
      expect(await store.forceRefreshMediaURLs(), isFalse);
    });

    test('goToToday returns to today from a history date', () {
      final today = dateOnly(DateTime.now());
      store.selectDate(today.subtract(const Duration(days: 3)));
      expect(dateOnly(store.selectedDate), isNot(today));
      store.goToToday();
      expect(dateOnly(store.selectedDate), today);
    });
  });
}
