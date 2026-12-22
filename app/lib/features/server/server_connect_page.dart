import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:url_launcher/url_launcher.dart';

import 'package:dear_baby/core/config/server_profile.dart';
import 'package:dear_baby/core/network/lan_discovery.dart';
import 'package:dear_baby/core/network/server_certificate.dart';
import 'package:dear_baby/core/network/server_endpoint_resolver.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/features/server/certificate_widgets.dart';
import 'package:dear_baby/features/server/server_qr_scan_page.dart';

/// First-run / add-server connection page.
///
/// Flow: scan or enter an address -> probe `server-info` -> show identity and
/// endpoints -> save only when initialization is complete.
class ServerConnectPage extends StatefulWidget {
  const ServerConnectPage({
    super.key,
    this.testScanOverride,
    this.discoveryScanner,
  });

  final Future<String?> Function()? testScanOverride;
  final LanDiscoveryScanner? discoveryScanner;

  @override
  State<ServerConnectPage> createState() => _ServerConnectPageState();
}

class _ServerConnectPageState extends State<ServerConnectPage> {
  final _manualController = TextEditingController();
  ServerResolution? _resolution;
  ServerProfileDraft? _draft;
  ServerIdMismatchException? _mismatch;
  ServerAppVersionException? _versionError;
  ServerCertificateUntrustedException? _certChallenge;
  ServerCertificateInfo? _pendingCert;
  String? _error;
  bool _busy = false;
  bool _saved = false;
  bool _allowPlainHttp = false;

  @override
  void dispose() {
    // A temporary first-connection approval dies with this page unless the
    // user saved the profile (which converts it into a persisted pin).
    final pending = _pendingCert;
    if (!_saved && pending != null) {
      StoreProvider.maybeRead(context)
          ?.clearPendingCertificate(pending.endpointOrigin);
    }
    _manualController.dispose();
    super.dispose();
  }

  Future<void> _scan() async {
    final raw = widget.testScanOverride != null
        ? await widget.testScanOverride!()
        : await Navigator.of(context).push<String>(
            MaterialPageRoute(
              builder: (_) => const ServerQrScanPage(),
            ),
          );
    if (!mounted || raw == null || raw.trim().isEmpty) return;
    await _probe(raw);
  }

  Future<void> _manualInput() async {
    final value = await showTextInputDialog(
      context,
      title: '输入服务器地址',
      hintText: '例如 http://192.168.1.50:8080',
      initialText: _manualController.text,
      keyboardType: TextInputType.url,
      confirmText: '连接',
      maxLines: 2,
    );
    if (!mounted || value == null || value.trim().isEmpty) return;
    _manualController.text = value.trim();
    await _probe(value.trim());
  }

  Future<void> _probe(String raw, {bool allowPlainHttp = false}) async {
    final draft = _draftFromInput(raw);
    if (draft == null) {
      setState(() {
        _busy = false;
        _error = '请输入有效的 HTTP(S) 服务器地址，或使用管理后台生成的连接二维码。';
      });
      return;
    }
    await _probeDraft(draft, allowPlainHttp: allowPlainHttp);
  }

  Future<void> _probeDraft(
    ServerProfileDraft draft, {
    bool allowPlainHttp = false,
  }) async {
    final store = StoreProvider.read(context);
    setState(() {
      _busy = true;
      _error = null;
      _mismatch = null;
      _versionError = null;
      _certChallenge = null;
      _resolution = null;
    });
    try {
      final resolution =
          await store.probeServer(draft, allowPlainHttp: allowPlainHttp);
      if (!mounted) return;
      setState(() {
        _busy = false;
        _draft = draft;
        _allowPlainHttp = allowPlainHttp;
        _resolution = resolution;
      });
    } on ServerPlainHttpConsentRequiredException {
      if (!mounted) return;
      setState(() => _busy = false);
      final confirmed = await showConfirmDialog(
        context,
        title: '使用内网 HTTP 连接？',
        message: '当前使用内网 HTTP 连接。仅建议在可信的家庭网络中继续，'
            '不要在公共 Wi-Fi 下输入密码。',
        confirmText: '仍要连接',
        cancelText: '取消',
      );
      if (confirmed && mounted) {
        await _probeDraft(draft, allowPlainHttp: true);
      }
    } on ServerCertificateUntrustedException catch (error) {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _draft = draft;
        _allowPlainHttp = allowPlainHttp;
        _certChallenge = error;
      });
    } on ServerIdMismatchException catch (error) {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _mismatch = error;
      });
    } on ServerAppVersionException catch (error) {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _versionError = error;
      });
    } catch (error) {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _error = store.serverConnectionError ?? _fallbackError(error);
      });
    }
  }

  /// Risk confirmation from a certificate block. Approval is temporary and
  /// scoped to this endpoint + fingerprint: the probe that follows reads
  /// `server-info`, then identity confirmation decides persistence. A
  /// rotated fingerprint on a saved profile takes the re-trust wording.
  Future<void> _continueWithRisk() async {
    final challenge = _certChallenge;
    if (challenge == null || _busy) return;
    final changed = challenge.isFingerprintChanged;
    final confirmed = await showCertificateRiskConfirm(
      context,
      title: changed ? '重新信任新指纹？' : '跳过 HTTPS 证书校验？',
      confirmText: changed ? '核对后重新信任新指纹' : '仍然跳过证书校验',
      message: changed
          ? '这台服务器返回了与上次信任记录不同的证书。请先在管理后台'
              '「系统设置」中核对新指纹；这可能是服务器更换了证书，也可能'
              '是网络拦截。确认后仅对当前地址更新信任，不影响公网连接。'
          : '这将允许中间人读取登录令牌、健康记录、相册和上传内容。'
              '仅对当前地址的这枚证书指纹临时放行，用于读取服务器信息；'
              '确认身份并保存档案后才记住此指纹。'
              '不会由二维码或首次探测自动开启。',
    );
    if (!confirmed || !mounted) return;
    final store = StoreProvider.read(context);
    store.trustCertificateTemporarily(challenge.certificate);
    setState(() {
      _pendingCert = challenge.certificate;
      _certChallenge = null;
    });
    final draft = _draft;
    if (draft != null) {
      await _probeDraft(draft, allowPlainHttp: _allowPlainHttp);
    }
  }

  ServerProfileDraft? _draftFromInput(String raw) {
    if (ServerUrlPolicy.isServerLink(raw)) {
      final link = ServerUrlPolicy.parseServerLink(raw);
      if (link == null) return null;
      return ServerProfileDraft(
        serverId: link.serverId,
        displayName: link.displayName,
        lanUrl: link.lanUrl,
        wanUrl: link.wanUrl,
      );
    }
    final normalized = ServerUrlPolicy.normalize(raw);
    if (normalized == null) return null;
    return ServerProfileDraft(manualUrl: normalized);
  }

  String _fallbackError(Object error) {
    if (error is ServerInsecureUrlException) {
      return '公网地址必须使用 HTTPS。请改用 https:// 地址。';
    }
    return '连接失败，请检查地址与网络后重试。';
  }

  Future<void> _save() async {
    final resolution = _resolution;
    if (resolution == null) return;
    final store = StoreProvider.read(context);
    setState(() => _busy = true);
    try {
      await store.saveServerResolution(
        resolution,
        certificateToPin: _pendingCert,
      );
      _saved = true;
      if (!mounted) return;
      Navigator.of(context).pop(true);
    } catch (_) {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _error = '保存服务器档案失败，请重试。';
      });
    }
  }

  Future<void> _recheckSetup() async {
    final draft = _draft;
    if (draft == null) return;
    final raw = draft.serverId.isNotEmpty
        ? 'dearbaby://server?v=1&id=${Uri.encodeComponent(draft.serverId)}'
            '${draft.lanUrl.isEmpty ? '' : '&lan=${Uri.encodeQueryComponent(draft.lanUrl)}'}'
            '${draft.wanUrl.isEmpty ? '' : '&wan=${Uri.encodeQueryComponent(draft.wanUrl)}'}'
            '${draft.manualUrl.isEmpty ? '' : '&manual=${Uri.encodeQueryComponent(draft.manualUrl)}'}'
        : draft.manualUrl;
    await _probe(raw, allowPlainHttp: _allowPlainHttp);
    if (!mounted) return;
    if (_resolution != null && !_resolution!.info.setupRequired) {
      showToast(context, '服务器已完成初始化，可以保存并继续了');
    }
  }

  Future<void> _copySetupUrl() async {
    final resolution = _resolution;
    if (resolution == null) return;
    final relative = resolution.info.resolvedSetupUrl;
    final full = relative.startsWith('http')
        ? relative
        : '${resolution.activeBaseUrl}$relative';
    await Clipboard.setData(ClipboardData(text: full));
    if (mounted) showToast(context, '设置地址已复制');
  }

  Future<void> _openSetupUrl() async {
    final resolution = _resolution;
    if (resolution == null) return;
    final relative = resolution.info.resolvedSetupUrl;
    final full = relative.startsWith('http')
        ? relative
        : '${resolution.activeBaseUrl}$relative';
    final uri = Uri.tryParse(full);
    if (uri == null) return;
    if (!await launchUrl(uri, mode: LaunchMode.externalApplication)) {
      if (mounted) showToast(context, '无法打开浏览器，请复制地址后手动访问');
    }
  }

  Future<void> _openLanDiscovery() async {
    final scanner = widget.discoveryScanner ?? const NsdLanDiscoveryScanner();
    final selected = await showModalBottomSheet<DiscoveredServer>(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.transparent,
      builder: (_) => _LanDiscoverySheet(scanner: scanner),
    );
    if (!mounted || selected == null) return;
    _manualController.text = selected.baseUrl;
    await _probeDraft(
      ServerProfileDraft(
        serverId: selected.serverId,
        displayName: selected.name,
        lanUrl: selected.baseUrl,
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    StoreProvider.of(context);
    return Scaffold(
      body: SafeArea(
        child: Column(
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(10, 6, 14, 4),
              child: Row(
                children: [
                  SquareIconButton(
                    icon: Icons.chevron_left_rounded,
                    onTap: () => Navigator.of(context).pop(false),
                  ),
                  const SizedBox(width: 4),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          '连接家庭服务器',
                          style: TextStyle(
                            fontSize: 22,
                            fontWeight: FontWeight.w700,
                            color: palette.ink,
                          ),
                        ),
                        Text(
                          '扫码或输入地址，连接你们家的私有服务器',
                          style: TextStyle(fontSize: 11.5, color: palette.muted),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
            ),
            Expanded(
              child: ListView(
                padding: const EdgeInsets.fromLTRB(16, 10, 16, 28),
                children: [
                  _heroCard(palette),
                  const SizedBox(height: 14),
                  _optionTile(
                    palette,
                    icon: Icons.qr_code_scanner_rounded,
                    title: '扫描连接二维码',
                    subtitle: '管理后台「系统设置」生成，只包含服务器标识与候选地址',
                    onTap: _busy ? null : _scan,
                    accent: palette.coral,
                  ),
                  const SizedBox(height: 10),
                  _optionTile(
                    palette,
                    icon: Icons.keyboard_alt_outlined,
                    title: '手动输入服务器地址',
                    subtitle: '例如 http://192.168.1.50:8080 或 https://baby.example.com',
                    onTap: _busy ? null : _manualInput,
                    accent: palette.sage,
                  ),
                  const SizedBox(height: 10),
                  _optionTile(
                    palette,
                    icon: Icons.wifi_rounded,
                    title: '在同一 Wi-Fi 下查找',
                    subtitle: '通过 mDNS（_dearbaby._tcp）发现同一局域网内的家庭服务器',
                    onTap: _busy ? null : _openLanDiscovery,
                    accent: palette.blue,
                  ),
                  if (_busy) ...[
                    const SizedBox(height: 22),
                    const Center(child: CircularProgressIndicator()),
                    const SizedBox(height: 8),
                    Center(
                      child: Text(
                        '正在读取服务器信息并探测候选地址…',
                        style: TextStyle(fontSize: 11.5, color: palette.muted),
                      ),
                    ),
                  ],
                  if (_mismatch != null) ...[
                    const SizedBox(height: 18),
                    _mismatchCard(palette, _mismatch!),
                  ],
                  if (_versionError != null) ...[
                    const SizedBox(height: 18),
                    _versionCard(palette, _versionError!),
                  ],
                  if (_certChallenge != null) ...[
                    const SizedBox(height: 18),
                    if (_certChallenge!.isFingerprintChanged)
                      _certChangedCard(palette, _certChallenge!)
                    else
                      _certUntrustedCard(palette, _certChallenge!),
                  ],
                  if (_error != null) ...[
                    const SizedBox(height: 18),
                    _errorCard(palette, _error!),
                  ],
                  if (_resolution != null) ...[
                    const SizedBox(height: 18),
                    _serverFoundCard(palette, _resolution!),
                  ],
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _heroCard(AppPalette palette) {
    return Container(
      padding: const EdgeInsets.fromLTRB(18, 18, 18, 18),
      decoration: BoxDecoration(
        gradient: LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: [palette.coralSoft, palette.card],
        ),
        borderRadius: BorderRadius.circular(24),
        border: Border.all(color: palette.coral.withValues(alpha: .22)),
      ),
      child: Row(
        children: [
          Container(
            width: 52,
            height: 52,
            decoration: BoxDecoration(
              color: palette.coral,
              borderRadius: BorderRadius.circular(17),
            ),
            child: const Icon(Icons.dns_rounded,
                color: Color(0xFFFFF9F2), size: 27),
          ),
          const SizedBox(width: 14),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  '先连接，再登录',
                  style: TextStyle(
                    fontSize: 17,
                    fontWeight: FontWeight.w800,
                    color: palette.ink,
                  ),
                ),
                const SizedBox(height: 3),
                Text(
                  '连接后会校验服务器身份并保存为独立档案；'
                  '局域网优先，失败时自动回退公网。',
                  style: TextStyle(
                    fontSize: 11.8,
                    height: 1.5,
                    color: palette.muted,
                  ),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }

  Widget _optionTile(
    AppPalette palette, {
    required IconData icon,
    required String title,
    required String subtitle,
    required VoidCallback? onTap,
    required Color accent,
  }) {
    return AppCard(
      padding: const EdgeInsets.fromLTRB(14, 13, 12, 13),
      onTap: onTap,
      child: Row(
        children: [
          SoftIcon(
            icon: icon,
            background: accent.withValues(alpha: .16),
            foreground: accent,
            size: 42,
          ),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  title,
                  style: TextStyle(
                    fontSize: 14.5,
                    fontWeight: FontWeight.w700,
                    color: palette.ink,
                  ),
                ),
                const SizedBox(height: 2),
                Text(
                  subtitle,
                  style: TextStyle(
                    fontSize: 11.2,
                    height: 1.45,
                    color: palette.muted,
                  ),
                ),
              ],
            ),
          ),
          Icon(Icons.chevron_right_rounded, color: palette.muted2, size: 20),
        ],
      ),
    );
  }

  Widget _errorCard(AppPalette palette, String text) {
    return Container(
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: palette.dangerSoft,
        borderRadius: BorderRadius.circular(18),
        border: Border.all(color: palette.danger.withValues(alpha: .35)),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Icon(Icons.error_outline_rounded, color: palette.danger, size: 20),
          const SizedBox(width: 9),
          Expanded(
            child: Text(
              text,
              style: TextStyle(
                fontSize: 12.5,
                color: palette.danger,
                height: 1.55,
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _certUntrustedCard(
    AppPalette palette,
    ServerCertificateUntrustedException challenge,
  ) {
    final cert = challenge.certificate;
    return Container(
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: palette.amberSoft,
        borderRadius: BorderRadius.circular(20),
        border: Border.all(color: palette.amber.withValues(alpha: .5)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const CertificateWarningArt(),
          const SizedBox(height: 12),
          Text(
            'HTTPS 证书不受信任',
            style: TextStyle(
              fontSize: 17,
              fontWeight: FontWeight.w800,
              color: palette.ink,
            ),
          ),
          const SizedBox(height: 8),
          Text(
            '连接被证书校验阻止。它可能是家庭服务器使用的自签名证书，'
            '也可能是中间人拦截；请对照管理后台「系统设置」中的证书'
            '指纹核对后再决定。系统没有找到可信签发链，不会自动跳过校验。',
            style: TextStyle(fontSize: 12.5, height: 1.6, color: palette.inkSoft),
          ),
          const SizedBox(height: 14),
          CertificateInfoRows(certificate: cert),
          const SizedBox(height: 10),
          Align(
            alignment: Alignment.centerRight,
            child: certificateCopyButton(context, cert),
          ),
          const SizedBox(height: 12),
          Row(
            children: [
              Expanded(
                child: FilledButton(
                  onPressed: _busy
                      ? null
                      : () => setState(() => _certChallenge = null),
                  style: FilledButton.styleFrom(
                    minimumSize: const Size(0, 48),
                  ),
                  child: const Text('返回检查地址'),
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: OutlinedButton(
                  onPressed: _busy ? null : _continueWithRisk,
                  style: OutlinedButton.styleFrom(
                    minimumSize: const Size(0, 48),
                  ),
                  child: const Text('了解风险并继续'),
                ),
              ),
            ],
          ),
          const SizedBox(height: 10),
          Text(
            '临时信任仅对当前地址的这枚证书指纹生效，用于读取服务器信息；'
            '确认身份并保存档案后才固定指纹。不会影响公网 WAN 端点，'
            '也不会由二维码或首次探测自动开启。',
            style: TextStyle(fontSize: 11.5, height: 1.55, color: palette.muted),
          ),
        ],
      ),
    );
  }

  Widget _certChangedCard(
    AppPalette palette,
    ServerCertificateUntrustedException challenge,
  ) {
    final cert = challenge.certificate;
    final oldFingerprint =
        formatCertificateFingerprint(challenge.expectedFingerprint ?? '');
    return Container(
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: palette.dangerSoft,
        borderRadius: BorderRadius.circular(20),
        border: Border.all(color: palette.danger.withValues(alpha: .45)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const CertificateWarningArt(),
          const SizedBox(height: 12),
          Text(
            '服务器证书已变更',
            style: TextStyle(
              fontSize: 17,
              fontWeight: FontWeight.w800,
              color: palette.danger,
            ),
          ),
          const SizedBox(height: 8),
          Text(
            '这台服务器返回的证书指纹与你上次信任的记录不一致。可能是'
            '服务器更换了证书，也可能是网络拦截；请先在管理后台核对新'
            '指纹。在确认前，连接已阻断，不会发送登录凭据或继续同步。',
            style: TextStyle(fontSize: 12.5, height: 1.6, color: palette.inkSoft),
          ),
          const SizedBox(height: 14),
          _fingerprintBlock(palette, '上次信任的旧指纹', oldFingerprint),
          const SizedBox(height: 10),
          _fingerprintBlock(palette, '本次收到的新指纹', cert.formattedFingerprint),
          const SizedBox(height: 10),
          Align(
            alignment: Alignment.centerRight,
            child: certificateCopyButton(context, cert),
          ),
          const SizedBox(height: 12),
          Row(
            children: [
              Expanded(
                child: FilledButton(
                  onPressed: _busy
                      ? null
                      : () => setState(() => _certChallenge = null),
                  style: FilledButton.styleFrom(
                    minimumSize: const Size(0, 48),
                  ),
                  child: const Text('返回检查地址'),
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: OutlinedButton(
                  onPressed: _busy ? null : _continueWithRisk,
                  style: OutlinedButton.styleFrom(
                    minimumSize: const Size(0, 48),
                  ),
                  child: const Text('核对后重新信任新指纹'),
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }

  Widget _fingerprintBlock(AppPalette palette, String label, String value) {
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 9),
      decoration: BoxDecoration(
        color: palette.card,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: palette.line),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            label,
            style: TextStyle(
              fontSize: 11.5,
              fontWeight: FontWeight.w700,
              color: palette.muted,
            ),
          ),
          const SizedBox(height: 4),
          SelectableText(
            value,
            style: TextStyle(
              fontSize: 11.5,
              height: 1.5,
              fontFamily: 'monospace',
              fontWeight: FontWeight.w600,
              color: palette.inkSoft,
            ),
          ),
        ],
      ),
    );
  }

  Widget _mismatchCard(AppPalette palette, ServerIdMismatchException error) {
    return Container(
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: palette.dangerSoft,
        borderRadius: BorderRadius.circular(20),
        border: Border.all(color: palette.danger.withValues(alpha: .4)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(Icons.shield_outlined, color: palette.danger, size: 22),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  '连接到了另一台服务器',
                  style: TextStyle(
                    fontSize: 15.5,
                    fontWeight: FontWeight.w800,
                    color: palette.danger,
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 8),
          Text(
            '目标服务器返回的编号与档案不一致，已停止切换并保留原连接。'
            '请核对二维码或服务器地址后再试。',
            style: TextStyle(
              fontSize: 12.2,
              height: 1.55,
              color: palette.inkSoft,
            ),
          ),
          const SizedBox(height: 10),
          _monoLine(palette, '档案编号', error.expectedServerId),
          const SizedBox(height: 4),
          _monoLine(palette, '返回编号', error.actualServerId),
          const SizedBox(height: 12),
          Row(
            children: [
              Expanded(
                child: OutlinedButton(
                  onPressed: () => setState(() {
                    _mismatch = null;
                    _error = null;
                  }),
                  child: const Text('重新输入'),
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: FilledButton(
                  onPressed: () => Navigator.of(context).pop(false),
                  child: const Text('保留原连接'),
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }

  Widget _versionCard(AppPalette palette, ServerAppVersionException error) {
    return Container(
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: palette.amberSoft,
        borderRadius: BorderRadius.circular(20),
        border: Border.all(color: palette.amber.withValues(alpha: .4)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(Icons.system_update_alt_rounded,
                  color: palette.amberInk, size: 21),
              const SizedBox(width: 8),
              Text(
                '需要更新客户端',
                style: TextStyle(
                  fontSize: 15,
                  fontWeight: FontWeight.w800,
                  color: palette.amberInk,
                ),
              ),
            ],
          ),
          const SizedBox(height: 8),
          Text(
            '服务器要求客户端版本不低于 ${error.requiredVersion}，'
            '当前为 ${error.currentVersion}。请更新后重新连接。',
            style: TextStyle(
              fontSize: 12.2,
              height: 1.55,
              color: palette.inkSoft,
            ),
          ),
        ],
      ),
    );
  }

  Widget _serverFoundCard(AppPalette palette, ServerResolution resolution) {
    final info = resolution.info;
    final setupRequired = info.setupRequired;
    return Container(
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: palette.card,
        borderRadius: BorderRadius.circular(24),
        border: Border.all(color: palette.line),
        boxShadow: [
          BoxShadow(
            color: palette.shadow,
            blurRadius: 20,
            offset: const Offset(0, 8),
          ),
        ],
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              SoftIcon(
                icon: Icons.verified_user_outlined,
                background: palette.sageSoft,
                foreground: palette.sageInk,
                size: 44,
              ),
              const SizedBox(width: 12),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      info.displayName.isEmpty
                          ? '家庭服务器'
                          : info.displayName,
                      style: TextStyle(
                        fontSize: 17,
                        fontWeight: FontWeight.w800,
                        color: palette.ink,
                      ),
                    ),
                    const SizedBox(height: 2),
                    Text(
                      setupRequired ? '尚未完成初始化' : '身份已校验，可以保存',
                      style: TextStyle(
                        fontSize: 11.5,
                        color: setupRequired
                            ? palette.amberInk
                            : palette.sageInk,
                      ),
                    ),
                  ],
                ),
              ),
              TagPill(
                label: 'v${info.serverVersion}',
                dense: true,
                softActive: true,
              ),
            ],
          ),
          if (!setupRequired) ...[
            const SizedBox(height: 12),
            Text(
              '这是你们家的服务器吗？',
              style: TextStyle(
                fontSize: 14,
                fontWeight: FontWeight.w800,
                color: palette.ink,
              ),
            ),
            const SizedBox(height: 4),
            Text(
              '请确认名称与下方地址无误；保存后才会记住服务器身份与证书指纹。',
              style: TextStyle(
                fontSize: 11.8,
                height: 1.5,
                color: palette.muted,
              ),
            ),
          ],
          if (_pendingCert != null) ...[
            const SizedBox(height: 12),
            Container(
              width: double.infinity,
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 9),
              decoration: BoxDecoration(
                color: palette.amberSoft,
                borderRadius: BorderRadius.circular(12),
                border: Border.all(color: palette.amber.withValues(alpha: .5)),
              ),
              child: Row(
                children: [
                  Icon(Icons.warning_amber_rounded,
                      size: 16, color: palette.amberInk),
                  const SizedBox(width: 7),
                  Expanded(
                    child: Text(
                      '当前连接未校验证书 · 仅信任此端点指纹（不影响公网连接）',
                      style: TextStyle(
                        fontSize: 11.5,
                        fontWeight: FontWeight.w700,
                        color: palette.amberInk,
                        height: 1.45,
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ],
          const SizedBox(height: 12),
          _monoLine(palette, '服务器编号', info.serverId),
          const SizedBox(height: 8),
          Wrap(
            spacing: 6,
            runSpacing: 6,
            children: [
              _backendPill(palette, '数据库', _backendLabel(info.backends.database)),
              _backendPill(palette, '缓存', _backendLabel(info.backends.cache)),
              _backendPill(palette, '对象存储', _backendLabel(info.backends.storage)),
            ],
          ),
          const SizedBox(height: 14),
          Text(
            '候选地址',
            style: TextStyle(
              fontSize: 12.5,
              fontWeight: FontWeight.w700,
              color: palette.inkSoft,
            ),
          ),
          const SizedBox(height: 7),
          for (final probe in resolution.probes) ...[
            _endpointRow(palette, probe, resolution.activeBaseUrl),
            const SizedBox(height: 7),
          ],
          if (setupRequired) ...[
            const SizedBox(height: 6),
            Container(
              padding: const EdgeInsets.all(13),
              decoration: BoxDecoration(
                color: palette.amberSoft,
                borderRadius: BorderRadius.circular(16),
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    '服务器还没有完成初始化',
                    style: TextStyle(
                      fontSize: 13.5,
                      fontWeight: FontWeight.w800,
                      color: palette.amberInk,
                    ),
                  ),
                  const SizedBox(height: 4),
                  Text(
                    '请在浏览器打开设置地址，完成后回到这里重新检查。'
                    '初始化完成前不会保存这份服务器档案。',
                    style: TextStyle(
                      fontSize: 11.8,
                      height: 1.5,
                      color: palette.inkSoft,
                    ),
                  ),
                  const SizedBox(height: 10),
                  _monoLine(
                    palette,
                    '设置地址',
                    '${resolution.activeBaseUrl}${info.resolvedSetupUrl}',
                  ),
                  const SizedBox(height: 10),
                  Row(
                    children: [
                      Expanded(
                        child: OutlinedButton.icon(
                          onPressed: _openSetupUrl,
                          icon: const Icon(Icons.open_in_new_rounded, size: 16),
                          label: const Text('打开'),
                        ),
                      ),
                      const SizedBox(width: 8),
                      Expanded(
                        child: OutlinedButton.icon(
                          onPressed: _copySetupUrl,
                          icon: const Icon(Icons.copy_rounded, size: 16),
                          label: const Text('复制'),
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 8),
                  SizedBox(
                    width: double.infinity,
                    child: FilledButton(
                      onPressed: _busy ? null : _recheckSetup,
                      child: const Text('设置完成后重新检查'),
                    ),
                  ),
                ],
              ),
            ),
          ] else ...[
            const SizedBox(height: 10),
            SizedBox(
              width: double.infinity,
              child: FilledButton(
                onPressed: _busy ? null : _save,
                child: _busy
                    ? const SizedBox(
                        width: 20,
                        height: 20,
                        child: CircularProgressIndicator(
                          strokeWidth: 2.2,
                          color: Colors.white,
                        ),
                      )
                    : const Text('保存并继续'),
              ),
            ),
          ],
          const SizedBox(height: 8),
          Text(
            '连接码与服务器信息不包含密码、密钥或对象存储信息。',
            style: TextStyle(fontSize: 10.5, color: palette.muted2),
          ),
        ],
      ),
    );
  }

  Widget _endpointRow(
    AppPalette palette,
    ServerProbeResult probe,
    String activeUrl,
  ) {
    final active = probe.candidate.url == activeUrl && probe.reachable;
    final reachable = probe.reachable;
    return Container(
      padding: const EdgeInsets.fromLTRB(10, 9, 10, 9),
      decoration: BoxDecoration(
        color: active ? palette.sageSoft : palette.cardSoft,
        borderRadius: BorderRadius.circular(13),
        border: Border.all(
          color: active ? palette.sage.withValues(alpha: .5) : palette.line,
        ),
      ),
      child: Row(
        children: [
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 3),
            decoration: BoxDecoration(
              color: probe.candidate.kind == ServerEndpointKind.lan
                  ? palette.blueSoft
                  : palette.coralSoft,
              borderRadius: BorderRadius.circular(7),
            ),
            child: Text(
              probe.candidate.kind.shortLabel,
              style: TextStyle(
                fontSize: 9.5,
                fontWeight: FontWeight.w800,
                color: probe.candidate.kind == ServerEndpointKind.lan
                    ? palette.blueInk
                    : palette.coralInk,
              ),
            ),
          ),
          const SizedBox(width: 8),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  probe.candidate.url,
                  style: TextStyle(
                    fontSize: 11.5,
                    fontWeight: FontWeight.w600,
                    color: palette.ink,
                  ),
                ),
                Text(
                  active ? '当前使用' : probe.candidate.kind.description,
                  style: TextStyle(fontSize: 9.8, color: palette.muted),
                ),
              ],
            ),
          ),
          const SizedBox(width: 6),
          Text(
            reachable ? '${probe.latencyMs}ms' : (probe.error ?? '不可达'),
            style: TextStyle(
              fontSize: 10.2,
              fontWeight: FontWeight.w700,
              color: reachable ? palette.sageInk : palette.danger,
            ),
          ),
        ],
      ),
    );
  }

  Widget _backendPill(AppPalette palette, String label, String value) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 5),
      decoration: BoxDecoration(
        color: palette.cardSoft,
        borderRadius: BorderRadius.circular(999),
        border: Border.all(color: palette.line),
      ),
      child: Text(
        '$label · $value',
        style: TextStyle(
          fontSize: 10.2,
          fontWeight: FontWeight.w600,
          color: palette.inkSoft,
        ),
      ),
    );
  }

  String _backendLabel(String raw) {
    return switch (raw) {
      'sqlite' => 'SQLite',
      'postgres' => 'PostgreSQL',
      'none' => '无 Redis',
      'redis' => 'Redis',
      'local' => '本地',
      's3' => 'S3 兼容',
      _ => raw,
    };
  }

  Widget _monoLine(AppPalette palette, String label, String value) {
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        SizedBox(
          width: 92,
          child: Text(
            label,
            style: TextStyle(fontSize: 10.5, color: palette.muted),
          ),
        ),
        Expanded(
          child: SelectableText(
            value,
            style: TextStyle(
              fontSize: 10.8,
              height: 1.4,
              fontFamily: 'monospace',
              color: palette.inkSoft,
            ),
          ),
        ),
      ],
    );
  }
}

class _LanDiscoverySheet extends StatefulWidget {
  const _LanDiscoverySheet({required this.scanner});

  final LanDiscoveryScanner scanner;

  @override
  State<_LanDiscoverySheet> createState() => _LanDiscoverySheetState();
}

class _LanDiscoverySheetState extends State<_LanDiscoverySheet> {
  StreamSubscription<List<DiscoveredServer>>? _sub;
  List<DiscoveredServer> _servers = const [];
  bool _scanning = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    _startScan();
  }

  @override
  void dispose() {
    _sub?.cancel();
    super.dispose();
  }

  void _startScan() {
    _sub?.cancel();
    setState(() {
      _scanning = true;
      _error = null;
      _servers = const [];
    });
    _sub = widget.scanner.scan().listen(
      (list) {
        if (!mounted) return;
        setState(() => _servers = list);
      },
      onError: (_) {
        if (!mounted) return;
        setState(() {
          _scanning = false;
          _error = '局域网查找不可用，请确认已授予本地网络权限并连接家庭 Wi-Fi。';
        });
      },
      onDone: () {
        if (!mounted) return;
        setState(() => _scanning = false);
      },
    );
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return Container(
      decoration: BoxDecoration(
        color: palette.card,
        borderRadius: const BorderRadius.vertical(top: Radius.circular(26)),
      ),
      padding: const EdgeInsets.fromLTRB(20, 14, 20, 28),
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
            const SizedBox(height: 14),
            Row(
              children: [
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        '在同一 Wi-Fi 下查找',
                        style: TextStyle(
                          fontSize: 17.5,
                          fontWeight: FontWeight.w800,
                          color: palette.ink,
                        ),
                      ),
                      const SizedBox(height: 2),
                      Text(
                        _scanning
                            ? '正在扫描局域网中的家庭服务器…'
                            : (_servers.isEmpty
                                ? '未发现广播中的服务器'
                                : '发现 ${_servers.length} 台服务器，点击连接并校验身份'),
                        style: TextStyle(fontSize: 11.8, color: palette.muted),
                      ),
                    ],
                  ),
                ),
                if (_scanning)
                  const SizedBox(
                    width: 20,
                    height: 20,
                    child: CircularProgressIndicator(strokeWidth: 2.2),
                  )
                else
                  TextButton.icon(
                    onPressed: _startScan,
                    icon: const Icon(Icons.refresh_rounded, size: 17),
                    label: const Text('重新扫描'),
                  ),
              ],
            ),
            const SizedBox(height: 14),
            if (_error != null)
              Container(
                width: double.infinity,
                padding: const EdgeInsets.all(12),
                decoration: BoxDecoration(
                  color: palette.dangerSoft,
                  borderRadius: BorderRadius.circular(14),
                ),
                child: Text(
                  _error!,
                  style: TextStyle(
                    fontSize: 12,
                    color: palette.danger,
                    height: 1.5,
                  ),
                ),
              )
            else if (_servers.isEmpty && !_scanning)
              Container(
                width: double.infinity,
                padding: const EdgeInsets.all(14),
                decoration: BoxDecoration(
                  color: palette.cardSoft,
                  borderRadius: BorderRadius.circular(16),
                ),
                child: Text(
                  '请确认手机与家庭服务器连接在同一个路由器 Wi-Fi 下，且服务器未关闭局域网发现；'
                  '也可以直接扫描管理后台的连接二维码或手动输入地址。',
                  style: TextStyle(
                    fontSize: 12,
                    color: palette.muted,
                    height: 1.55,
                  ),
                ),
              )
            else
              ConstrainedBox(
                constraints: const BoxConstraints(maxHeight: 280),
                child: ListView.separated(
                  shrinkWrap: true,
                  itemCount: _servers.length,
                  separatorBuilder: (_, __) => const SizedBox(height: 8),
                  itemBuilder: (_, index) {
                    final server = _servers[index];
                    return AppCard(
                      padding: const EdgeInsets.fromLTRB(12, 11, 12, 11),
                      onTap: () => Navigator.of(context).pop(server),
                      child: Row(
                        children: [
                          SoftIcon(
                            icon: Icons.dns_rounded,
                            background: palette.blueSoft,
                            foreground: palette.blueInk,
                            size: 38,
                          ),
                          const SizedBox(width: 11),
                          Expanded(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Text(
                                  server.name,
                                  style: TextStyle(
                                    fontSize: 14,
                                    fontWeight: FontWeight.w700,
                                    color: palette.ink,
                                  ),
                                ),
                                const SizedBox(height: 2),
                                Text(
                                  server.baseUrl,
                                  style: TextStyle(
                                    fontSize: 11,
                                    fontFamily: 'monospace',
                                    color: palette.muted,
                                  ),
                                ),
                              ],
                            ),
                          ),
                          Icon(
                            Icons.chevron_right_rounded,
                            color: palette.muted2,
                            size: 20,
                          ),
                        ],
                      ),
                    );
                  },
                ),
              ),
          ],
        ),
      ),
    );
  }
}
