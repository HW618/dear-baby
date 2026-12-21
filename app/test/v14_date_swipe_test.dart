import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/features/care/status_page.dart';
import 'package:dear_baby/features/home/home_page.dart';

Future<AppStore> _newStore() async {
  SharedPreferences.setMockInitialValues({});
  final store = AppStore();
  await store.load();
  await store.loginAs(memberName: '妈妈', role: '管理员');
  return store;
}

void _setPhoneSize(WidgetTester tester) {
  tester.view.physicalSize = const Size(1080, 2400);
  tester.view.devicePixelRatio = 3;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);
}

Future<void> _pumpPage(
  WidgetTester tester,
  AppStore store,
  Widget home,
) async {
  await tester.pumpWidget(
    StoreProvider(
      store: store,
      child: MaterialApp(
        theme: buildAppTheme(AppPalette.light, brightness: Brightness.light),
        home: home,
      ),
    ),
  );
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('home disables date swipe today and enables it on history dates',
      (tester) async {
    _setPhoneSize(tester);
    final store = await _newStore();
    addTearDown(store.dispose);
    final today = dateOnly(DateTime.now());
    final yesterday = today.subtract(const Duration(days: 1));
    final twoDaysAgo = today.subtract(const Duration(days: 2));

    await _pumpPage(tester, store, const HomePage());
    final scroller = find.byType(SingleChildScrollView);

    await tester.drag(scroller, const Offset(-240, 0));
    await tester.pumpAndSettle();
    expect(dateOnly(store.selectedDate), today);

    await tester.drag(scroller, const Offset(240, 0));
    await tester.pumpAndSettle();
    expect(dateOnly(store.selectedDate), today);

    store.selectDate(yesterday);
    await tester.pumpAndSettle();

    await tester.drag(scroller, const Offset(240, 0));
    await tester.pumpAndSettle();
    expect(dateOnly(store.selectedDate), twoDaysAgo);

    await tester.drag(scroller, const Offset(-240, 0));
    await tester.pumpAndSettle();
    expect(dateOnly(store.selectedDate), yesterday);

    await tester.drag(scroller, const Offset(0, -140));
    await tester.pumpAndSettle();
    expect(dateOnly(store.selectedDate), yesterday);

    await tester.drag(scroller, const Offset(-240, 0));
    await tester.pumpAndSettle();
    expect(dateOnly(store.selectedDate), today);

    await tester.drag(scroller, const Offset(240, 0));
    await tester.pumpAndSettle();
    expect(dateOnly(store.selectedDate), today);
  });

  testWidgets(
      'month calendar swipes months without changing the selected date or leaving bounds',
      (tester) async {
    _setPhoneSize(tester);
    final store = await _newStore();
    addTearDown(store.dispose);
    final today = dateOnly(DateTime.now());
    final previousMonth = DateTime(today.year, today.month - 1, 1);
    final birthday = dateOnly(store.baby.birthday);
    final monthAfterBirthday = DateTime(birthday.year, birthday.month + 1, 1);

    await _pumpPage(tester, store, const HomePage());

    await tester.tap(find.byIcon(Icons.calendar_today_rounded));
    await tester.pumpAndSettle();
    expect(find.text('${today.year} 年 ${today.month} 月'), findsOneWidget);

    final grid = find.byType(GridView).last;
    await tester.drag(grid, const Offset(240, 0));
    await tester.pumpAndSettle();
    expect(
      find.text('${previousMonth.year} 年 ${previousMonth.month} 月'),
      findsOneWidget,
    );

    await tester.tap(find.widgetWithText(FilledButton, '查看'));
    await tester.pumpAndSettle();
    expect(store.selectedDateIsToday, isTrue);

    await tester.tap(find.byIcon(Icons.calendar_today_rounded));
    await tester.pumpAndSettle();
    await tester.drag(find.byType(GridView).last, const Offset(-240, 0));
    await tester.pumpAndSettle();
    expect(find.text('${today.year} 年 ${today.month} 月'), findsOneWidget);

    await tester.tap(find.widgetWithText(TextButton, '取消'));
    await tester.pumpAndSettle();
    store.selectDate(birthday);
    await tester.pumpAndSettle();

    await tester.tap(find.byIcon(Icons.calendar_today_rounded));
    await tester.pumpAndSettle();
    expect(
      find.text('${birthday.year} 年 ${birthday.month} 月'),
      findsOneWidget,
    );

    await tester.drag(find.byType(GridView).last, const Offset(240, 0));
    await tester.pumpAndSettle();
    expect(
      find.text('${birthday.year} 年 ${birthday.month} 月'),
      findsOneWidget,
    );

    await tester.drag(find.byType(GridView).last, const Offset(-240, 0));
    await tester.pumpAndSettle();
    expect(
      find.text(
          '${monthAfterBirthday.year} 年 ${monthAfterBirthday.month} 月'),
      findsOneWidget,
    );

    await tester.tap(find.widgetWithText(FilledButton, '查看'));
    await tester.pumpAndSettle();
    expect(dateOnly(store.selectedDate), birthday);
  });

  testWidgets(
      'milk, pee, poop and sleep pages swipe days within birth and today bounds',
      (tester) async {
    _setPhoneSize(tester);
    final store = await _newStore();
    addTearDown(store.dispose);
    final today = dateOnly(DateTime.now());
    final yesterday = today.subtract(const Duration(days: 1));
    final twoDaysAgo = today.subtract(const Duration(days: 2));
    final birthday = dateOnly(store.baby.birthday);

    for (final kind in StatusKind.values) {
      store.selectDate(yesterday);
      await _pumpPage(tester, store, StatusPage(kind: kind));
      final list = find.byType(ListView);

      await tester.drag(list, const Offset(240, 0));
      await tester.pumpAndSettle();
      expect(dateOnly(store.selectedDate), twoDaysAgo);
      expect(
        find.text('${twoDaysAgo.month}月${twoDaysAgo.day}日的记录'),
        findsOneWidget,
      );

      await tester.drag(list, const Offset(-240, 0));
      await tester.pumpAndSettle();
      expect(dateOnly(store.selectedDate), yesterday);

      await tester.drag(list, const Offset(-240, 0));
      await tester.pumpAndSettle();
      expect(dateOnly(store.selectedDate), today);
      expect(find.text('今天的记录'), findsOneWidget);

      await tester.drag(list, const Offset(-240, 0));
      await tester.pumpAndSettle();
      expect(dateOnly(store.selectedDate), today);

      store.selectDate(birthday);
      await tester.pumpAndSettle();
      await tester.drag(find.byType(ListView), const Offset(240, 0));
      await tester.pumpAndSettle();
      expect(dateOnly(store.selectedDate), birthday);
    }
  });
}
