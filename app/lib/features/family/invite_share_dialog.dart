import 'dart:async';
import 'dart:ui' as ui;

import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:qr_flutter/qr_flutter.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/report_delivery.dart';
import 'package:dear_baby/core/widgets/common.dart';

enum _InviteShareTab { qr, link, account }

/// Shows the 3-tab family invitation dialog matching the mobile prototype:
/// `扫码加入` (real scannable QR + save/share PNG), `链接邀请` (URL + 1-time code),
/// and `账号密码` (Family ID + username + 1-time initial password).
Future<void> showInviteShareDialog(
  BuildContext context, {
  required AppStore store,
  required FamilyMember member,
  String? inviteUrl,
  String? inviteCode,
  String? initialPassword,
  Future<void> Function()? onResetPasswordRequested,
}) async {
  final shouldClear = await showDialog<bool>(
    context: context,
    barrierDismissible: false,
    builder: (dialogContext) => _InviteShareDialog(
      store: store,
      member: member,
      initialInviteUrl: inviteUrl ?? member.inviteUrl,
      initialInviteCode: inviteCode ?? member.inviteCode,
      initialPassword: initialPassword,
      onResetPasswordRequested: onResetPasswordRequested,
    ),
  );
  if (shouldClear == true) {
    await store.clearMemberInitialPassword(member.id);
  }
}

class _InviteShareDialog extends StatefulWidget {
  const _InviteShareDialog({
    required this.store,
    required this.member,
    this.initialInviteUrl,
    this.initialInviteCode,
    this.initialPassword,
    this.onResetPasswordRequested,
  });

  final AppStore store;
  final FamilyMember member;
  final String? initialInviteUrl;
  final String? initialInviteCode;
  final String? initialPassword;
  final Future<void> Function()? onResetPasswordRequested;

  @override
  State<_InviteShareDialog> createState() => _InviteShareDialogState();
}

class _InviteShareDialogState extends State<_InviteShareDialog> {
  final _qrCaptureKey = GlobalKey();
  _InviteShareTab _tab = _InviteShareTab.qr;
  String? _inviteUrl;
  String? _inviteCode;
  String? _issueError;
  bool _issuing = false;
  bool _exporting = false;
  bool _passwordCopied = false;

  bool get _hasInitialPassword =>
      (widget.initialPassword ?? '').trim().isNotEmpty;

  @override
  void initState() {
    super.initState();
    _inviteUrl = widget.initialInviteUrl;
    _inviteCode = widget.initialInviteCode;
    if ((_inviteUrl == null || _inviteUrl!.isEmpty) &&
        (_inviteCode == null || _inviteCode!.isEmpty)) {
      WidgetsBinding.instance.addPostFrameCallback((_) => _regenerateInvite());
    }
  }

  String? get _effectiveInviteCode {
    final code = (_inviteCode ?? '').trim();
    if (code.isNotEmpty) return code;
    final url = (_inviteUrl ?? '').trim();
    if (url.isNotEmpty) {
      final segs = Uri.tryParse(url)?.pathSegments;
      if (segs != null && segs.isNotEmpty && segs.last.trim().isNotEmpty) {
        return segs.last.trim();
      }
    }
    if (widget.store.isDemoMode) return 'INV-DEMO72H';
    return null;
  }

  String? get _effectiveInviteUrl {
    final url = (_inviteUrl ?? '').trim();
    if (url.isNotEmpty) return url;
    final code = _effectiveInviteCode;
    if (code != null && code.isNotEmpty) {
      return 'https://dearbaby.app/invite/$code';
    }
    return null;
  }

  Future<void> _regenerateInvite({bool showFeedback = false}) async {
    if (_issuing) return;
    setState(() {
      _issuing = true;
      _issueError = null;
    });
    try {
      final res = await widget.store.issueMemberInviteLink(widget.member.id);
      if (!mounted) return;
      if (res != null) {
        setState(() {
          _inviteUrl = res.inviteUrl;
          _inviteCode = res.inviteCode;
          _issueError = null;
        });
        if (showFeedback) {
          showToast(context, '已生成新邀请，旧二维码和链接已失效');
        }
      } else if (!widget.store.isDemoMode) {
        setState(() => _issueError = '未能获取邀请链接，请重试');
      }
    } on ApiException catch (e) {
      if (mounted) {
        setState(() => _issueError = e.message);
        showToast(context, e.message);
      }
    } catch (_) {
      if (mounted) {
        setState(() => _issueError = '生成邀请失败，请稍后重试');
        showToast(context, '生成邀请失败，请稍后重试');
      }
    } finally {
      if (mounted) setState(() => _issuing = false);
    }
  }

  Future<Uint8List?> _captureQrPngBytes() async {
    final boundary = _qrCaptureKey.currentContext?.findRenderObject()
        as RenderRepaintBoundary?;
    if (boundary == null) return null;
    final image = await boundary.toImage(pixelRatio: 3.0);
    final data = await image.toByteData(format: ui.ImageByteFormat.png);
    return data?.buffer.asUint8List();
  }

  Future<void> _deliverQr({required bool openShare}) async {
    if (_exporting || _effectiveInviteUrl == null) return;
    setState(() => _exporting = true);
    try {
      final bytes = await _captureQrPngBytes();
      if (bytes == null) {
        if (mounted) showToast(context, '二维码生成中，请稍后再试');
        return;
      }
      final result = await ReportDeliveryService.deliver(
        format: ReportExportFormat.png,
        bytes: bytes,
        babyName: '亲亲宝贝',
        fileSuffix: '家庭邀请_${widget.member.name}',
        openShare: openShare,
        shareTitle: '分享家庭邀请二维码',
      );
      if (!mounted) return;
      if (openShare) {
        showToast(
          context,
          result.shared ? '已打开系统分享' : '二维码已保存到 ${result.savedLocation}',
        );
      } else {
        showToast(context, '二维码已保存到 ${result.savedLocation}');
      }
    } catch (_) {
      if (mounted) showToast(context, openShare ? '转发二维码失败' : '保存二维码失败');
    } finally {
      if (mounted) setState(() => _exporting = false);
    }
  }

  void _copy(String text, String label) {
    Clipboard.setData(ClipboardData(text: text));
    showToast(context, '已复制$label');
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final isDark = Theme.of(context).brightness == Brightness.dark;
    return PopScope(
      canPop: !_hasInitialPassword,
      onPopInvokedWithResult: (didPop, _) {
        if (!didPop && mounted) {
          showToast(context, '请先记录初始密码后点击「完成」');
        }
      },
      child: AlertDialog(
        backgroundColor: palette.card,
        insetPadding: const EdgeInsets.symmetric(horizontal: 18, vertical: 24),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(26)),
        titlePadding: const EdgeInsets.fromLTRB(20, 18, 12, 0),
        contentPadding: const EdgeInsets.fromLTRB(20, 8, 20, 10),
        actionsPadding: const EdgeInsets.fromLTRB(20, 0, 20, 16),
        title: Row(
          children: [
            Expanded(
              child: Text(
                '分享家庭邀请',
                style: TextStyle(
                  fontSize: 19,
                  fontWeight: FontWeight.w800,
                  color: palette.ink,
                ),
              ),
            ),
            IconButton(
              onPressed: () => Navigator.of(context)
                  .pop(!_hasInitialPassword || _passwordCopied),
              icon: Icon(Icons.close_rounded, color: palette.muted),
              tooltip: '关闭',
            ),
          ],
        ),
        content: SizedBox(
          width: 360,
          child: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text.rich(
                  TextSpan(
                    style: TextStyle(
                      fontSize: 12.5,
                      color: palette.muted,
                      height: 1.5,
                    ),
                    children: [
                      const TextSpan(text: '把最适合的方式发给 '),
                      TextSpan(
                        text: widget.member.name,
                        style: TextStyle(
                          fontWeight: FontWeight.w700,
                          color: palette.ink,
                        ),
                      ),
                      TextSpan(
                        text: '，对方确认后加入「${widget.store.family.name}」。',
                      ),
                    ],
                  ),
                ),
                const SizedBox(height: 12),
                _tabs(palette),
                const SizedBox(height: 12),
                switch (_tab) {
                  _InviteShareTab.qr => _qrTab(palette, isDark),
                  _InviteShareTab.link => _linkTab(palette),
                  _InviteShareTab.account => _accountTab(palette),
                },
              ],
            ),
          ),
        ),
        actions: [
          SizedBox(
            width: double.infinity,
            child: FilledButton(
              onPressed: () => Navigator.of(context).pop(true),
              child: const Text('完成'),
            ),
          ),
        ],
      ),
    );
  }

  Widget _tabs(AppPalette palette) {
    return Container(
      padding: const EdgeInsets.all(4),
      decoration: BoxDecoration(
        color: palette.bgDeep,
        borderRadius: BorderRadius.circular(15),
      ),
      child: Row(
        children: [
          _tabItem('扫码加入', _InviteShareTab.qr, palette),
          _tabItem('链接邀请', _InviteShareTab.link, palette),
          _tabItem('账号密码', _InviteShareTab.account, palette),
        ],
      ),
    );
  }

  Widget _tabItem(String label, _InviteShareTab tab, AppPalette palette) {
    final active = _tab == tab;
    return Expanded(
      child: GestureDetector(
        onTap: () => setState(() => _tab = tab),
        behavior: HitTestBehavior.opaque,
        child: AnimatedContainer(
          duration: const Duration(milliseconds: 160),
          height: 38,
          alignment: Alignment.center,
          decoration: BoxDecoration(
            color: active ? palette.card : palette.card.withValues(alpha: 0),
            borderRadius: BorderRadius.circular(11),
            boxShadow: active
                ? [
                    BoxShadow(
                      color: palette.shadow,
                      blurRadius: 8,
                      offset: const Offset(0, 2),
                    ),
                  ]
                : null,
          ),
          child: Text(
            label,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(
              fontSize: 12,
              fontWeight: active ? FontWeight.w800 : FontWeight.w600,
              color: active ? palette.ink : palette.muted,
            ),
          ),
        ),
      ),
    );
  }

  Widget _qrTab(AppPalette palette, bool isDark) {
    final payload = _effectiveInviteUrl;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Container(
          padding: const EdgeInsets.fromLTRB(14, 15, 14, 14),
          decoration: BoxDecoration(
            gradient: isDark
                ? null
                : const LinearGradient(
                    begin: Alignment.topLeft,
                    end: Alignment.bottomRight,
                    colors: [Color(0xFFFFFDF9), Color(0xFFFFF5EA)],
                  ),
            color: isDark ? palette.cardSoft : null,
            borderRadius: BorderRadius.circular(22),
            border: Border.all(
              color: palette.coral.withValues(alpha: .24),
            ),
          ),
          child: Column(
            children: [
              RepaintBoundary(
                key: _qrCaptureKey,
                child: Container(
                  padding: const EdgeInsets.all(14),
                  decoration: BoxDecoration(
                    color: Colors.white,
                    borderRadius: BorderRadius.circular(20),
                    boxShadow: [
                      BoxShadow(
                        color: Colors.black.withValues(alpha: .08),
                        blurRadius: 20,
                        offset: const Offset(0, 8),
                      ),
                    ],
                  ),
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      SizedBox(
                        width: 158,
                        height: 158,
                        child: _issuing
                            ? const Center(
                                child: CircularProgressIndicator(strokeWidth: 2),
                              )
                            : payload == null
                                ? Column(
                                    mainAxisAlignment: MainAxisAlignment.center,
                                    children: [
                                      Icon(
                                        Icons.error_outline_rounded,
                                        size: 32,
                                        color: palette.danger,
                                      ),
                                      const SizedBox(height: 8),
                                      Text(
                                        _issueError ?? '邀请二维码暂不可用',
                                        textAlign: TextAlign.center,
                                        style: TextStyle(
                                          fontSize: 11.5,
                                          color: palette.muted,
                                          height: 1.4,
                                        ),
                                      ),
                                      const SizedBox(height: 6),
                                      TextButton(
                                        onPressed: () => _regenerateInvite(
                                          showFeedback: true,
                                        ),
                                        style: TextButton.styleFrom(
                                          minimumSize: const Size(0, 32),
                                          padding: const EdgeInsets.symmetric(
                                            horizontal: 12,
                                          ),
                                        ),
                                        child: const Text('重试'),
                                      ),
                                    ],
                                  )
                                : QrImageView(
                                    data: payload,
                                    version: QrVersions.auto,
                                    backgroundColor: Colors.white,
                                    padding: const EdgeInsets.all(6),
                                    errorCorrectionLevel: QrErrorCorrectLevel.M,
                                  ),
                      ),
                    ],
                  ),
                ),
              ),
              const SizedBox(height: 12),
              Text(
                '请 ${widget.member.name} 打开亲亲宝贝扫码',
                textAlign: TextAlign.center,
                style: TextStyle(
                  fontSize: 15,
                  fontWeight: FontWeight.w800,
                  color: palette.ink,
                ),
              ),
              const SizedBox(height: 5),
              Text(
                '二维码只承载一次性邀请，不包含密码。对方会先确认家庭与身份，再完成加入。',
                textAlign: TextAlign.center,
                style: TextStyle(
                  fontSize: 11.5,
                  color: palette.muted,
                  height: 1.5,
                ),
              ),
              const SizedBox(height: 10),
              Container(
                padding:
                    const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
                decoration: BoxDecoration(
                  color: palette.amberSoft,
                  borderRadius: BorderRadius.circular(999),
                ),
                child: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Icon(
                      Icons.schedule_rounded,
                      size: 14,
                      color: palette.amberInk,
                    ),
                    const SizedBox(width: 5),
                    Text(
                      '72 小时内有效 · 使用后失效',
                      style: TextStyle(
                        fontSize: 11,
                        fontWeight: FontWeight.w700,
                        color: palette.amberInk,
                      ),
                    ),
                  ],
                ),
              ),
              const SizedBox(height: 13),
              Row(
                children: [
                  Expanded(
                    child: OutlinedButton.icon(
                      onPressed: (_issuing || _exporting || payload == null)
                          ? null
                          : () => _deliverQr(openShare: false),
                      icon: const Icon(Icons.download_rounded, size: 17),
                      label: const Text('保存二维码'),
                      style: OutlinedButton.styleFrom(
                        backgroundColor: palette.coralSoft,
                        foregroundColor: palette.coralInk,
                        side: BorderSide.none,
                        minimumSize: const Size(0, 44),
                        padding: const EdgeInsets.symmetric(horizontal: 10),
                      ),
                    ),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: FilledButton.icon(
                      onPressed: (_issuing || _exporting || payload == null)
                          ? null
                          : () => _deliverQr(openShare: true),
                      icon: const Icon(Icons.send_rounded, size: 17),
                      label: const Text('转发二维码'),
                      style: FilledButton.styleFrom(
                        minimumSize: const Size(0, 44),
                        padding: const EdgeInsets.symmetric(horizontal: 10),
                      ),
                    ),
                  ),
                ],
              ),
            ],
          ),
        ),
        const SizedBox(height: 10),
        Container(
          padding: const EdgeInsets.all(10),
          decoration: BoxDecoration(
            color: palette.coralSoft,
            borderRadius: BorderRadius.circular(13),
          ),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Icon(
                Icons.shield_outlined,
                size: 16,
                color: palette.coralInk,
              ),
              const SizedBox(width: 7),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      '二维码用于识别邀请，不作为密码传递。管理员可随时重新生成，旧的二维码会失效。',
                      style: TextStyle(
                        fontSize: 11,
                        color: palette.coralInk,
                        height: 1.5,
                      ),
                    ),
                    const SizedBox(height: 2),
                    GestureDetector(
                      onTap: _issuing
                          ? null
                          : () => _regenerateInvite(showFeedback: true),
                      child: Padding(
                        padding: const EdgeInsets.symmetric(vertical: 2),
                        child: Text(
                          _issuing ? '正在重新生成…' : '重新生成二维码',
                          style: TextStyle(
                            fontSize: 11.5,
                            fontWeight: FontWeight.w700,
                            color: palette.coralInk,
                            decoration: TextDecoration.underline,
                          ),
                        ),
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ],
    );
  }

  Widget _linkTab(AppPalette palette) {
    final url = _effectiveInviteUrl;
    final code = _effectiveInviteCode;
    if (url == null || code == null) {
      return Container(
        width: double.infinity,
        padding: const EdgeInsets.all(16),
        decoration: BoxDecoration(
          color: palette.cardSoft,
          borderRadius: BorderRadius.circular(18),
          border: Border.all(color: palette.line),
        ),
        child: _issuing
            ? Row(
                mainAxisAlignment: MainAxisAlignment.center,
                children: [
                  const SizedBox(
                    width: 18,
                    height: 18,
                    child: CircularProgressIndicator(strokeWidth: 2),
                  ),
                  const SizedBox(width: 10),
                  Text(
                    '正在生成邀请链接…',
                    style: TextStyle(fontSize: 13, color: palette.muted),
                  ),
                ],
              )
            : Column(
                children: [
                  Icon(
                    Icons.error_outline_rounded,
                    size: 28,
                    color: palette.danger,
                  ),
                  const SizedBox(height: 8),
                  Text(
                    _issueError ?? '未能获取邀请链接，请检查网络后重试',
                    textAlign: TextAlign.center,
                    style: TextStyle(
                      fontSize: 12.5,
                      color: palette.muted,
                      height: 1.5,
                    ),
                  ),
                  const SizedBox(height: 10),
                  FilledButton.tonalIcon(
                    onPressed: () => _regenerateInvite(showFeedback: true),
                    icon: const Icon(Icons.refresh_rounded, size: 17),
                    label: const Text('重新生成'),
                  ),
                ],
              ),
      );
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        _copyRow(
          palette,
          label: '邀请链接',
          value: url,
          isMonospace: true,
          onCopy: () => _copy(url, '邀请链接'),
        ),
        const SizedBox(height: 8),
        _copyRow(
          palette,
          label: '一次性口令',
          value: code,
          isMonospace: true,
          valueStyle: TextStyle(
            fontFamily: 'monospace',
            fontSize: 15,
            fontWeight: FontWeight.w800,
            letterSpacing: 1.2,
            color: palette.ink,
          ),
          onCopy: () => _copy(code, '邀请口令'),
        ),
        const SizedBox(height: 10),
        Container(
          padding: const EdgeInsets.all(10),
          decoration: BoxDecoration(
            color: palette.sageSoft,
            borderRadius: BorderRadius.circular(13),
          ),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Icon(Icons.schedule_rounded, size: 16, color: palette.sageInk),
              const SizedBox(width: 7),
              Expanded(
                child: Text(
                  '链接与口令都是一次性邀请，72 小时内有效；打开链接后会自动带入口令。',
                  style: TextStyle(
                    fontSize: 11.5,
                    color: palette.sageInk,
                    height: 1.5,
                  ),
                ),
              ),
            ],
          ),
        ),
        const SizedBox(height: 10),
        Text(
          '如果对方不在身边，先复制链接；需要口头告知时，再单独复制口令。',
          style: TextStyle(fontSize: 11.5, color: palette.muted, height: 1.5),
        ),
      ],
    );
  }

  Widget _accountTab(AppPalette palette) {
    final pwd = (widget.initialPassword ?? '').trim();
    final hasPassword = pwd.isNotEmpty;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Container(
          decoration: BoxDecoration(
            color: palette.card,
            borderRadius: BorderRadius.circular(18),
            border: Border.all(color: palette.line),
          ),
          child: Column(
            children: [
              _credentialLine(
                palette,
                label: '家庭 ID',
                value: widget.store.family.id,
                onCopy: () => _copy(widget.store.family.id, '家庭 ID'),
              ),
              Divider(height: 1, color: palette.line),
              _credentialLine(
                palette,
                label: '登录称呼',
                value: widget.member.name,
                onCopy: () => _copy(widget.member.name, '登录称呼'),
              ),
              Divider(height: 1, color: palette.line),
              _credentialLine(
                palette,
                label: '初始密码',
                value: hasPassword ? pwd : '仅创建或重置密码时展示一次',
                isSecret: hasPassword,
                muted: !hasPassword,
                onCopy: hasPassword
                    ? () {
                        _passwordCopied = true;
                        _copy(pwd, '初始密码');
                      }
                    : null,
                trailingAction: !hasPassword &&
                        widget.onResetPasswordRequested != null
                    ? TextButton(
                        onPressed: () async {
                          Navigator.of(context).pop();
                          await widget.onResetPasswordRequested!();
                        },
                        style: TextButton.styleFrom(
                          padding: const EdgeInsets.symmetric(horizontal: 10),
                          minimumSize: const Size(0, 34),
                        ),
                        child: const Text('重置密码'),
                      )
                    : null,
              ),
            ],
          ),
        ),
        const SizedBox(height: 10),
        Container(
          padding: const EdgeInsets.all(10),
          decoration: BoxDecoration(
            color: palette.amberSoft,
            borderRadius: BorderRadius.circular(13),
          ),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Icon(Icons.lock_outline_rounded,
                  size: 16, color: palette.amberInk),
              const SizedBox(width: 7),
              Expanded(
                child: Text(
                  '密码仅本次展示，请私聊发送。不要把二维码、链接或账号密码发到公开群聊。',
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
        const SizedBox(height: 10),
        Text(
          '账号密码用于无法扫码或打开链接时手动登录；首次登录后建议由对方修改密码。',
          style: TextStyle(fontSize: 11.5, color: palette.muted, height: 1.5),
        ),
      ],
    );
  }

  Widget _copyRow(
    AppPalette palette, {
    required String label,
    required String value,
    bool isMonospace = false,
    TextStyle? valueStyle,
    required VoidCallback onCopy,
  }) {
    return Container(
      padding: const EdgeInsets.all(11),
      decoration: BoxDecoration(
        color: palette.bgDeep,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: palette.line),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  label,
                  style: TextStyle(fontSize: 10.5, color: palette.muted),
                ),
                const SizedBox(height: 3),
                SelectableText(
                  value,
                  style: valueStyle ??
                      TextStyle(
                        fontFamily: isMonospace ? 'monospace' : null,
                        fontSize: 12,
                        height: 1.5,
                        color: palette.ink,
                      ),
                ),
              ],
            ),
          ),
          const SizedBox(width: 8),
          _miniCopyButton(palette, label: label, onTap: onCopy),
        ],
      ),
    );
  }

  Widget _credentialLine(
    AppPalette palette, {
    required String label,
    required String value,
    bool isSecret = false,
    bool muted = false,
    VoidCallback? onCopy,
    Widget? trailingAction,
  }) {
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
      child: Row(
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  label,
                  style: TextStyle(fontSize: 10.5, color: palette.muted),
                ),
                const SizedBox(height: 2),
                SelectableText(
                  value,
                  style: TextStyle(
                    fontSize: isSecret ? 18 : (muted ? 12.5 : 14.5),
                    fontWeight: muted ? FontWeight.w600 : FontWeight.w800,
                    letterSpacing: isSecret ? 2.2 : .4,
                    fontFeatures:
                        isSecret ? const [FontFeature.tabularFigures()] : null,
                    color: muted ? palette.muted : palette.ink,
                  ),
                ),
              ],
            ),
          ),
          if (trailingAction != null) trailingAction,
          if (onCopy != null)
            _miniCopyButton(palette, label: label, onTap: onCopy),
        ],
      ),
    );
  }

  Widget _miniCopyButton(
    AppPalette palette, {
    required String label,
    required VoidCallback onTap,
  }) {
    return Material(
      color: palette.cardSoft,
      borderRadius: BorderRadius.circular(11),
      child: InkWell(
        borderRadius: BorderRadius.circular(11),
        onTap: onTap,
        child: Container(
          width: 36,
          height: 36,
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(11),
            border: Border.all(color: palette.line),
          ),
          child: Semantics(
            label: '复制$label',
            button: true,
            child: Icon(
              Icons.copy_rounded,
              size: 16,
              color: palette.coralInk,
            ),
          ),
        ),
      ),
    );
  }
}
