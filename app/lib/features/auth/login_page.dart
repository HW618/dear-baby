import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter/material.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/quick_actions.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/features/auth/qr_invite_scanner.dart';
import 'package:dear_baby/features/server/certificate_widgets.dart';
import 'package:dear_baby/features/server/server_connect_page.dart';
import 'package:dear_baby/features/server/server_network_page.dart';

enum _LoginMode { admin, family, link }

class LoginPage extends StatefulWidget {
  const LoginPage({super.key});

  @override
  State<LoginPage> createState() => _LoginPageState();
}

class _LoginPageState extends State<LoginPage> {
  _LoginMode _mode = _LoginMode.admin;
  final _email = TextEditingController();
  final _password = TextEditingController();
  final _familyId = TextEditingController();
  final _memberName = TextEditingController();
  final _link = TextEditingController();
  final _captchaCode = TextEditingController();
  String? _error;
  bool _busy = false;
  bool _initializedDefaults = false;
  bool _captchaRequired = false;
  bool _captchaLoading = false;
  String? _captchaId;
  String? _captchaImageDataUrl;
  _RegisterDraft? _registerDraft;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (!_initializedDefaults) {
      _initializedDefaults = true;
      final store = StoreProvider.read(context);
      if (store.isDemoMode && _familyId.text.isEmpty) {
        _familyId.text = store.family.id.isNotEmpty ? store.family.id : '628413';
      }
      if (store.isOnlineMode) {
        store.fetchRegistrationPolicy();
      }
    }
  }

  @override
  void dispose() {
    _email.dispose();
    _password.dispose();
    _familyId.dispose();
    _memberName.dispose();
    _link.dispose();
    _captchaCode.dispose();
    super.dispose();
  }

  Future<void> _refreshCaptcha(AppStore store) async {
    if (!store.isOnlineMode) return;
    setState(() => _captchaLoading = true);
    try {
      final res = await store.fetchPublicCaptcha();
      if (!mounted || res == null) return;
      setState(() {
        _captchaRequired = true;
        _captchaId = res.captchaId;
        _captchaImageDataUrl = res.imageDataUrl;
        _captchaCode.clear();
        _captchaLoading = false;
      });
    } catch (_) {
      if (!mounted) return;
      setState(() => _captchaLoading = false);
    }
  }

  Uint8List? _decodeCaptchaBytes(String? dataUrl) {
    if (dataUrl == null || dataUrl.isEmpty) return null;
    final idx = dataUrl.indexOf('base64,');
    if (idx < 0) return null;
    try {
      return base64Decode(dataUrl.substring(idx + 7));
    } catch (_) {
      return null;
    }
  }

  Future<void> _submit() async {
    final store = StoreProvider.read(context);
    setState(() {
      _error = null;
      _busy = true;
    });

    if (store.isDemoMode) {
      await _submitDemo(store);
      return;
    }

    try {
      switch (_mode) {
        case _LoginMode.admin:
          final email = _email.text.trim();
          if (!email.contains('@')) {
            setState(() {
              _error = '请输入有效的管理员邮箱';
              _busy = false;
            });
            return;
          }
          if (_password.text.length < 6) {
            setState(() {
              _error = '密码至少 6 位';
              _busy = false;
            });
            return;
          }
          if (_captchaRequired &&
              (_captchaId == null || _captchaCode.text.trim().length != 4)) {
            setState(() {
              _error = '请输入 4 位图形验证码';
              _busy = false;
            });
            if (_captchaId == null) unawaited(_refreshCaptcha(store));
            return;
          }
          await store.loginWithFamily(
            username: email,
            password: _password.text,
            captchaId: _captchaRequired ? _captchaId : null,
            captchaCode: _captchaRequired ? _captchaCode.text.trim() : null,
          );
          break;
        case _LoginMode.family:
          final famId = _familyId.text.trim();
          final trimmedName = _memberName.text.trim();
          if (!_isValidFamilyCodeFormat(famId)) {
            setState(() {
              _error = '家庭 ID 须为 6–20 位字母、数字或下划线，且至少包含 1 个字母或数字';
              _busy = false;
            });
            return;
          }
          if (trimmedName.length < 2 || trimmedName.length > 12) {
            setState(() {
              _error = '家庭成员称呼需为 2–12 个字';
              _busy = false;
            });
            return;
          }
          if (_password.text.length < 6) {
            setState(() {
              _error = '密码至少 6 位';
              _busy = false;
            });
            return;
          }
          if (_captchaRequired &&
              (_captchaId == null || _captchaCode.text.trim().length != 4)) {
            setState(() {
              _error = '请输入 4 位图形验证码';
              _busy = false;
            });
            if (_captchaId == null) unawaited(_refreshCaptcha(store));
            return;
          }
          await store.loginWithFamily(
            familyCode: famId,
            username: trimmedName,
            password: _password.text,
            captchaId: _captchaRequired ? _captchaId : null,
            captchaCode: _captchaRequired ? _captchaCode.text.trim() : null,
          );
          break;
        case _LoginMode.link:
          final linkText = _link.text.trim();
          if (linkText.isEmpty) {
            setState(() {
              _error = '请粘贴管理员发给你的邀请链接或口令';
              _busy = false;
            });
            return;
          }
          await store.loginWithInvite(linkText);
          break;
      }
      if (!mounted) return;
      setState(() => _busy = false);
    } on ApiException catch (e) {
      if (!mounted) return;
      final needCaptcha = e.isCaptchaRequired || _captchaRequired;
      setState(() {
        _error = e.message;
        _busy = false;
        if (e.isCaptchaRequired) {
          _captchaRequired = true;
        }
      });
      if (needCaptcha && _mode != _LoginMode.link) {
        unawaited(_refreshCaptcha(store));
      }
    } catch (_) {
      if (!mounted) return;
      setState(() {
        _error = '登录失败，请检查网络连接或服务配置';
        _busy = false;
      });
    }
  }

  Future<void> _submitDemo(AppStore store) async {
    await Future<void>.delayed(const Duration(milliseconds: 380));
    if (!mounted) return;

    String? error;
    String member = '妈妈';
    String role = '管理员';

    switch (_mode) {
      case _LoginMode.admin:
        if (!_email.text.trim().contains('@')) {
          error = '请输入有效的管理员邮箱';
        } else if (_password.text.length < 6) {
          error = '密码至少 6 位';
        }
        break;
      case _LoginMode.family:
        final famId = _familyId.text.trim();
        final trimmedName = _memberName.text.trim();
        if (!_isValidFamilyCodeFormat(famId)) {
          error = '家庭 ID 须为 6–20 位字母、数字或下划线，且至少包含 1 个字母或数字';
        } else if (trimmedName.length < 2 || trimmedName.length > 12) {
          error = '家庭成员称呼需为 2–12 个字';
        } else if (_password.text.length < 6) {
          error = '密码至少 6 位';
        } else if (famId.toLowerCase() != store.family.id.toLowerCase()) {
          error = '家庭 ID 不正确，请向管理员核对';
        } else {
          member = _memberName.text.trim();
          final existing =
              store.members.where((item) => item.name == member).toList();
          if (existing.isNotEmpty) {
            if (existing.first.status == 'disabled') {
              error = '该成员已停用，请联系管理员恢复';
            } else {
              role = existing.first.role;
            }
          } else {
            role = '记录者';
          }
        }
        break;
      case _LoginMode.link:
        final linkText = _link.text.trim();
        if (linkText.isEmpty) {
          error = '请粘贴管理员发给你的邀请链接或口令';
        } else {
          final matched = store.members
              .where((item) => linkText.contains(item.name))
              .toList();
          if (matched.isNotEmpty) {
            if (matched.first.status == 'disabled') {
              error = '该成员已停用，请联系管理员恢复';
            } else {
              member = matched.first.name;
              role = matched.first.role;
            }
          } else {
            final pending = store.members
                .where((item) => item.status != 'disabled' && !item.isSelf)
                .toList();
            if (pending.isNotEmpty) {
              member = pending.first.name;
              role = pending.first.role;
            } else {
              member = '奶奶';
              role = '记录者';
            }
          }
        }
        break;
    }

    if (error != null) {
      setState(() {
        _error = error;
        _busy = false;
      });
      return;
    }

    await store.loginAs(memberName: member, role: role);
  }

  void _clearError() {
    if (_error != null) {
      setState(() => _error = null);
    }
  }

  void _switchMode(_LoginMode mode) {
    setState(() {
      _mode = mode;
      _error = null;
    });
  }

  Future<void> _openRegisterSheet(BuildContext context, AppStore store) async {
    await showAppSheet(
      context,
      _RegisterFamilySheet(
        policy: store.registrationPolicy,
        initialDraft: _registerDraft,
        onSaveDraft: (draft) => _registerDraft = draft,
        onClearDraft: () => _registerDraft = null,
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final store = StoreProvider.of(context);
    return Scaffold(
      body: Stack(
        children: [
          Positioned(
            top: -130,
            right: -90,
            child: _Orb(size: 300, color: palette.coralSoft.withValues(alpha: .8)),
          ),
          Positioned(
            top: 150,
            left: -110,
            child: _Orb(size: 240, color: palette.sageSoft.withValues(alpha: .7)),
          ),
          SafeArea(
            child: SingleChildScrollView(
              padding: const EdgeInsets.fromLTRB(22, 14, 22, 24),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  _Brand(palette: palette),
                  const SizedBox(height: 18),
                  const Center(child: LoginHeroArt(size: 150)),
                  const SizedBox(height: 14),
                  Text(
                    '把每一次成长，\n轻轻记下。',
                    style: TextStyle(
                      fontSize: 28,
                      height: 1.3,
                      fontWeight: FontWeight.w800,
                      letterSpacing: -.3,
                      color: palette.ink,
                    ),
                  ),
                  const SizedBox(height: 8),
                  Text(
                    store.isOnlineMode
                        ? '和家人一起照顾宝宝的每一天。喂养、睡眠、疫苗和那些微小又重要的瞬间，都在这里。'
                        : '和家人一起照顾${store.baby.name}的每一天。喂养、睡眠、疫苗和那些微小又重要的瞬间，都在这里。',
                    style: TextStyle(
                      fontSize: 14,
                      height: 1.7,
                      color: palette.muted,
                    ),
                  ),
                  const SizedBox(height: 16),
                  _loginCard(palette, store),
                  const SizedBox(height: 10),
                  Center(
                    child: Text(
                      store.isOnlineMode
                          ? '亲亲宝贝 · 多端实时协同与离线队列同步'
                          : '本地演示版 · 家庭数据仅保存在本机，不会上传服务器',
                      style: TextStyle(fontSize: 11.5, color: palette.muted2),
                    ),
                  ),
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }

  Future<void> _openQrJoinFlow(AppStore store) async {
    await showQrInviteJoinFlow(context, store: store);
  }

  Widget _serverEntry(AppPalette palette, AppStore store) {
    final profile = store.serverProfile;
    final connected = profile != null;
    final isDark = Theme.of(context).brightness == Brightness.dark;
    return Material(
      color: Colors.transparent,
      child: InkWell(
        onTap: () async {
          final changed = await Navigator.of(context).push<bool>(
            MaterialPageRoute(
              builder: (_) => connected
                  ? const ServerNetworkPage()
                  : const ServerConnectPage(),
            ),
          );
          if (!mounted || changed != true) return;
          showToast(
            context,
            '已连接 ${store.serverProfile?.displayName ?? '家庭服务器'}',
          );
        },
        borderRadius: BorderRadius.circular(17),
        child: Container(
          constraints: const BoxConstraints(minHeight: 58),
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
          decoration: BoxDecoration(
            color: isDark
                ? palette.cardSoft
                : (connected ? palette.sageSoft : palette.cardSoft),
            borderRadius: BorderRadius.circular(17),
            border: Border.all(
              color: connected
                  ? palette.sage.withValues(alpha: .4)
                  : palette.line,
            ),
          ),
          child: Row(
            children: [
              Container(
                width: 38,
                height: 38,
                decoration: BoxDecoration(
                  color: connected ? palette.sage : palette.coral,
                  borderRadius: BorderRadius.circular(13),
                ),
                child: Icon(
                  connected ? Icons.dns_rounded : Icons.link_rounded,
                  size: 20,
                  color: const Color(0xFFFFF9F2),
                ),
              ),
              const SizedBox(width: 11),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      connected
                          ? (profile.displayName.isEmpty
                              ? '家庭服务器'
                              : profile.displayName)
                          : '连接家庭服务器',
                      style: TextStyle(
                        fontSize: 13.5,
                        fontWeight: FontWeight.w800,
                        color: palette.ink,
                      ),
                    ),
                    const SizedBox(height: 2),
                    Text(
                      connected
                          ? store.serverConnectionLabel
                          : '扫码或手动输入地址，连接你们家的私有服务器',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        fontSize: 11,
                        height: 1.4,
                        color: store.hasUnverifiedCertificateEndpoint
                            ? palette.amberInk
                            : (connected ? palette.sageInk : palette.muted),
                      ),
                    ),
                    if (store.hasUnverifiedCertificateEndpoint) ...[
                      const SizedBox(height: 5),
                      const Align(
                        alignment: Alignment.centerLeft,
                        child: UnverifiedCertificateBadge(),
                      ),
                    ],
                  ],
                ),
              ),
              const SizedBox(width: 6),
              Icon(
                Icons.chevron_right_rounded,
                size: 18,
                color: connected ? palette.sageInk : palette.coralInk,
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _scanInviteEntry(AppPalette palette, AppStore store) {
    final isDark = Theme.of(context).brightness == Brightness.dark;
    return Material(
      color: Colors.transparent,
      child: InkWell(
        onTap: () => _openQrJoinFlow(store),
        borderRadius: BorderRadius.circular(17),
        child: Container(
          constraints: const BoxConstraints(minHeight: 58),
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
          decoration: BoxDecoration(
            gradient: isDark
                ? null
                : LinearGradient(
                    begin: Alignment.topLeft,
                    end: Alignment.bottomRight,
                    colors: [palette.coralSoft, const Color(0xFFFFF4E9)],
                  ),
            color: isDark ? palette.coralSoft : null,
            borderRadius: BorderRadius.circular(17),
            border: Border.all(
              color: palette.coral.withValues(alpha: .32),
            ),
          ),
          child: Row(
            children: [
              Container(
                width: 38,
                height: 38,
                decoration: BoxDecoration(
                  color: palette.coral,
                  borderRadius: BorderRadius.circular(13),
                  boxShadow: [
                    BoxShadow(
                      color: palette.coral.withValues(alpha: .24),
                      blurRadius: 12,
                      offset: const Offset(0, 5),
                    ),
                  ],
                ),
                child: const Icon(
                  Icons.qr_code_scanner_rounded,
                  size: 20,
                  color: Color(0xFFFFF9F2),
                ),
              ),
              const SizedBox(width: 11),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      '扫描家庭邀请，直接加入',
                      style: TextStyle(
                        fontSize: 13.5,
                        fontWeight: FontWeight.w800,
                        color: palette.ink,
                      ),
                    ),
                    const SizedBox(height: 2),
                    Text(
                      '向家庭管理员获取二维码，无需手动填写家庭 ID',
                      style: TextStyle(
                        fontSize: 11,
                        height: 1.4,
                        color: palette.muted,
                      ),
                    ),
                  ],
                ),
              ),
              const SizedBox(width: 6),
              Icon(
                Icons.chevron_right_rounded,
                size: 18,
                color: palette.coralInk,
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _loginDivider(AppPalette palette) {
    return Row(
      children: [
        Expanded(child: Divider(height: 1, color: palette.line)),
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 8),
          child: Text(
            '或使用其他登录方式',
            style: TextStyle(fontSize: 10.5, color: palette.muted2),
          ),
        ),
        Expanded(child: Divider(height: 1, color: palette.line)),
      ],
    );
  }

  Widget _policyBanner(AppPalette palette, AppStore store) {
    final policy = store.registrationPolicy;
    final openReg = store.isOnlineMode && (policy?.openRegistration ?? true);
    if (openReg) {
      return Container(
        padding: const EdgeInsets.fromLTRB(12, 8, 8, 8),
        decoration: BoxDecoration(
          color: palette.sageSoft,
          borderRadius: BorderRadius.circular(14),
        ),
        child: Row(
          children: [
            Icon(Icons.home_rounded, size: 17, color: palette.sageInk),
            const SizedBox(width: 8),
            Expanded(
              child: Text(
                '还没有家庭空间？用邮箱即可立即创建',
                style: TextStyle(
                  fontSize: 11.8,
                  color: palette.sageInk,
                  height: 1.4,
                ),
              ),
            ),
            TextButton(
              onPressed: () => _openRegisterSheet(context, store),
              style: TextButton.styleFrom(
                minimumSize: const Size(54, 32),
                padding: const EdgeInsets.symmetric(horizontal: 8),
                foregroundColor: palette.coralInk,
                textStyle: const TextStyle(
                  fontSize: 11.8,
                  fontWeight: FontWeight.w700,
                ),
              ),
              child: const Text('创建家庭'),
            ),
          ],
        ),
      );
    }

    final closedTip = (store.isOnlineMode &&
            policy != null &&
            policy.closedTip.isNotEmpty)
        ? policy.closedTip
        : '当前仅限邀请注册，扫描家庭二维码即可加入';
    return Container(
      padding: const EdgeInsets.fromLTRB(12, 8, 8, 8),
      decoration: BoxDecoration(
        color: palette.amberSoft,
        borderRadius: BorderRadius.circular(14),
      ),
      child: Row(
        children: [
          Icon(Icons.lock_outline_rounded, size: 17, color: palette.amberInk),
          const SizedBox(width: 8),
          Expanded(
            child: Text(
              closedTip,
              style: TextStyle(
                fontSize: 11.8,
                color: palette.amberInk,
                height: 1.4,
              ),
            ),
          ),
          TextButton(
            onPressed: () => _openQrJoinFlow(store),
            style: TextButton.styleFrom(
              minimumSize: const Size(46, 32),
              padding: const EdgeInsets.symmetric(horizontal: 8),
              foregroundColor: palette.coralInk,
              textStyle: const TextStyle(
                fontSize: 11.5,
                fontWeight: FontWeight.w700,
              ),
            ),
            child: const Text('去扫码'),
          ),
        ],
      ),
    );
  }

  Widget _loginCard(AppPalette palette, AppStore store) {
    return Container(
      padding: const EdgeInsets.fromLTRB(16, 14, 16, 14),
      decoration: BoxDecoration(
        color: palette.card,
        borderRadius: BorderRadius.circular(28),
        boxShadow: [
          BoxShadow(
            color: palette.shadow,
            blurRadius: 34,
            offset: const Offset(0, 14),
          ),
        ],
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          _serverEntry(palette, store),
          const SizedBox(height: 10),
          _scanInviteEntry(palette, store),
          const SizedBox(height: 10),
          _loginDivider(palette),
          const SizedBox(height: 10),
          Container(
            padding: const EdgeInsets.all(4),
            decoration: BoxDecoration(
              color: palette.bgDeep,
              borderRadius: BorderRadius.circular(16),
            ),
            child: Row(
              children: [
                _tab('管理员', _LoginMode.admin, palette),
                _tab('家庭成员', _LoginMode.family, palette),
                _tab('链接 / 口令', _LoginMode.link, palette),
              ],
            ),
          ),
          const SizedBox(height: 12),
          _policyBanner(palette, store),
          const SizedBox(height: 12),
          AnimatedSwitcher(
            duration: const Duration(milliseconds: 200),
            child: switch (_mode) {
              _LoginMode.admin => _adminForm(palette, store),
              _LoginMode.family => _familyForm(palette),
              _LoginMode.link => _linkForm(palette),
            },
          ),
          if (_captchaRequired && _mode != _LoginMode.link) ...[
            const SizedBox(height: 13),
            _label('安全验证码', palette),
            const SizedBox(height: 7),
            Row(
              children: [
                Expanded(
                  child: TextField(
                    controller: _captchaCode,
                    maxLength: 4,
                    textCapitalization: TextCapitalization.characters,
                    onChanged: (_) => _clearError(),
                    decoration: const InputDecoration(
                      hintText: '输入右侧 4 位字符',
                      counterText: '',
                    ),
                  ),
                ),
                const SizedBox(width: 10),
                InkWell(
                  onTap: _captchaLoading ? null : () => _refreshCaptcha(store),
                  borderRadius: BorderRadius.circular(12),
                  child: Container(
                    width: 112,
                    height: 44,
                    alignment: Alignment.center,
                    decoration: BoxDecoration(
                      color: palette.cardSoft,
                      borderRadius: BorderRadius.circular(12),
                      border: Border.all(color: palette.line),
                    ),
                    child: _captchaLoading
                        ? const SizedBox(
                            width: 18,
                            height: 18,
                            child: CircularProgressIndicator(strokeWidth: 2),
                          )
                        : (() {
                            final bytes =
                                _decodeCaptchaBytes(_captchaImageDataUrl);
                            if (bytes != null) {
                              return ClipRRect(
                                borderRadius: BorderRadius.circular(10),
                                child: Image.memory(
                                  bytes,
                                  width: 108,
                                  height: 40,
                                  fit: BoxFit.contain,
                                ),
                              );
                            }
                            return Text(
                              '点击刷新',
                              style: TextStyle(
                                fontSize: 12,
                                color: palette.muted,
                              ),
                            );
                          })(),
                  ),
                ),
              ],
            ),
          ],
          if (_error != null) ...[
            const SizedBox(height: 10),
            Row(
              children: [
                Icon(Icons.error_outline_rounded,
                    size: 16, color: palette.danger),
                const SizedBox(width: 6),
                Expanded(
                  child: Text(
                    _error!,
                    style: TextStyle(fontSize: 12.5, color: palette.danger),
                  ),
                ),
              ],
            ),
          ],
          const SizedBox(height: 12),
          SizedBox(
            width: double.infinity,
            child: FilledButton(
              onPressed: _busy ? null : _submit,
              child: _busy
                  ? const SizedBox(
                      width: 20,
                      height: 20,
                      child: CircularProgressIndicator(
                        strokeWidth: 2.4,
                        color: Colors.white,
                      ),
                    )
                  : const Text('登录'),
            ),
          ),
          if (_mode == _LoginMode.admin) ...[
            const SizedBox(height: 8),
            Row(
              children: [
                TextButton(
                  onPressed: () => showToast(
                    context,
                    '普通成员可请家庭管理员在「成员与权限」中重置密码；家庭超级管理员请联系客服重置。',
                  ),
                  style: TextButton.styleFrom(
                    padding: EdgeInsets.zero,
                    minimumSize: const Size(0, 30),
                    foregroundColor: palette.muted2,
                    textStyle: const TextStyle(fontSize: 11.5),
                  ),
                  child: const Text('忘记密码？'),
                ),
                const Spacer(),
                if (store.isDemoMode)
                  TextButton(
                    onPressed: () {
                      setState(() {
                        _email.text = 'demo${String.fromCharCode(64)}example.com';
                        _password.text = '123456';
                        _error = null;
                      });
                    },
                    style: TextButton.styleFrom(
                      padding: EdgeInsets.zero,
                      minimumSize: const Size(0, 30),
                      foregroundColor: palette.coralInk,
                      textStyle: const TextStyle(
                        fontSize: 12,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                    child: const Text('填入演示账号'),
                  )
                else if (store.isOnlineMode &&
                    ((store.registrationPolicy?.openRegistration ?? true) ||
                        (store.registrationPolicy?.keepJoinEntry ?? false)))
                  TextButton(
                    onPressed: () => _openRegisterSheet(context, store),
                    style: TextButton.styleFrom(
                      padding: EdgeInsets.zero,
                      minimumSize: const Size(0, 30),
                      foregroundColor: palette.coralInk,
                      textStyle: const TextStyle(
                        fontSize: 12,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                    child: Text(
                      (store.registrationPolicy?.openRegistration ?? true)
                          ? '注册并创建家庭'
                          : '邀请码建家',
                    ),
                  ),
              ],
            ),
          ],
        ],
      ),
    );
  }

  Widget _tab(String label, _LoginMode mode, AppPalette palette) {
    final active = _mode == mode;
    return Expanded(
      child: GestureDetector(
        onTap: () => _switchMode(mode),
        behavior: HitTestBehavior.opaque,
        child: AnimatedContainer(
          duration: const Duration(milliseconds: 180),
          height: 40,
          alignment: Alignment.center,
          decoration: BoxDecoration(
            color: active ? palette.card : palette.card.withValues(alpha: 0),
            borderRadius: BorderRadius.circular(13),
            boxShadow: active
                ? [
                    BoxShadow(
                      color: palette.shadow,
                      blurRadius: 10,
                      offset: const Offset(0, 3),
                    )
                  ]
                : null,
          ),
          child: Text(
            label,
            style: TextStyle(
              fontSize: 12.8,
              fontWeight: active ? FontWeight.w700 : FontWeight.w500,
              color: active ? palette.coralInk : palette.muted,
            ),
          ),
        ),
      ),
    );
  }

  Widget _adminForm(AppPalette palette, AppStore store) {
    return Column(
      key: const ValueKey('admin'),
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        _label('建家管理员邮箱', palette),
        const SizedBox(height: 7),
        TextField(
          controller: _email,
          keyboardType: TextInputType.emailAddress,
          textInputAction: TextInputAction.next,
          autofillHints: const [AutofillHints.email],
          onChanged: (_) => _clearError(),
          decoration: const InputDecoration(
            hintText: 'parent@example.com',
            contentPadding: EdgeInsets.symmetric(horizontal: 16, vertical: 12),
          ),
        ),
        const SizedBox(height: 6),
        Text(
          '仅创建家庭时绑定的邮箱可用此登录；其他管理员或成员请点「家庭成员」用家庭 ID 登录。',
          style: TextStyle(fontSize: 11, color: palette.muted2, height: 1.45),
        ),
        const SizedBox(height: 12),
        _label('登录密码', palette),
        const SizedBox(height: 7),
        TextField(
          controller: _password,
          obscureText: true,
          autofillHints: const [AutofillHints.password],
          onChanged: (_) => _clearError(),
          decoration: const InputDecoration(
            hintText: '请输入登录密码',
            contentPadding: EdgeInsets.symmetric(horizontal: 16, vertical: 12),
          ),
        ),
      ],
    );
  }

  Widget _familyForm(AppPalette palette) {
    return Column(
      key: const ValueKey('family'),
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        _label('家庭 ID', palette),
        const SizedBox(height: 7),
        TextField(
          controller: _familyId,
          keyboardType: TextInputType.text,
          maxLength: 20,
          autocorrect: false,
          enableSuggestions: false,
          onChanged: (_) => _clearError(),
          decoration: const InputDecoration(
            hintText: '6–20 位字母、数字或下划线',
            counterText: '',
          ),
        ),
        const SizedBox(height: 13),
        _label('我在家庭中的身份', palette),
        const SizedBox(height: 7),
        TextField(
          controller: _memberName,
          maxLength: 12,
          onChanged: (_) => _clearError(),
          decoration: const InputDecoration(
            hintText: '输入称呼，或从下方选择',
            counterText: '',
          ),
        ),
        const SizedBox(height: 9),
        Wrap(
          spacing: 8,
          runSpacing: 8,
          children: [
            for (final name in presetMemberNames)
              TagPill(
                label: name,
                dense: true,
                isActive: _memberName.text == name,
                onTap: () => setState(() {
                  _memberName.text = name;
                  _error = null;
                }),
              ),
          ],
        ),
        Padding(
          padding: const EdgeInsets.only(top: 8),
          child: Text(
            '所有家庭成员（含家庭管理员与记录者）均可用家庭 ID + 称呼（2–12 字）登录。',
            style: TextStyle(fontSize: 11, color: palette.muted2, height: 1.5),
          ),
        ),
        const SizedBox(height: 13),
        _label('登录密码', palette),
        const SizedBox(height: 7),
        TextField(
          controller: _password,
          obscureText: true,
          onChanged: (_) => _clearError(),
          decoration: const InputDecoration(hintText: '初始密码或自行修改后的密码'),
        ),
      ],
    );
  }

  Widget _linkForm(AppPalette palette) {
    return Column(
      key: const ValueKey('link'),
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        _label('邀请链接或口令', palette),
        const SizedBox(height: 7),
        TextField(
          controller: _link,
          minLines: 3,
          maxLines: 4,
          onChanged: (_) => _clearError(),
          decoration: const InputDecoration(
            hintText: '把管理员发来的链接或口令粘贴到这里\n链接仅可使用一次，有效期 72 小时',
          ),
        ),
        const SizedBox(height: 8),
        Text(
          '若微信内无法直接拉起 App，可复制整段邀请文本后粘贴到这里，稳定兜底。',
          style: TextStyle(fontSize: 11.5, color: palette.muted2, height: 1.5),
        ),
      ],
    );
  }

  Widget _label(String text, AppPalette palette) {
    return Text(
      text,
      style: TextStyle(
        fontSize: 12.5,
        fontWeight: FontWeight.w600,
        color: palette.inkSoft,
      ),
    );
  }
}

class _RegisterDraft {
  const _RegisterDraft({
    required this.email,
    required this.emailCode,
    required this.phone,
    required this.smsCode,
    required this.inviteCode,
    required this.password,
    required this.familyCode,
    required this.familyName,
    required this.adminName,
    required this.babyNick,
    required this.birthday,
    required this.gender,
    required this.consent,
  });

  final String email;
  final String emailCode;
  final String phone;
  final String smsCode;
  final String inviteCode;
  final String password;
  final String familyCode;
  final String familyName;
  final String adminName;
  final String babyNick;
  final DateTime birthday;
  final String gender;
  final bool consent;
}

class _RegisterFamilySheet extends StatefulWidget {
  const _RegisterFamilySheet({
    required this.policy,
    this.initialDraft,
    required this.onSaveDraft,
    required this.onClearDraft,
  });

  final PublicRegistrationPolicy? policy;
  final _RegisterDraft? initialDraft;
  final ValueChanged<_RegisterDraft> onSaveDraft;
  final VoidCallback onClearDraft;

  @override
  State<_RegisterFamilySheet> createState() => _RegisterFamilySheetState();
}

class _RegisterFamilySheetState extends State<_RegisterFamilySheet> {
  final _email = TextEditingController();
  final _emailCode = TextEditingController();
  final _phone = TextEditingController();
  final _smsCode = TextEditingController();
  final _inviteCode = TextEditingController();
  final _password = TextEditingController();
  final _familyCode = TextEditingController();
  final _familyName = TextEditingController();
  final _adminName = TextEditingController(text: '妈妈');
  final _babyNick = TextEditingController();
  DateTime _birthday = dateOnly(DateTime.now()).subtract(const Duration(days: 90));
  String _gender = '女宝宝';
  bool _consent = false;
  bool _busy = false;
  bool _checkingCode = false;
  FamilyCodeCheckResult? _codeCheck;
  Timer? _codeDebounce;
  String? _error;
  bool _submitted = false;

  @override
  void initState() {
    super.initState();
    final d = widget.initialDraft;
    if (d != null) {
      _email.text = d.email;
      _emailCode.text = d.emailCode;
      _phone.text = d.phone;
      _smsCode.text = d.smsCode;
      _inviteCode.text = d.inviteCode;
      _password.text = d.password;
      _familyCode.text = d.familyCode;
      _familyName.text = d.familyName;
      _adminName.text = d.adminName;
      _babyNick.text = d.babyNick;
      _birthday = d.birthday;
      _gender = d.gender;
      _consent = d.consent;
    }
  }

  _RegisterDraft _currentDraft() => _RegisterDraft(
        email: _email.text,
        emailCode: _emailCode.text,
        phone: _phone.text,
        smsCode: _smsCode.text,
        inviteCode: _inviteCode.text,
        password: _password.text,
        familyCode: _familyCode.text,
        familyName: _familyName.text,
        adminName: _adminName.text,
        babyNick: _babyNick.text,
        birthday: _birthday,
        gender: _gender,
        consent: _consent,
      );

  void _persistDraftIfNeeded() {
    if (!_submitted) {
      widget.onSaveDraft(_currentDraft());
    }
  }

  @override
  void dispose() {
    _persistDraftIfNeeded();
    _codeDebounce?.cancel();
    _email.dispose();
    _emailCode.dispose();
    _phone.dispose();
    _smsCode.dispose();
    _inviteCode.dispose();
    _password.dispose();
    _familyCode.dispose();
    _familyName.dispose();
    _adminName.dispose();
    _babyNick.dispose();
    super.dispose();
  }

  void _onFamilyCodeChanged(String value) {
    _codeDebounce?.cancel();
    if (_error != null) setState(() => _error = null);
    final trimmed = value.trim();
    if (trimmed.isEmpty) {
      setState(() {
        _codeCheck = null;
        _checkingCode = false;
      });
      return;
    }
    if (!_isValidFamilyCodeFormat(trimmed)) {
      setState(() {
        _codeCheck = FamilyCodeCheckResult(
          available: false,
          normalizedCode: trimmed.toLowerCase(),
          reason: 'INVALID_FORMAT',
          message: '需为 6–20 位字母、数字或下划线，且至少包含 1 个字母或数字',
        );
        _checkingCode = false;
      });
      return;
    }
    setState(() => _checkingCode = true);
    _codeDebounce = Timer(const Duration(milliseconds: 260), () {
      _runFamilyCodeCheck(trimmed);
    });
  }

  Future<void> _runFamilyCodeCheck(String code) async {
    final store = StoreProvider.read(context);
    try {
      final result = await store.checkFamilyCode(code);
      if (!mounted || _familyCode.text.trim() != code) return;
      setState(() {
        _codeCheck = result;
        _checkingCode = false;
      });
    } on ApiException catch (e) {
      if (!mounted || _familyCode.text.trim() != code) return;
      setState(() {
        _codeCheck = FamilyCodeCheckResult(
          available: false,
          normalizedCode: code.toLowerCase(),
          message: e.message,
          suggestions: e.suggestions,
        );
        _checkingCode = false;
      });
    } catch (_) {
      if (!mounted) return;
      setState(() => _checkingCode = false);
    }
  }

  Future<void> _sendCode(String channel, String target) async {
    final store = StoreProvider.read(context);
    try {
      await store.sendVerificationCode(channel: channel, target: target);
      if (mounted) showToast(context, '验证码已发送');
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    }
  }

  Future<void> _pickBirthday() async {
    final picked = await showDatePicker(
      context: context,
      initialDate: _birthday,
      firstDate: DateTime(DateTime.now().year - 6),
      lastDate: dateOnly(DateTime.now()),
      helpText: '选择宝宝出生日期',
      cancelText: '取消',
      confirmText: '确定',
    );
    if (picked != null) setState(() => _birthday = picked);
  }

  // Errors render only in the fixed footer above submit (see build). The
  // in-form error spot is below the fold and SnackBars do not surface over
  // this modal sheet, so either spot alone makes a failed tap look dead.
  void _fail(String message) {
    setState(() => _error = message);
  }

  Future<void> _submit() async {
    final store = StoreProvider.read(context);
    final email = _email.text.trim();
    final famCode = _familyCode.text.trim();
    final famName = _familyName.text.trim();
    final adminName = _adminName.text.trim();
    final babyNick = _babyNick.text.trim();
    if (!email.contains('@')) {
      _fail('请输入有效邮箱');
      return;
    }
    if (!_isValidFamilyCodeFormat(famCode)) {
      _fail('家庭 ID 须为 6–20 位字母、数字或下划线，且至少包含 1 个字母或数字');
      return;
    }
    if (_codeCheck != null && !_codeCheck!.available) {
      _fail(_codeCheck!.message.isNotEmpty
          ? '${_codeCheck!.message}，请修改或点击下方推荐 ID'
          : '该家庭 ID 不可用，请更换');
      return;
    }
    if (_password.text.length < 6 || _password.text.length > 64) {
      _fail('密码需为 6–64 位字符');
      return;
    }
    if (famName.isEmpty || famName.runes.length > 40) {
      _fail('家庭名称需为 1–40 字');
      return;
    }
    if (adminName.runes.length < 2 || adminName.runes.length > 12) {
      _fail('管理员称呼需为 2–12 字');
      return;
    }
    if (babyNick.isEmpty || babyNick.runes.length > 12) {
      _fail('宝宝小名需为 1–12 字');
      return;
    }
    if (!_consent) {
      _fail('请阅读并同意《儿童个人信息保护规则及监护人须知》');
      return;
    }
    setState(() {
      _error = null;
      _busy = true;
    });
    try {
      await store.registerFamily(
        email: email,
        password: _password.text,
        familyCode: famCode,
        familyName: famName,
        adminUsername: adminName,
        babyNickname: babyNick,
        babyBirthday: _birthday,
        babyGender: _gender,
        emailCode: _emailCode.text,
        phone: _phone.text,
        smsCode: _smsCode.text,
        registrationInviteCode: _inviteCode.text,
      );
      if (!mounted) return;
      _submitted = true;
      widget.onClearDraft();
      Navigator.of(context).pop();
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() {
        if (e.isFamilyCodeConflict) {
          _codeCheck = FamilyCodeCheckResult(
            available: false,
            normalizedCode: famCode.toLowerCase(),
            reason: 'CONFLICT',
            message: e.message,
            suggestions: e.suggestions,
          );
        }
        _error = e.message;
        _busy = false;
      });
    } catch (_) {
      if (!mounted) return;
      setState(() {
        _error = '注册失败，请检查网络连接';
        _busy = false;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final policy = widget.policy;
    final needInvite = policy != null && !policy.openRegistration;
    final needEmailCode = policy?.emailVerifyEnabled ?? false;
    final needSmsCode = policy?.smsVerifyEnabled ?? false;

    return PopScope(
      canPop: false,
      onPopInvokedWithResult: (didPop, _) {
        if (didPop) return;
        final focus = FocusManager.instance.primaryFocus;
        final keyboardOpen = MediaQuery.viewInsetsOf(context).bottom > 0;
        if (keyboardOpen || (focus != null && focus.hasFocus)) {
          focus?.unfocus();
          return;
        }
        _persistDraftIfNeeded();
        Navigator.of(context).pop();
      },
      child: SheetFrame(
        title: '创建我的家庭',
        subtitle: '家庭 ID 由你自定义（6–20 位），创建后不可更改',
        onClose: () {
          _persistDraftIfNeeded();
          Navigator.of(context).pop();
        },
        errorText: _error,
        footer: SizedBox(
          width: double.infinity,
          child: FilledButton(
            onPressed: _busy ? null : _submit,
            child: _busy
                ? const SizedBox(
                    width: 20,
                    height: 20,
                    child: CircularProgressIndicator(
                        strokeWidth: 2.2, color: Colors.white),
                  )
                : const Text('创建并进入'),
          ),
        ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (needInvite) ...[
            Text('注册邀请码', style: TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600, color: palette.inkSoft)),
            const SizedBox(height: 6),
            TextField(
              controller: _inviteCode,
              decoration: const InputDecoration(hintText: '粘贴客服提供的注册邀请码'),
            ),
            const SizedBox(height: 12),
          ],
          Text('管理员邮箱', style: TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600, color: palette.inkSoft)),
          const SizedBox(height: 6),
          TextField(
            controller: _email,
            keyboardType: TextInputType.emailAddress,
            decoration: const InputDecoration(hintText: 'parent@example.com'),
          ),
          if (needEmailCode) ...[
            const SizedBox(height: 8),
            Row(
              children: [
                Expanded(
                  child: TextField(
                    controller: _emailCode,
                    decoration: const InputDecoration(hintText: '邮箱验证码'),
                  ),
                ),
                const SizedBox(width: 8),
                OutlinedButton(
                  onPressed: () => _sendCode('email', _email.text),
                  child: const Text('获取验证码'),
                ),
              ],
            ),
          ],
          if (needSmsCode) ...[
            const SizedBox(height: 12),
            Text('手机号与短信验证码', style: TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600, color: palette.inkSoft)),
            const SizedBox(height: 6),
            TextField(
              controller: _phone,
              keyboardType: TextInputType.phone,
              decoration: const InputDecoration(hintText: '13800138000'),
            ),
            const SizedBox(height: 8),
            Row(
              children: [
                Expanded(
                  child: TextField(
                    controller: _smsCode,
                    decoration: const InputDecoration(hintText: '短信验证码'),
                  ),
                ),
                const SizedBox(width: 8),
                OutlinedButton(
                  onPressed: () => _sendCode('sms', _phone.text),
                  child: const Text('发送短信'),
                ),
              ],
            ),
          ],
          const SizedBox(height: 12),
          Text('登录密码', style: TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600, color: palette.inkSoft)),
          const SizedBox(height: 6),
          TextField(
            controller: _password,
            obscureText: true,
            decoration: const InputDecoration(hintText: '至少 6 位字符'),
          ),
          const SizedBox(height: 12),
          Text('家庭名称', style: TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600, color: palette.inkSoft)),
          const SizedBox(height: 6),
          TextField(
            controller: _familyName,
            maxLength: 40,
            decoration: const InputDecoration(hintText: '例如：橙子之家', counterText: ''),
          ),
          const SizedBox(height: 12),
          Row(
            children: [
              Text('家庭 ID', style: TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600, color: palette.inkSoft)),
              const SizedBox(width: 6),
              Text('6–20 位，创建后不可更改', style: TextStyle(fontSize: 11, color: palette.muted2)),
            ],
          ),
          const SizedBox(height: 6),
          TextField(
            controller: _familyCode,
            maxLength: 20,
            autocorrect: false,
            enableSuggestions: false,
            onChanged: _onFamilyCodeChanged,
            decoration: const InputDecoration(
              hintText: '例如：chengzi_home（字母、数字或下划线）',
              counterText: '',
            ),
          ),
          if (_checkingCode)
            Padding(
              padding: const EdgeInsets.only(top: 6),
              child: Text(
                '正在检查家庭 ID 是否可用…',
                style: TextStyle(fontSize: 11, color: palette.muted),
              ),
            )
          else if (_codeCheck != null) ...[
            Padding(
              padding: const EdgeInsets.only(top: 6),
              child: Row(
                children: [
                  Icon(
                    _codeCheck!.available
                        ? Icons.check_circle_outline_rounded
                        : Icons.error_outline_rounded,
                    size: 15,
                    color: _codeCheck!.available
                        ? palette.sageInk
                        : palette.danger,
                  ),
                  const SizedBox(width: 5),
                  Expanded(
                    child: Text(
                      _codeCheck!.available
                          ? (_codeCheck!.message.isNotEmpty
                              ? _codeCheck!.message
                              : '这个 ID 可用，家人可用它登录')
                          : _codeCheck!.message,
                      style: TextStyle(
                        fontSize: 11.2,
                        color: _codeCheck!.available
                            ? palette.sageInk
                            : palette.danger,
                      ),
                    ),
                  ),
                ],
              ),
            ),
            if (!_codeCheck!.available && _codeCheck!.suggestions.isNotEmpty) ...[
              const SizedBox(height: 6),
              Wrap(
                spacing: 6,
                runSpacing: 6,
                children: [
                  for (final sug in _codeCheck!.suggestions)
                    ActionChip(
                      label: Text(
                        sug,
                        style: TextStyle(
                          fontSize: 11,
                          fontWeight: FontWeight.w700,
                          color: palette.coralInk,
                        ),
                      ),
                      backgroundColor: palette.coralSoft,
                      side: BorderSide.none,
                      visualDensity: VisualDensity.compact,
                      onPressed: () {
                        _familyCode.text = sug;
                        _onFamilyCodeChanged(sug);
                      },
                    ),
                ],
              ),
            ],
          ],
          const SizedBox(height: 12),
          Text('我的称呼（超级管理员）', style: TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600, color: palette.inkSoft)),
          const SizedBox(height: 6),
          TextField(
            controller: _adminName,
            maxLength: 12,
            decoration: const InputDecoration(hintText: '2–12 字，如：妈妈 / 爸爸', counterText: ''),
          ),
          const SizedBox(height: 12),
          Text('宝宝小名', style: TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600, color: palette.inkSoft)),
          const SizedBox(height: 6),
          TextField(
            controller: _babyNick,
            maxLength: 12,
            decoration: const InputDecoration(hintText: '最多 12 字，如：小橙子', counterText: ''),
          ),
          const SizedBox(height: 12),
          Row(
            children: [
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text('出生日期', style: TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600, color: palette.inkSoft)),
                    const SizedBox(height: 6),
                    InkWell(
                      onTap: _pickBirthday,
                      borderRadius: BorderRadius.circular(14),
                      child: Container(
                        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 12),
                        decoration: BoxDecoration(
                          border: Border.all(color: palette.line),
                          borderRadius: BorderRadius.circular(14),
                        ),
                        child: Text(formatFullDate(_birthday), style: TextStyle(fontSize: 13.5, color: palette.ink)),
                      ),
                    ),
                  ],
                ),
              ),
              const SizedBox(width: 12),
              Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text('性别', style: TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600, color: palette.inkSoft)),
                  const SizedBox(height: 6),
                  Wrap(
                    spacing: 6,
                    children: [
                      for (final g in ['女宝宝', '男宝宝'])
                        TagPill(
                          label: g,
                          dense: true,
                          isActive: _gender == g,
                          onTap: () => setState(() => _gender = g),
                        ),
                    ],
                  ),
                ],
              ),
            ],
          ),
          const SizedBox(height: 12),
          Material(
            type: MaterialType.transparency,
            child: CheckboxListTile(
              value: _consent,
              onChanged: (v) => setState(() => _consent = v ?? false),
              contentPadding: EdgeInsets.zero,
              controlAffinity: ListTileControlAffinity.leading,
              title: Text(
                '我已阅读并同意《儿童个人信息保护规则及监护人须知》',
                style: TextStyle(fontSize: 12, color: palette.inkSoft),
              ),
            ),
          ),
        ],
      ),
    ),
    );
  }
}

class _Brand extends StatelessWidget {
  const _Brand({required this.palette});

  final AppPalette palette;

  @override
  Widget build(BuildContext context) {
    return Row(
      children: [
        const BabyAvatar(size: 40),
        const SizedBox(width: 10),
        Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              '亲亲宝贝',
              style: TextStyle(
                fontSize: 17,
                fontWeight: FontWeight.w800,
                color: palette.ink,
                height: 1.2,
              ),
            ),
            Text(
              'QINQIN BABY',
              style: TextStyle(
                fontSize: 8.5,
                letterSpacing: 2.1,
                fontWeight: FontWeight.w600,
                color: palette.muted2,
              ),
            ),
          ],
        ),
      ],
    );
  }
}

class _Orb extends StatelessWidget {
  const _Orb({required this.size, required this.color});

  final double size;
  final Color color;

  @override
  Widget build(BuildContext context) {
    return IgnorePointer(
      child: Container(
        width: size,
        height: size,
        decoration: BoxDecoration(color: color, shape: BoxShape.circle),
      ),
    );
  }
}

bool _isValidFamilyCodeFormat(String raw) {
  final trimmed = raw.trim();
  return RegExp(r'^[A-Za-z0-9_]{6,20}$').hasMatch(trimmed) &&
      RegExp(r'[A-Za-z0-9]').hasMatch(trimmed);
}
