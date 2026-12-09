import 'package:flutter/material.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/widgets/avatar_picker.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/features/family/export_page.dart';

class ProfilePage extends StatelessWidget {
  const ProfilePage({super.key});

  @override
  Widget build(BuildContext context) {
    final store = StoreProvider.of(context);
    final palette = AppPalette.of(context);
    final baby = store.baby;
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
                          '宝宝档案',
                          style: TextStyle(
                            fontSize: 22,
                            fontWeight: FontWeight.w700,
                            color: palette.ink,
                          ),
                        ),
                        Text(
                          '${baby.name}的成长底色',
                          style: TextStyle(fontSize: 11.5, color: palette.muted),
                        ),
                      ],
                    ),
                  ),
                  if (store.isAdmin)
                    TextButton(
                      onPressed: () => _openEditor(context, store),
                      child: const Text('编辑'),
                    ),
                ],
              ),
            ),
            Expanded(
              child: ListView(
                padding: const EdgeInsets.fromLTRB(16, 10, 16, 24),
                children: [
                  AppCard(
                    padding: const EdgeInsets.fromLTRB(18, 20, 18, 18),
                    child: Column(
                      children: [
                        Stack(
                          clipBehavior: Clip.none,
                          children: [
                            BabyAvatar(
                              size: 96,
                              avatarPath: store.resolvedBabyAvatarPath,
                              showRing: true,
                            ),
                            Positioned(
                              right: -2,
                              bottom: -2,
                              child: GestureDetector(
                                onTap: () => openBabyAvatarSheet(context, store),
                                child: Container(
                                  width: 32,
                                  height: 32,
                                  decoration: BoxDecoration(
                                    color: palette.coral,
                                    shape: BoxShape.circle,
                                    border: Border.all(
                                        color: palette.card, width: 2),
                                  ),
                                  child: const Icon(Icons.camera_alt_rounded,
                                      size: 15, color: Colors.white),
                                ),
                              ),
                            ),
                          ],
                        ),
                        const SizedBox(height: 12),
                        Text(
                          baby.name,
                          style: TextStyle(
                            fontSize: 22,
                            fontWeight: FontWeight.w800,
                            color: palette.ink,
                          ),
                        ),
                        const SizedBox(height: 3),
                        Text(
                          '${formatAge(baby.birthday)} · ${baby.sex}',
                          style: TextStyle(fontSize: 12.5, color: palette.muted),
                        ),
                        if (baby.allergy.isNotEmpty) ...[
                          const SizedBox(height: 8),
                          Container(
                            padding: const EdgeInsets.symmetric(
                                horizontal: 10, vertical: 4),
                            decoration: BoxDecoration(
                              color: palette.dangerSoft,
                              borderRadius: BorderRadius.circular(99),
                            ),
                            child: Row(
                              mainAxisSize: MainAxisSize.min,
                              children: [
                                Icon(Icons.warning_amber_rounded,
                                    size: 13, color: palette.danger),
                                const SizedBox(width: 4),
                                Text(
                                  baby.allergy,
                                  style: TextStyle(
                                    fontSize: 11,
                                    fontWeight: FontWeight.w600,
                                    color: palette.danger,
                                  ),
                                ),
                              ],
                            ),
                          ),
                        ],
                      ],
                    ),
                  ),
                  const SizedBox(height: 14),
                  AppCard(
                    padding: const EdgeInsets.symmetric(vertical: 2),
                    child: Column(
                      children: [
                        _infoRow('姓名', baby.fullName, palette),
                        _divider(palette),
                        _infoRow('出生日期', formatFullDate(baby.birthday), palette),
                        _divider(palette),
                        _infoRow('性别', baby.sex, palette),
                        _divider(palette),
                        _infoRow('过敏原',
                            baby.allergy.isEmpty ? '暂无' : baby.allergy, palette),
                        _divider(palette),
                        _infoRow('出生体重',
                            baby.birthWeight.isEmpty ? '未填写' : baby.birthWeight, palette),
                        _divider(palette),
                        _infoRow('出生身长',
                            baby.birthLength.isEmpty ? '未填写' : baby.birthLength, palette),
                        _divider(palette),
                        _infoRow('喂养方式', baby.feeding, palette),
                      ],
                    ),
                  ),
                  if (baby.note.isNotEmpty) ...[
                    const SizedBox(height: 14),
                    AppCard(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            '照护备注',
                            style: TextStyle(
                              fontSize: 12,
                              color: palette.muted,
                            ),
                          ),
                          const SizedBox(height: 5),
                          Text(
                            baby.note,
                            style: TextStyle(
                              fontSize: 13.5,
                              color: palette.ink,
                              height: 1.65,
                            ),
                          ),
                        ],
                      ),
                    ),
                  ],
                  const SizedBox(height: 14),
                  Container(
                    padding: const EdgeInsets.all(14),
                    decoration: BoxDecoration(
                      color: palette.cardSoft,
                      borderRadius: BorderRadius.circular(16),
                      border: Border.all(color: palette.line),
                    ),
                    child: Row(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Icon(Icons.shield_rounded,
                            size: 18, color: palette.sageInk),
                        const SizedBox(width: 8),
                        Expanded(
                          child: Text(
                            '宝宝档案仅家庭成员可见。新建档案前已确认《儿童个人信息保护规则及监护人须知》。',
                            style: TextStyle(
                              fontSize: 11.5,
                              color: palette.muted,
                              height: 1.55,
                            ),
                          ),
                        ),
                      ],
                    ),
                  ),
                  if (store.isAdmin || store.canRecord) ...[
                    const SizedBox(height: 16),
                    Row(
                      children: [
                        if (store.isAdmin)
                          Expanded(
                            child: OutlinedButton.icon(
                              onPressed: () => _openEditor(context, store),
                              icon: const Icon(Icons.edit_rounded, size: 17),
                              label: const Text('编辑档案'),
                            ),
                          ),
                        if (store.isAdmin && store.canRecord)
                          const SizedBox(width: 10),
                        if (store.canRecord)
                          Expanded(
                            child: FilledButton.icon(
                              onPressed: () => Navigator.of(context).push(
                                MaterialPageRoute(
                                  builder: (_) => const ExportPage(),
                                ),
                              ),
                              icon: const Icon(Icons.download_rounded, size: 17),
                              label: const Text('导出就医报告'),
                            ),
                          ),
                      ],
                    ),
                  ],
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _infoRow(String label, String value, AppPalette palette) {
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 13),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SizedBox(
            width: 86,
            child: Text(
              label,
              style: TextStyle(fontSize: 12.5, color: palette.muted),
            ),
          ),
          Expanded(
            child: Text(
              value,
              style: TextStyle(
                fontSize: 13.5,
                fontWeight: FontWeight.w500,
                color: palette.ink,
                height: 1.5,
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _divider(AppPalette palette) =>
      Divider(color: palette.line, height: 1, indent: 16, endIndent: 16);

  Future<void> _openEditor(BuildContext context, AppStore store) async {
    await showAppSheet(context, _BabyEditorSheet(baby: store.baby));
  }
}

class _BabyEditorSheet extends StatefulWidget {
  const _BabyEditorSheet({required this.baby});

  final BabyProfile baby;

  @override
  State<_BabyEditorSheet> createState() => _BabyEditorSheetState();
}

class _BabyEditorSheetState extends State<_BabyEditorSheet> {
  late AppStore _store;
  late TextEditingController _name;
  late TextEditingController _fullName;
  late TextEditingController _allergy;
  late TextEditingController _weight;
  late TextEditingController _length;
  late TextEditingController _feeding;
  late TextEditingController _note;
  late DateTime _birthday;
  late String _sex;
  String? _error;

  @override
  void initState() {
    super.initState();
    _store = StoreProvider.read(context);
    final baby = widget.baby;
    _name = TextEditingController(text: baby.name);
    _fullName = TextEditingController(text: baby.fullName);
    _allergy = TextEditingController(text: baby.allergy);
    _weight = TextEditingController(
        text: baby.birthWeight.replaceFirst(RegExp(r'\s*kg$', caseSensitive: false), ''));
    _length = TextEditingController(
        text: baby.birthLength.replaceFirst(RegExp(r'\s*cm$', caseSensitive: false), ''));
    _feeding = TextEditingController(text: baby.feeding);
    _note = TextEditingController(text: baby.note);
    _birthday = baby.birthday;
    _sex = baby.sex;
  }

  @override
  void dispose() {
    _name.dispose();
    _fullName.dispose();
    _allergy.dispose();
    _weight.dispose();
    _length.dispose();
    _feeding.dispose();
    _note.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    final nick = _name.text.trim();
    if (nick.isEmpty) {
      setState(() => _error = '请填写宝宝小名');
      return;
    }
    if (nick.runes.length > 12) {
      setState(() => _error = '宝宝小名最多 12 个字');
      return;
    }
    final weightText = _weight.text.trim();
    String normalizedWeight = '';
    if (weightText.isNotEmpty) {
      final wMatch = RegExp(r'-?\d+(?:\.\d+)?').firstMatch(weightText);
      final wVal = wMatch == null ? null : double.tryParse(wMatch.group(0)!);
      if (wVal == null || wVal < 0.3 || wVal > 30.0) {
        setState(() => _error = '出生体重需在 0.3–30.0 kg 之间');
        return;
      }
      normalizedWeight = '${wMatch!.group(0)!}kg';
    }
    final lengthText = _length.text.trim();
    String normalizedLength = '';
    if (lengthText.isNotEmpty) {
      final lMatch = RegExp(r'-?\d+(?:\.\d+)?').firstMatch(lengthText);
      final lVal = lMatch == null ? null : double.tryParse(lMatch.group(0)!);
      if (lVal == null || lVal < 25.0 || lVal > 120.0) {
        setState(() => _error = '出生身长需在 25–120 cm 之间');
        return;
      }
      normalizedLength = '${lMatch!.group(0)!}cm';
    }
    try {
      await _store.updateBaby(
        widget.baby.copyWith(
          name: nick,
          fullName: _fullName.text.trim().isEmpty
              ? nick
              : _fullName.text.trim(),
          birthday: _birthday,
          sex: _sex,
          allergy: _allergy.text.trim(),
          birthWeight: normalizedWeight,
          birthLength: normalizedLength,
          feeding:
              _feeding.text.trim().isEmpty ? '混合喂养' : _feeding.text.trim(),
          note: _note.text.trim(),
        ),
      );
      if (!mounted) return;
      Navigator.of(context).pop();
      showToast(context, '宝宝档案已更新');
    } on ApiException catch (e) {
      if (!mounted) return;
      if (e.isPreconditionFailed) {
        await _store.refreshFromServer();
        if (!mounted) return;
        Navigator.of(context).pop();
        showToast(context, '宝宝档案已被家人更新，已为你刷新最新状态');
        return;
      }
      setState(() => _error = e.message);
    }
  }

  Future<void> _pickBirthday() async {
    final picked = await showDatePicker(
      context: context,
      initialDate: _birthday,
      firstDate: DateTime(DateTime.now().year - 6),
      lastDate: dateOnly(DateTime.now()),
      helpText: '选择出生日期',
      cancelText: '取消',
      confirmText: '确定',
    );
    if (picked != null) setState(() => _birthday = picked);
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return SheetFrame(
      title: '编辑宝宝档案',
      subtitle: '档案由管理员维护，全家人同步看到',
      footer: SizedBox(
        width: double.infinity,
        child: FilledButton(onPressed: _save, child: const Text('保存档案')),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          _label('小名', palette),
          const SizedBox(height: 6),
          TextField(
            controller: _name,
            maxLength: 12,
            decoration: const InputDecoration(counterText: ''),
          ),
          const SizedBox(height: 12),
          _label('姓名', palette),
          const SizedBox(height: 6),
          TextField(
            controller: _fullName,
            maxLength: 40,
            decoration: const InputDecoration(counterText: ''),
          ),
          const SizedBox(height: 12),
          _label('出生日期', palette),
          const SizedBox(height: 6),
          Material(
            color: palette.cardSoft,
            borderRadius: BorderRadius.circular(16),
            child: InkWell(
              borderRadius: BorderRadius.circular(16),
              onTap: _pickBirthday,
              child: Container(
                padding:
                    const EdgeInsets.symmetric(horizontal: 15, vertical: 14),
                decoration: BoxDecoration(
                  borderRadius: BorderRadius.circular(16),
                  border: Border.all(color: palette.line),
                ),
                child: Row(
                  children: [
                    Text(
                      formatFullDate(_birthday),
                      style: TextStyle(fontSize: 14, color: palette.ink),
                    ),
                    const Spacer(),
                    Icon(Icons.calendar_today_rounded,
                        size: 17, color: palette.muted2),
                  ],
                ),
              ),
            ),
          ),
          const SizedBox(height: 12),
          _label('性别', palette),
          const SizedBox(height: 6),
          Wrap(
            spacing: 8,
            children: [
              for (final sex in ['女宝宝', '男宝宝'])
                TagPill(
                  label: sex,
                  isActive: _sex == sex,
                  onTap: () => setState(() => _sex = sex),
                ),
            ],
          ),
          const SizedBox(height: 12),
          _label('过敏原', palette),
          const SizedBox(height: 6),
          TextField(
            controller: _allergy,
            decoration: const InputDecoration(hintText: '例如：牛奶蛋白过敏'),
          ),
          const SizedBox(height: 12),
          Row(
            children: [
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    _label('出生体重 (kg)', palette),
                    const SizedBox(height: 6),
                    TextField(
                      controller: _weight,
                      keyboardType:
                          const TextInputType.numberWithOptions(decimal: true),
                      decoration: const InputDecoration(
                        hintText: '例如 3.35',
                        suffixText: 'kg',
                      ),
                    ),
                  ],
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    _label('出生身长 (cm)', palette),
                    const SizedBox(height: 6),
                    TextField(
                      controller: _length,
                      keyboardType:
                          const TextInputType.numberWithOptions(decimal: true),
                      decoration: const InputDecoration(
                        hintText: '例如 50',
                        suffixText: 'cm',
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ),
          const SizedBox(height: 12),
          _label('喂养方式', palette),
          const SizedBox(height: 6),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              for (final option in const ['混合喂养', '纯母乳', '配方奶', '辅食+奶'])
                TagPill(
                  label: option,
                  isActive: (_feeding.text.trim().isEmpty
                          ? '混合喂养'
                          : _feeding.text.trim()) ==
                      option,
                  onTap: () => setState(() => _feeding.text = option),
                ),
            ],
          ),
          const SizedBox(height: 12),
          _label('照护备注', palette),
          const SizedBox(height: 6),
          TextField(
            controller: _note,
            minLines: 2,
            maxLines: 4,
            decoration: const InputDecoration(hintText: '例如：夜里容易在 2 点左右醒一次'),
          ),
          if (_error != null) ...[
            const SizedBox(height: 10),
            Text(_error!, style: TextStyle(color: palette.danger, fontSize: 12.5)),
          ],
        ],
      ),
    );
  }

  Widget _label(String text, AppPalette palette) => Text(
        text,
        style: TextStyle(fontSize: 12.5, color: palette.muted),
      );
}
