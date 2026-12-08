import 'package:flutter/material.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/quick_actions.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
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
  final _familyId = TextEditingController(text: '628413');
  final _memberName = TextEditingController();
  final _link = TextEditingController();
  String? _error;
  bool _busy = false;

  @override
  void dispose() {
    _email.dispose();
    _password.dispose();
    _familyId.dispose();
    _memberName.dispose();
    _link.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    final store = StoreProvider.read(context);
    setState(() {
      _error = null;
      _busy = true;
    });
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
          final existing = store.members
              .where((item) => item.name == member)
              .toList();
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

  void _switchMode(_LoginMode mode) {
    setState(() {
      _mode = mode;
      _error = null;
    });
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
                    '和家人一起照顾${store.baby.name}的每一天。喂奶、睡眠、疫苗和那些微小又重要的瞬间，都在这里。',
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
                      '本地演示版 · 家庭数据仅保存在本机，不会上传服务器',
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
          Container(
            padding: const EdgeInsets.fromLTRB(12, 8, 8, 8),
            decoration: BoxDecoration(
              color: palette.amberSoft,
              borderRadius: BorderRadius.circular(14),
            ),
            child: Row(
              children: [
                Icon(Icons.lock_outline_rounded,
                    size: 17, color: palette.amberInk),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    '当前仅限邀请注册，请联系客服获取链接',
                    style: TextStyle(
                      fontSize: 11.8,
                      color: palette.amberInk,
                      height: 1.4,
                    ),
                  ),
                ),
                TextButton(
                  onPressed: () => _switchMode(_LoginMode.link),
                  style: TextButton.styleFrom(
                    minimumSize: const Size(46, 32),
                    padding: const EdgeInsets.symmetric(horizontal: 8),
                    foregroundColor: palette.coralInk,
                    textStyle: const TextStyle(
                      fontSize: 11.5,
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                  child: const Text('去登录'),
                ),
              ],
            ),
          ),
          const SizedBox(height: 12),
          AnimatedSwitcher(
            duration: const Duration(milliseconds: 200),
            child: switch (_mode) {
              _LoginMode.admin => _adminForm(palette, store),
              _LoginMode.family => _familyForm(palette),
              _LoginMode.link => _linkForm(palette),
            },
          ),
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
                    '普通成员可请家庭管理员在「成员与权限」中重置密码；家庭管理员请联系客服重置。',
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
