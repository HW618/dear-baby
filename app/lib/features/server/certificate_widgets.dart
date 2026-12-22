import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'package:dear_baby/core/network/server_certificate.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/widgets/common.dart';

/// Warning (not success) art for certificate blockers: amber/red exclamation,
/// never the green check shield used for verified states.
class CertificateWarningArt extends StatelessWidget {
  const CertificateWarningArt({super.key, this.size = 58});

  final double size;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return Container(
      width: size,
      height: size,
      decoration: BoxDecoration(
        color: palette.amberSoft,
        borderRadius: BorderRadius.circular(size * 0.34),
        border: Border.all(color: palette.amber.withValues(alpha: .55)),
      ),
      child: Icon(
        Icons.warning_amber_rounded,
        color: palette.danger,
        size: size * 0.52,
      ),
    );
  }
}

/// Key/value facts of a presented certificate. Body text stays at or above
/// 11.5px and the fingerprint at or above 11px so elder mode only scales up.
class CertificateInfoRows extends StatelessWidget {
  const CertificateInfoRows({super.key, required this.certificate});

  final ServerCertificateInfo certificate;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        _row(palette, '主机', certificate.hostPortLabel),
        const SizedBox(height: 7),
        _row(palette, '主题', _orUnknown(certificate.subject)),
        const SizedBox(height: 7),
        _row(palette, 'SAN', certificate.sanText),
        const SizedBox(height: 7),
        _row(palette, '签发者', _orUnknown(certificate.issuer)),
        const SizedBox(height: 7),
        _row(palette, '有效期', certificate.validityLabel),
        const SizedBox(height: 10),
        Text(
          'SHA-256 指纹',
          style: TextStyle(
            fontSize: 11.5,
            fontWeight: FontWeight.w700,
            color: palette.muted,
          ),
        ),
        const SizedBox(height: 5),
        Container(
          width: double.infinity,
          padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 9),
          decoration: BoxDecoration(
            color: palette.cardSoft,
            borderRadius: BorderRadius.circular(12),
            border: Border.all(color: palette.line),
          ),
          child: SelectableText(
            certificate.formattedFingerprint,
            style: TextStyle(
              fontSize: 11.5,
              height: 1.5,
              fontFamily: 'monospace',
              fontWeight: FontWeight.w600,
              color: palette.inkSoft,
            ),
          ),
        ),
      ],
    );
  }

  Widget _row(AppPalette palette, String label, String value) {
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        SizedBox(
          width: 52,
          child: Text(
            label,
            style: TextStyle(fontSize: 12, color: palette.muted),
          ),
        ),
        Expanded(
          child: SelectableText(
            value,
            style: TextStyle(
              fontSize: 12,
              height: 1.45,
              color: palette.inkSoft,
            ),
          ),
        ),
      ],
    );
  }

  String _orUnknown(String value) => value.trim().isEmpty ? '未知' : value;
}

Future<void> copyCertificateFingerprint(
  BuildContext context,
  ServerCertificateInfo certificate,
) async {
  await Clipboard.setData(
    ClipboardData(text: certificate.formattedFingerprint),
  );
  if (context.mounted) showToast(context, '证书指纹已复制');
}

Widget certificateCopyButton(
  BuildContext context,
  ServerCertificateInfo certificate, {
  bool filled = false,
}) {
  final palette = AppPalette.of(context);
  Widget child = const Text('复制指纹');
  if (filled) {
    return FilledButton.icon(
      onPressed: () => copyCertificateFingerprint(context, certificate),
      icon: const Icon(Icons.copy_rounded, size: 17),
      label: child,
      style: FilledButton.styleFrom(
        minimumSize: const Size(0, 48),
        backgroundColor: palette.coral,
      ),
    );
  }
  return OutlinedButton.icon(
    onPressed: () => copyCertificateFingerprint(context, certificate),
    icon: const Icon(Icons.copy_rounded, size: 17),
    label: child,
    style: OutlinedButton.styleFrom(minimumSize: const Size(0, 48)),
  );
}

/// Amber badge shown on the settings row and login server card whenever an
/// endpoint of the active server is used without system certificate checks.
class UnverifiedCertificateBadge extends StatelessWidget {
  const UnverifiedCertificateBadge({super.key});

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
      decoration: BoxDecoration(
        color: palette.amberSoft,
        borderRadius: BorderRadius.circular(999),
        border: Border.all(color: palette.amber.withValues(alpha: .5)),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(Icons.warning_amber_rounded, size: 13, color: palette.amberInk),
          const SizedBox(width: 4),
          Text(
            '未校验证书',
            style: TextStyle(
              fontSize: 11,
              fontWeight: FontWeight.w800,
              color: palette.amberInk,
            ),
          ),
        ],
      ),
    );
  }
}

/// Danger confirmation for skipping certificate validation. Cancel keeps the
/// initial focus so an accidental Enter can never approve the risky action.
Future<bool> showCertificateRiskConfirm(
  BuildContext context, {
  required String confirmText,
  required String message,
  String title = '跳过 HTTPS 证书校验？',
}) async {
  final palette = AppPalette.of(context);
  final result = await showDialog<bool>(
    context: context,
    builder: (dialogContext) => AlertDialog(
      backgroundColor: palette.card,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(24)),
      title: Text(
        title,
        style: TextStyle(fontSize: 18, fontWeight: FontWeight.w700, color: palette.ink),
      ),
      content: Text(
        message,
        style: TextStyle(fontSize: 13.5, color: palette.muted, height: 1.65),
      ),
      actionsPadding: const EdgeInsets.fromLTRB(16, 0, 16, 14),
      actions: [
        TextButton(
          autofocus: true,
          onPressed: () => Navigator.of(dialogContext).pop(false),
          style: TextButton.styleFrom(
            foregroundColor: palette.muted,
            minimumSize: const Size(88, 48),
          ),
          child: const Text('取消'),
        ),
        FilledButton(
          onPressed: () => Navigator.of(dialogContext).pop(true),
          style: FilledButton.styleFrom(
            backgroundColor: palette.danger,
            minimumSize: const Size(120, 48),
          ),
          child: Text(confirmText),
        ),
      ],
    ),
  );
  return result ?? false;
}

Future<void> showCertificateDetailsSheet(
  BuildContext context,
  ServerCertificateInfo certificate,
) async {
  final palette = AppPalette.of(context);
  await showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    backgroundColor: Colors.transparent,
    builder: (sheetContext) => Container(
      decoration: BoxDecoration(
        color: palette.card,
        borderRadius: const BorderRadius.vertical(top: Radius.circular(26)),
      ),
      padding: const EdgeInsets.fromLTRB(20, 14, 20, 24),
      child: SafeArea(
        top: false,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Center(
              child: Container(
                width: 38,
                height: 4,
                decoration: BoxDecoration(
                  color: palette.line,
                  borderRadius: BorderRadius.circular(999),
                ),
              ),
            ),
            const SizedBox(height: 16),
            Text(
              'HTTPS 证书详情',
              style: TextStyle(
                fontSize: 18,
                fontWeight: FontWeight.w800,
                color: palette.ink,
              ),
            ),
            const SizedBox(height: 4),
            Text(
              certificate.endpointOrigin,
              style: TextStyle(fontSize: 12, color: palette.muted),
            ),
            const SizedBox(height: 14),
            CertificateInfoRows(certificate: certificate),
            const SizedBox(height: 16),
            SizedBox(
              width: double.infinity,
              child: certificateCopyButton(sheetContext, certificate, filled: true),
            ),
          ],
        ),
      ),
    ),
  );
}
