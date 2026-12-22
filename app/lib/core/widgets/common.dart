import 'dart:io';

import 'package:flutter/material.dart';

import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/cdn_image.dart';

/// Painted orange-baby mark used across the app. Falls back to a photo when
/// the family has uploaded an avatar.
class BabyAvatar extends StatelessWidget {
  const BabyAvatar({
    super.key,
    this.size = 44,
    this.avatarPath,
    this.showRing = false,
  });

  final double size;
  final String? avatarPath;
  final bool showRing;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    Widget content;
    if (avatarPath != null && avatarPath!.isNotEmpty) {
      final path = avatarPath!;
      final resolved = CdnImage.resolve(context, path);
      if (resolved.startsWith('http://') || resolved.startsWith('https://')) {
        content = Image.network(
          resolved,
          width: size,
          height: size,
          fit: BoxFit.cover,
          gaplessPlayback: true,
          errorBuilder: (_, __, ___) => _painted(palette),
        );
      } else {
        final file = File(path);
        content = Image.file(
          file,
          width: size,
          height: size,
          fit: BoxFit.cover,
          gaplessPlayback: true,
          errorBuilder: (_, __, ___) => _painted(palette),
        );
      }
    } else {
      content = _painted(palette);
    }
    return Container(
      width: size,
      height: size,
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        border: showRing ? Border.all(color: palette.card, width: 2) : null,
        boxShadow: showRing
            ? [
                BoxShadow(
                  color: palette.shadow,
                  blurRadius: 10,
                  offset: const Offset(0, 4),
                )
              ]
            : null,
      ),
      child: ClipOval(child: content),
    );
  }

  Widget _painted(AppPalette palette) =>
      CustomPaint(size: Size(size, size), painter: _BabyFacePainter(palette));
}

class _BabyFacePainter extends CustomPainter {
  _BabyFacePainter(this.palette);

  final AppPalette palette;

  @override
  void paint(Canvas canvas, Size size) {
    final rect = Offset.zero & size;
    final radius = size.width / 2;
    final center = Offset(radius, radius * 0.96);
    canvas.drawCircle(
      rect.center,
      radius,
      Paint()..color = const Color(0xFFFBE8DD),
    );
    final body = Paint()..color = const Color(0xFFF2A05E);
    canvas.drawCircle(center, radius * 0.72, body);

    // Leaf.
    final leaf = Path()
      ..moveTo(center.dx + radius * 0.05, center.dy - radius * 0.70)
      ..quadraticBezierTo(center.dx + radius * 0.42, center.dy - radius * 0.96,
          center.dx + radius * 0.48, center.dy - radius * 0.52)
      ..quadraticBezierTo(center.dx + radius * 0.18, center.dy - radius * 0.56,
          center.dx + radius * 0.05, center.dy - radius * 0.70)
      ..close();
    canvas.drawPath(leaf, Paint()..color = const Color(0xFF9CB380));

    final eye = Paint()..color = const Color(0xFF4A2E1E);
    canvas.drawCircle(
      Offset(center.dx - radius * 0.24, center.dy - radius * 0.05),
      radius * 0.055,
      eye,
    );
    canvas.drawCircle(
      Offset(center.dx + radius * 0.24, center.dy - radius * 0.05),
      radius * 0.055,
      eye,
    );
    final smile = Paint()
      ..color = const Color(0xFF4A2E1E)
      ..style = PaintingStyle.stroke
      ..strokeWidth = radius * 0.055
      ..strokeCap = StrokeCap.round;
    canvas.drawArc(
      Rect.fromCenter(
        center: Offset(center.dx, center.dy + radius * 0.12),
        width: radius * 0.42,
        height: radius * 0.28,
      ),
      0.2,
      2.74,
      false,
      smile,
    );
    final blush = Paint()..color = const Color(0x66E98561);
    canvas.drawCircle(
      Offset(center.dx - radius * 0.40, center.dy + radius * 0.18),
      radius * 0.09,
      blush,
    );
    canvas.drawCircle(
      Offset(center.dx + radius * 0.40, center.dy + radius * 0.18),
      radius * 0.09,
      blush,
    );
  }

  @override
  bool shouldRepaint(covariant _BabyFacePainter oldDelegate) =>
      oldDelegate.palette != palette;
}

/// Large warm illustration for the login page.
class LoginHeroArt extends StatelessWidget {
  const LoginHeroArt({super.key, this.size = 190});

  final double size;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return SizedBox(
      width: size * 1.25,
      height: size,
      child: CustomPaint(painter: _HeroPainter(palette)),
    );
  }
}

class _HeroPainter extends CustomPainter {
  _HeroPainter(this.palette);

  final AppPalette palette;

  @override
  void paint(Canvas canvas, Size size) {
    final w = size.width;
    final h = size.height;
    final base = Offset(w * 0.5, h * 0.55);
    final r = h * 0.26;

    // Halo.
    canvas.drawCircle(
      base,
      r * 1.6,
      Paint()..color = palette.amberSoft.withValues(alpha: .55),
    );
    canvas.drawCircle(
      base,
      r * 1.28,
      Paint()..color = palette.coralSoft.withValues(alpha: .8),
    );

    // Body / arms.
    final body = Paint()..color = const Color(0xFFF2A05E);
    canvas.drawCircle(base, r, body);
    final arm = Paint()
      ..color = const Color(0xFFF2A05E)
      ..style = PaintingStyle.stroke
      ..strokeWidth = r * 0.42
      ..strokeCap = StrokeCap.round;
    canvas.drawArc(
      Rect.fromCenter(
          center: Offset(base.dx, base.dy + r * 0.25),
          width: r * 1.75,
          height: r * 1.05),
      0.15,
      2.84,
      false,
      arm,
    );

    // Leaf.
    final leaf = Path()
      ..moveTo(base.dx + r * 0.02, base.dy - r * 0.98)
      ..quadraticBezierTo(base.dx + r * 0.62, base.dy - r * 1.35,
          base.dx + r * 0.70, base.dy - r * 0.72)
      ..quadraticBezierTo(base.dx + r * 0.24, base.dy - r * 0.76,
          base.dx + r * 0.02, base.dy - r * 0.98)
      ..close();
    canvas.drawPath(leaf, Paint()..color = palette.sage);

    // Face.
    final eye = Paint()..color = const Color(0xFF4A2E1E);
    canvas.drawCircle(
        Offset(base.dx - r * 0.33, base.dy - r * 0.06), r * 0.075, eye);
    canvas.drawCircle(
        Offset(base.dx + r * 0.33, base.dy - r * 0.06), r * 0.075, eye);
    final smile = Paint()
      ..color = const Color(0xFF4A2E1E)
      ..style = PaintingStyle.stroke
      ..strokeWidth = r * 0.075
      ..strokeCap = StrokeCap.round;
    canvas.drawArc(
      Rect.fromCenter(
          center: Offset(base.dx, base.dy + r * 0.16),
          width: r * 0.55,
          height: r * 0.36),
      0.25,
      2.64,
      false,
      smile,
    );
    final blush = Paint()..color = const Color(0x66E98561);
    canvas.drawCircle(
        Offset(base.dx - r * 0.56, base.dy + r * 0.22), r * 0.12, blush);
    canvas.drawCircle(
        Offset(base.dx + r * 0.56, base.dy + r * 0.22), r * 0.12, blush);

    // Sparkles.
    final sparkle = Paint()
      ..color = palette.sage
      ..strokeWidth = 2.6
      ..strokeCap = StrokeCap.round;
    void drawSparkle(Offset center, double length) {
      canvas.drawLine(
          center - Offset(length, 0), center + Offset(length, 0), sparkle);
      canvas.drawLine(
          center - Offset(0, length), center + Offset(0, length), sparkle);
    }

    drawSparkle(Offset(w * 0.14, h * 0.32), 5.5);
    drawSparkle(Offset(w * 0.86, h * 0.25), 4.5);
    canvas.drawCircle(
        Offset(w * 0.78, h * 0.53), 4.5, Paint()..color = palette.blue);
    canvas.drawCircle(
        Offset(w * 0.22, h * 0.62), 3.5, Paint()..color = palette.amber);
  }

  @override
  bool shouldRepaint(covariant _HeroPainter oldDelegate) =>
      oldDelegate.palette != palette;
}

class AppCard extends StatelessWidget {
  const AppCard({
    super.key,
    required this.child,
    this.padding = const EdgeInsets.all(16),
    this.color,
    this.radius = 22,
    this.onTap,
    this.border,
  });

  final Widget child;
  final EdgeInsetsGeometry padding;
  final Color? color;
  final double radius;
  final VoidCallback? onTap;
  final Border? border;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final content = Container(
      width: double.infinity,
      padding: padding,
      decoration: BoxDecoration(
        color: color ?? palette.card,
        borderRadius: BorderRadius.circular(radius),
        border: border,
        boxShadow: [
          BoxShadow(
            color: palette.shadow,
            blurRadius: 18,
            offset: const Offset(0, 6),
          ),
        ],
      ),
      child: child,
    );
    if (onTap == null) return content;
    return Material(
      color: Colors.transparent,
      child: InkWell(
        borderRadius: BorderRadius.circular(radius),
        onTap: onTap,
        child: content,
      ),
    );
  }
}

class SoftIcon extends StatelessWidget {
  const SoftIcon({
    super.key,
    required this.icon,
    required this.background,
    required this.foreground,
    this.size = 38,
    this.iconSize = 20,
  });

  final IconData icon;
  final Color background;
  final Color foreground;
  final double size;
  final double iconSize;

  @override
  Widget build(BuildContext context) {
    return Container(
      width: size,
      height: size,
      decoration: BoxDecoration(
        color: background,
        borderRadius: BorderRadius.circular(size * 0.34),
      ),
      child: Icon(icon, size: iconSize, color: foreground),
    );
  }
}

class SectionTitle extends StatelessWidget {
  const SectionTitle({super.key, required this.title, this.trailing});

  final String title;
  final Widget? trailing;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return Padding(
      padding: const EdgeInsets.fromLTRB(4, 18, 4, 10),
      child: Row(
        children: [
          Text(
            title,
            style: TextStyle(
              fontSize: 17,
              fontWeight: FontWeight.w700,
              color: palette.ink,
            ),
          ),
          const Spacer(),
          if (trailing != null) trailing!,
        ],
      ),
    );
  }
}

class TagPill extends StatelessWidget {
  const TagPill({
    super.key,
    required this.label,
    this.isActive = false,
    this.onTap,
    this.tone,
    this.icon,
    this.dense = false,
    this.softActive = false,
  });

  final String label;
  final bool isActive;
  final VoidCallback? onTap;
  final Color? tone;
  final IconData? icon;
  final bool dense;
  final bool softActive;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final accent = tone ?? palette.coral;
    final activeBg = softActive ? palette.coralSoft : accent;
    final activeFg = softActive
        ? palette.coralInk
        : (accent.computeLuminance() > .6 ? palette.ink : Colors.white);
    return Material(
      color: Colors.transparent,
      child: InkWell(
        borderRadius: BorderRadius.circular(999),
        onTap: onTap,
        child: AnimatedContainer(
          duration: const Duration(milliseconds: 160),
          constraints: const BoxConstraints(minHeight: 40),
          padding: EdgeInsets.symmetric(
            horizontal: dense ? 12 : 15,
            vertical: dense ? 7 : 9,
          ),
          decoration: BoxDecoration(
            color: isActive ? activeBg : palette.cardSoft,
            borderRadius: BorderRadius.circular(999),
            border: Border.all(
              color: isActive ? activeBg : palette.line,
            ),
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              if (icon != null) ...[
                Icon(
                  icon,
                  size: 16,
                  color: isActive ? activeFg : palette.muted,
                ),
                const SizedBox(width: 6),
              ],
              Text(
                label,
                style: TextStyle(
                  fontSize: dense ? 13 : 13.5,
                  fontWeight: isActive ? FontWeight.w700 : FontWeight.w500,
                  color: isActive ? activeFg : palette.inkSoft,
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class EmptyState extends StatelessWidget {
  const EmptyState({
    super.key,
    required this.icon,
    required this.title,
    this.message,
  });

  final IconData icon;
  final String title;
  final String? message;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 42, horizontal: 24),
      child: Column(
        children: [
          Container(
            width: 64,
            height: 64,
            decoration: BoxDecoration(
              color: palette.coralSoft,
              borderRadius: BorderRadius.circular(22),
            ),
            child: Icon(icon, color: palette.coralInk, size: 30),
          ),
          const SizedBox(height: 14),
          Text(
            title,
            style: TextStyle(
              fontSize: 16,
              fontWeight: FontWeight.w700,
              color: palette.ink,
            ),
          ),
          if (message != null) ...[
            const SizedBox(height: 6),
            Text(
              message!,
              textAlign: TextAlign.center,
              style: TextStyle(fontSize: 13, color: palette.muted, height: 1.6),
            ),
          ],
        ],
      ),
    );
  }
}

/// Rounded bottom-sheet shell with a drag handle, title, scrollable body and
/// optional sticky footer.
class SheetFrame extends StatelessWidget {
  const SheetFrame({
    super.key,
    required this.title,
    this.subtitle,
    required this.child,
    this.footer,
    this.errorText,
    this.onClose,
    this.maxHeightFactor = .9,
    this.scrollPhysics,
  });

  final String title;
  final String? subtitle;
  final Widget child;
  final Widget? footer;

  /// Validation/server error rendered in the fixed bottom area above
  /// [footer]. Sheets must pass their error here instead of placing it at
  /// the end of the scrollable body, where it sits below the fold while
  /// the submit button stays fixed and visible.
  final String? errorText;
  final VoidCallback? onClose;
  final double maxHeightFactor;
  final ScrollPhysics? scrollPhysics;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final size = MediaQuery.sizeOf(context);
    const sheetRadius = BorderRadius.vertical(top: Radius.circular(28));
    return Container(
      constraints: BoxConstraints(maxHeight: size.height * maxHeightFactor),
      decoration: BoxDecoration(
        color: palette.bg,
        borderRadius: sheetRadius,
        boxShadow: [
          BoxShadow(
            color: Colors.black.withValues(alpha: .14),
            blurRadius: 20,
            offset: const Offset(0, -4),
          ),
        ],
      ),
      child: ClipRRect(
        borderRadius: sheetRadius,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Padding(
              padding: const EdgeInsets.only(top: 10),
              child: Container(
                width: 42,
                height: 5,
                decoration: BoxDecoration(
                  color: palette.lineStrong,
                  borderRadius: BorderRadius.circular(99),
                ),
              ),
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(20, 12, 12, 8),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          title,
                          style: TextStyle(
                            fontSize: 21,
                            fontWeight: FontWeight.w700,
                            color: palette.ink,
                          ),
                        ),
                        if (subtitle != null) ...[
                          const SizedBox(height: 3),
                          Text(
                            subtitle!,
                            style: TextStyle(
                              fontSize: 12.5,
                              color: palette.muted,
                              height: 1.5,
                            ),
                          ),
                        ],
                      ],
                    ),
                  ),
                  IconButton(
                    onPressed: onClose ??
                        () {
                          if (ModalRoute.of(context)?.isCurrent == true) {
                            Navigator.of(context).maybePop();
                          }
                        },
                    style: IconButton.styleFrom(
                      backgroundColor: palette.coralSoft,
                      foregroundColor: palette.coralInk,
                      minimumSize: const Size(44, 44),
                    ),
                    icon: const Icon(Icons.close_rounded, size: 22),
                  ),
                ],
              ),
            ),
            Flexible(
              child: RepaintBoundary(
                child: SingleChildScrollView(
                  physics: scrollPhysics,
                  padding: const EdgeInsets.fromLTRB(16, 4, 16, 16),
                  child: child,
                ),
              ),
            ),
            if (footer != null || errorText != null)
              Container(
                padding: const EdgeInsets.fromLTRB(16, 10, 16, 12),
                decoration: BoxDecoration(
                  color: palette.bg,
                  border: Border(top: BorderSide(color: palette.line)),
                ),
                child: SafeArea(
                  top: false,
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      if (errorText != null) ...[
                        Text(
                          errorText!,
                          style:
                              TextStyle(fontSize: 12.5, color: palette.danger),
                        ),
                        if (footer != null) const SizedBox(height: 8),
                      ],
                      if (footer != null) footer!,
                    ],
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }
}

Future<T?> showAppSheet<T>(BuildContext context, Widget child) {
  FocusManager.instance.primaryFocus?.unfocus();
  return showModalBottomSheet<T>(
    context: context,
    isScrollControlled: true,
    useSafeArea: true,
    backgroundColor: Colors.transparent,
    barrierColor: Colors.black.withValues(alpha: .30),
    builder: (sheetContext) => Padding(
      padding: EdgeInsets.only(
        bottom: MediaQuery.viewInsetsOf(sheetContext).bottom,
      ),
      child: child,
    ),
  ).whenComplete(() => FocusManager.instance.primaryFocus?.unfocus());
}

Future<bool> showConfirmDialog(
  BuildContext context, {
  required String title,
  required String message,
  String confirmText = '确认',
  String cancelText = '取消',
  bool danger = false,
}) async {
  final palette = AppPalette.of(context);
  final result = await showDialog<bool>(
    context: context,
    builder: (dialogContext) => AlertDialog(
      backgroundColor: palette.card,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(24)),
      title: Text(
        title,
        style: TextStyle(
          fontSize: 18,
          fontWeight: FontWeight.w700,
          color: palette.ink,
        ),
      ),
      content: Text(
        message,
        style: TextStyle(fontSize: 14, color: palette.muted, height: 1.65),
      ),
      actionsPadding: const EdgeInsets.fromLTRB(16, 0, 16, 14),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(dialogContext).pop(false),
          style: TextButton.styleFrom(foregroundColor: palette.muted),
          child: Text(cancelText),
        ),
        FilledButton(
          onPressed: () => Navigator.of(dialogContext).pop(true),
          style: FilledButton.styleFrom(
            backgroundColor: danger ? palette.danger : palette.coral,
            minimumSize: const Size(88, 44),
          ),
          child: Text(confirmText),
        ),
      ],
    ),
  );
  return result ?? false;
}

void showToast(BuildContext context, String message) {
  final messenger = ScaffoldMessenger.maybeOf(context);
  if (messenger == null) return;
  messenger
    ..clearSnackBars()
    ..showSnackBar(SnackBar(content: Text(message)));
}

/// Shows a single-field text input dialog whose [TextEditingController] is
/// owned by a [StatefulWidget] and disposed safely after exit animation ends.
Future<String?> showTextInputDialog(
  BuildContext context, {
  required String title,
  String initialText = '',
  String hintText = '',
  String? suffixText,
  int? maxLength,
  int minLines = 1,
  int maxLines = 1,
  TextInputType? keyboardType,
  bool autofocus = false,
  String confirmText = '保存',
  String cancelText = '取消',
}) {
  FocusManager.instance.primaryFocus?.unfocus();
  return showDialog<String>(
    context: context,
    builder: (_) => _TextInputDialog(
      title: title,
      initialText: initialText,
      hintText: hintText,
      suffixText: suffixText,
      maxLength: maxLength,
      minLines: minLines,
      maxLines: maxLines,
      keyboardType: keyboardType,
      autofocus: autofocus,
      confirmText: confirmText,
      cancelText: cancelText,
    ),
  );
}

class _TextInputDialog extends StatefulWidget {
  const _TextInputDialog({
    required this.title,
    required this.initialText,
    required this.hintText,
    this.suffixText,
    this.maxLength,
    required this.minLines,
    required this.maxLines,
    this.keyboardType,
    required this.autofocus,
    required this.confirmText,
    required this.cancelText,
  });

  final String title;
  final String initialText;
  final String hintText;
  final String? suffixText;
  final int? maxLength;
  final int minLines;
  final int maxLines;
  final TextInputType? keyboardType;
  final bool autofocus;
  final String confirmText;
  final String cancelText;

  @override
  State<_TextInputDialog> createState() => _TextInputDialogState();
}

class _TextInputDialogState extends State<_TextInputDialog> {
  late final TextEditingController _controller;

  @override
  void initState() {
    super.initState();
    _controller = TextEditingController(text: widget.initialText);
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return AlertDialog(
      backgroundColor: palette.card,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(22)),
      title: Text(widget.title),
      content: TextField(
        controller: _controller,
        autofocus: widget.autofocus,
        minLines: widget.minLines,
        maxLines: widget.maxLines,
        maxLength: widget.maxLength,
        keyboardType: widget.keyboardType,
        decoration: InputDecoration(
          hintText: widget.hintText.isEmpty ? null : widget.hintText,
          suffixText: widget.suffixText,
          counterText:
              widget.maxLength != null && widget.maxLines == 1 ? '' : null,
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(context).pop(),
          child: Text(widget.cancelText),
        ),
        FilledButton(
          onPressed: () => Navigator.of(context).pop(_controller.text.trim()),
          child: Text(widget.confirmText),
        ),
      ],
    );
  }
}

class SquareIconButton extends StatelessWidget {
  const SquareIconButton({
    super.key,
    required this.icon,
    this.onTap,
    this.background,
    this.foreground,
    this.size = 44,
    this.tooltip,
  });

  final IconData icon;
  final VoidCallback? onTap;
  final Color? background;
  final Color? foreground;
  final double size;
  final String? tooltip;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final button = Material(
      color: background ?? Colors.transparent,
      borderRadius: BorderRadius.circular(14),
      child: InkWell(
        borderRadius: BorderRadius.circular(14),
        onTap: onTap,
        child: SizedBox(
          width: size,
          height: size,
          child:
              Icon(icon, size: size * 0.52, color: foreground ?? palette.ink),
        ),
      ),
    );
    if (tooltip == null) return button;
    return Tooltip(message: tooltip!, child: button);
  }
}
