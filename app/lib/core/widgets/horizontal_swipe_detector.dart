import 'package:flutter/material.dart';

class HorizontalSwipeDetector extends StatefulWidget {
  const HorizontalSwipeDetector({
    super.key,
    required this.child,
    required this.onSwipeLeft,
    required this.onSwipeRight,
    this.enabled = true,
    this.behavior = HitTestBehavior.translucent,
  });

  final Widget child;
  final VoidCallback onSwipeLeft;
  final VoidCallback onSwipeRight;
  final bool enabled;
  final HitTestBehavior behavior;

  @override
  State<HorizontalSwipeDetector> createState() =>
      _HorizontalSwipeDetectorState();
}

class _HorizontalSwipeDetectorState extends State<HorizontalSwipeDetector> {
  double _dx = 0;

  @override
  void didUpdateWidget(covariant HorizontalSwipeDetector oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!widget.enabled) _dx = 0;
  }

  void _handleDragEnd(DragEndDetails details) {
    final velocity = details.primaryVelocity ?? 0;
    final dx = _dx;
    _dx = 0;
    final traveled = dx.abs() >= 72;
    final flicked =
        velocity.abs() >= 500 && dx.sign == velocity.sign && dx.abs() >= 24;
    if (!traveled && !flicked) return;
    if (dx < 0) {
      widget.onSwipeLeft();
    } else {
      widget.onSwipeRight();
    }
  }

  @override
  Widget build(BuildContext context) {
    if (!widget.enabled) return widget.child;
    return GestureDetector(
      behavior: widget.behavior,
      onHorizontalDragStart: (_) => _dx = 0,
      onHorizontalDragUpdate: (details) => _dx += details.delta.dx,
      onHorizontalDragCancel: () => _dx = 0,
      onHorizontalDragEnd: _handleDragEnd,
      child: widget.child,
    );
  }
}
