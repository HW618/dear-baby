import 'dart:async';

import 'package:flutter/material.dart';
import 'package:image_picker/image_picker.dart';
import 'package:mobile_scanner/mobile_scanner.dart';

import 'package:dear_baby/core/data/api_mapper.dart';
import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/widgets/common.dart';

enum QrInviteErrorKind { expired, invalid }

/// Launches the prototype-aligned QR invitation join flow:
/// 1) Camera / album scan (or simulated scan in demo mode)
/// 2) Invite preview confirmation card (`确认加入家庭`)
/// 3) Expired (`410`) / non-invite (`404` or unrecognized QR) error modals.
Future<void> showQrInviteJoinFlow(
  BuildContext context, {
  required AppStore store,
  Future<String?> Function()? testScanOverride,
}) async {
  while (context.mounted) {
    final scanOutcome = await showDialog<_ScanOutcome>(
      context: context,
      builder: (_) => _QrScanDialog(
        store: store,
        testScanOverride: testScanOverride,
      ),
    );
    if (scanOutcome == null || !context.mounted) return;

    if (scanOutcome.errorKind != null) {
      final retry = await showDialog<bool>(
        context: context,
        builder: (_) => _QrInviteErrorDialog(kind: scanOutcome.errorKind!),
      );
      if (!context.mounted) return;
      if (retry == true) continue;
      return;
    }

    final payload = scanOutcome.payload;
    final preview = scanOutcome.preview;
    if (payload == null || preview == null) return;

    final previewOutcome = await showDialog<_PreviewOutcome>(
      context: context,
      builder: (_) => _QrInvitePreviewDialog(
        store: store,
        payload: payload,
        preview: preview,
      ),
    );
    if (!context.mounted) return;
    if (previewOutcome == _PreviewOutcome.rescan) {
      continue;
    }
    if (previewOutcome == _PreviewOutcome.expired) {
      final retry = await showDialog<bool>(
        context: context,
        builder: (_) =>
            const _QrInviteErrorDialog(kind: QrInviteErrorKind.expired),
      );
      if (!context.mounted) return;
      if (retry == true) continue;
    }
    return;
  }
}

enum _PreviewOutcome { rescan, joined, expired, cancelled }

class _ScanOutcome {
  const _ScanOutcome.success({
    required this.payload,
    required this.preview,
  }) : errorKind = null;

  const _ScanOutcome.error(this.errorKind)
      : payload = null,
        preview = null;

  final String? payload;
  final PublicInvitePreview? preview;
  final QrInviteErrorKind? errorKind;
}

class _QrScanDialog extends StatefulWidget {
  const _QrScanDialog({
    required this.store,
    this.testScanOverride,
  });

  final AppStore store;
  final Future<String?> Function()? testScanOverride;

  @override
  State<_QrScanDialog> createState() => _QrScanDialogState();
}

class _QrScanDialogState extends State<_QrScanDialog>
    with SingleTickerProviderStateMixin {
  late final AnimationController _scanLineController;
  MobileScannerController? _scannerController;
  final _picker = ImagePicker();
  bool _handling = false;
  String? _statusNote;

  bool get _isDemo => widget.store.isDemoMode;

  @override
  void initState() {
    super.initState();
    _scanLineController = AnimationController(
      vsync: this,
      duration: const Duration(milliseconds: 2200),
    )..repeat(reverse: true);
    if (!_isDemo && widget.testScanOverride == null) {
      _scannerController = MobileScannerController(
        formats: const [BarcodeFormat.qrCode],
        detectionSpeed: DetectionSpeed.noDuplicates,
      );
    }
  }

  @override
  void dispose() {
    _scanLineController.dispose();
    _scannerController?.dispose();
    super.dispose();
  }

  Future<void> _handlePayload(String rawPayload) async {
    if (_handling || !mounted) return;
    setState(() {
      _handling = true;
      _statusNote = '正在识别家庭邀请…';
    });
    try {
      final preview = await widget.store.previewInvite(rawPayload);
      if (!mounted) return;
      if (preview == null) {
        Navigator.of(context)
            .pop(const _ScanOutcome.error(QrInviteErrorKind.invalid));
        return;
      }
      Navigator.of(context).pop(
        _ScanOutcome.success(payload: rawPayload, preview: preview),
      );
    } on ApiException catch (e) {
      if (!mounted) return;
      if (e.isGone) {
        Navigator.of(context)
            .pop(const _ScanOutcome.error(QrInviteErrorKind.expired));
      } else if (e.isNotFound || e.code == 'INVALID_INVITE_QR') {
        Navigator.of(context)
            .pop(const _ScanOutcome.error(QrInviteErrorKind.invalid));
      } else {
        setState(() {
          _handling = false;
          _statusNote = e.message;
        });
      }
    } catch (_) {
      if (!mounted) return;
      setState(() {
        _handling = false;
        _statusNote = '网络连接失败，请稍后重试';
      });
    }
  }

  Future<void> _pickFromAlbum() async {
    if (_handling) return;
    if (widget.testScanOverride != null) {
      final raw = await widget.testScanOverride!();
      if (raw != null && raw.isNotEmpty) {
        await _handlePayload(raw);
      }
      return;
    }
    if (_isDemo) {
      await _handlePayload('https://dearbaby.app/invite/INV-DEMO72H');
      return;
    }

    try {
      final picked = await _picker.pickImage(source: ImageSource.gallery);
      if (picked == null || !mounted) return;
      setState(() {
        _handling = true;
        _statusNote = '正在识别相册中的二维码…';
      });
      final capture = await _scannerController?.analyzeImage(picked.path);
      String? rawValue;
      if (capture != null) {
        for (final barcode in capture.barcodes) {
          final val = (barcode.rawValue ?? '').trim();
          if (val.isNotEmpty) {
            rawValue = val;
            break;
          }
        }
      }
      if (!mounted) return;
      if (rawValue == null) {
        Navigator.of(context)
            .pop(const _ScanOutcome.error(QrInviteErrorKind.invalid));
        return;
      }
      setState(() => _handling = false);
      await _handlePayload(rawValue);
    } catch (_) {
      if (!mounted) return;
      setState(() {
        _handling = false;
        _statusNote = '相册图片识别失败，请更换二维码截图重试';
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return AlertDialog(
      backgroundColor: palette.card,
      insetPadding: const EdgeInsets.symmetric(horizontal: 18, vertical: 24),
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(26)),
      titlePadding: const EdgeInsets.fromLTRB(20, 18, 12, 0),
      contentPadding: const EdgeInsets.fromLTRB(20, 10, 20, 8),
      actionsPadding: const EdgeInsets.fromLTRB(20, 0, 20, 14),
      title: Row(
        children: [
          Expanded(
            child: Text(
              '扫描家庭邀请',
              style: TextStyle(
                fontSize: 19,
                fontWeight: FontWeight.w800,
                color: palette.ink,
              ),
            ),
          ),
          IconButton(
            onPressed: () => Navigator.of(context).pop(),
            icon: Icon(Icons.close_rounded, color: palette.muted),
            tooltip: '关闭',
          ),
        ],
      ),
      content: SizedBox(
        width: 356,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              _buildScannerStage(palette),
              const SizedBox(height: 10),
              Text(
                _statusNote ?? '客户端需要相机权限；如果无法使用相机，也可以从相册识别二维码。',
                style: TextStyle(
                  fontSize: 11.5,
                  color: _statusNote != null ? palette.coralInk : palette.muted,
                  height: 1.5,
                ),
              ),
            ],
          ),
        ),
      ),
      actions: [
        SizedBox(
          width: double.infinity,
          child: TextButton(
            onPressed: () => Navigator.of(context).pop(),
            style: TextButton.styleFrom(
              foregroundColor: palette.muted,
              backgroundColor: palette.bgDeep,
              minimumSize: const Size(0, 44),
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(14),
              ),
            ),
            child: const Text('取消'),
          ),
        ),
      ],
    );
  }

  Widget _buildScannerStage(AppPalette palette) {
    final controller = _scannerController;
    return ClipRRect(
      borderRadius: BorderRadius.circular(22),
      child: Container(
        constraints: const BoxConstraints(minHeight: 252),
        decoration: const BoxDecoration(
          gradient: RadialGradient(
            center: Alignment(0, -0.15),
            radius: 0.9,
            colors: [Color(0xFF4C4039), Color(0xFF26201D)],
          ),
        ),
        child: Stack(
          alignment: Alignment.center,
          children: [
            if (controller != null)
              Positioned.fill(
                child: MobileScanner(
                  controller: controller,
                  fit: BoxFit.cover,
                  onDetect: (capture) {
                    if (_handling) return;
                    for (final barcode in capture.barcodes) {
                      final raw = (barcode.rawValue ?? '').trim();
                      if (raw.isNotEmpty) {
                        unawaited(_handlePayload(raw));
                        break;
                      }
                    }
                  },
                  errorBuilder: (context, error) => Container(
                    color: const Color(0xFF26201D),
                    alignment: Alignment.center,
                    padding: const EdgeInsets.all(20),
                    child: const Text(
                      '相机暂不可用，请点击下方「从相册识别」选择二维码图片',
                      textAlign: TextAlign.center,
                      style: TextStyle(
                        color: Color(0xCCFFF9F2),
                        fontSize: 12,
                        height: 1.5,
                      ),
                    ),
                  ),
                ),
              ),
            if (controller != null)
              Positioned.fill(
                child: Container(
                  color: Colors.black.withValues(alpha: .36),
                ),
              ),
            Padding(
              padding: const EdgeInsets.fromLTRB(18, 22, 18, 18),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  _ScanFrame(
                    controller: _scanLineController,
                    coral: palette.coral,
                    busy: _handling,
                  ),
                  const SizedBox(height: 16),
                  const Text(
                    '将邀请二维码放入框内',
                    style: TextStyle(
                      color: Color(0xFFFFF9F2),
                      fontSize: 14.5,
                      fontWeight: FontWeight.w800,
                    ),
                  ),
                  const SizedBox(height: 5),
                  const Text(
                    '二维码只用于邀请加入，不包含登录密码。扫描后仍会先展示加入信息。',
                    textAlign: TextAlign.center,
                    style: TextStyle(
                      color: Color(0xCCFFF9F2),
                      fontSize: 11.5,
                      height: 1.5,
                    ),
                  ),
                  const SizedBox(height: 14),
                  Row(
                    children: [
                      if (_isDemo || widget.testScanOverride != null) ...[
                        Expanded(
                          child: FilledButton(
                            onPressed: _handling
                                ? null
                                : () async {
                                    if (widget.testScanOverride != null) {
                                      final raw =
                                          await widget.testScanOverride!();
                                      if (raw != null && raw.isNotEmpty) {
                                        await _handlePayload(raw);
                                      }
                                    } else {
                                      await _handlePayload(
                                          'https://dearbaby.app/invite/INV-DEMO72H');
                                    }
                                  },
                            style: FilledButton.styleFrom(
                              minimumSize: const Size(0, 42),
                              padding:
                                  const EdgeInsets.symmetric(horizontal: 10),
                            ),
                            child: const Text('模拟扫码'),
                          ),
                        ),
                        const SizedBox(width: 8),
                      ],
                      Expanded(
                        child: OutlinedButton.icon(
                          onPressed: _handling ? null : _pickFromAlbum,
                          icon: const Icon(Icons.image_outlined, size: 17),
                          label: const Text('从相册识别'),
                          style: OutlinedButton.styleFrom(
                            foregroundColor: const Color(0xFFFFF9F2),
                            backgroundColor:
                                Colors.white.withValues(alpha: .14),
                            side: BorderSide(
                              color: Colors.white.withValues(alpha: .22),
                            ),
                            minimumSize: const Size(0, 42),
                            padding: const EdgeInsets.symmetric(horizontal: 10),
                          ),
                        ),
                      ),
                    ],
                  ),
                  if (_isDemo) ...[
                    const SizedBox(height: 10),
                    Wrap(
                      spacing: 14,
                      children: [
                        _demoErrorLink(
                          '演示：二维码已过期',
                          () => _handlePayload(
                              'https://dearbaby.app/invite/INV-EXPIRED'),
                        ),
                        _demoErrorLink(
                          '演示：非家庭邀请',
                          () => _handlePayload('https://example.com/not-invite'),
                        ),
                      ],
                    ),
                  ],
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _demoErrorLink(String label, VoidCallback onTap) {
    return GestureDetector(
      onTap: _handling ? null : onTap,
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: 2),
        child: Text(
          label,
          style: TextStyle(
            fontSize: 10.5,
            color: const Color(0xFFFFF9F2).withValues(alpha: .68),
            decoration: TextDecoration.underline,
            decorationColor: const Color(0xFFFFF9F2).withValues(alpha: .55),
          ),
        ),
      ),
    );
  }
}

class _ScanFrame extends StatelessWidget {
  const _ScanFrame({
    required this.controller,
    required this.coral,
    required this.busy,
  });

  final AnimationController controller;
  final Color coral;
  final bool busy;

  @override
  Widget build(BuildContext context) {
    return SizedBox(
      width: 138,
      height: 138,
      child: Stack(
        children: [
          Container(
            decoration: BoxDecoration(
              borderRadius: BorderRadius.circular(20),
              border: Border.all(
                color: Colors.white.withValues(alpha: .82),
                width: 2,
              ),
            ),
          ),
          // Top-left coral corner
          Positioned(
            left: 0,
            top: 0,
            child: Container(
              width: 26,
              height: 26,
              decoration: BoxDecoration(
                borderRadius: const BorderRadius.only(
                  topLeft: Radius.circular(18),
                ),
                border: Border(
                  top: BorderSide(color: coral, width: 4),
                  left: BorderSide(color: coral, width: 4),
                ),
              ),
            ),
          ),
          // Bottom-right coral corner
          Positioned(
            right: 0,
            bottom: 0,
            child: Container(
              width: 26,
              height: 26,
              decoration: BoxDecoration(
                borderRadius: const BorderRadius.only(
                  bottomRight: Radius.circular(18),
                ),
                border: Border(
                  bottom: BorderSide(color: coral, width: 4),
                  right: BorderSide(color: coral, width: 4),
                ),
              ),
            ),
          ),
          if (busy)
            const Center(
              child: CircularProgressIndicator(
                strokeWidth: 2.5,
                color: Color(0xFFFFD9C7),
              ),
            )
          else
            AnimatedBuilder(
              animation: controller,
              builder: (context, _) {
                final top = 20 + controller.value * 96;
                return Positioned(
                  left: 10,
                  right: 10,
                  top: top,
                  child: Container(
                    height: 2.2,
                    decoration: const BoxDecoration(
                      gradient: LinearGradient(
                        colors: [
                          Colors.transparent,
                          Color(0xFFFFD9C7),
                          Colors.transparent,
                        ],
                      ),
                      boxShadow: [
                        BoxShadow(
                          color: Color(0x99FFD9C7),
                          blurRadius: 8,
                        ),
                      ],
                    ),
                  ),
                );
              },
            ),
        ],
      ),
    );
  }
}

class _QrInvitePreviewDialog extends StatefulWidget {
  const _QrInvitePreviewDialog({
    required this.store,
    required this.payload,
    required this.preview,
  });

  final AppStore store;
  final String payload;
  final PublicInvitePreview preview;

  @override
  State<_QrInvitePreviewDialog> createState() => _QrInvitePreviewDialogState();
}

class _QrInvitePreviewDialogState extends State<_QrInvitePreviewDialog> {
  bool _joining = false;
  String? _error;

  String get _memberName => widget.preview.memberUsername.isNotEmpty
      ? widget.preview.memberUsername
      : '家庭成员';

  String get _roleLabel =>
      ApiMapper.roleToUi(widget.preview.memberRole ?? 'editor');

  String get _babySummary {
    final nick = widget.preview.babyNickname.isNotEmpty
        ? widget.preview.babyNickname
        : '宝宝';
    final age = widget.preview.babyAgeLabel.trim();
    return age.isNotEmpty ? '$nick · $age' : nick;
  }

  Future<void> _confirmJoin() async {
    if (_joining) return;
    setState(() {
      _joining = true;
      _error = null;
    });
    try {
      await widget.store.loginWithInvite(
        widget.payload,
        demoMemberName: _memberName,
        demoMemberRole: _roleLabel,
      );
      if (!mounted) return;
      Navigator.of(context).pop(_PreviewOutcome.joined);
      showToast(
        context,
        '已加入${widget.preview.familyName}，欢迎$_memberName',
      );
    } on ApiException catch (e) {
      if (!mounted) return;
      if (e.isGone) {
        Navigator.of(context).pop(_PreviewOutcome.expired);
        return;
      }
      setState(() {
        _joining = false;
        _error = e.message;
      });
    } catch (_) {
      if (!mounted) return;
      setState(() {
        _joining = false;
        _error = '加入家庭失败，请检查网络后重试';
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final inviter = widget.preview.inviterLabel.isNotEmpty
        ? widget.preview.inviterLabel
        : '家庭管理员';
    final babyName = widget.preview.babyNickname.isNotEmpty
        ? widget.preview.babyNickname
        : '宝宝';
    return AlertDialog(
      backgroundColor: palette.card,
      insetPadding: const EdgeInsets.symmetric(horizontal: 18, vertical: 24),
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(26)),
      titlePadding: const EdgeInsets.fromLTRB(20, 18, 12, 0),
      contentPadding: const EdgeInsets.fromLTRB(20, 10, 20, 10),
      actionsPadding: const EdgeInsets.fromLTRB(20, 0, 20, 16),
      title: Row(
        children: [
          Expanded(
            child: Text(
              '确认加入家庭',
              style: TextStyle(
                fontSize: 19,
                fontWeight: FontWeight.w800,
                color: palette.ink,
              ),
            ),
          ),
          IconButton(
            onPressed: _joining
                ? null
                : () => Navigator.of(context).pop(_PreviewOutcome.cancelled),
            icon: Icon(Icons.close_rounded, color: palette.muted),
          ),
        ],
      ),
      content: SizedBox(
        width: 356,
        child: SingleChildScrollView(
          child: Container(
            padding: const EdgeInsets.all(14),
            decoration: BoxDecoration(
              color: palette.card,
              borderRadius: BorderRadius.circular(22),
              border: Border.all(color: palette.line),
              boxShadow: [
                BoxShadow(
                  color: palette.shadow,
                  blurRadius: 12,
                  offset: const Offset(0, 4),
                ),
              ],
            ),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Container(
                      width: 50,
                      height: 50,
                      decoration: BoxDecoration(
                        color: palette.coralSoft,
                        borderRadius: BorderRadius.circular(17),
                      ),
                      child: Icon(
                        Icons.child_care_rounded,
                        size: 26,
                        color: palette.coralInk,
                      ),
                    ),
                    const SizedBox(width: 12),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            widget.preview.familyName,
                            style: TextStyle(
                              fontSize: 17,
                              fontWeight: FontWeight.w800,
                              color: palette.ink,
                            ),
                          ),
                          const SizedBox(height: 3),
                          Text(
                            '家庭管理员邀请你一起照顾 $babyName',
                            style: TextStyle(
                              fontSize: 11.5,
                              color: palette.muted,
                            ),
                          ),
                        ],
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 13),
                Row(
                  children: [
                    Expanded(child: _cell(palette, '宝宝', _babySummary)),
                    const SizedBox(width: 8),
                    Expanded(child: _cell(palette, '邀请人', inviter)),
                  ],
                ),
                const SizedBox(height: 8),
                Row(
                  children: [
                    Expanded(child: _cell(palette, '你的称呼', _memberName)),
                    const SizedBox(width: 8),
                    Expanded(child: _cell(palette, '权限', _roleLabel)),
                  ],
                ),
                const SizedBox(height: 12),
                Container(
                  padding: const EdgeInsets.all(10),
                  decoration: BoxDecoration(
                    color: palette.sageSoft,
                    borderRadius: BorderRadius.circular(13),
                  ),
                  child: Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Icon(
                        Icons.shield_outlined,
                        size: 16,
                        color: palette.sageInk,
                      ),
                      const SizedBox(width: 7),
                      Expanded(
                        child: Text(
                          '确认后，你会以「$_memberName」的身份加入，仅能访问这个家庭的数据。二维码不能重复使用。',
                          style: TextStyle(
                            fontSize: 11,
                            color: palette.sageInk,
                            height: 1.5,
                          ),
                        ),
                      ),
                    ],
                  ),
                ),
                if (_error != null) ...[
                  const SizedBox(height: 10),
                  Text(
                    _error!,
                    style: TextStyle(fontSize: 12, color: palette.danger),
                  ),
                ],
              ],
            ),
          ),
        ),
      ),
      actions: [
        Row(
          children: [
            Expanded(
              child: TextButton(
                onPressed: _joining
                    ? null
                    : () => Navigator.of(context).pop(_PreviewOutcome.rescan),
                style: TextButton.styleFrom(
                  foregroundColor: palette.muted,
                  backgroundColor: palette.bgDeep,
                  minimumSize: const Size(0, 44),
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(14),
                  ),
                ),
                child: const Text('重新扫描'),
              ),
            ),
            const SizedBox(width: 10),
            Expanded(
              child: FilledButton(
                onPressed: _joining ? null : _confirmJoin,
                style: FilledButton.styleFrom(
                  minimumSize: const Size(0, 44),
                ),
                child: _joining
                    ? const SizedBox(
                        width: 18,
                        height: 18,
                        child: CircularProgressIndicator(
                          strokeWidth: 2.2,
                          color: Colors.white,
                        ),
                      )
                    : const Text('确认加入'),
              ),
            ),
          ],
        ),
      ],
    );
  }

  Widget _cell(AppPalette palette, String label, String value) {
    return Container(
      padding: const EdgeInsets.all(10),
      decoration: BoxDecoration(
        color: palette.bgDeep,
        borderRadius: BorderRadius.circular(14),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            label,
            style: TextStyle(fontSize: 10, color: palette.muted),
          ),
          const SizedBox(height: 2),
          Text(
            value,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(
              fontSize: 13,
              fontWeight: FontWeight.w800,
              color: palette.ink,
            ),
          ),
        ],
      ),
    );
  }
}

class _QrInviteErrorDialog extends StatelessWidget {
  const _QrInviteErrorDialog({required this.kind});

  final QrInviteErrorKind kind;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final expired = kind == QrInviteErrorKind.expired;
    return AlertDialog(
      backgroundColor: palette.card,
      insetPadding: const EdgeInsets.symmetric(horizontal: 18, vertical: 24),
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(26)),
      titlePadding: const EdgeInsets.fromLTRB(20, 18, 12, 0),
      contentPadding: const EdgeInsets.fromLTRB(20, 10, 20, 10),
      actionsPadding: const EdgeInsets.fromLTRB(20, 0, 20, 16),
      title: Row(
        children: [
          Expanded(
            child: Text(
              expired ? '二维码已失效' : '不是家庭邀请',
              style: TextStyle(
                fontSize: 19,
                fontWeight: FontWeight.w800,
                color: palette.ink,
              ),
            ),
          ),
          IconButton(
            onPressed: () => Navigator.of(context).pop(false),
            icon: Icon(Icons.close_rounded, color: palette.muted),
          ),
        ],
      ),
      content: SizedBox(
        width: 356,
        child: Container(
          padding: const EdgeInsets.all(14),
          decoration: BoxDecoration(
            color: palette.card,
            borderRadius: BorderRadius.circular(22),
            border: Border.all(color: palette.line),
          ),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Container(
                    width: 50,
                    height: 50,
                    decoration: BoxDecoration(
                      color: palette.amberSoft,
                      borderRadius: BorderRadius.circular(17),
                    ),
                    child: Icon(
                      Icons.error_outline_rounded,
                      size: 26,
                      color: palette.amberInk,
                    ),
                  ),
                  const SizedBox(width: 12),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          expired ? '请向家庭管理员获取新二维码' : '没有识别到可用的家庭邀请',
                          style: TextStyle(
                            fontSize: 16,
                            fontWeight: FontWeight.w800,
                            color: palette.ink,
                          ),
                        ),
                        const SizedBox(height: 4),
                        Text(
                          expired
                              ? '这张二维码已使用或超过 72 小时有效期，不能再次加入家庭。'
                              : '当前二维码可能来自其他网站或已无效。请确认发送人身份后再扫描。',
                          style: TextStyle(
                            fontSize: 11.5,
                            color: palette.muted,
                            height: 1.5,
                          ),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 12),
              Container(
                padding: const EdgeInsets.all(10),
                decoration: BoxDecoration(
                  color: palette.amberSoft,
                  borderRadius: BorderRadius.circular(13),
                ),
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Icon(
                      Icons.shield_outlined,
                      size: 16,
                      color: palette.amberInk,
                    ),
                    const SizedBox(width: 7),
                    Expanded(
                      child: Text(
                        '为保护家庭数据，客户端不会保存失效二维码中的信息。',
                        style: TextStyle(
                          fontSize: 11,
                          color: palette.amberInk,
                          height: 1.5,
                        ),
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
      actions: [
        Row(
          children: [
            Expanded(
              child: TextButton(
                onPressed: () => Navigator.of(context).pop(false),
                style: TextButton.styleFrom(
                  foregroundColor: palette.muted,
                  backgroundColor: palette.bgDeep,
                  minimumSize: const Size(0, 44),
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(14),
                  ),
                ),
                child: const Text('返回登录'),
              ),
            ),
            const SizedBox(width: 10),
            Expanded(
              child: FilledButton(
                onPressed: () => Navigator.of(context).pop(true),
                style: FilledButton.styleFrom(
                  minimumSize: const Size(0, 44),
                ),
                child: const Text('重新扫描'),
              ),
            ),
          ],
        ),
      ],
    );
  }
}
