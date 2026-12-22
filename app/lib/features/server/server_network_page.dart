import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';

import 'package:dear_baby/core/config/server_profile.dart';
import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/network/server_certificate.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/features/server/certificate_widgets.dart';
import 'package:dear_baby/features/server/server_connect_page.dart';

/// Server profile / LAN-WAN status page reachable from the login page and
/// Settings. Shows candidate addresses, reachability and saved profiles.
class ServerNetworkPage extends StatefulWidget {
  const ServerNetworkPage({super.key});

  @override
  State<ServerNetworkPage> createState() => _ServerNetworkPageState();
}

class _ServerNetworkPageState extends State<ServerNetworkPage> {
  bool _busy = false;

  Future<void> _refresh() async {
    final store = StoreProvider.read(context);
    setState(() => _busy = true);
    try {
      await store.refreshActiveServer();
      if (mounted) showToast(context, '地址检测完成');
    } catch (_) {
      if (mounted) {
        showToast(context, store.serverConnectionError ?? '检测失败，请稍后重试');
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _openConnect() async {
    final changed = await Navigator.of(context).push<bool>(
      MaterialPageRoute(builder: (_) => const ServerConnectPage()),
    );
    if (!mounted || changed != true) return;
    final store = StoreProvider.read(context);
    showToast(context, '已保存 ${store.serverProfile?.displayName ?? '家庭服务器'}');
  }

  Future<void> _select(ServerProfile profile) async {
    final store = StoreProvider.read(context);
    setState(() => _busy = true);
    try {
      await store.selectServer(profile.serverId);
      if (mounted) showToast(context, '已切换到 ${profile.displayName}');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _remove(ServerProfile profile) async {
    final store = StoreProvider.read(context);
    final confirmed = await showConfirmDialog(
      context,
      title: '移除服务器档案？',
      message: '将清除本机保存的「${profile.displayName}」登录凭据与离线缓存，'
          '服务器上的家庭数据不会删除。',
      confirmText: '移除',
      danger: true,
    );
    if (!confirmed) return;
    await store.removeServer(profile.serverId);
    if (mounted) showToast(context, '已移除服务器档案');
  }

  Future<void> _openSetup() async {
    final store = StoreProvider.read(context);
    final url = store.activeSetupUrl;
    final uri = Uri.tryParse(url);
    if (uri == null) return;
    if (!await launchUrl(uri, mode: LaunchMode.externalApplication)) {
      if (mounted) showToast(context, '无法打开浏览器，请复制地址后手动访问');
    }
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final store = StoreProvider.of(context);
    final profile = store.serverProfile;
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
                    onTap: () => Navigator.of(context).pop(),
                  ),
                  const SizedBox(width: 4),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          '服务器与网络',
                          style: TextStyle(
                            fontSize: 22,
                            fontWeight: FontWeight.w700,
                            color: palette.ink,
                          ),
                        ),
                        Text(
                          '局域网优先，失败时自动回退公网',
                          style: TextStyle(fontSize: 11.5, color: palette.muted),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
            ),
            Expanded(
              child: profile == null
                  ? _emptyState(palette)
                  : ListView(
                      padding: const EdgeInsets.fromLTRB(16, 10, 16, 28),
                      children: [
                        if (store.certificateError != null) ...[
                          _certificateBlockerCard(palette, store),
                          const SizedBox(height: 12),
                        ] else if (store.hasUnverifiedCertificateEndpoint) ...[
                          _riskStrip(palette),
                          const SizedBox(height: 12),
                        ],
                        _profileCard(palette, store, profile),
                        _httpsCertCard(palette, store),
                        if (store.serverSetupRequired) ...[
                          const SizedBox(height: 12),
                          _setupBanner(palette, store),
                        ],
                        const SizedBox(height: 16),
                        Row(
                          children: [
                            Text(
                              '候选地址',
                              style: TextStyle(
                                fontSize: 13,
                                fontWeight: FontWeight.w700,
                                color: palette.muted,
                              ),
                            ),
                            const Spacer(),
                            if (store.serverProbing || _busy)
                              Text(
                                '检测中…',
                                style: TextStyle(
                                    fontSize: 10.5, color: palette.muted),
                              ),
                          ],
                        ),
                        const SizedBox(height: 8),
                        ..._candidateRows(palette, store, profile),
                        const SizedBox(height: 18),
                        _otherProfiles(palette, store, profile),
                        const SizedBox(height: 16),
                        SizedBox(
                          width: double.infinity,
                          child: OutlinedButton.icon(
                            onPressed: _busy ? null : _openConnect,
                            icon: const Icon(Icons.add_link_rounded, size: 18),
                            label: const Text('添加或连接另一台服务器'),
                          ),
                        ),
                        const SizedBox(height: 10),
                        Text(
                          '地址切换只认稳定的服务器编号；不一致时会立即阻断并保留原连接。'
                          '客户端不会展示存储桶、对象键或任何密钥。',
                          style: TextStyle(
                            fontSize: 10.8,
                            height: 1.55,
                            color: palette.muted2,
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

  Widget _emptyState(AppPalette palette) {
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(28),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            SoftIcon(
              icon: Icons.dns_outlined,
              background: palette.coralSoft,
              foreground: palette.coralInk,
              size: 64,
            ),
            const SizedBox(height: 16),
            Text(
              '还没有连接家庭服务器',
              style: TextStyle(
                fontSize: 17,
                fontWeight: FontWeight.w800,
                color: palette.ink,
              ),
            ),
            const SizedBox(height: 6),
            Text(
              '扫描管理后台的连接二维码，或手动输入服务器地址。',
              textAlign: TextAlign.center,
              style: TextStyle(fontSize: 12.5, color: palette.muted, height: 1.5),
            ),
            const SizedBox(height: 18),
            FilledButton(
              onPressed: _openConnect,
              child: const Text('连接家庭服务器'),
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _approveBlockedCertificate() async {
    final store = StoreProvider.read(context);
    final error = store.certificateError;
    if (error == null || _busy) return;
    final changed = error.isFingerprintChanged;
    final confirmed = await showCertificateRiskConfirm(
      context,
      title: changed ? '重新信任新指纹？' : '跳过 HTTPS 证书校验？',
      confirmText: changed ? '核对后重新信任新指纹' : '仍然跳过证书校验',
      message: changed
          ? '请确认已在管理后台「系统设置」中核对新指纹。确认后仅对当前'
              '地址更新指纹信任，不影响公网连接。'
          : '这将允许中间人读取登录令牌、健康记录、相册和上传内容。'
              '仅对当前地址的这枚证书指纹恢复信任，不影响公网连接。',
    );
    if (!confirmed || !mounted) return;
    setState(() => _busy = true);
    try {
      await store.approveCertificateForActiveServer();
      if (mounted) showToast(context, '已信任当前端点证书，正在重新连接');
    } catch (_) {
      if (mounted) {
        showToast(context, store.serverConnectionError ?? '重新连接失败，请稍后重试');
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _disableSkipVerification(String origin) async {
    final store = StoreProvider.read(context);
    if (_busy) return;
    setState(() => _busy = true);
    try {
      // Closing the pin re-probes immediately: a self-signed endpoint blocks
      // again instead of being relabeled as system-trusted.
      await store.disableCertificatePin(origin);
      if (mounted) showToast(context, '已关闭跳过校验，连接已按系统证书校验重新检测');
    } on ServerCertificateUntrustedException {
      if (mounted) showToast(context, 'HTTPS 证书不受信任，已阻断连接');
    } catch (_) {
      if (mounted) {
        showToast(context, store.serverConnectionError ?? '重新检测失败，请稍后重试');
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Widget _riskStrip(AppPalette palette) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
      decoration: BoxDecoration(
        color: palette.amberSoft,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: palette.amber.withValues(alpha: .5)),
      ),
      child: Row(
        children: [
          Icon(Icons.warning_amber_rounded, size: 18, color: palette.amberInk),
          const SizedBox(width: 8),
          Expanded(
            child: Text(
              '当前连接未校验证书 · 仅信任此端点指纹（不影响公网连接）',
              style: TextStyle(
                fontSize: 12,
                fontWeight: FontWeight.w700,
                color: palette.amberInk,
                height: 1.45,
              ),
            ),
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

  Widget _certificateBlockerCard(AppPalette palette, AppStore store) {
    final error = store.certificateError!;
    final cert = error.certificate;
    final changed = error.isFingerprintChanged;
    return Container(
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: changed ? palette.dangerSoft : palette.amberSoft,
        borderRadius: BorderRadius.circular(20),
        border: Border.all(
          color: (changed ? palette.danger : palette.amber)
              .withValues(alpha: .5),
        ),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const CertificateWarningArt(),
          const SizedBox(height: 12),
          Text(
            changed ? '服务器证书已变更' : 'HTTPS 证书不受信任',
            style: TextStyle(
              fontSize: 17,
              fontWeight: FontWeight.w800,
              color: changed ? palette.danger : palette.ink,
            ),
          ),
          const SizedBox(height: 8),
          Text(
            changed
                ? '这台服务器返回的证书指纹与你上次信任的记录不一致。可能是'
                    '服务器更换了证书，也可能是网络拦截；请先在管理后台核对'
                    '新指纹。在确认前，连接已阻断。'
                : '连接被证书校验阻止。请对照管理后台「系统设置」中的证书'
                    '指纹核对后再决定；系统不会自动跳过校验。',
            style: TextStyle(fontSize: 12.5, height: 1.6, color: palette.inkSoft),
          ),
          const SizedBox(height: 14),
          if (changed) ...[
            _fingerprintBlock(
              palette,
              '上次信任的旧指纹',
              formatCertificateFingerprint(error.expectedFingerprint ?? ''),
            ),
            const SizedBox(height: 10),
            _fingerprintBlock(
              palette,
              '本次收到的新指纹',
              cert.formattedFingerprint,
            ),
          ] else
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
                  onPressed: _busy ? null : _refresh,
                  style: FilledButton.styleFrom(
                    minimumSize: const Size(0, 48),
                  ),
                  child: const Text('返回检查'),
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: OutlinedButton(
                  onPressed: _busy ? null : _approveBlockedCertificate,
                  style: OutlinedButton.styleFrom(
                    minimumSize: const Size(0, 48),
                  ),
                  child: Text(changed ? '核对后重新信任新指纹' : '了解风险并继续'),
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }

  Widget _httpsCertCard(AppPalette palette, AppStore store) {
    final url = store.activeServerBaseUrl;
    final uri = Uri.tryParse(url);
    // Plain HTTP has no HTTPS certificate to show; never fabricate one.
    if (uri == null || uri.scheme != 'https') {
      return const SizedBox.shrink();
    }
    final pin = store.activeCertificatePin;
    final cert = store.activeCertificate;
    // A callback-accepted certificate is never "system trusted", even before
    // the corresponding pin has been persisted.
    final unverified = pin != null ||
        (cert != null &&
            store.tlsPolicy.wasAcceptedViaCallback(url, cert.fingerprint));
    return Column(
      children: [
        const SizedBox(height: 12),
        Container(
          width: double.infinity,
          padding: const EdgeInsets.all(16),
          decoration: BoxDecoration(
            color: palette.card,
            borderRadius: BorderRadius.circular(20),
            border: Border.all(color: palette.line),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  Text(
                    'HTTPS 证书',
                    style: TextStyle(
                      fontSize: 15,
                      fontWeight: FontWeight.w800,
                      color: palette.ink,
                    ),
                  ),
                  const Spacer(),
                  if (unverified)
                    const UnverifiedCertificateBadge()
                  else
                    Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Icon(Icons.verified_user_outlined,
                            size: 15, color: palette.sageInk),
                        const SizedBox(width: 4),
                        Text(
                          '系统可信',
                          style: TextStyle(
                            fontSize: 11.5,
                            fontWeight: FontWeight.w800,
                            color: palette.sageInk,
                          ),
                        ),
                      ],
                    ),
                ],
              ),
              const SizedBox(height: 12),
              if (cert != null) ...[
                CertificateInfoRows(certificate: cert),
                const SizedBox(height: 14),
                if (pin != null) ...[
                  Row(
                    children: [
                      Expanded(
                        child: OutlinedButton.icon(
                          onPressed: _busy
                              ? null
                              : () =>
                                  showCertificateDetailsSheet(context, cert),
                          icon: const Icon(Icons.shield_outlined, size: 17),
                          label: const Text('查看证书详情'),
                          style: OutlinedButton.styleFrom(
                            minimumSize: const Size(0, 48),
                          ),
                        ),
                      ),
                      const SizedBox(width: 10),
                      Expanded(
                        child: FilledButton.icon(
                          onPressed: _busy
                              ? null
                              : () => _disableSkipVerification(url),
                          icon: const Icon(Icons.verified_user_outlined, size: 17),
                          label: const Text('关闭跳过校验'),
                          style: FilledButton.styleFrom(
                            minimumSize: const Size(0, 48),
                            backgroundColor: palette.sageInk,
                          ),
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 8),
                  Text(
                    '公网 WAN 端点仍使用系统证书校验，不受此内网指纹影响。',
                    style: TextStyle(
                      fontSize: 11.5,
                      height: 1.5,
                      color: palette.muted,
                    ),
                  ),
                ],
              ] else
                Text(
                  '当前端点通过系统证书链校验。',
                  style: TextStyle(
                    fontSize: 12,
                    height: 1.5,
                    color: palette.muted,
                  ),
                ),
            ],
          ),
        ),
      ],
    );
  }

  Widget _profileCard(
    AppPalette palette,
    AppStore store,
    ServerProfile profile,
  ) {
    final activeUrl = store.activeServerBaseUrl;
    final uri = Uri.tryParse(activeUrl);
    final insecure = uri != null && uri.scheme == 'http';
    return Container(
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: palette.card,
        borderRadius: BorderRadius.circular(22),
        border: Border.all(color: palette.line),
        boxShadow: [
          BoxShadow(
            color: palette.shadow,
            blurRadius: 18,
            offset: const Offset(0, 6),
          ),
        ],
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              if (store.certificateError != null)
                SoftIcon(
                  icon: Icons.warning_amber_rounded,
                  background: palette.amberSoft,
                  foreground: palette.danger,
                  size: 44,
                )
              else if (store.hasUnverifiedCertificateEndpoint)
                SoftIcon(
                  icon: Icons.shield_outlined,
                  background: palette.amberSoft,
                  foreground: palette.amberInk,
                  size: 44,
                )
              else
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
                      profile.displayName.isEmpty
                          ? '家庭服务器'
                          : profile.displayName,
                      style: TextStyle(
                        fontSize: 16.5,
                        fontWeight: FontWeight.w800,
                        color: palette.ink,
                      ),
                    ),
                    Text(
                      store.serverConnectionLabel,
                      style: TextStyle(
                        fontSize: 11.2,
                        color: store.serverConnectionError != null
                            ? palette.danger
                            : palette.muted,
                      ),
                    ),
                  ],
                ),
              ),
              _statusDot(palette, store),
            ],
          ),
          const SizedBox(height: 12),
          _line(palette, '服务器编号', profile.serverId),
          const SizedBox(height: 5),
          _line(palette, '当前地址', activeUrl.isEmpty ? '尚未检测' : activeUrl),
          if (insecure) ...[
            const SizedBox(height: 9),
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 6),
              decoration: BoxDecoration(
                color: palette.amberSoft,
                borderRadius: BorderRadius.circular(10),
              ),
              child: Text(
                '内网直连 · 非加密',
                style: TextStyle(
                  fontSize: 11.5,
                  fontWeight: FontWeight.w700,
                  color: palette.amberInk,
                ),
              ),
            ),
            const SizedBox(height: 7),
            Text(
              '此连接使用内网 HTTP，不适用 HTTPS 证书校验；不要在公共 Wi-Fi 下输入密码。',
              style: TextStyle(
                fontSize: 11.5,
                height: 1.5,
                color: palette.amberInk,
              ),
            ),
          ],
          if (store.serverConnectionError != null) ...[
            const SizedBox(height: 10),
            Text(
              store.serverConnectionError!,
              style: TextStyle(
                fontSize: 11.5,
                color: palette.danger,
                height: 1.5,
              ),
            ),
          ],
          const SizedBox(height: 12),
          Row(
            children: [
              Expanded(
                child: OutlinedButton.icon(
                  onPressed: _busy ? null : _refresh,
                  icon: const Icon(Icons.radar_rounded, size: 17),
                  label: Text(_busy ? '检测中…' : '重新检测'),
                ),
              ),
              const SizedBox(width: 9),
              Expanded(
                child: FilledButton.icon(
                  onPressed: _busy ? null : _openConnect,
                  icon: const Icon(Icons.sync_alt_rounded, size: 17),
                  label: const Text('更换服务器'),
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }

  Widget _statusDot(AppPalette palette, AppStore store) {
    final error = store.serverConnectionError;
    final color = error != null
        ? palette.danger
        : (store.serverProbing ? palette.amber : palette.sage);
    return Container(
      width: 10,
      height: 10,
      decoration: BoxDecoration(
        color: color,
        shape: BoxShape.circle,
        boxShadow: [
          BoxShadow(color: color.withValues(alpha: .35), blurRadius: 8),
        ],
      ),
    );
  }

  Widget _setupBanner(AppPalette palette, AppStore store) {
    return Container(
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: palette.amberSoft,
        borderRadius: BorderRadius.circular(18),
        border: Border.all(color: palette.amber.withValues(alpha: .4)),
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
            '请在浏览器打开设置地址，完成后返回这里重新检测。',
            style: TextStyle(
              fontSize: 11.8,
              height: 1.5,
              color: palette.inkSoft,
            ),
          ),
          const SizedBox(height: 10),
          SizedBox(
            width: double.infinity,
            child: FilledButton(
              onPressed: _openSetup,
              child: const Text('打开设置页面'),
            ),
          ),
        ],
      ),
    );
  }

  List<Widget> _candidateRows(
    AppPalette palette,
    AppStore store,
    ServerProfile profile,
  ) {
    final probes = store.serverProbes;
    if (probes.isEmpty) {
      return profile.candidates
          .map((candidate) => _candidateRow(
                palette,
                kind: candidate.kind,
                url: candidate.url,
                state: '尚未检测',
                ok: null,
              ))
          .toList(growable: false);
    }
    return probes
        .map((probe) => _candidateRow(
              palette,
              kind: probe.candidate.kind,
              url: probe.candidate.url,
              state: probe.reachable
                  ? '${probe.latencyMs}ms'
                  : (probe.error ?? '不可达'),
              ok: probe.reachable,
              active: probe.candidate.url == store.activeServerBaseUrl,
            ))
        .toList(growable: false);
  }

  Widget _candidateRow(
    AppPalette palette, {
    required ServerEndpointKind kind,
    required String url,
    required String state,
    required bool? ok,
    bool active = false,
  }) {
    return Container(
      margin: const EdgeInsets.only(bottom: 8),
      padding: const EdgeInsets.fromLTRB(11, 10, 11, 10),
      decoration: BoxDecoration(
        color: active ? palette.sageSoft : palette.card,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(
          color: active ? palette.sage.withValues(alpha: .5) : palette.line,
        ),
      ),
      child: Row(
        children: [
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 3),
            decoration: BoxDecoration(
              color: kind == ServerEndpointKind.lan
                  ? palette.blueSoft
                  : palette.coralSoft,
              borderRadius: BorderRadius.circular(7),
            ),
            child: Text(
              kind.shortLabel,
              style: TextStyle(
                fontSize: 9.5,
                fontWeight: FontWeight.w800,
                color: kind == ServerEndpointKind.lan
                    ? palette.blueInk
                    : palette.coralInk,
              ),
            ),
          ),
          const SizedBox(width: 9),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  url,
                  style: TextStyle(
                    fontSize: 11.5,
                    fontWeight: FontWeight.w600,
                    color: palette.ink,
                  ),
                ),
                Text(
                  active ? '当前使用' : kind.description,
                  style: TextStyle(fontSize: 9.8, color: palette.muted),
                ),
              ],
            ),
          ),
          Text(
            state,
            style: TextStyle(
              fontSize: 10.2,
              fontWeight: FontWeight.w700,
              color: ok == true
                  ? palette.sageInk
                  : (ok == false ? palette.danger : palette.muted2),
            ),
          ),
        ],
      ),
    );
  }

  Widget _otherProfiles(
    AppPalette palette,
    AppStore store,
    ServerProfile active,
  ) {
    final others =
        store.serverProfiles.where((p) => p.serverId != active.serverId).toList();
    if (others.isEmpty) return const SizedBox.shrink();
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          '其他服务器档案',
          style: TextStyle(
            fontSize: 13,
            fontWeight: FontWeight.w700,
            color: palette.muted,
          ),
        ),
        const SizedBox(height: 8),
        for (final profile in others)
          Container(
            margin: const EdgeInsets.only(bottom: 8),
            decoration: BoxDecoration(
              color: palette.card,
              borderRadius: BorderRadius.circular(14),
              border: Border.all(color: palette.line),
            ),
            child: ListTile(
              onTap: _busy ? null : () => _select(profile),
              leading: SoftIcon(
                icon: Icons.dns_outlined,
                background: palette.cardSoft,
                foreground: palette.inkSoft,
                size: 38,
              ),
              title: Text(
                profile.displayName.isEmpty ? '家庭服务器' : profile.displayName,
                style: TextStyle(
                  fontSize: 13.5,
                  fontWeight: FontWeight.w600,
                  color: palette.ink,
                ),
              ),
              subtitle: Text(
                profile.serverId,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  fontSize: 10.5,
                  fontFamily: 'monospace',
                  color: palette.muted,
                ),
              ),
              trailing: IconButton(
                onPressed: _busy ? null : () => _remove(profile),
                tooltip: '移除档案',
                icon: Icon(Icons.delete_outline_rounded,
                    color: palette.muted, size: 20),
              ),
            ),
          ),
      ],
    );
  }

  Widget _line(AppPalette palette, String label, String value) {
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        SizedBox(
          width: 76,
          child: Text(
            label,
            style: TextStyle(fontSize: 10.5, color: palette.muted),
          ),
        ),
        Expanded(
          child: SelectableText(
            value,
            style: TextStyle(
              fontSize: 11,
              height: 1.45,
              fontFamily: 'monospace',
              color: palette.inkSoft,
            ),
          ),
        ),
      ],
    );
  }
}
