import 'dart:async';

import 'package:flutter/material.dart';
import 'package:mobile_scanner/mobile_scanner.dart';

import 'package:dear_baby/core/config/server_profile.dart';
import 'package:dear_baby/core/theme/app_theme.dart';

/// Full-screen QR scanner for `dearbaby://server?...` connection codes.
///
/// Returns the raw payload, or null when the user closes the page.
class ServerQrScanPage extends StatefulWidget {
  const ServerQrScanPage({super.key, this.testScanOverride});

  final Future<String?> Function()? testScanOverride;

  @override
  State<ServerQrScanPage> createState() => _ServerQrScanPageState();
}

class _ServerQrScanPageState extends State<ServerQrScanPage>
    with SingleTickerProviderStateMixin {
  late final AnimationController _lineController;
  MobileScannerController? _controller;
  bool _handled = false;
  bool _torchOn = false;
  String? _hint;

  bool get _simulated => widget.testScanOverride != null;

  @override
  void initState() {
    super.initState();
    _lineController = AnimationController(
      vsync: this,
      duration: const Duration(milliseconds: 2200),
    )..repeat(reverse: true);
    if (!_simulated) {
      _controller = MobileScannerController(
        formats: const [BarcodeFormat.qrCode],
        detectionSpeed: DetectionSpeed.noDuplicates,
      );
    }
  }

  @override
  void dispose() {
    _lineController.dispose();
    _controller?.dispose();
    super.dispose();
  }

  void _accept(String raw) {
    if (_handled) return;
    final value = raw.trim();
    if (!ServerUrlPolicy.isServerLink(value)) {
      setState(() => _hint = '这不是服务器连接二维码，请扫描管理后台「系统设置」生成的二维码。');
      return;
    }
    _handled = true;
    Navigator.of(context).pop(value);
  }

  Future<void> _simulate() async {
    if (_handled) return;
    final raw = await widget.testScanOverride?.call();
    if (raw != null && raw.isNotEmpty) {
      _accept(raw);
    }
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final controller = _controller;
    return Scaffold(
      backgroundColor: const Color(0xFF211A16),
      body: SafeArea(
        child: Column(
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(8, 4, 8, 0),
              child: Row(
                children: [
                  IconButton(
                    onPressed: () => Navigator.of(context).pop(),
                    icon: const Icon(Icons.close_rounded,
                        color: Color(0xFFFFF9F2)),
                    tooltip: '关闭',
                  ),
                  const Expanded(
                    child: Text(
                      '扫描服务器连接码',
                      style: TextStyle(
                        color: Color(0xFFFFF9F2),
                        fontSize: 17,
                        fontWeight: FontWeight.w800,
                      ),
                    ),
                  ),
                  if (controller != null)
                    IconButton(
                      onPressed: () async {
                        await controller.toggleTorch();
                        if (mounted) setState(() => _torchOn = !_torchOn);
                      },
                      icon: Icon(
                        _torchOn
                            ? Icons.flashlight_on_rounded
                            : Icons.flashlight_off_rounded,
                        color: const Color(0xFFFFF9F2),
                      ),
                      tooltip: '手电筒',
                    ),
                ],
              ),
            ),
            Expanded(
              child: Stack(
                alignment: Alignment.center,
                children: [
                  if (controller != null)
                    Positioned.fill(
                      child: MobileScanner(
                        controller: controller,
                        fit: BoxFit.cover,
                        onDetect: (capture) {
                          for (final barcode in capture.barcodes) {
                            final raw = (barcode.rawValue ?? '').trim();
                            if (raw.isNotEmpty) {
                              _accept(raw);
                              break;
                            }
                          }
                        },
                        errorBuilder: (context, error) => const _CameraUnavailable(),
                      ),
                    )
                  else
                    const Positioned.fill(child: _CameraUnavailable()),
                  if (controller != null)
                    Positioned.fill(
                      child: Container(color: Colors.black.withValues(alpha: .34)),
                    ),
                  Padding(
                    padding: const EdgeInsets.fromLTRB(24, 30, 24, 24),
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        _ScanFrame(
                          controller: _lineController,
                          coral: palette.coral,
                          busy: _handled,
                        ),
                        const SizedBox(height: 18),
                        const Text(
                          '将连接二维码放入框内',
                          style: TextStyle(
                            color: Color(0xFFFFF9F2),
                            fontSize: 15,
                            fontWeight: FontWeight.w800,
                          ),
                        ),
                        const SizedBox(height: 6),
                        const Text(
                          '连接码只包含服务器标识与候选地址，不包含密码或密钥。',
                          textAlign: TextAlign.center,
                          style: TextStyle(
                            color: Color(0xCCFFF9F2),
                            fontSize: 11.5,
                            height: 1.5,
                          ),
                        ),
                        if (_hint != null) ...[
                          const SizedBox(height: 10),
                          Text(
                            _hint!,
                            textAlign: TextAlign.center,
                            style: TextStyle(
                              color: palette.amber,
                              fontSize: 11.5,
                              height: 1.45,
                            ),
                          ),
                        ],
                        if (_simulated) ...[
                          const SizedBox(height: 16),
                          FilledButton(
                            onPressed: _simulate,
                            style: FilledButton.styleFrom(
                              minimumSize: const Size(0, 44),
                            ),
                            child: const Text('模拟扫码'),
                          ),
                        ],
                      ],
                    ),
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _CameraUnavailable extends StatelessWidget {
  const _CameraUnavailable();

  @override
  Widget build(BuildContext context) {
    return Container(
      color: const Color(0xFF26201D),
      alignment: Alignment.center,
      padding: const EdgeInsets.all(26),
      child: const Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(Icons.no_photography_outlined,
              color: Color(0xCCFFF9F2), size: 38),
          SizedBox(height: 12),
          Text(
            '相机暂不可用',
            style: TextStyle(
              color: Color(0xFFFFF9F2),
              fontSize: 15,
              fontWeight: FontWeight.w700,
            ),
          ),
          SizedBox(height: 6),
          Text(
            '请在系统设置中允许相机权限，或返回后手动输入服务器地址。',
            textAlign: TextAlign.center,
            style: TextStyle(
              color: Color(0xCCFFF9F2),
              fontSize: 12,
              height: 1.5,
            ),
          ),
        ],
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
      width: 236,
      height: 236,
      child: Stack(
        children: [
          Positioned.fill(
            child: DecoratedBox(
              decoration: BoxDecoration(
                borderRadius: BorderRadius.circular(24),
                border: Border.all(
                  color: const Color(0x66FFF9F2),
                  width: 1.2,
                ),
              ),
            ),
          ),
          for (final alignment in const [
            Alignment.topLeft,
            Alignment.topRight,
            Alignment.bottomLeft,
            Alignment.bottomRight,
          ])
            Align(
              alignment: alignment,
              child: Container(
                width: 42,
                height: 42,
                decoration: BoxDecoration(
                  border: Border(
                    top: alignment.y < 0
                        ? BorderSide(color: coral, width: 3)
                        : BorderSide.none,
                    bottom: alignment.y > 0
                        ? BorderSide(color: coral, width: 3)
                        : BorderSide.none,
                    left: alignment.x < 0
                        ? BorderSide(color: coral, width: 3)
                        : BorderSide.none,
                    right: alignment.x > 0
                        ? BorderSide(color: coral, width: 3)
                        : BorderSide.none,
                  ),
                  borderRadius: BorderRadius.circular(10),
                ),
              ),
            ),
          AnimatedBuilder(
            animation: controller,
            builder: (context, _) {
              return Align(
                alignment: Alignment(0, controller.value * 1.55 - .78),
                child: Container(
                  height: 2,
                  margin: const EdgeInsets.symmetric(horizontal: 18),
                  decoration: BoxDecoration(
                    gradient: LinearGradient(
                      colors: [
                        coral.withValues(alpha: 0),
                        coral,
                        coral.withValues(alpha: 0),
                      ],
                    ),
                  ),
                ),
              );
            },
          ),
          if (busy)
            const Center(
              child: CircularProgressIndicator(color: Color(0xFFFFF9F2)),
            ),
        ],
      ),
    );
  }
}
