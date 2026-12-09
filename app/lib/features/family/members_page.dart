import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/quick_actions.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/widgets/common.dart';

class MembersPage extends StatelessWidget {
  const MembersPage({super.key});

  @override
  Widget build(BuildContext context) {
    final store = StoreProvider.of(context);
    final palette = AppPalette.of(context);
    return Scaffold(
      body: SafeArea(
        child: Column(
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(10, 6, 12, 4),
              child: Row(
                children: [
                  SquareIconButton(
                    icon: Icons.chevron_left_rounded,
                    onTap: () {
                      if (Navigator.of(context).canPop()) {
                        Navigator.of(context).pop();
                      }
                    },
                  ),
                  const SizedBox(width: 4),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          '成员与权限',
                          style: TextStyle(
                            fontSize: 22,
                            fontWeight: FontWeight.w700,
                            color: palette.ink,
                          ),
                        ),
                        Text(
                          '一起记录，也各自有边界',
                          style: TextStyle(fontSize: 11.5, color: palette.muted),
                        ),
                      ],
                    ),
                  ),
                  if (store.isAdmin)
                    TextButton.icon(
                      onPressed: () => _showAddMember(context, store),
                      icon: const Icon(Icons.add_rounded, size: 18),
                      label: const Text('新增'),
                    ),
                ],
              ),
            ),
            Expanded(
              child: ListView(
                padding: const EdgeInsets.fromLTRB(16, 10, 16, 24),
                children: [
                  Container(
                    padding: const EdgeInsets.symmetric(
                        horizontal: 14, vertical: 10),
                    decoration: BoxDecoration(
                      color: palette.coralSoft,
                      borderRadius: BorderRadius.circular(16),
                    ),
                    child: Row(
                      children: [
                        Icon(Icons.link_rounded,
                            size: 17, color: palette.coralInk),
                        const SizedBox(width: 8),
                        Expanded(
                          child: Text(
                            '家庭 ID ${store.family.id}',
                            style: TextStyle(
                              fontSize: 12.5,
                              fontWeight: FontWeight.w600,
                              color: palette.coralInk,
                            ),
                          ),
                        ),
                        TextButton(
                          onPressed: () {
                            Clipboard.setData(
                                ClipboardData(text: store.family.id));
                            showToast(context, '家庭 ID 已复制');
                          },
                          style: TextButton.styleFrom(
                            minimumSize: const Size(0, 30),
                            padding: const EdgeInsets.symmetric(horizontal: 8),
                          ),
                          child: const Text('复制'),
                        ),
                      ],
                    ),
                  ),
                  const SizedBox(height: 14),
                  for (final member in store.members)
                    Padding(
                      padding: const EdgeInsets.only(bottom: 9),
                      child: _memberCard(context, store, palette, member),
                    ),
                  if (store.isAdmin) ...[
                    const SizedBox(height: 6),
                    AppCard(
                      padding: const EdgeInsets.symmetric(
                          horizontal: 13, vertical: 12),
                      radius: 18,
                      onTap: () => _showAddMember(context, store),
                      child: Row(
                        mainAxisAlignment: MainAxisAlignment.center,
                        children: [
                          Icon(Icons.person_add_alt_1_rounded,
                              size: 19, color: palette.coralInk),
                          const SizedBox(width: 7),
                          Text(
                            '新增家庭成员',
                            style: TextStyle(
                              fontSize: 13.5,
                              fontWeight: FontWeight.w600,
                              color: palette.coralInk,
                            ),
                          ),
                        ],
                      ),
                    ),
                  ],
                  const SizedBox(height: 18),
                  Text(
                    '权限说明',
                    style: TextStyle(
                      fontSize: 13,
                      fontWeight: FontWeight.w700,
                      color: palette.ink,
                    ),
                  ),
                  const SizedBox(height: 8),
                  AppCard(
                    padding: const EdgeInsets.symmetric(vertical: 4),
                    child: Column(
                      children: [
                        _permissionRow(
                            '管理员', '管理成员、导出数据、修改家庭信息', palette),
                        Divider(color: palette.line, height: 1, indent: 16, endIndent: 16),
                        _permissionRow(
                            '记录者', '记录宝宝日常，查看家庭共享数据', palette),
                        Divider(color: palette.line, height: 1, indent: 16, endIndent: 16),
                        _permissionRow('只读', '仅查看，不能新增或修改记录', palette),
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

  Widget _memberCard(
    BuildContext context,
    AppStore store,
    AppPalette palette,
    FamilyMember member,
  ) {
    final disabled = member.status == 'disabled';
    final statusText = switch (member.status) {
      'online' => '在线',
      'pending' => '未登录过',
      'disabled' => '已停用',
      _ => member.lastActive,
    };
    final statusColor = switch (member.status) {
      'online' => palette.sageInk,
      'pending' => palette.amberInk,
      'disabled' => palette.muted2,
      _ => palette.muted,
    };
    final tone = switch (member.name) {
      '妈妈' => palette.coralSoft,
      '爸爸' => palette.blueSoft,
      '奶奶' || '爷爷' => palette.sageSoft,
      _ => palette.amberSoft,
    };
    final ink = switch (member.name) {
      '妈妈' => palette.coralInk,
      '爸爸' => palette.blueInk,
      '奶奶' || '爷爷' => palette.sageInk,
      _ => palette.amberInk,
    };
    return AppCard(
      padding: const EdgeInsets.fromLTRB(12, 11, 10, 11),
      radius: 18,
      child: Row(
        children: [
          Container(
            width: 44,
            height: 44,
            decoration: BoxDecoration(color: tone, shape: BoxShape.circle),
            alignment: Alignment.center,
            child: Text(
              member.name.characters.first,
              style: TextStyle(
                fontSize: 17,
                fontWeight: FontWeight.w700,
                color: ink,
              ),
            ),
          ),
          const SizedBox(width: 11),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Text(
                      member.name,
                      style: TextStyle(
                        fontSize: 14.5,
                        fontWeight: FontWeight.w700,
                        color: disabled ? palette.muted2 : palette.ink,
                      ),
                    ),
                    if (member.isSelf) ...[
                      const SizedBox(width: 5),
                      Container(
                        padding: const EdgeInsets.symmetric(
                            horizontal: 6, vertical: 1),
                        decoration: BoxDecoration(
                          color: palette.bgDeep,
                          borderRadius: BorderRadius.circular(99),
                        ),
                        child: Text(
                          '我',
                          style: TextStyle(
                            fontSize: 9.5,
                            color: palette.muted,
                          ),
                        ),
                      ),
                    ],
                    const SizedBox(width: 6),
                    Container(
                      padding: const EdgeInsets.symmetric(
                          horizontal: 6, vertical: 1),
                      decoration: BoxDecoration(
                        color: palette.coralSoft,
                        borderRadius: BorderRadius.circular(99),
                      ),
                      child: Text(
                        member.role,
                        style: TextStyle(
                          fontSize: 9.5,
                          fontWeight: FontWeight.w600,
                          color: palette.coralInk,
                        ),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 2),
                Row(
                  children: [
                    Container(
                      width: 6,
                      height: 6,
                      decoration: BoxDecoration(
                        color: statusColor,
                        shape: BoxShape.circle,
                      ),
                    ),
                    const SizedBox(width: 5),
                    Text(
                      statusText,
                      style: TextStyle(fontSize: 10.8, color: statusColor),
                    ),
                    if (member.initialPassword != null &&
                        member.status != 'disabled') ...[
                      const SizedBox(width: 8),
                      Text(
                        '初始密码 ${member.initialPassword}',
                        style:
                            TextStyle(fontSize: 10.5, color: palette.muted2),
                      ),
                    ],
                  ],
                ),
              ],
            ),
          ),
          if (!member.isSelf && store.isAdmin)
            IconButton(
              onPressed: () => _memberActions(context, store, member),
              icon: Icon(Icons.more_horiz_rounded,
                  size: 20, color: palette.muted),
              tooltip: '成员操作',
            ),
        ],
      ),
    );
  }

  Widget _permissionRow(String role, String desc, AppPalette palette) {
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SizedBox(
            width: 62,
            child: Text(
              role,
              style: TextStyle(
                fontSize: 12.5,
                fontWeight: FontWeight.w600,
                color: palette.ink,
              ),
            ),
          ),
          Expanded(
            child: Text(
              desc,
              style: TextStyle(fontSize: 11.5, color: palette.muted, height: 1.5),
            ),
          ),
        ],
      ),
    );
  }

  Future<void> _memberActions(
      BuildContext context, AppStore store, FamilyMember member) async {
    final palette = AppPalette.of(context);
    await showAppSheet<void>(
      context,
      Builder(
        builder: (sheetContext) => SheetFrame(
          title: member.name,
          subtitle:
              '${member.role} · ${member.status == 'disabled' ? '已停用' : member.status == 'pending' ? '未登录过' : '正常'}',
          onClose: () {
            if (ModalRoute.of(sheetContext)?.isCurrent == true) {
              Navigator.of(sheetContext).maybePop();
            }
          },
          child: Column(
            children: [
              _action(
                sheetContext,
                palette,
                Icons.badge_rounded,
                '修改角色',
                () async {
                  if (ModalRoute.of(sheetContext)?.isCurrent == true) {
                    Navigator.of(sheetContext).pop();
                  }
                  if (context.mounted) {
                    await _changeRole(context, store, member);
                  }
                },
              ),
              if (store.isOnlineMode && member.status != 'disabled') ...[
                const SizedBox(height: 8),
                _action(
                  sheetContext,
                  palette,
                  Icons.link_rounded,
                  '生成一次性登录链接',
                  () async {
                    if (ModalRoute.of(sheetContext)?.isCurrent == true) {
                      Navigator.of(sheetContext).pop();
                    }
                    try {
                      final inv = await store.issueMemberInviteLink(member.id);
                      if (inv == null || !context.mounted) return;
                      await Clipboard.setData(ClipboardData(
                        text:
                            '亲亲宝贝邀请：点击链接或复制口令登录（一次性有效）：${inv.inviteUrl}（口令：${inv.inviteCode}）',
                      ));
                      if (context.mounted) {
                        _showInviteLinkDialog(
                          context,
                          member.name,
                          inv.inviteUrl,
                          inv.inviteCode,
                        );
                      }
                    } on ApiException catch (e) {
                      if (context.mounted) showToast(context, e.message);
                    }
                  },
                ),
              ],
              const SizedBox(height: 8),
              _action(
                sheetContext,
                palette,
                Icons.password_rounded,
                '重置密码',
                () async {
                  if (ModalRoute.of(sheetContext)?.isCurrent == true) {
                    Navigator.of(sheetContext).pop();
                  }
                  if (!context.mounted) return;
                  final confirmed = await showConfirmDialog(
                    context,
                    title: '重置 ${member.name} 的密码？',
                    message: '将生成新的 6 位初始密码，旧密码立即失效，并需要重新登录。',
                    confirmText: '重置',
                  );
                  if (!confirmed || !context.mounted) return;
                  try {
                    final password = await store.resetMemberPassword(member.id);
                    if (!context.mounted) return;
                    _showCredentials(context, store, member.name, password,
                        isReset: true);
                  } on ApiException catch (e) {
                    if (context.mounted) showToast(context, e.message);
                  }
                },
              ),
              const SizedBox(height: 8),
              _action(
                sheetContext,
                palette,
                member.status == 'disabled'
                    ? Icons.play_circle_rounded
                    : Icons.pause_circle_rounded,
                member.status == 'disabled' ? '恢复成员' : '停用成员',
                () async {
                  if (ModalRoute.of(sheetContext)?.isCurrent == true) {
                    Navigator.of(sheetContext).pop();
                  }
                  if (!context.mounted) return;
                  final confirmed = await showConfirmDialog(
                    context,
                    title: member.status == 'disabled'
                        ? '恢复该成员？'
                        : '停用 ${member.name}？',
                    message: member.status == 'disabled'
                        ? '恢复后该成员可重新登录并查看家庭记录。'
                        : '停用后该成员将立即被踢下线，历史记录会保留并标注「已停用」。',
                    confirmText: member.status == 'disabled' ? '恢复' : '停用',
                    danger: member.status != 'disabled',
                  );
                  if (!confirmed || !context.mounted) return;
                  try {
                    await store.updateMember(
                      member.copyWith(
                        status:
                            member.status == 'disabled' ? 'pending' : 'disabled',
                        lastActive:
                            member.status == 'disabled' ? '未登录过' : '已停用',
                      ),
                    );
                    if (context.mounted) {
                      showToast(context,
                          member.status == 'disabled' ? '成员已恢复' : '成员已停用');
                    }
                  } on ApiException catch (e) {
                    if (context.mounted) showToast(context, e.message);
                  }
                },
              ),
              const SizedBox(height: 8),
              _action(
                sheetContext,
                palette,
                Icons.delete_outline_rounded,
                '移除成员',
                () async {
                  if (ModalRoute.of(sheetContext)?.isCurrent == true) {
                    Navigator.of(sheetContext).pop();
                  }
                  if (!context.mounted) return;
                  final confirmed = await showConfirmDialog(
                    context,
                    title: '移除 ${member.name}？',
                    message: '移除后该成员无法再访问家庭数据；历史记录仍会保留。',
                    confirmText: '移除',
                    danger: true,
                  );
                  if (!confirmed || !context.mounted) return;
                  try {
                    await store.removeMember(member.id);
                    if (context.mounted) showToast(context, '成员已移除');
                  } on ApiException catch (e) {
                    if (context.mounted) showToast(context, e.message);
                  }
                },
                danger: true,
              ),
            ],
          ),
        ),
      ),
    );
  }

  void _showInviteLinkDialog(
    BuildContext context,
    String name,
    String inviteUrl,
    String inviteCode,
  ) {
    final palette = AppPalette.of(context);
    showDialog<void>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        backgroundColor: palette.card,
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(24)),
        title: Text('已生成 $name 的邀请链接'),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              '以下内容已复制到剪贴板，72 小时内一次性有效：',
              style: TextStyle(fontSize: 12.5, color: palette.muted),
            ),
            const SizedBox(height: 10),
            if (inviteCode.isNotEmpty) _credentialRow('一次性口令', inviteCode, palette),
            if (inviteUrl.isNotEmpty) ...[
              const SizedBox(height: 8),
              Container(
                width: double.infinity,
                padding: const EdgeInsets.all(10),
                decoration: BoxDecoration(
                  color: palette.cardSoft,
                  borderRadius: BorderRadius.circular(12),
                ),
                child: SelectableText(
                  inviteUrl,
                  style: TextStyle(
                    fontSize: 11.5,
                    color: palette.inkSoft,
                    height: 1.45,
                  ),
                ),
              ),
            ],
          ],
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(dialogContext).pop(),
            child: const Text('知道了'),
          ),
          FilledButton.icon(
            onPressed: () {
              Clipboard.setData(ClipboardData(
                text:
                    '亲亲宝贝邀请：点击链接或复制口令登录（一次性有效）：$inviteUrl（口令：$inviteCode）',
              ));
              showToast(dialogContext, '邀请链接与口令已复制');
            },
            icon: const Icon(Icons.copy_rounded, size: 16),
            label: const Text('再次复制'),
          ),
        ],
      ),
    );
  }

  Widget _action(
    BuildContext context,
    AppPalette palette,
    IconData icon,
    String label,
    VoidCallback onTap, {
    bool danger = false,
  }) {
    return Material(
      color: danger ? palette.dangerSoft : palette.cardSoft,
      borderRadius: BorderRadius.circular(16),
      child: InkWell(
        borderRadius: BorderRadius.circular(16),
        onTap: onTap,
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 13, vertical: 13),
          child: Row(
            children: [
              Icon(icon,
                  size: 20,
                  color: danger ? palette.danger : palette.coralInk),
              const SizedBox(width: 10),
              Expanded(
                child: Text(
                  label,
                  style: TextStyle(
                    fontSize: 14,
                    fontWeight: FontWeight.w600,
                    color: danger ? palette.danger : palette.ink,
                  ),
                ),
              ),
              Icon(Icons.chevron_right_rounded,
                  size: 18, color: palette.muted2),
            ],
          ),
        ),
      ),
    );
  }

  Future<void> _changeRole(
      BuildContext context, AppStore store, FamilyMember member) async {
    final palette = AppPalette.of(context);
    String role = member.role;
    final selectedRole = await showAppSheet<String>(
      context,
      StatefulBuilder(
        builder: (sheetContext, setState) => SheetFrame(
          title: '修改 ${member.name} 的角色',
          subtitle: '权限调整立即生效',
          footer: SizedBox(
            width: double.infinity,
            child: FilledButton(
              onPressed: () => Navigator.of(sheetContext).pop(role),
              child: const Text('保存角色'),
            ),
          ),
          child: Column(
            children: [
              for (final option in ['管理员', '记录者', '只读'])
                Padding(
                  padding: const EdgeInsets.only(bottom: 8),
                  child: Material(
                    color: role == option ? palette.coralSoft : palette.cardSoft,
                    borderRadius: BorderRadius.circular(16),
                    child: InkWell(
                      borderRadius: BorderRadius.circular(16),
                      onTap: () => setState(() => role = option),
                      child: Padding(
                        padding: const EdgeInsets.symmetric(
                            horizontal: 14, vertical: 13),
                        child: Row(
                          children: [
                            Text(
                              option,
                              style: TextStyle(
                                fontSize: 14,
                                fontWeight: FontWeight.w600,
                                color: palette.ink,
                              ),
                            ),
                            const Spacer(),
                            if (role == option)
                              Icon(Icons.check_circle_rounded,
                                  size: 20, color: palette.coral),
                          ],
                        ),
                      ),
                    ),
                  ),
                ),
            ],
          ),
        ),
      ),
    );
    if (selectedRole != null && context.mounted) {
      try {
        await store.updateMember(member.copyWith(role: selectedRole));
        if (context.mounted) showToast(context, '角色已更新为 $selectedRole');
      } on ApiException catch (e) {
        if (context.mounted) showToast(context, e.message);
      }
    }
  }

  Future<void> _showAddMember(BuildContext context, AppStore store) async {
    final created = await showAppSheet<FamilyMember>(
      context,
      _AddMemberSheet(
          occupied: store.members.map((member) => member.name).toSet()),
    );
    if (created == null || !context.mounted) return;
    _showCreated(
      context,
      store,
      created.initialPassword ?? '------',
      created.name,
      created.inviteUrl,
      created.inviteCode,
    );
  }

  void _showCreated(
    BuildContext context,
    AppStore store,
    String password,
    String name,
    String? inviteUrl,
    String? inviteCode,
  ) {
    final palette = AppPalette.of(context);
    showDialog<void>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        backgroundColor: palette.card,
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(24)),
        title: const Text('成员已创建'),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              '把登录信息发给 $name：',
              style: TextStyle(fontSize: 13, color: palette.muted),
            ),
            const SizedBox(height: 12),
            Text(
              '家庭 ID  ${store.family.id}',
              style: TextStyle(
                fontSize: 14,
                fontWeight: FontWeight.w600,
                color: palette.ink,
              ),
            ),
            const SizedBox(height: 6),
            Text(
              '身份  $name',
              style: TextStyle(
                fontSize: 14,
                fontWeight: FontWeight.w600,
                color: palette.ink,
              ),
            ),
            const SizedBox(height: 6),
            Text(
              '初始密码  $password',
              style: TextStyle(
                fontSize: 17,
                fontWeight: FontWeight.w800,
                color: palette.ink,
                letterSpacing: 1,
              ),
            ),
            if (inviteCode != null && inviteCode.isNotEmpty) ...[
              const SizedBox(height: 10),
              Text(
                '一次性口令  $inviteCode',
                style: TextStyle(
                  fontSize: 12,
                  fontWeight: FontWeight.w600,
                  color: palette.coralInk,
                ),
              ),
            ],
            const SizedBox(height: 12),
            Text(
              inviteUrl != null && inviteUrl.isNotEmpty
                  ? '长辈也可直接粘贴一次性链接或口令免密登录（72 小时内有效）。'
                  : '可同时生成一次性登录链接（演示版从「邀请家人一起记录」复制）。',
              style: TextStyle(
                fontSize: 11.5,
                color: palette.muted2,
                height: 1.5,
              ),
            ),
          ],
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(dialogContext).pop(),
            child: const Text('知道了'),
          ),
          FilledButton.icon(
            onPressed: () {
              final extra = (inviteUrl != null && inviteUrl.isNotEmpty)
                  ? '\n一次性登录链接：$inviteUrl（口令：$inviteCode）'
                  : '';
              Clipboard.setData(ClipboardData(
                text:
                    '亲亲宝贝：家庭 ID ${store.family.id}，身份 $name，初始密码 $password$extra',
              ));
              showToast(dialogContext, '登录信息已复制');
            },
            icon: const Icon(Icons.copy_rounded, size: 16),
            label: const Text('复制'),
          ),
        ],
      ),
    );
  }

  void _showCredentials(
    BuildContext context,
    AppStore store,
    String name,
    String password, {
    bool isReset = false,
  }) {
    final palette = AppPalette.of(context);
    showDialog<void>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        backgroundColor: palette.card,
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(24)),
        title: Text(isReset ? '密码已重置' : '成员已创建'),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              '把以下信息发给 $name：',
              style: TextStyle(fontSize: 13, color: palette.muted),
            ),
            const SizedBox(height: 12),
            _credentialRow('家庭 ID', store.family.id, palette),
            const SizedBox(height: 8),
            _credentialRow('身份', name, palette),
            const SizedBox(height: 8),
            _credentialRow('初始密码', password, palette),
            const SizedBox(height: 12),
            Text(
              '密码仅本次展示，请提醒成员登录后自行修改。一次性登录链接 72 小时内有效。',
              style: TextStyle(
                fontSize: 11.5,
                color: palette.muted2,
                height: 1.55,
              ),
            ),
          ],
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(dialogContext).pop(),
            child: const Text('知道了'),
          ),
          FilledButton.icon(
            onPressed: () {
              Clipboard.setData(ClipboardData(
                text:
                    '亲亲宝贝：家庭 ID ${store.family.id}，身份 $name，初始密码 $password',
              ));
              showToast(dialogContext, '账号信息已复制');
            },
            icon: const Icon(Icons.copy_rounded, size: 16),
            label: const Text('复制'),
          ),
        ],
      ),
    );
  }

  Widget _credentialRow(String label, String value, AppPalette palette) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 9),
      decoration: BoxDecoration(
        color: palette.cardSoft,
        borderRadius: BorderRadius.circular(12),
      ),
      child: Row(
        children: [
          SizedBox(
            width: 70,
            child: Text(
              label,
              style: TextStyle(fontSize: 12, color: palette.muted),
            ),
          ),
          Text(
            value,
            style: TextStyle(
              fontSize: 15,
              fontWeight: FontWeight.w700,
              color: palette.ink,
              letterSpacing: .5,
            ),
          ),
        ],
      ),
    );
  }
}

class _AddMemberSheet extends StatefulWidget {
  const _AddMemberSheet({required this.occupied});

  final Set<String> occupied;

  @override
  State<_AddMemberSheet> createState() => _AddMemberSheetState();
}

class _AddMemberSheetState extends State<_AddMemberSheet> {
  late AppStore _store;
  final _name = TextEditingController();
  String _role = '记录者';
  String? _error;

  @override
  void initState() {
    super.initState();
    _store = StoreProvider.read(context);
  }

  @override
  void dispose() {
    _name.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    final name = _name.text.trim();
    if (name.length < 2 || name.length > 12) {
      setState(() => _error = '称呼需为 2–12 个字');
      return;
    }
    if (widget.occupied.contains(name)) {
      setState(() => _error = '该称呼已被占用，请换一个');
      return;
    }
    try {
      final member = await _store.addMember(
        name: name,
        role: _role,
        customRole: !presetMemberNames.contains(name),
      );
      if (!mounted) return;
      Navigator.of(context).pop(member);
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    }
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return SheetFrame(
      title: '新增家庭成员',
      subtitle: '预设称呼排重，也支持 2–12 字自定义称呼',
      footer: SizedBox(
        width: double.infinity,
        child: FilledButton(onPressed: _save, child: const Text('创建成员')),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            '身份称呼',
            style: TextStyle(fontSize: 12.5, color: palette.muted),
          ),
          const SizedBox(height: 7),
          TextField(
            controller: _name,
            maxLength: 12,
            onChanged: (_) => setState(() => _error = null),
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
                  isActive: _name.text == name,
                  tone: widget.occupied.contains(name)
                      ? palette.muted
                      : palette.coral,
                  onTap: widget.occupied.contains(name)
                      ? null
                      : () => setState(() {
                            _name.text = name;
                            _error = null;
                          }),
                ),
            ],
          ),
          const SizedBox(height: 16),
          Text(
            '角色权限',
            style: TextStyle(fontSize: 12.5, color: palette.muted),
          ),
          const SizedBox(height: 8),
          Wrap(
            spacing: 8,
            children: [
              for (final role in ['记录者', '只读', '管理员'])
                TagPill(
                  label: role,
                  isActive: _role == role,
                  onTap: () => setState(() => _role = role),
                ),
            ],
          ),
          const SizedBox(height: 8),
          Text(
            '系统会生成 6 位随机初始密码；成员登录后可自行修改。',
            style: TextStyle(fontSize: 11.5, color: palette.muted2),
          ),
          if (_error != null) ...[
            const SizedBox(height: 10),
            Text(_error!,
                style: TextStyle(color: palette.danger, fontSize: 12.5)),
          ],
        ],
      ),
    );
  }
}
