import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:image_picker/image_picker.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/notifications/reminder_service.dart';
import 'package:dear_baby/core/notifications/reminder_sync.dart';
import 'package:dear_baby/core/quick_actions.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/features/server/certificate_widgets.dart';
import 'package:dear_baby/features/server/server_connect_page.dart';
import 'package:dear_baby/features/server/server_network_page.dart';
import 'package:dear_baby/features/update/update_dialog.dart';
import 'package:dear_baby/features/upload/upload_center_page.dart';

class SettingsPage extends StatelessWidget {
  const SettingsPage({super.key});

  @override
  Widget build(BuildContext context) {
    final store = StoreProvider.of(context);
    final palette = AppPalette.of(context);
    final settings = store.settings;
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
                          '个性化与账号',
                          style: TextStyle(
                            fontSize: 22,
                            fontWeight: FontWeight.w700,
                            color: palette.ink,
                          ),
                        ),
                        Text(
                          '把界面调成你们顺手的样子',
                          style:
                              TextStyle(fontSize: 11.5, color: palette.muted),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
            ),
            Expanded(
              child: ListView(
                padding: const EdgeInsets.fromLTRB(16, 10, 16, 26),
                children: [
                  Container(
                    padding: const EdgeInsets.all(12),
                    decoration: BoxDecoration(
                      color: palette.amberSoft,
                      borderRadius: BorderRadius.circular(16),
                    ),
                    child: Text(
                      '以下设置仅保存在本机，不同步给其他家人。进入「直接打开上次类型」时，若还没有喂养记录会回退到先选类型。',
                      style: TextStyle(
                        fontSize: 11.5,
                        color: palette.amberInk,
                        height: 1.55,
                      ),
                    ),
                  ),
                  _sectionTitle('服务器与网络', palette),
                  _card(
                    palette,
                    Column(
                      children: [
                        _navRow(
                          palette,
                          title: store.serverProfile?.displayName.isNotEmpty ==
                                  true
                              ? store.serverProfile!.displayName
                              : '连接家庭服务器',
                          subtitle: store.hasServerProfile
                              ? '${store.serverConnectionLabel} · 点击查看候选地址'
                              : '扫码或手动输入地址',
                          icon: Icons.dns_rounded,
                          showUnverifiedBadge:
                              store.hasUnverifiedCertificateEndpoint,
                          onTap: () {
                            Navigator.of(context).push(
                              MaterialPageRoute(
                                builder: (_) => store.hasServerProfile
                                    ? const ServerNetworkPage()
                                    : const ServerConnectPage(),
                              ),
                            );
                          },
                        ),
                        Divider(color: palette.line, height: 1),
                        _navRow(
                          palette,
                          title: '连接二维码 / 更换服务器',
                          subtitle: '添加另一台私有服务器，档案与凭据互相隔离',
                          icon: Icons.qr_code_scanner_rounded,
                          onTap: () {
                            Navigator.of(context).push(
                              MaterialPageRoute(
                                builder: (_) => const ServerConnectPage(),
                              ),
                            );
                          },
                        ),
                        Divider(color: palette.line, height: 1),
                        _navRow(
                          palette,
                          title: '上传中心',
                          subtitle: store.uploadQueue == null
                              ? '连接服务器后可查看后台上传任务'
                              : '${store.uploadQueue!.activeCount} 项进行中 · 支持暂停与续传',
                          icon: Icons.cloud_upload_outlined,
                          onTap: () {
                            Navigator.of(context).push(
                              MaterialPageRoute(
                                builder: (_) => const UploadCenterPage(),
                              ),
                            );
                          },
                        ),
                      ],
                    ),
                  ),
                  _sectionTitle('阅读与显示', palette),
                  _card(
                    palette,
                    Column(
                      children: [
                        _switchRow(
                          palette,
                          '长辈关怀大字模式',
                          '全局放大字号，触控热区同步加大',
                          settings.elderMode,
                          store.setElderMode,
                        ),
                        Divider(color: palette.line, height: 1),
                        _switchRow(
                          palette,
                          '深色护眼主题',
                          '开启深色模式，减少夜间亮度刺激',
                          store.isDarkNow,
                          (enabled) => store.setThemePreference(
                            enabled ? ThemePreference.on : ThemePreference.off,
                          ),
                        ),
                      ],
                    ),
                  ),
                  _sectionTitle('本地提醒', palette),
                  _card(
                    palette,
                    Column(
                      children: [
                        _switchRow(
                          palette,
                          '本地提醒',
                          '仅本机生效，不同步其他成员',
                          settings.remindersEnabled,
                          (value) async {
                            if (value) {
                              final granted = await ReminderService.instance
                                  .requestPermission();
                              if (!granted) {
                                if (context.mounted) {
                                  showToast(context, '请在系统设置中允许通知');
                                }
                                return;
                              }
                            } else {
                              await ReminderService.instance.cancelAll();
                            }
                            await store.setRemindersEnabled(value);
                            if (value) {
                              await syncVaccineReminders(store);
                            }
                          },
                        ),
                        if (settings.remindersEnabled) ...[
                          Divider(color: palette.line, height: 1),
                          _switchRow(
                            palette,
                            '疫苗提醒',
                            '接种前 3 天与当天 09:00 提醒',
                            settings.vaccineReminders,
                            (value) async {
                              await store.setVaccineReminders(value);
                              if (value) {
                                await syncVaccineReminders(store);
                              } else {
                                await cancelVaccineReminders(store);
                              }
                            },
                          ),
                          Divider(color: palette.line, height: 1),
                          _switchRow(
                            palette,
                            '亲喂单边提醒',
                            '单侧到设定时长后提醒，可继续',
                            settings.breastSideReminders,
                            (value) async {
                              await store.setBreastSideReminders(value);
                              if (!value) {
                                await ReminderService.instance
                                    .cancel(breastSideReminderId);
                              }
                            },
                          ),
                          Divider(color: palette.line, height: 1),
                          _switchRow(
                            palette,
                            '辅食观察提醒',
                            '首次尝试 72 小时后提醒观察过敏',
                            settings.foodObservationReminders,
                            (value) async {
                              await store.setFoodObservationReminders(value);
                              if (!value) {
                                await ReminderService.instance
                                    .cancel(foodObservationReminderId);
                              }
                            },
                          ),
                        ],
                      ],
                    ),
                  ),
                  _sectionTitle('提醒轮播', palette),
                  _card(
                    palette,
                    Padding(
                      padding: const EdgeInsets.fromLTRB(14, 12, 14, 12),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Row(
                            children: [
                              Expanded(
                                child: Column(
                                  crossAxisAlignment: CrossAxisAlignment.start,
                                  children: [
                                    Text(
                                      '多条提醒自动切换',
                                      style: TextStyle(
                                        fontSize: 13.5,
                                        color: palette.ink,
                                      ),
                                    ),
                                    const SizedBox(height: 1),
                                    Text(
                                      '首页叠放多条通知时，每隔多久切到下一条',
                                      style: TextStyle(
                                        fontSize: 10.5,
                                        color: palette.muted,
                                      ),
                                    ),
                                  ],
                                ),
                              ),
                            ],
                          ),
                          const SizedBox(height: 10),
                          Container(
                            padding: const EdgeInsets.all(3),
                            decoration: BoxDecoration(
                              color: palette.bgDeep,
                              borderRadius: BorderRadius.circular(12),
                            ),
                            child: Row(
                              children: [
                                for (final sec in const [3, 5, 8, 10])
                                  Expanded(
                                    child: GestureDetector(
                                      onTap: () async {
                                        await store.setReminderIntervalSec(sec);
                                        if (context.mounted) {
                                          showToast(context, '提醒每 $sec 秒切换');
                                        }
                                      },
                                      child: AnimatedContainer(
                                        duration:
                                            const Duration(milliseconds: 150),
                                        padding: const EdgeInsets.symmetric(
                                          vertical: 7,
                                        ),
                                        decoration: BoxDecoration(
                                          color: settings.reminderIntervalSec ==
                                                  sec
                                              ? palette.card
                                              : palette.card
                                                  .withValues(alpha: 0),
                                          borderRadius:
                                              BorderRadius.circular(9),
                                        ),
                                        child: Text(
                                          '$sec 秒',
                                          textAlign: TextAlign.center,
                                          style: TextStyle(
                                            fontSize: 12,
                                            fontWeight:
                                                settings.reminderIntervalSec ==
                                                        sec
                                                    ? FontWeight.w700
                                                    : FontWeight.w400,
                                            color:
                                                settings.reminderIntervalSec ==
                                                        sec
                                                    ? palette.coralInk
                                                    : palette.muted,
                                          ),
                                        ),
                                      ),
                                    ),
                                  ),
                              ],
                            ),
                          ),
                          const SizedBox(height: 8),
                          Text(
                            '默认 5 秒。手指按住卡片或展开关闭菜单时暂停轮播，离开后自动继续。',
                            style: TextStyle(
                              fontSize: 10.5,
                              color: palette.muted2,
                              height: 1.45,
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                  _sectionTitle('语音识别', palette),
                  _card(
                    palette,
                    Column(
                      children: [
                        for (final option in const [
                          ('system', '系统语音（默认）', '离线可用，响应更快'),
                          ('server', '服务器语音', '识别更准，会上传语音片段'),
                        ])
                          _choiceRow(
                            context,
                            palette,
                            title: option.$2,
                            subtitle: option.$3,
                            isActive: settings.voiceAsrProvider == option.$1,
                            onTap: () =>
                                _chooseVoiceProvider(context, store, option.$1),
                          ),
                      ],
                    ),
                  ),
                  _sectionTitle('计量单位', palette),
                  _card(
                    palette,
                    Column(
                      children: [
                        _unitRow(
                          context,
                          palette,
                          '奶量',
                          ['ml', 'oz'],
                          settings.volumeUnit == VolumeUnit.ml ? 0 : 1,
                          (index) => store.setVolumeUnit(
                              index == 0 ? VolumeUnit.ml : VolumeUnit.oz),
                        ),
                        Divider(color: palette.line, height: 1),
                        _unitRow(
                          context,
                          palette,
                          '体温',
                          ['℃', '℉'],
                          settings.temperatureUnit == TemperatureUnit.celsius
                              ? 0
                              : 1,
                          (index) => store.setTemperatureUnit(index == 0
                              ? TemperatureUnit.celsius
                              : TemperatureUnit.fahrenheit),
                        ),
                      ],
                    ),
                  ),
                  _sectionTitle('记录偏好', palette),
                  _card(
                    palette,
                    Column(
                      children: [
                        Padding(
                          padding: const EdgeInsets.fromLTRB(14, 12, 14, 2),
                          child: Align(
                            alignment: Alignment.centerLeft,
                            child: Text(
                              '点击喂养按钮后',
                              style:
                                  TextStyle(fontSize: 13.5, color: palette.ink),
                            ),
                          ),
                        ),
                        _choiceRow(
                          context,
                          palette,
                          title: '先选类型（默认）',
                          subtitle: '先弹出奶粉 / 亲喂 / 母乳(瓶) / 辅食浮层',
                          isActive:
                              settings.feedPreference == FeedPreference.choose,
                          onTap: () =>
                              store.setFeedPreference(FeedPreference.choose),
                        ),
                        _choiceRow(
                          context,
                          palette,
                          title: '直接打开上次类型',
                          subtitle: '跳过浮层；没有历史时回退到先选类型',
                          isActive:
                              settings.feedPreference == FeedPreference.last,
                          onTap: () =>
                              store.setFeedPreference(FeedPreference.last),
                        ),
                        const SizedBox(height: 6),
                      ],
                    ),
                  ),
                  _sectionTitle('快捷区动作', palette),
                  _QuickActionsEditor(store: store),
                  _sectionTitle('标签', palette),
                  _TagsEditor(store: store),
                  _sectionTitle('存储', palette),
                  _card(palette, _StorageSection(store: store)),
                  _sectionTitle('关于与更新', palette),
                  _card(
                    palette,
                    Column(
                      children: [
                        _navRow(
                          palette,
                          title: '当前版本',
                          subtitle: store.clientVersionLabel,
                          icon: Icons.info_outline_rounded,
                          onTap: () {},
                        ),
                        _navRow(
                          palette,
                          title: '检查更新',
                          subtitle: '从当前服务器获取最新安装包',
                          icon: Icons.system_update_alt_rounded,
                          onTap: () async {
                            final status = await store.checkForUpdate();
                            if (!context.mounted) return;
                            await presentUpdateStatus(
                              context,
                              service: store.updateService,
                              status: status,
                            );
                          },
                        ),
                        SwitchListTile(
                          value:
                              store.updateService?.preferences.autoCheck ?? true,
                          title: const Text('自动检查更新'),
                          subtitle: const Text('启动时检查一次，强制更新会提示'),
                          onChanged: (value) async {
                            await store.updateService?.preferences
                                .setAutoCheck(value);
                            if (context.mounted) {
                              (context as Element).markNeedsBuild();
                            }
                          },
                        ),
                      ],
                    ),
                  ),
                  _sectionTitle('账号', palette),
                  _card(
                    palette,
                    Column(
                      children: [
                        _menuRow(
                          context,
                          palette,
                          Icons.lock_reset_rounded,
                          '修改密码',
                          () => _changePassword(context, store),
                        ),
                        Divider(color: palette.line, height: 1),
                        _menuRow(
                          context,
                          palette,
                          Icons.feedback_outlined,
                          '意见反馈',
                          () => _feedback(context, store),
                        ),
                        Divider(color: palette.line, height: 1),
                        _menuRow(
                          context,
                          palette,
                          Icons.privacy_tip_outlined,
                          '隐私政策',
                          () => _policy(context, '隐私政策', _privacyText),
                        ),
                        Divider(color: palette.line, height: 1),
                        _menuRow(
                          context,
                          palette,
                          Icons.child_care_rounded,
                          '儿童个人信息保护规则',
                          () =>
                              _policy(context, '儿童个人信息保护规则', _childPolicyText),
                        ),
                        Divider(color: palette.line, height: 1),
                        _menuRow(
                          context,
                          palette,
                          Icons.logout_rounded,
                          '退出登录',
                          () => _logout(context, store),
                          danger: true,
                        ),
                      ],
                    ),
                  ),
                  const SizedBox(height: 18),
                  Center(
                    child: Text(
                      '当前身份：${store.currentMemberName} · ${store.currentRole} · 家庭 ID ${store.family.id}',
                      style: TextStyle(fontSize: 11, color: palette.muted),
                    ),
                  ),
                  const SizedBox(height: 4),
                  Center(
                    child: Text(
                      store.isOnlineMode
                          ? '亲亲宝贝 V${store.clientVersionLabel} · 多端协同版'
                          : '亲亲宝贝 V${store.clientVersionLabel} · 本地演示版',
                      style: TextStyle(fontSize: 10.5, color: palette.muted2),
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

  Widget _sectionTitle(String text, AppPalette palette) {
    return Padding(
      padding: const EdgeInsets.fromLTRB(4, 20, 4, 9),
      child: Text(
        text,
        style: TextStyle(
          fontSize: 13,
          fontWeight: FontWeight.w700,
          color: palette.muted,
        ),
      ),
    );
  }

  Widget _card(AppPalette palette, Widget child) {
    return Container(
      decoration: BoxDecoration(
        color: palette.card,
        borderRadius: BorderRadius.circular(20),
        boxShadow: [
          BoxShadow(
            color: palette.shadow,
            blurRadius: 16,
            offset: const Offset(0, 5),
          )
        ],
      ),
      child: ClipRRect(
        borderRadius: BorderRadius.circular(20),
        child: child,
      ),
    );
  }

  Widget _navRow(
    AppPalette palette, {
    required String title,
    required String subtitle,
    required IconData icon,
    required VoidCallback onTap,
    bool showUnverifiedBadge = false,
  }) {
    return Material(
      color: Colors.transparent,
      child: InkWell(
        onTap: onTap,
        child: Padding(
          padding: const EdgeInsets.fromLTRB(14, 12, 10, 12),
          child: Row(
            children: [
              SoftIcon(
                icon: icon,
                background: palette.coralSoft,
                foreground: palette.coralInk,
                size: 38,
              ),
              const SizedBox(width: 11),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      title,
                      style: TextStyle(fontSize: 13.5, color: palette.ink),
                    ),
                    const SizedBox(height: 1),
                    Text(
                      subtitle,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        fontSize: 10.5,
                        height: 1.4,
                        color: palette.muted,
                      ),
                    ),
                  ],
                ),
              ),
              if (showUnverifiedBadge) ...[
                const SizedBox(width: 8),
                const UnverifiedCertificateBadge(),
                const SizedBox(width: 4),
              ],
              Icon(
                Icons.chevron_right_rounded,
                size: 18,
                color: palette.muted2,
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _choiceRow(
    BuildContext context,
    AppPalette palette, {
    required String title,
    required String subtitle,
    required bool isActive,
    required VoidCallback onTap,
  }) {
    return InkWell(
      onTap: onTap,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 11),
        child: Row(
          children: [
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    title,
                    style: TextStyle(
                      fontSize: 13,
                      fontWeight: isActive ? FontWeight.w600 : FontWeight.w400,
                      color: palette.ink,
                    ),
                  ),
                  const SizedBox(height: 1),
                  Text(
                    subtitle,
                    style: TextStyle(fontSize: 10.5, color: palette.muted),
                  ),
                ],
              ),
            ),
            if (isActive)
              Icon(Icons.check_circle_rounded, size: 20, color: palette.coral)
            else
              Icon(Icons.circle_outlined, size: 20, color: palette.lineStrong),
          ],
        ),
      ),
    );
  }

  Widget _unitRow(
    BuildContext context,
    AppPalette palette,
    String title,
    List<String> options,
    int isActive,
    ValueChanged<int> onChanged,
  ) {
    return Padding(
      padding: const EdgeInsets.fromLTRB(14, 11, 14, 11),
      child: Row(
        children: [
          Text(title, style: TextStyle(fontSize: 13.5, color: palette.ink)),
          const Spacer(),
          Container(
            padding: const EdgeInsets.all(3),
            decoration: BoxDecoration(
              color: palette.bgDeep,
              borderRadius: BorderRadius.circular(12),
            ),
            child: Row(
              children: [
                for (var index = 0; index < options.length; index++)
                  GestureDetector(
                    onTap: () => onChanged(index),
                    child: AnimatedContainer(
                      duration: const Duration(milliseconds: 150),
                      padding: const EdgeInsets.symmetric(
                          horizontal: 16, vertical: 6),
                      decoration: BoxDecoration(
                        color: isActive == index
                            ? palette.card
                            : palette.card.withValues(alpha: 0),
                        borderRadius: BorderRadius.circular(9),
                      ),
                      child: Text(
                        options[index],
                        style: TextStyle(
                          fontSize: 12.5,
                          fontWeight: isActive == index
                              ? FontWeight.w700
                              : FontWeight.w400,
                          color: isActive == index
                              ? palette.coralInk
                              : palette.muted,
                        ),
                      ),
                    ),
                  ),
              ],
            ),
          ),
        ],
      ),
    );
  }

  Widget _menuRow(
    BuildContext context,
    AppPalette palette,
    IconData icon,
    String label,
    VoidCallback onTap, {
    bool danger = false,
  }) {
    return InkWell(
      onTap: onTap,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 14),
        child: Row(
          children: [
            Icon(icon,
                size: 19, color: danger ? palette.danger : palette.coralInk),
            const SizedBox(width: 10),
            Expanded(
              child: Text(
                label,
                style: TextStyle(
                  fontSize: 13.5,
                  color: danger ? palette.danger : palette.ink,
                ),
              ),
            ),
            Icon(Icons.chevron_right_rounded, size: 18, color: palette.muted2),
          ],
        ),
      ),
    );
  }

  Future<void> _changePassword(BuildContext context, AppStore store) async {
    final result = await showDialog<bool>(
      context: context,
      builder: (_) => _ChangePasswordDialog(store: store),
    );
    if (result == true && context.mounted) {
      if (store.isOnlineMode) {
        Navigator.of(context).popUntil((route) => route.isFirst);
        showToast(context, '密码已更新，请使用新密码重新登录');
      } else {
        showToast(context, '密码已修改（演示版仅本机生效）');
      }
    }
  }

  Future<void> _feedback(BuildContext context, AppStore store) async {
    final result = await showDialog<bool>(
      context: context,
      builder: (_) => _FeedbackDialog(store: store),
    );
    if (result == true && context.mounted) {
      showToast(
        context,
        store.isOnlineMode ? '感谢反馈，我们已收到' : '感谢反馈，已记录到本机',
      );
    }
  }

  Future<void> _policy(
      BuildContext context, String title, String content) async {
    final palette = AppPalette.of(context);
    await showDialog<void>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        backgroundColor: palette.card,
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(24)),
        title: Text(title),
        content: SingleChildScrollView(
          child: Text(
            content,
            style: TextStyle(
              fontSize: 12.5,
              color: palette.muted,
              height: 1.7,
            ),
          ),
        ),
        actions: [
          FilledButton(
            onPressed: () => Navigator.of(dialogContext).pop(),
            child: const Text('知道了'),
          ),
        ],
      ),
    );
  }

  Future<void> _logout(BuildContext context, AppStore store) async {
    final confirmed = await showConfirmDialog(
      context,
      title: '退出登录？',
      message: '退出后将清理本机缓存的家庭数据与偏好设置，需要凭家庭 ID 和密码，或新的邀请链接重新登录。',
      confirmText: '退出登录',
      danger: true,
    );
    if (!confirmed || !context.mounted) return;
    Navigator.of(context).popUntil((route) => route.isFirst);
    await store.logout();
  }

  static const _privacyText = '''
亲亲宝贝尊重并保护家庭隐私。本演示版的所有数据（宝宝档案、护理记录、设置）仅保存在当前设备，不会上传服务器，也不会与第三方共享。

正式版本中，家庭数据仅对已加入同一家庭的成员可见；服务端通过 JWT 派生家庭 ID，绝不信任客户端传入的 tenant 字段。宝宝头像、反馈截图等对象存储内容仅家庭成员可访问。

我们采用最小必要原则收集信息，不收集与照护无关的个人信息。你可以随时在「我的家 → 个性化与账号」中清除本机数据或退出登录。''';

  static const _childPolicyText = '''
本应用面向婴幼儿家庭。创建宝宝档案前，监护人需确认已阅读并同意《儿童个人信息保护规则及监护人须知》。

我们仅为家庭照护目的处理宝宝的小名、出生日期、性别、过敏原与成长记录。所有信息仅在家庭成员之间共享，不用于广告画像或对外提供。

监护人有权查看、更正或删除宝宝信息；管理员可在「宝宝档案」中编辑，或移除成员以收回访问权限。若发现信息处理异常，请通过意见反馈联系我们。''';
}

Future<void> _chooseVoiceProvider(
  BuildContext context,
  AppStore store,
  String provider,
) async {
  if (provider == 'server' && !store.settings.voicePrivacyAccepted) {
    final accepted = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('服务器语音隐私说明'),
        content: const Text('切换到服务器语音后，录音会上传用于本次转写，服务端不保存音频正文。'
            '网络不可用时会回退到系统语音。'),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('暂不使用'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('同意并切换'),
          ),
        ],
      ),
    );
    if (accepted != true || !context.mounted) return;
    await store.setVoicePrivacyAccepted(true);
  }
  await store.setVoiceAsrProvider(provider);
  if (context.mounted) {
    showToast(
      context,
      provider == 'server' ? '已切换为服务器语音' : '已切换为系统语音',
    );
  }
}

class _QuickActionsEditor extends StatelessWidget {
  const _QuickActionsEditor({required this.store});

  final AppStore store;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final main = store.settings.quickMain;
    final extras =
        store.settings.quickExtras.where((id) => !main.contains(id)).toList();
    final available = quickActionPool
        .map((action) => action.id)
        .where((id) => !main.contains(id) && !extras.contains(id))
        .toList();
    return Container(
      decoration: BoxDecoration(
        color: palette.card,
        borderRadius: BorderRadius.circular(20),
        boxShadow: [
          BoxShadow(
            color: palette.shadow,
            blurRadius: 16,
            offset: const Offset(0, 5),
          )
        ],
      ),
      padding: const EdgeInsets.fromLTRB(12, 12, 12, 12),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Text(
                '主按钮 · 3 个',
                style: TextStyle(
                  fontSize: 12,
                  fontWeight: FontWeight.w600,
                  color: palette.muted,
                ),
              ),
              const Spacer(),
              Text(
                '长按拖动排序',
                style: TextStyle(fontSize: 10, color: palette.muted2),
              ),
            ],
          ),
          const SizedBox(height: 6),
          ReorderableListView.builder(
            shrinkWrap: true,
            physics: const NeverScrollableScrollPhysics(),
            buildDefaultDragHandles: false,
            itemCount: main.length,
            onReorder: (oldIndex, newIndex) {
              if (newIndex > oldIndex) newIndex -= 1;
              final next = [...main];
              final item = next.removeAt(oldIndex);
              next.insert(newIndex, item);
              store.setQuickActions(main: next, extras: extras);
            },
            itemBuilder: (context, index) => _mainRow(
              context,
              palette,
              main,
              index,
              key: ValueKey('main_${main[index]}'),
            ),
          ),
          const SizedBox(height: 12),
          Row(
            children: [
              Text(
                '左滑更多 · 最多 6 个',
                style: TextStyle(
                  fontSize: 12,
                  fontWeight: FontWeight.w600,
                  color: palette.muted,
                ),
              ),
              const Spacer(),
              Text(
                '${extras.length}/6',
                style: TextStyle(fontSize: 10, color: palette.muted2),
              ),
            ],
          ),
          const SizedBox(height: 4),
          if (extras.isNotEmpty)
            ReorderableListView.builder(
              shrinkWrap: true,
              physics: const NeverScrollableScrollPhysics(),
              buildDefaultDragHandles: false,
              itemCount: extras.length,
              onReorder: (oldIndex, newIndex) {
                if (newIndex > oldIndex) newIndex -= 1;
                final next = [...extras];
                final item = next.removeAt(oldIndex);
                next.insert(newIndex, item);
                store.setQuickActions(main: main, extras: next);
              },
              itemBuilder: (context, index) => _extraRow(
                context,
                palette,
                extras,
                index,
                key: ValueKey('extra_${extras[index]}'),
              ),
            ),
          if (extras.isEmpty)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 8),
              child: Text(
                '还没有扩展项，从下方勾选加入。',
                style: TextStyle(fontSize: 11, color: palette.muted2),
              ),
            ),
          if (available.isNotEmpty) ...[
            const SizedBox(height: 8),
            Text(
              '可加入',
              style: TextStyle(fontSize: 11, color: palette.muted2),
            ),
            const SizedBox(height: 6),
            Wrap(
              spacing: 7,
              runSpacing: 7,
              children: [
                for (final id in available)
                  TagPill(
                    label: quickActionById(id).label,
                    dense: true,
                    onTap: extras.length >= 6
                        ? () => showToast(context, '左滑扩展项最多 6 个')
                        : () => store.setQuickActions(
                              main: main,
                              extras: [...extras, id],
                            ),
                  ),
              ],
            ),
          ],
          const SizedBox(height: 10),
          Row(
            children: [
              Text(
                '已启用 ${main.length + extras.length} 个动作',
                style: TextStyle(fontSize: 10.5, color: palette.muted2),
              ),
              const Spacer(),
              TextButton(
                onPressed: () => store.setQuickActions(
                  main: const ['diaper', 'feed', 'sleep'],
                  extras: const [
                    'growth',
                    'temp',
                    'medicine',
                    'vaccine',
                    'skin'
                  ],
                ),
                style: TextButton.styleFrom(
                  minimumSize: const Size(0, 32),
                  padding: const EdgeInsets.symmetric(horizontal: 6),
                  textStyle: const TextStyle(fontSize: 11),
                ),
                child: const Text('恢复默认'),
              ),
            ],
          ),
        ],
      ),
    );
  }

  Widget _mainRow(
    BuildContext context,
    AppPalette palette,
    List<String> main,
    int index, {
    Key? key,
  }) {
    final action = quickActionById(main[index]);
    final tone = quickToneColor(palette, action.tone);
    final soft = quickSoftColor(palette, action.tone);
    return Padding(
      key: key,
      padding: const EdgeInsets.only(bottom: 7),
      child: Container(
        padding: const EdgeInsets.fromLTRB(8, 6, 6, 6),
        decoration: BoxDecoration(
          color: palette.cardSoft,
          borderRadius: BorderRadius.circular(14),
          border: Border.all(color: palette.line),
        ),
        child: Row(
          children: [
            Text(
              '${index + 1}',
              style: TextStyle(
                fontSize: 10,
                fontWeight: FontWeight.w700,
                color: palette.muted2,
              ),
            ),
            const SizedBox(width: 7),
            SoftIcon(
              icon: action.icon,
              background: soft,
              foreground: tone,
              size: 32,
              iconSize: 17,
            ),
            const SizedBox(width: 8),
            Expanded(
              child: Text(
                action.label,
                style: TextStyle(
                  fontSize: 13,
                  fontWeight: FontWeight.w600,
                  color: palette.ink,
                ),
              ),
            ),
            TextButton(
              onPressed: () => _replaceMain(context, main, index),
              style: TextButton.styleFrom(
                minimumSize: const Size(0, 30),
                padding: const EdgeInsets.symmetric(horizontal: 7),
                backgroundColor: palette.bgDeep,
                textStyle: const TextStyle(
                    fontSize: 10.5, fontWeight: FontWeight.w600),
              ),
              child: const Text('更换'),
            ),
            const SizedBox(width: 4),
            ReorderableDelayedDragStartListener(
              index: index,
              child: Padding(
                padding: const EdgeInsets.all(6),
                child: Icon(Icons.drag_indicator_rounded,
                    size: 18, color: palette.muted2),
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _extraRow(
    BuildContext context,
    AppPalette palette,
    List<String> extras,
    int index, {
    Key? key,
  }) {
    final action = quickActionById(extras[index]);
    final tone = quickToneColor(palette, action.tone);
    final soft = quickSoftColor(palette, action.tone);
    return Padding(
      key: key,
      padding: const EdgeInsets.only(bottom: 6),
      child: Row(
        children: [
          SoftIcon(
            icon: action.icon,
            background: soft,
            foreground: tone,
            size: 30,
            iconSize: 16,
          ),
          const SizedBox(width: 8),
          Expanded(
            child: Text(
              action.label,
              style: TextStyle(fontSize: 12.5, color: palette.ink),
            ),
          ),
          IconButton(
            onPressed: () => store.setQuickActions(
              main: store.settings.quickMain,
              extras: extras.where((id) => id != action.id).toList(),
            ),
            icon: Icon(Icons.close_rounded, size: 15, color: palette.muted2),
            style: IconButton.styleFrom(minimumSize: const Size(30, 30)),
            tooltip: '移出扩展项',
          ),
          ReorderableDelayedDragStartListener(
            index: index,
            child: Padding(
              padding: const EdgeInsets.all(6),
              child: Icon(Icons.drag_indicator_rounded,
                  size: 18, color: palette.muted2),
            ),
          ),
        ],
      ),
    );
  }

  Future<void> _replaceMain(
      BuildContext context, List<String> main, int index) async {
    final palette = AppPalette.of(context);
    final used = main.toSet();
    final choices =
        quickActionPool.where((action) => !used.contains(action.id)).toList();
    final picked = await showAppSheet<String>(
      context,
      SheetFrame(
        title: '更换主按钮',
        subtitle: '被换下的「${quickActionById(main[index]).label}」会自动移入左滑区',
        child: Column(
          children: [
            for (final action in choices)
              Padding(
                padding: const EdgeInsets.only(bottom: 8),
                child: Material(
                  color: palette.cardSoft,
                  borderRadius: BorderRadius.circular(14),
                  child: InkWell(
                    borderRadius: BorderRadius.circular(14),
                    onTap: () => Navigator.of(context).pop(action.id),
                    child: Padding(
                      padding: const EdgeInsets.symmetric(
                          horizontal: 13, vertical: 11),
                      child: Row(
                        children: [
                          SoftIcon(
                            icon: action.icon,
                            background: quickSoftColor(palette, action.tone),
                            foreground: quickToneColor(palette, action.tone),
                            size: 32,
                            iconSize: 17,
                          ),
                          const SizedBox(width: 10),
                          Text(
                            action.label,
                            style: TextStyle(
                              fontSize: 13.5,
                              color: palette.ink,
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
              ),
          ],
        ),
      ),
    );
    if (picked == null) return;
    final oldId = main[index];
    final nextMain = [...main];
    nextMain[index] = picked;
    var nextExtras = store.settings.quickExtras
        .where((id) => id != picked && !nextMain.contains(id))
        .toList();
    if (!nextExtras.contains(oldId) && nextExtras.length < 6) {
      nextExtras = [...nextExtras, oldId];
    }
    await store.setQuickActions(main: nextMain, extras: nextExtras);
  }
}

class _TagsEditor extends StatelessWidget {
  const _TagsEditor({required this.store});

  final AppStore store;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final tags = store.settings.customTags;
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.fromLTRB(14, 12, 14, 12),
      decoration: BoxDecoration(
        color: palette.card,
        borderRadius: BorderRadius.circular(20),
        boxShadow: [
          BoxShadow(
            color: palette.shadow,
            blurRadius: 16,
            offset: const Offset(0, 5),
          )
        ],
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            '全家共用标签 · 最长 8 字 · 最多 20 个',
            style: TextStyle(fontSize: 11, color: palette.muted),
          ),
          const SizedBox(height: 9),
          Wrap(
            spacing: 7,
            runSpacing: 7,
            children: [
              for (final tag in tags)
                GestureDetector(
                  onLongPress: () => _remove(context, tag),
                  child: Container(
                    padding:
                        const EdgeInsets.symmetric(horizontal: 12, vertical: 7),
                    decoration: BoxDecoration(
                      color: palette.sageSoft,
                      borderRadius: BorderRadius.circular(99),
                    ),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Text(
                          tag,
                          style: TextStyle(
                            fontSize: 12,
                            fontWeight: FontWeight.w500,
                            color: palette.sageInk,
                          ),
                        ),
                        const SizedBox(width: 4),
                        GestureDetector(
                          onTap: () => _remove(context, tag),
                          child: Icon(Icons.close_rounded,
                              size: 13, color: palette.sageInk),
                        ),
                      ],
                    ),
                  ),
                ),
              TagPill(
                label: '＋ 新增标签',
                dense: true,
                onTap: () => _add(context),
              ),
            ],
          ),
          if (tags.isEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 6),
              child: Text(
                '还没有自定义标签。长按标签可删除。',
                style: TextStyle(fontSize: 10.5, color: palette.muted2),
              ),
            ),
        ],
      ),
    );
  }

  Future<void> _add(BuildContext context) async {
    final name = await showTextInputDialog(
      context,
      title: '新增全家共用标签',
      hintText: '标签名，最多 8 字',
      maxLength: 8,
    );
    if (name == null || name.isEmpty) return;
    try {
      await store.addCustomTag(name);
    } on ArgumentError catch (error) {
      if (context.mounted) showToast(context, error.message.toString());
    } on ApiException catch (error) {
      if (context.mounted) showToast(context, error.message);
    }
  }

  Future<void> _remove(BuildContext context, String tag) async {
    final confirmed = await showConfirmDialog(
      context,
      title: '删除标签「$tag」？',
      message: '已使用该标签的历史记录会保留标签文本，但标签不再出现在可选列表。',
      confirmText: '删除',
      danger: true,
    );
    if (!confirmed) return;
    try {
      await store.removeCustomTag(tag);
    } on ApiException catch (error) {
      if (context.mounted) showToast(context, error.message);
    }
  }
}

class _ChangePasswordDialog extends StatefulWidget {
  const _ChangePasswordDialog({required this.store});

  final AppStore store;

  @override
  State<_ChangePasswordDialog> createState() => _ChangePasswordDialogState();
}

class _ChangePasswordDialogState extends State<_ChangePasswordDialog> {
  final _oldPassword = TextEditingController();
  final _newPassword = TextEditingController();
  final _confirmPassword = TextEditingController();
  String? _error;
  bool _busy = false;

  @override
  void dispose() {
    _oldPassword.dispose();
    _newPassword.dispose();
    _confirmPassword.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    if (_oldPassword.text.isEmpty && !widget.store.mustChangePassword) {
      setState(() => _error = '请输入当前密码');
      return;
    }
    if (_newPassword.text.length < 6) {
      setState(() => _error = '新密码至少需要 6 位');
      return;
    }
    if (_newPassword.text != _confirmPassword.text) {
      setState(() => _error = '两次输入的新密码不一致');
      return;
    }
    if (widget.store.isOnlineMode) {
      setState(() {
        _error = null;
        _busy = true;
      });
      try {
        await widget.store.changePassword(
          currentPassword: _oldPassword.text,
          newPassword: _newPassword.text,
        );
      } on ApiException catch (e) {
        if (!mounted) return;
        setState(() {
          _error = e.message;
          _busy = false;
        });
        return;
      } catch (_) {
        if (!mounted) return;
        setState(() {
          _error = '修改密码失败，请稍后再试';
          _busy = false;
        });
        return;
      }
    }
    if (mounted) Navigator.of(context).pop(true);
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return AlertDialog(
      backgroundColor: palette.card,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(24)),
      title: const Text('修改密码'),
      content: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          TextField(
            controller: _oldPassword,
            obscureText: true,
            decoration: const InputDecoration(labelText: '当前密码'),
          ),
          const SizedBox(height: 10),
          TextField(
            controller: _newPassword,
            obscureText: true,
            decoration: const InputDecoration(labelText: '新密码（至少 6 位）'),
          ),
          const SizedBox(height: 10),
          TextField(
            controller: _confirmPassword,
            obscureText: true,
            decoration: const InputDecoration(labelText: '确认新密码'),
          ),
          if (_error != null) ...[
            const SizedBox(height: 8),
            Text(
              _error!,
              style: TextStyle(fontSize: 12, color: palette.danger),
            ),
          ],
          if (widget.store.isDemoMode) ...[
            const SizedBox(height: 8),
            Text(
              '演示版仅在本机校验，不连接服务端。',
              style: TextStyle(fontSize: 10.5, color: palette.muted2),
            ),
          ],
        ],
      ),
      actions: [
        TextButton(
          onPressed: _busy ? null : () => Navigator.of(context).pop(false),
          child: const Text('取消'),
        ),
        FilledButton(
          onPressed: _busy ? null : _submit,
          child: const Text('保存'),
        ),
      ],
    );
  }
}

class _FeedbackDialog extends StatefulWidget {
  const _FeedbackDialog({required this.store});

  final AppStore store;

  @override
  State<_FeedbackDialog> createState() => _FeedbackDialogState();
}

class _FeedbackShot {
  _FeedbackShot({required this.bytes, required this.contentType});

  final Uint8List bytes;
  final String contentType;
}

class _FeedbackDialogState extends State<_FeedbackDialog> {
  final _controller = TextEditingController();
  final List<_FeedbackShot> _screenshots = [];
  String? _error;
  bool _busy = false;

  static const int _maxScreenshots = 4;
  static const int _maxScreenshotBytes = 5 * 1024 * 1024;

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  Future<void> _addScreenshots() async {
    if (_busy || _screenshots.length >= _maxScreenshots) return;
    final remaining = _maxScreenshots - _screenshots.length;
    try {
      final files = await ImagePicker().pickMultiImage(
        imageQuality: 90,
        maxWidth: 1600,
        limit: remaining,
      );
      if (!mounted) return;
      for (final file in files.take(remaining)) {
        final type =
            (file.mimeType ?? _guessScreenshotType(file.name)).toLowerCase();
        if (type == 'image/heic' || type == 'image/heif') {
          setState(() => _error = '暂不支持 HEIC 截图，请先转换为 JPG');
          continue;
        }
        if (type != 'image/jpeg' &&
            type != 'image/jpg' &&
            type != 'image/png' &&
            type != 'image/webp') {
          setState(() => _error = '截图仅支持 JPG、PNG 或 WebP');
          continue;
        }
        final bytes = await file.readAsBytes();
        if (bytes.isEmpty) continue;
        if (bytes.length > _maxScreenshotBytes) {
          setState(() => _error = '单张截图不能超过 5MB');
          continue;
        }
        if (!mounted) return;
        setState(() {
          _error = null;
          _screenshots.add(_FeedbackShot(
            bytes: bytes,
            contentType: type == 'image/jpg' ? 'image/jpeg' : type,
          ));
        });
      }
    } catch (_) {
      if (mounted) setState(() => _error = '无法读取截图，请检查相册权限');
    }
  }

  static String _guessScreenshotType(String name) {
    final lower = name.toLowerCase();
    if (lower.endsWith('.png')) return 'image/png';
    if (lower.endsWith('.webp')) return 'image/webp';
    return 'image/jpeg';
  }

  Future<void> _submit() async {
    final content = _controller.text.trim();
    if (content.length < 2) {
      setState(() => _error = '请至少输入 2 个字');
      return;
    }
    if (widget.store.isOnlineMode) {
      if (_screenshots.isNotEmpty && !widget.store.api.usesTusUploads) {
        setState(() => _error = '当前服务器暂不支持截图上传');
        return;
      }
      setState(() {
        _error = null;
        _busy = true;
      });
      try {
        final ids = <String>[];
        for (final shot in _screenshots) {
          ids.add(await widget.store.uploadFeedbackScreenshot(
            shot.bytes,
            contentType: shot.contentType,
          ));
        }
        await widget.store.submitFeedback(
          content: content,
          screenshotObjectIds: ids,
        );
      } on ApiException catch (e) {
        if (!mounted) return;
        setState(() {
          _error = e.message;
          _busy = false;
        });
        return;
      } catch (_) {
        if (!mounted) return;
        setState(() {
          _error = '提交失败，请稍后重试';
          _busy = false;
        });
        return;
      }
    }
    if (mounted) Navigator.of(context).pop(true);
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return AlertDialog(
      backgroundColor: palette.card,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(24)),
      title: const Text('意见反馈'),
      content: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          TextField(
            controller: _controller,
            minLines: 4,
            maxLines: 6,
            maxLength: 300,
            decoration: const InputDecoration(hintText: '告诉我们哪里可以做得更好…'),
          ),
          const SizedBox(height: 10),
          Row(
            children: [
              Text(
                '截图（选填，最多 $_maxScreenshots 张）',
                style: TextStyle(fontSize: 11.5, color: palette.muted),
              ),
              const Spacer(),
              if (_screenshots.length < _maxScreenshots)
                TextButton.icon(
                  onPressed: _busy ? null : _addScreenshots,
                  icon:
                      const Icon(Icons.add_photo_alternate_outlined, size: 18),
                  label: const Text('添加'),
                ),
            ],
          ),
          if (_screenshots.isNotEmpty)
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                for (var i = 0; i < _screenshots.length; i++)
                  Stack(
                    clipBehavior: Clip.none,
                    children: [
                      ClipRRect(
                        borderRadius: BorderRadius.circular(10),
                        child: Image.memory(
                          _screenshots[i].bytes,
                          width: 58,
                          height: 58,
                          fit: BoxFit.cover,
                          cacheWidth: 120,
                        ),
                      ),
                      Positioned(
                        top: -8,
                        right: -8,
                        child: IconButton(
                          onPressed: _busy
                              ? null
                              : () => setState(() => _screenshots.removeAt(i)),
                          icon: const Icon(Icons.cancel, size: 18),
                          color: palette.muted,
                          padding: EdgeInsets.zero,
                          constraints: const BoxConstraints(
                            minWidth: 24,
                            minHeight: 24,
                          ),
                        ),
                      ),
                    ],
                  ),
              ],
            ),
          if (_error != null) ...[
            const SizedBox(height: 6),
            Text(
              _error!,
              style: TextStyle(fontSize: 12, color: palette.danger),
            ),
          ],
        ],
      ),
      actions: [
        TextButton(
          onPressed: _busy ? null : () => Navigator.of(context).pop(false),
          child: const Text('取消'),
        ),
        FilledButton(
          onPressed: _busy ? null : _submit,
          child: const Text('提交'),
        ),
      ],
    );
  }
}

Widget _switchRow(
  AppPalette palette,
  String title,
  String subtitle,
  bool value,
  ValueChanged<bool> onChanged,
) {
  return Padding(
    padding: const EdgeInsets.fromLTRB(14, 6, 6, 6),
    child: Row(
      children: [
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                title,
                style: TextStyle(fontSize: 13.5, color: palette.ink),
              ),
              const SizedBox(height: 1),
              Text(
                subtitle,
                style: TextStyle(fontSize: 10.5, color: palette.muted),
              ),
            ],
          ),
        ),
        Switch(value: value, onChanged: onChanged),
      ],
    ),
  );
}

/// 存储分区（V1.4 §7）:流量提醒开关 + 缩略图/原图分区统计与清理 + 全部清理。
class _StorageSection extends StatefulWidget {
  const _StorageSection({required this.store});

  final AppStore store;

  @override
  State<_StorageSection> createState() => _StorageSectionState();
}

class _StorageSectionState extends State<_StorageSection> {
  int _thumbBytes = 0;
  int _originalBytes = 0;
  bool _loading = true;
  bool _failed = false;
  String? _busyKey;

  bool get _busy => _busyKey != null;

  @override
  void initState() {
    super.initState();
    _read();
  }

  Future<void> _read() async {
    try {
      final thumb = await widget.store
          .mediaCachePartitionBytes(AppStore.cachePartitionThumb);
      final original = await widget.store
          .mediaCachePartitionBytes(AppStore.cachePartitionOriginal);
      if (!mounted) return;
      setState(() {
        _thumbBytes = thumb;
        _originalBytes = original;
        _loading = false;
        _failed = false;
      });
    } catch (_) {
      // Statistics must never block the settings page (V1.4 §7.1).
      if (!mounted) return;
      setState(() {
        _loading = false;
        _failed = true;
      });
    }
  }

  Future<void> _clearPartition(
    String partition,
    String label,
    int before,
  ) async {
    if (_busy || _loading) return;
    final capText =
        partition == AppStore.cachePartitionThumb ? '200 MB' : '500 MB';
    final confirmed = await showConfirmDialog(
      context,
      title: '清理$label缓存？',
      message:
          '将删除本机已缓存的$label（上限 $capText），下次打开会重新下载。已保存到手机相册的内容不受影响。',
      confirmText: '清理',
      danger: true,
    );
    if (!confirmed || !mounted) return;
    setState(() => _busyKey = partition);
    try {
      await widget.store.clearMediaPartition(partition);
      await _read();
      if (mounted) {
        showToast(
          context,
          before > 0 ? '$label缓存已清理，释放 ${_formatBytes(before)}' : '$label缓存已清理',
        );
      }
    } finally {
      if (mounted) setState(() => _busyKey = null);
    }
  }

  Future<void> _clearAll() async {
    if (_busy || _loading) return;
    final confirmed = await showConfirmDialog(
      context,
      title: '清理全部缓存？',
      message: '将删除已缓存的图片、视频和本地缓存的日记、相册元数据，下次打开会重新同步。已保存到手机相册的照片不会受影响。',
      confirmText: '清理',
      danger: true,
    );
    if (!confirmed || !mounted) return;
    final before = _thumbBytes + _originalBytes;
    setState(() => _busyKey = 'all');
    try {
      await widget.store.clearLocalCache();
      await _read();
      if (mounted) {
        showToast(context, before > 0 ? '已清理缓存，释放 ${_formatBytes(before)}' : '缓存已清理');
      }
    } finally {
      if (mounted) setState(() => _busyKey = null);
    }
  }

  static String _formatBytes(int bytes) {
    if (bytes <= 0) return '0 MB';
    if (bytes < 1024 * 1024) {
      return '${(bytes / 1024).toStringAsFixed(1)} KB';
    }
    return '${(bytes / (1024 * 1024)).toStringAsFixed(1)} MB';
  }

  Widget _cacheRow({
    required AppPalette palette,
    required IconData icon,
    required String title,
    required String subtitle,
    required bool busy,
    required VoidCallback? onTap,
  }) {
    return InkWell(
      onTap: onTap,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 14),
        child: Row(
          children: [
            Icon(icon, size: 19, color: palette.coralInk),
            const SizedBox(width: 10),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    title,
                    style: TextStyle(fontSize: 13.5, color: palette.ink),
                  ),
                  const SizedBox(height: 2),
                  Text(
                    busy ? '正在清理…' : subtitle,
                    style: TextStyle(fontSize: 11, color: palette.muted),
                  ),
                ],
              ),
            ),
            if (busy)
              const SizedBox(
                width: 16,
                height: 16,
                child: CircularProgressIndicator(strokeWidth: 2),
              )
            else
              Icon(Icons.chevron_right_rounded,
                  size: 18, color: palette.muted2),
          ],
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final settings = widget.store.settings;
    final thumbSubtitle = _loading
        ? '统计中…'
        : _failed
            ? '—'
            : '已缓存 ${_formatBytes(_thumbBytes)} · 上限 200 MB · 仅本机';
    final originalSubtitle = _loading
        ? '统计中…'
        : _failed
            ? '—'
            : '已缓存 ${_formatBytes(_originalBytes)} · 上限 500 MB · 仅本机';
    return Column(
      children: [
        _switchRow(
          palette,
          '移动网络播放提醒',
          '在线播放视频前提醒，可能消耗较多流量 · 仅本机',
          settings.cellularVideoReminder,
          widget.store.setCellularVideoReminder,
        ),
        Divider(color: palette.line, height: 1),
        _cacheRow(
          palette: palette,
          icon: Icons.photo_outlined,
          title: '缩略图缓存',
          subtitle: thumbSubtitle,
          busy: _busyKey == AppStore.cachePartitionThumb,
          onTap: _busy
              ? null
              : () => _clearPartition(
                    AppStore.cachePartitionThumb,
                    '缩略图',
                    _thumbBytes,
                  ),
        ),
        Divider(color: palette.line, height: 1),
        _cacheRow(
          palette: palette,
          icon: Icons.high_quality_outlined,
          title: '原图与视频缓存',
          subtitle: originalSubtitle,
          busy: _busyKey == AppStore.cachePartitionOriginal,
          onTap: _busy
              ? null
              : () => _clearPartition(
                    AppStore.cachePartitionOriginal,
                    '原图与视频',
                    _originalBytes,
                  ),
        ),
        Divider(color: palette.line, height: 1),
        _cacheRow(
          palette: palette,
          icon: Icons.cleaning_services_outlined,
          title: '清理全部缓存',
          subtitle: '含本地记录缓存，下次打开会重新同步',
          busy: _busyKey == 'all',
          onTap: _busy ? null : _clearAll,
        ),
      ],
    );
  }
}
