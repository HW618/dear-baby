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
          if (famId.length != 6) {
            setState(() {
              _error = '家庭 ID 为 6 位数字';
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
        final trimmedName = _memberName.text.trim();
        if (_familyId.text.trim().length != 6) {
          error = '家庭 ID 为 6 位数字';
        } else if (trimmedName.length < 2 || trimmedName.length > 12) {
          error = '家庭成员称呼需为 2–12 个字';
        } else if (_password.text.length < 6) {
          error = '密码至少 6 位';
        } else if (_familyId.text.trim() != store.family.id) {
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
      _RegisterFamilySheet(policy: store.registrationPolicy),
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
                        ? '和家人一起照顾宝宝的每一天。喂奶、睡眠、疫苗和那些微小又重要的瞬间，都在这里。'
                        : '和家人一起照顾${store.baby.name}的每一天。喂奶、睡眠、疫苗和那些微小又重要的瞬间，都在这里。',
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

    final closedTip = policy?.closedTip.isNotEmpty == true
        ? policy!.closedTip
        : '当前仅限邀请注册，请联系客服获取链接';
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
            onPressed: () {
              if (store.isOnlineMode && (policy?.keepJoinEntry ?? true)) {
                _openRegisterSheet(context, store);
              } else {
                _switchMode(_LoginMode.link);
              }
            },
            style: TextButton.styleFrom(
              minimumSize: const Size(46, 32),
              padding: const EdgeInsets.symmetric(horizontal: 8),
              foregroundColor: palette.coralInk,
              textStyle: const TextStyle(
                fontSize: 11.5,
                fontWeight: FontWeight.w700,
              ),
            ),
            child: Text(
              store.isOnlineMode && (policy?.keepJoinEntry ?? true)
                  ? '邀请码建家'
                  : '去登录',
            ),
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
                else if (store.registrationPolicy?.openRegistration ?? true)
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
                    child: const Text('注册并创建家庭'),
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
            color: active ? palette.card : Colors.transparent,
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
        _label('管理员邮箱', palette),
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
        const SizedBox(height: 13),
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
          keyboardType: TextInputType.number,
          maxLength: 6,
          onChanged: (_) => _clearError(),
          decoration: const InputDecoration(
            hintText: '6 位数字家庭 ID',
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
            '选择你在家庭中的称呼，也可以输入自定义称呼（2–12 字）。',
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

class _RegisterFamilySheet extends StatefulWidget {
  const _RegisterFamilySheet({required this.policy});

  final PublicRegistrationPolicy? policy;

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
  final _familyName = TextEditingController();
  final _adminName = TextEditingController(text: '妈妈');
  final _babyNick = TextEditingController();
  DateTime _birthday = dateOnly(DateTime.now()).subtract(const Duration(days: 90));
  String _gender = '女宝宝';
  bool _consent = false;
  bool _busy = false;
  String? _error;

  @override
  void dispose() {
    _email.dispose();
    _emailCode.dispose();
    _phone.dispose();
    _smsCode.dispose();
    _inviteCode.dispose();
    _password.dispose();
    _familyName.dispose();
    _adminName.dispose();
    _babyNick.dispose();
    super.dispose();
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

  Future<void> _submit() async {
    final store = StoreProvider.read(context);
    final email = _email.text.trim();
    final famName = _familyName.text.trim();
    final adminName = _adminName.text.trim();
    final babyNick = _babyNick.text.trim();
    if (!email.contains('@')) {
      setState(() => _error = '请输入有效邮箱');
      return;
    }
    if (_password.text.length < 6 || _password.text.length > 64) {
      setState(() => _error = '密码需为 6–64 位字符');
      return;
    }
    if (famName.isEmpty || famName.runes.length > 40) {
      setState(() => _error = '家庭名称需为 1–40 字');
      return;
    }
    if (adminName.runes.length < 2 || adminName.runes.length > 12) {
      setState(() => _error = '管理员称呼需为 2–12 字');
      return;
    }
    if (babyNick.isEmpty || babyNick.runes.length > 12) {
      setState(() => _error = '宝宝小名需为 1–12 字');
      return;
    }
    if (!_consent) {
      setState(() => _error = '请阅读并同意《儿童个人信息保护规则及监护人须知》');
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
      Navigator.of(context).pop();
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() {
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

    return SheetFrame(
      title: '创建我的家庭',
      subtitle: '建家后可生成 6 位家庭 ID 与一次性链接邀请家人',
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
          CheckboxListTile(
            value: _consent,
            onChanged: (v) => setState(() => _consent = v ?? false),
            contentPadding: EdgeInsets.zero,
            controlAffinity: ListTileControlAffinity.leading,
            title: Text(
              '我已阅读并同意《儿童个人信息保护规则及监护人须知》',
              style: TextStyle(fontSize: 12, color: palette.inkSoft),
            ),
          ),
          if (_error != null) ...[
            const SizedBox(height: 6),
            Text(_error!, style: TextStyle(fontSize: 12, color: palette.danger)),
          ],
        ],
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
