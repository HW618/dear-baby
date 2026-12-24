import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/features/family/export_page.dart';
import 'package:dear_baby/features/family/invite_share_dialog.dart';
import 'package:dear_baby/features/family/members_page.dart';
import 'package:dear_baby/features/family/profile_page.dart';
import 'package:dear_baby/features/family/settings_page.dart';
import 'package:dear_baby/features/health/health_archive_page.dart';

class FamilyPage extends StatelessWidget {
  const FamilyPage({super.key});

  @override
  Widget build(BuildContext context) {
    final store = StoreProvider.of(context);
    final palette = AppPalette.of(context);
    final canPop = Navigator.of(context).canPop();
    return Scaffold(
      body: SafeArea(
        bottom: false,
        child: SingleChildScrollView(
          padding: const EdgeInsets.fromLTRB(16, 10, 16, 24),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  if (canPop) ...[
                    SquareIconButton(
                      icon: Icons.chevron_left_rounded,
                      onTap: () {
                        if (Navigator.of(context).canPop()) {
                          Navigator.of(context).pop();
                        }
                      },
                    ),
                    const SizedBox(width: 4),
                  ],
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          '家庭空间',
                          style: TextStyle(
                            fontSize: 10.5,
                            letterSpacing: 1.4,
                            color: palette.muted2,
                          ),
                        ),
                        const SizedBox(height: 2),
                        Text(
                          '我的家',
                          style: TextStyle(
                            fontSize: 26,
                            fontWeight: FontWeight.w800,
                            color: palette.ink,
                            height: 1.15,
                          ),
                        ),
                        const SizedBox(height: 2),
                        Text(
                          '一起照顾${store.baby.name}的第 ${store.daysWithFamily} 天',
                          style: TextStyle(fontSize: 11.5, color: palette.muted),
                        ),
                      ],
                    ),
                  ),
                  SquareIconButton(
                    icon: Icons.settings_rounded,
                    onTap: () => Navigator.of(context).push(
                      MaterialPageRoute(builder: (_) => const SettingsPage()),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 16),
              AppCard(
                padding: const EdgeInsets.all(18),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Expanded(
                          child: Text(
                            store.family.name,
                            style: TextStyle(
                              fontSize: 19,
                              fontWeight: FontWeight.w800,
                              color: palette.ink,
                            ),
                          ),
                        ),
                        Container(
                          padding: const EdgeInsets.symmetric(
                              horizontal: 9, vertical: 4),
                          decoration: BoxDecoration(
                            color: palette.coralSoft,
                            borderRadius: BorderRadius.circular(99),
                          ),
                          child: Text(
                            '${store.currentMemberName} · ${store.currentRole}',
                            style: TextStyle(
                              fontSize: 10.5,
                              fontWeight: FontWeight.w600,
                              color: palette.coralInk,
                            ),
                          ),
                        ),
                      ],
                    ),
                    const SizedBox(height: 2),
                    Text(
                      '家庭 ID 让家人找到你们',
                      style: TextStyle(fontSize: 11.5, color: palette.muted),
                    ),
                    const SizedBox(height: 12),
                    Row(
                      children: [
                        Flexible(
                          child: FittedBox(
                            fit: BoxFit.scaleDown,
                            alignment: Alignment.centerLeft,
                            child: Text(
                              store.family.id,
                              style: TextStyle(
                                fontSize: store.family.id.length > 8 ? 22 : 26,
                                letterSpacing:
                                    store.family.id.length > 8 ? 1.2 : 3,
                                fontWeight: FontWeight.w800,
                                color: palette.ink,
                                fontFeatures: const [
                                  FontFeature.tabularFigures()
                                ],
                              ),
                            ),
                          ),
                        ),
                        const SizedBox(width: 10),
                        TextButton.icon(
                          onPressed: () {
                            Clipboard.setData(
                                ClipboardData(text: store.family.id));
                            showToast(context, '家庭 ID 已复制');
                          },
                          icon: const Icon(Icons.copy_rounded, size: 15),
                          label: const Text('复制 ID'),
                          style: TextButton.styleFrom(
                            minimumSize: const Size(0, 34),
                            padding: const EdgeInsets.symmetric(horizontal: 8),
                            textStyle: const TextStyle(
                                fontSize: 11.5, fontWeight: FontWeight.w600),
                          ),
                        ),
                      ],
                    ),
                    if (store.isAdmin) ...[
                      const SizedBox(height: 12),
                      SizedBox(
                        width: double.infinity,
                        child: FilledButton.icon(
                          onPressed: () => _showInvite(context, store),
                          icon: const Icon(Icons.person_add_alt_1_rounded,
                              size: 19),
                          label: const Text('邀请家人一起记录'),
                        ),
                      ),
                    ],
                  ],
                ),
              ),
              const SizedBox(height: 14),
              _menuRow(
                context,
                palette,
                icon: Icons.child_care_rounded,
                tone: palette.coralSoft,
                ink: palette.coralInk,
                title: '宝宝档案',
                subtitle:
                    '${store.baby.name} · ${store.baby.allergy.isEmpty ? '暂无过敏原' : store.baby.allergy}',
                onTap: () => _push(context, const ProfilePage()),
              ),
              const SizedBox(height: 8),
              _menuRow(
                context,
                palette,
                icon: Icons.groups_rounded,
                tone: palette.sageSoft,
                ink: palette.sageInk,
                title: '成员与权限',
                subtitle:
                    '${store.members.length} 位成员 · ${store.members.where((member) => member.status == 'online').length} 位在线',
                onTap: () => _push(context, const MembersPage()),
              ),
              const SizedBox(height: 8),
              _menuRow(
                context,
                palette,
                icon: Icons.folder_shared_outlined,
                tone: palette.sageSoft,
                ink: palette.sageInk,
                title: '健康档案',
                subtitle: '疫苗本、化验单与就诊记录',
                onTap: () => _push(context, const HealthArchivePage()),
              ),
              const SizedBox(height: 8),
              _menuRow(
                context,
                palette,
                icon: Icons.download_rounded,
                tone: palette.blueSoft,
                ink: palette.blueInk,
                title: '健康数据导出',
                subtitle: '生成儿科医生看得懂的记录长图',
                onTap: () => _push(context, const ExportPage()),
              ),
              const SizedBox(height: 8),
              _menuRow(
                context,
                palette,
                icon: Icons.tune_rounded,
                tone: palette.amberSoft,
                ink: palette.amberInk,
                title: '个性化与账号',
                subtitle: '长辈关怀、夜间护眼、单位与快捷按钮',
                onTap: () => _push(context, const SettingsPage()),
              ),
              const SizedBox(height: 16),
              Text(
                '家庭数据仅对成员可见。删除、停用等操作需要二次确认。',
                style: TextStyle(fontSize: 11.5, color: palette.muted2, height: 1.5),
              ),
            ],
          ),
        ),
      ),
    );
  }

  void _push(BuildContext context, Widget page) {
    Navigator.of(context).push(MaterialPageRoute(builder: (_) => page));
  }

  Widget _menuRow(
    BuildContext context,
    AppPalette palette, {
    required IconData icon,
    required Color tone,
    required Color ink,
    required String title,
    required String subtitle,
    required VoidCallback onTap,
  }) {
    return AppCard(
      padding: const EdgeInsets.symmetric(horizontal: 13, vertical: 12),
      radius: 18,
      onTap: onTap,
      child: Row(
        children: [
          SoftIcon(
            icon: icon,
            background: tone,
            foreground: ink,
            size: 42,
            iconSize: 21,
          ),
          const SizedBox(width: 11),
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
                const SizedBox(height: 1),
                Text(
                  subtitle,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(fontSize: 11, color: palette.muted),
                ),
              ],
            ),
          ),
          Icon(Icons.chevron_right_rounded, size: 19, color: palette.muted2),
        ],
      ),
    );
  }

  Future<void> _showInvite(BuildContext context, AppStore store) async {
    final palette = AppPalette.of(context);
    final invitable = store.members
        .where((m) => !m.isSelf && m.status != 'disabled')
        .toList();
    String? selectedId = invitable.isNotEmpty ? invitable.first.id : null;
    bool busy = false;
    String? error;

    final selected = await showAppSheet<
        ({
          String memberId,
          String inviteUrl,
          String inviteCode,
        })>(
      context,
      StatefulBuilder(
        builder: (sheetContext, setSheetState) => SheetFrame(
          title: '邀请家人一起记录',
          subtitle: '选择要邀请的家庭成员后，可生成二维码或一次性链接',
          onClose: () => Navigator.of(sheetContext).maybePop(),
          child: invitable.isEmpty
              ? Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Container(
                      width: double.infinity,
                      padding: const EdgeInsets.all(14),
                      decoration: BoxDecoration(
                        color: palette.cardSoft,
                        borderRadius: BorderRadius.circular(16),
                      ),
                      child: Text(
                        '当前还没有可邀请的其他成员。先到「成员与权限」新增家庭成员，系统会自动生成邀请二维码、一次性链接与初始密码。',
                        style: TextStyle(
                          fontSize: 13,
                          color: palette.muted,
                          height: 1.55,
                        ),
                      ),
                    ),
                    const SizedBox(height: 12),
                    SizedBox(
                      width: double.infinity,
                      child: FilledButton.icon(
                        onPressed: () {
                          Navigator.of(sheetContext).pop();
                          if (context.mounted) {
                            _push(context, const MembersPage());
                          }
                        },
                        icon: const Icon(Icons.groups_rounded, size: 18),
                        label: const Text('前往成员与权限'),
                      ),
                    ),
                  ],
                )
              : Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      '选择要邀请的成员',
                      style: TextStyle(fontSize: 12.5, color: palette.muted),
                    ),
                    const SizedBox(height: 8),
                    Wrap(
                      spacing: 8,
                      runSpacing: 8,
                      children: [
                        for (final member in invitable)
                          TagPill(
                            label: '${member.name} · ${member.role}',
                            isActive: selectedId == member.id,
                            onTap: busy
                                ? null
                                : () => setSheetState(() {
                                      selectedId = member.id;
                                      error = null;
                                    }),
                          ),
                      ],
                    ),
                    const SizedBox(height: 14),
                    SizedBox(
                      width: double.infinity,
                      child: FilledButton.icon(
                        onPressed: busy || selectedId == null
                            ? null
                            : () async {
                                final target = invitable.firstWhere(
                                    (m) => m.id == selectedId);
                                setSheetState(() {
                                  busy = true;
                                  error = null;
                                });
                                try {
                                  final res = await store
                                      .issueMemberInviteLink(target.id);
                                  if (!sheetContext.mounted) return;
                                  Navigator.of(sheetContext).pop((
                                    memberId: target.id,
                                    inviteUrl:
                                        res?.inviteUrl ?? target.inviteUrl ?? '',
                                    inviteCode:
                                        res?.inviteCode ?? target.inviteCode ?? '',
                                  ));
                                } on ApiException catch (e) {
                                  if (!sheetContext.mounted) return;
                                  setSheetState(() {
                                    busy = false;
                                    error = e.message;
                                  });
                                } catch (_) {
                                  if (!sheetContext.mounted) return;
                                  setSheetState(() {
                                    busy = false;
                                    error = '生成邀请失败，请稍后重试';
                                  });
                                }
                              },
                        icon: busy
                            ? const SizedBox(
                                width: 16,
                                height: 16,
                                child: CircularProgressIndicator(
                                    strokeWidth: 2, color: Colors.white),
                              )
                            : const Icon(Icons.qr_code_2_rounded, size: 18),
                        label: Text(busy ? '正在生成...' : '打开分享面板'),
                      ),
                    ),
                    if (error != null) ...[
                      const SizedBox(height: 10),
                      Text(error!,
                          style:
                              TextStyle(color: palette.danger, fontSize: 12.5)),
                    ],
                  ],
                ),
        ),
      ),
    );

    if (selected == null || !context.mounted) return;
    final member = store.members.firstWhere(
      (m) => m.id == selected.memberId,
      orElse: () => invitable.first,
    );
    await showInviteShareDialog(
      context,
      store: store,
      member: member,
      inviteUrl: selected.inviteUrl,
      inviteCode: selected.inviteCode,
      initialPassword: member.initialPassword,
    );
  }
}
