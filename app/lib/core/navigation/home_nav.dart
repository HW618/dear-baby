import 'package:flutter/foundation.dart';

/// Cross-tab navigation requests raised by home actions.
///
/// A value of `-1` means "no pending request". The receiving page resets the
/// notifier after handling it so the same request can fire again.
final ValueNotifier<int> homeShellTabRequest = ValueNotifier<int>(-1);
final ValueNotifier<int> growthCenterSegmentRequest = ValueNotifier<int>(-1);
final ValueNotifier<int> homeScrollToTopRequest = ValueNotifier<int>(0);
