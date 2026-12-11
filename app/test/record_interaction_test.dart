import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/widgets/time_quick_picker.dart';

void main() {
  testWidgets('TimeQuickPicker exposes separate date and time entries',
      (tester) async {
    var value = DateTime(2026, 12, 11, 10, 0);
    DateTime? changed;
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(
        body: StatefulBuilder(
          builder: (context, setState) => TimeQuickPicker(
            value: value,
            firstDate: DateTime(2025),
            lastDate: DateTime(2026, 12, 11),
            onChanged: (next) {
              changed = next;
              setState(() => value = next);
            },
          ),
        ),
      ),
    ));

    expect(find.text('12月11日'), findsOneWidget);
    expect(find.text('10:00'), findsWidgets);

    await tester.tap(find.text('12月11日'));
    await tester.pumpAndSettle();
    expect(find.text('选择记录日期'), findsOneWidget);
    await tester.tap(find.text('取消'));
    await tester.pumpAndSettle();

    await tester.tap(find.text('10:00').first);
    await tester.pumpAndSettle();
    expect(find.text('选择记录时间'), findsOneWidget);
    await tester.tap(find.text('取消'));
    await tester.pumpAndSettle();

    await tester.tap(find.text('-5 分'));
    await tester.pumpAndSettle();
    expect(changed, isNotNull);
    expect(changed!.year, 2026);
    expect(changed!.month, 12);
    expect(changed!.day, 11);
    expect(changed!.second, 0);
  });

  test('AppSettings round-trips local custom symptom candidates', () {
    final settings = AppSettings(customSymptomsByBaby: {
      'baby-1': ['口水疹', '夜醒'],
    });
    final restored = AppSettings.fromJson(settings.toJson());
    expect(restored.customSymptomsByBaby['baby-1'], ['口水疹', '夜醒']);
  });

  test('rememberCustomSymptom keeps newest first, deduped and capped at 20',
      () async {
    final store = AppStore();
    store.settings = AppSettings();
    store.baby = BabyProfile(
      id: 'baby-1',
      name: '宝宝',
      fullName: '宝宝',
      birthday: DateTime(2025, 1, 1),
      sex: '女',
    );

    for (var i = 0; i < 21; i++) {
      await store.rememberCustomSymptom('症状$i');
    }
    var list = store.settings.customSymptomsByBaby['baby-1']!;
    expect(list.length, 20);
    expect(list.first, '症状20');
    expect(list.contains('症状0'), isFalse);

    await store.rememberCustomSymptom('症状5');
    list = store.settings.customSymptomsByBaby['baby-1']!;
    expect(list.length, 20);
    expect(list.first, '症状5');

    await expectLater(
      store.rememberCustomSymptom('   '),
      throwsArgumentError,
    );
    expect(store.settings.customSymptomsByBaby['baby-1']!.length, 20);
  });
}
