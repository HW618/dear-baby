import 'package:flutter/material.dart';

import 'package:dear_baby/core/theme/app_theme.dart';

/// Action ids available to the home quick area. Growth and vaccine entries
/// moved into the health panel in V1.2.1.
class QuickAction {
  const QuickAction(this.id, this.label, this.icon, this.tone);

  final String id;
  final String label;
  final IconData icon;

  /// coral / sage / amber / blue / muted
  final String tone;
}

const List<QuickAction> quickActionPool = [
  QuickAction('diaper', '尿布', Icons.baby_changing_station_rounded, 'blue'),
  QuickAction('feed', '喂养', Icons.local_drink_rounded, 'coral'),
  QuickAction('sleep', '睡眠', Icons.bedtime_rounded, 'sage'),
  QuickAction('health', '健康', Icons.health_and_safety_rounded, 'sage'),
  QuickAction('temp', '体温', Icons.thermostat_rounded, 'coral'),
  QuickAction('medicine', '吃药', Icons.medication_rounded, 'amber'),
  QuickAction('skin', '皮肤', Icons.healing_rounded, 'blue'),
  QuickAction('mood', '情绪', Icons.sentiment_satisfied_alt_rounded, 'sage'),
];

const List<String> presetMemberNames = ['爸爸', '妈妈', '爷爷', '奶奶', '姥姥', '姥爷', '月嫂'];

QuickAction quickActionById(String id) => quickActionPool
    .firstWhere((action) => action.id == id, orElse: () => quickActionPool.first);

Color quickToneColor(AppPalette palette, String tone) {
  switch (tone) {
    case 'coral':
      return palette.coral;
    case 'sage':
      return palette.sage;
    case 'amber':
      return palette.amber;
    case 'blue':
      return palette.blue;
    default:
      return palette.muted;
  }
}

Color quickSoftColor(AppPalette palette, String tone) {
  switch (tone) {
    case 'coral':
      return palette.coralSoft;
    case 'sage':
      return palette.sageSoft;
    case 'amber':
      return palette.amberSoft;
    case 'blue':
      return palette.blueSoft;
    default:
      return palette.bgDeep;
  }
}
