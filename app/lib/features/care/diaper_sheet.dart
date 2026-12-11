import 'package:flutter/material.dart';
import 'package:uuid/uuid.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/core/widgets/photo_attachment_picker.dart';
import 'package:dear_baby/core/widgets/time_quick_picker.dart';
import 'package:dear_baby/features/care/record_utils.dart';

class DiaperSheet extends StatefulWidget {
  const DiaperSheet({super.key, this.existing, this.initialKind});

  final CareRecord? existing;
  final DiaperKind? initialKind;

  @override
  State<DiaperSheet> createState() => _DiaperSheetState();
}

class _DiaperSheetState extends State<DiaperSheet> {
  late AppStore _store;
  late DiaperKind _kind;
  late DateTime _at;
  bool _customTime = false;
  late TextEditingController _note;
  String _urineAmount = '中量';
  String _urineColor = '淡黄';
  String _stoolAmount = '中量';
  String _stoolColor = '金黄';
  final Set<String> _consistency = {'糊状/软便'};
  bool _rash = false;
  bool _barrierCream = false;
  late List<MediaAttachment> _photos;

  static const _stoolColors = [
    ('金黄/土黄', '金黄', Color(0xFFE4B24A)),
    ('黄绿/绿色', '黄绿', Color(0xFF9BB35A)),
    ('墨绿', '墨绿', Color(0xFF4F6B45)),
    ('灰白/陶土色', '灰白', Color(0xFFD9CFC2)),
    ('红色/带血丝', '红色', Color(0xFFC75B4E)),
    ('黑色', '黑色', Color(0xFF3A312C)),
  ];

  static const _consistencies = [
    '糊状/软便',
    '水样/稀便',
    '成型软条',
    '干硬',
    '带奶瓣',
    '带黏液',
    '有泡沫',
  ];

  static const _warnings = {
    '灰白': '灰白或陶土色便便可能与胆道问题有关，建议尽快就医并带上记录。',
    '红色': '红色或带血丝可能提示消化道出血或过敏，建议及时咨询医生。',
    '黑色': '黑色便便需排除非胎便因素；若宝宝精神不佳，请尽快就医。',
  };

  @override
  void initState() {
    super.initState();
    _store = StoreProvider.read(context);
    final existing = widget.existing;
    _kind = existing?.diaperKind ?? widget.initialKind ?? DiaperKind.pee;
    _at = existing?.at ?? initialTimeForSelectedDate(_store.selectedDate);
    _customTime = existing != null;
    _note = TextEditingController(text: existing?.note ?? '');
    _urineAmount = existing?.urineAmount ?? '中量';
    _urineColor = existing?.urineColor ?? '淡黄';
    _stoolAmount = existing?.stoolAmount ?? '中量';
    _stoolColor = existing?.stoolColor ?? '金黄';
    _rash = existing?.rash ?? false;
    _barrierCream = existing?.barrierCream ?? false;
    _photos = List<MediaAttachment>.from(existing?.photos ?? const []);
    if (existing != null && existing.stoolConsistency.isNotEmpty) {
      _consistency
        ..clear()
        ..addAll(existing.stoolConsistency);
    }
  }

  @override
  void dispose() {
    _note.dispose();
    super.dispose();
  }

  bool get _needsPee => _kind == DiaperKind.pee || _kind == DiaperKind.both;
  bool get _needsPoop => _kind == DiaperKind.poop || _kind == DiaperKind.both;

  Future<bool> _confirmDuplicate() async {
    final duplicate = _store.findRecentDuplicate(CareType.diaper, _at);
    if (duplicate == null || widget.existing != null) return true;
    final minutes = _at.difference(duplicate.at).abs().inMinutes;
    final lead = formatDuplicateLead(minutes);
    return showConfirmDialog(
      context,
      title: '刚刚记录过一次',
      message: '$lead ${duplicate.recorder} 刚记录过一次尿布，是否仍要保存？',
      confirmText: '仍然保存',
      cancelText: '取消',
    );
  }

  Future<void> _save() async {
    if (_kind != DiaperKind.dry && _needsPoop && _consistency.isEmpty) {
      showToast(context, '请选择至少一种便便性状');
      return;
    }
    if (_note.text.trim().length > 500) {
      showToast(context, '备注最多 500 字');
      return;
    }
    var forcedByLocalCheck = false;
    final recordIsPast = !isSameDate(_at, DateTime.now());
    final isBackfill = widget.existing == null && recordIsPast;
    if (isBackfill) {
      final confirmed = await confirmBackfillSave(context, _at);
      if (!confirmed || !mounted) return;
    } else {
      final duplicate = _store.findRecentDuplicate(CareType.diaper, _at);
      if (duplicate != null && widget.existing == null) {
        if (!await _confirmDuplicate() || !mounted) return;
        forcedByLocalCheck = true;
      }
    }
    final existing = widget.existing;
    final backfillFlag = existing == null
        ? recordIsPast
        : (isSameDate(existing.at, _at)
            ? existing.isBackfill
            : recordIsPast);
    final record = CareRecord(
      id: existing?.id ?? const Uuid().v4(),
      type: CareType.diaper,
      at: _at,
      recorder: existing?.recorder ?? _store.currentMemberName,
      version: existing?.version ?? 1,
      isBackfill: backfillFlag,
      createdAt: existing?.createdAt,
      diaperKind: _kind,
      urineAmount: _needsPee ? _urineAmount : null,
      urineColor: _needsPee ? _urineColor : null,
      stoolAmount: _needsPoop ? _stoolAmount : null,
      stoolColor: _needsPoop ? _stoolColor : null,
      stoolConsistency: _needsPoop ? _consistency.toList() : const [],
      rash: _rash,
      barrierCream: _barrierCream,
      note: _note.text.trim().isEmpty ? null : _note.text.trim(),
      tags: existing?.tags ?? const [],
      photos: _photos,
    );
    final ok = await saveCareRecordWithGuards(
      context,
      _store,
      record,
      isEdit: existing != null,
      force: forcedByLocalCheck,
    );
    if (!ok || !mounted) return;
    Navigator.of(context).pop();
    showToast(
      context,
      saveSuccessMessage(
        _store,
        record.id,
        existing != null
            ? '已更新尿布记录'
            : isBackfill
                ? '已补录到 ${formatMonthDay(_at)}'
                : '已保存尿布记录',
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final editing = widget.existing != null;
    final isPast = !editing && !isSameDate(_at, DateTime.now());
    return SheetFrame(
      title: editing ? '编辑尿布记录' : (isPast ? '补录尿布' : '记录尿布'),
      subtitle: isPast
          ? '补录 ${formatMonthDay(_at)} · 颜色和性状会进入报告'
          : '干爽、嘘嘘、便便都可以在这里记下',
      footer: SizedBox(
        width: double.infinity,
        child: FilledButton(
          onPressed: _save,
          child: Text(editing ? '保存修改' : (isPast ? '保存补录' : '保存尿布记录')),
        ),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (isPast) BackfillBanner(date: _at),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              for (final kind in DiaperKind.values)
                TagPill(
                  label: diaperKindLabel(kind),
                  isActive: _kind == kind,
                  icon: _kind == kind ? Icons.check_rounded : null,
                  onTap: () => setState(() => _kind = kind),
                ),
            ],
          ),
          const SizedBox(height: 14),
          TimeQuickPicker(
            value: _at,
            firstDate: dateOnly(_store.baby.birthday),
            lastDate: dateOnly(DateTime.now()),
            isCustomSelected: _customTime,
            onCustomChanged: (value) => setState(() => _customTime = value),
            onChanged: (value) => setState(() => _at = value),
          ),
          if (_needsPee) ...[
            const SizedBox(height: 14),
            _groupLabel('尿量', palette),
            Wrap(
              spacing: 8,
              children: [
                for (final amount in ['少', '中量', '多'])
                  TagPill(
                    label: amount,
                    dense: true,
                    isActive: _urineAmount == amount,
                    onTap: () => setState(() => _urineAmount = amount),
                  ),
              ],
            ),
            const SizedBox(height: 10),
            _groupLabel('尿色', palette),
            Wrap(
              spacing: 8,
              children: [
                for (final color in ['清澈', '淡黄', '深黄'])
                  TagPill(
                    label: color,
                    dense: true,
                    isActive: _urineColor == color,
                    onTap: () => setState(() => _urineColor = color),
                  ),
              ],
            ),
            if (_urineColor == '深黄')
              Padding(
                padding: const EdgeInsets.only(top: 8),
                child: Text(
                  '尿色偏深，可适当增加喂养或补水；若持续深黄请咨询医生。',
                  style: TextStyle(
                    fontSize: 11.5,
                    color: palette.amberInk,
                    height: 1.5,
                  ),
                ),
              ),
          ],
          if (_needsPoop) ...[
            const SizedBox(height: 14),
            _groupLabel('便便颜色（单选）', palette),
            const SizedBox(height: 8),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                for (final entry in _stoolColors)
                  GestureDetector(
                    onTap: () => setState(() => _stoolColor = entry.$2),
                    child: AnimatedContainer(
                      duration: const Duration(milliseconds: 160),
                      width: 100,
                      padding: const EdgeInsets.fromLTRB(10, 10, 10, 10),
                      decoration: BoxDecoration(
                        color: _stoolColor == entry.$2
                            ? palette.coralSoft
                            : palette.cardSoft,
                        borderRadius: BorderRadius.circular(14),
                        border: Border.all(
                          color: _stoolColor == entry.$2
                              ? palette.coral
                              : palette.line,
                          width: _stoolColor == entry.$2 ? 1.6 : 1,
                        ),
                      ),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Container(
                            width: 26,
                            height: 26,
                            decoration: BoxDecoration(
                              color: entry.$3,
                              shape: BoxShape.circle,
                              border: Border.all(color: palette.lineStrong),
                            ),
                          ),
                          const SizedBox(height: 6),
                          Text(
                            entry.$1,
                            style: TextStyle(
                              fontSize: 11.5,
                              color: palette.inkSoft,
                              height: 1.35,
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
              ],
            ),
            if (_warnings.containsKey(_stoolColor))
              Container(
                margin: const EdgeInsets.only(top: 10),
                padding: const EdgeInsets.all(11),
                decoration: BoxDecoration(
                  color: palette.dangerSoft,
                  borderRadius: BorderRadius.circular(14),
                ),
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Icon(Icons.warning_amber_rounded,
                        size: 18, color: palette.danger),
                    const SizedBox(width: 7),
                    Expanded(
                      child: Text(
                        _warnings[_stoolColor]!,
                        style: TextStyle(
                          fontSize: 11.8,
                          color: palette.danger,
                          height: 1.55,
                        ),
                      ),
                    ),
                  ],
                ),
              ),
            const SizedBox(height: 12),
            _groupLabel('性状（可多选）', palette),
            const SizedBox(height: 6),
            Wrap(
              spacing: 7,
              runSpacing: 7,
              children: [
                for (final item in _consistencies)
                  TagPill(
                    label: item,
                    dense: true,
                    isActive: _consistency.contains(item),
                    onTap: () => setState(() {
                      if (_consistency.contains(item)) {
                        _consistency.remove(item);
                      } else {
                        _consistency.add(item);
                      }
                    }),
                  ),
              ],
            ),
            const SizedBox(height: 10),
            _groupLabel('便量', palette),
            Wrap(
              spacing: 8,
              children: [
                for (final amount in ['少', '中量', '多'])
                  TagPill(
                    label: amount,
                    dense: true,
                    isActive: _stoolAmount == amount,
                    onTap: () => setState(() => _stoolAmount = amount),
                  ),
              ],
            ),
          ],
          const SizedBox(height: 14),
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 4),
            decoration: BoxDecoration(
              color: palette.cardSoft,
              borderRadius: BorderRadius.circular(16),
              border: Border.all(color: palette.line),
            ),
            child: Column(
              children: [
                _switchRow(
                  '红屁屁',
                  _rash,
                  (value) => setState(() => _rash = value),
                  palette,
                ),
                Container(height: 1, width: double.infinity, color: palette.line),
                _switchRow(
                  '已涂护臀膏',
                  _barrierCream,
                  (value) => setState(() => _barrierCream = value),
                  palette,
                ),
              ],
            ),
          ),
          const SizedBox(height: 12),
          PhotoAttachmentPicker(
            photos: _photos,
            onAdd: () async {
              try {
                final added = await pickAndUploadCarePhotos(
                  context: context,
                  babyId: _store.baby.id,
                  category: 'diaper',
                  remaining: 3 - _photos.length,
                  upload: _store.api.uploadCarePhoto,
                );
                if (!mounted) return;
                setState(() => _photos = [..._photos, ...added]);
              } on CarePhotoException catch (e) {
                if (context.mounted) showToast(context, e.message);
              } catch (_) {
                if (context.mounted) showToast(context, '照片上传失败，请重试');
              }
            },
            onRemove: (photo) async {
              setState(() => _photos = _photos
                  .where((p) => p.storageObjectId != photo.storageObjectId)
                  .toList());
            },
          ),
          const SizedBox(height: 12),
          TextField(
            controller: _note,
            minLines: 1,
            maxLines: 3,
            decoration: const InputDecoration(hintText: '备注（可选）'),
          ),
        ],
      ),
    );
  }

  Widget _groupLabel(String text, AppPalette palette) => Text(
        text,
        style: TextStyle(
          fontSize: 12.5,
          fontWeight: FontWeight.w600,
          color: palette.muted,
        ),
      );

  Widget _switchRow(
    String label,
    bool value,
    ValueChanged<bool> onChanged,
    AppPalette palette,
  ) {
    return Row(
      children: [
        Expanded(
          child: Text(
            label,
            style: TextStyle(fontSize: 13.5, color: palette.inkSoft),
          ),
        ),
        Switch(value: value, onChanged: onChanged),
      ],
    );
  }
}
