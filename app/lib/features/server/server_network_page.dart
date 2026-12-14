import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';

import 'package:dear_baby/core/config/server_profile.dart';
import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/widgets/common.dart';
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
                  IconButton(
                    onPressed: _busy ? null : _refresh,
                    tooltip: '重新检测',
                    icon: Icon(Icons.refresh_rounded, color: palette.coralInk),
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
                        _profileCard(palette, store, profile),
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
                          '地址切换只认稳定的 server_id；不一致时会立即阻断并保留原连接。'
                          '客户端不会展示 Bucket、object_key 或任何密钥。',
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
          _line(palette, 'server_id', profile.serverId),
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
                  fontSize: 10.5,
                  fontWeight: FontWeight.w700,
                  color: palette.amberInk,
                ),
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
