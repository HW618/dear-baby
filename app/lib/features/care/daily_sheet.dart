import 'package:flutter/material.dart';
import 'package:uuid/uuid.dart';

import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/utils/units.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/core/widgets/photo_attachment_picker.dart';
import 'package:dear_baby/core/widgets/time_quick_picker.dart';
import 'package:dear_baby/features/care/record_utils.dart';

class DailySheet extends StatefulWidget {
  const DailySheet({super.key, this.initialType = CareType.temperature, this.existing});

  final CareType initialType;
  final CareRecord? existing;

  @override
  State<DailySheet> createState() => _DailySheetState();
}

class _DailySheetState extends State<DailySheet> {
  late AppStore _store;
  late CareType _type;
  late DateTime _at;
  bool _customTime = false;
  late TextEditingController _note;
  late TextEditingController _temperature;
  late TextEditingController _medicineName;
  late TextEditingController _medicineDose;
  late TextEditingController _customSkin;
  String _spitAmount = '少量';
  String _mood = '开心';
  String _skin = '正常';
  String _customSkinValue = '';
  bool _customSkinFormOpen = false;
  String? _skinInlineError;
  final Set<String> _tags = {};
  final Set<String> _symptoms = {};
  late TextEditingController _illnessTemperature;
  late TextEditingController _illnessNote;
  bool _illnessVisited = false;
  String? _error;
  late List<MediaAttachment> _photos;

  static const _fixedSkins = ['正常', '红疹', '干燥', '红屁屁'];

  @override
  void initState() {
    super.initState();
    _store = StoreProvider.read(context);
    final existing = widget.existing;
    _type = existing?.type ?? widget.initialType;
    _at = existing?.at ?? initialTimeForSelectedDate(_store.selectedDate);
    _customTime = existing != null;
    _note = TextEditingController(text: existing?.note ?? '');
    final celsius = existing?.temperatureC ?? 37.0;
    _temperature = TextEditingController(
      text: celsiusToInput(celsius, _store.settings.temperatureUnit)
          .toStringAsFixed(1),
    );
    _medicineName = TextEditingController(text: existing?.medicineName ?? '');
    _medicineDose = TextEditingController(text: existing?.medicineDose ?? '');
    _spitAmount = existing?.spitAmount ?? '少量';
    _mood = existing?.mood ?? '开心';
    _skin = existing?.skinStatus ?? '正常';
    _photos = List<MediaAttachment>.from(existing?.photos ?? const []);
    _customSkin = TextEditingController();
    _illnessTemperature = TextEditingController(
      text: existing?.illnessTemperatureC == null
          ? ''
          : celsiusToInput(
                  existing!.illnessTemperatureC!,
                  _store.settings.temperatureUnit,
                )
              .toStringAsFixed(1),
    );
    _illnessNote =
        TextEditingController(text: existing?.illnessNote ?? '');
    _illnessVisited = existing?.illnessVisited ?? false;
    if (existing != null) _symptoms.addAll(existing.illnessSymptoms);
    if (existing != null &&
        existing.skinStatus != null &&
        !_fixedSkins.contains(existing.skinStatus)) {
      _customSkinValue = existing.skinStatus!;
      _customSkin.text = existing.skinStatus!;
    }
    if (existing != null) {
      _tags.addAll(existing.tags);
    } else {
      final defaultTag = careTypeLabel(_type);
      if (defaultCareTags.contains(defaultTag) && defaultTag != '其他') {
        _tags.add(defaultTag);
      }
    }
  }

  @override
  void dispose() {
    _note.dispose();
    _temperature.dispose();
    _medicineName.dispose();
    _medicineDose.dispose();
    _customSkin.dispose();
    _illnessTemperature.dispose();
    _illnessNote.dispose();
    super.dispose();
  }

  String get _title {
    switch (_type) {
      case CareType.temperature:
        return '记录体温';
      case CareType.medicine:
        return '记录吃药';
      case CareType.spitUp:
        return '记录吐奶';
      case CareType.mood:
        return '记录情绪';
      case CareType.skin:
        return '记录皮肤';
      case CareType.illness:
        return '记录生病';
      default:
        return '记录日常状况';
    }
  }

  Future<void> _save() async {
    String? error;
    double? celsius;
    if (_type == CareType.temperature) {
      final value = double.tryParse(_temperature.text.trim());
      if (value == null) {
        error = '请输入有效体温';
      } else {
        celsius =
            inputToCelsius(value, _store.settings.temperatureUnit);
        if (celsius < 34 || celsius > 43) error = '体温超出合理范围（34–43℃）';
      }
    }
    if (_type == CareType.medicine) {
      final med = _medicineName.text.trim();
      if (med.isEmpty) {
        error = '请填写药品名称';
      } else if (med.length > 30) {
        error = '药品名称最多 30 字';
      } else if (_medicineDose.text.trim().length > 30) {
        error = '剂量最多 30 字';
      }
    }
    if (_type == CareType.skin && _customSkinFormOpen) {
      final raw = _customSkin.text.trim();
      if (raw.isEmpty) {
        error = '请先填写或取消自定义皮肤状态';
      } else {
        _applyCustomSkin(raw);
      }
    }
    if (_type == CareType.illness) {
      if (_symptoms.isEmpty && _illnessTemperature.text.trim().isEmpty) {
        error = '请至少选择一项症状或填写体温';
      }
      final rawTemp = _illnessTemperature.text.trim();
      if (error == null && rawTemp.isNotEmpty) {
        final value = double.tryParse(rawTemp);
        if (value == null) {
          error = '请输入有效体温';
        } else {
          final temp =
              inputToCelsius(value, _store.settings.temperatureUnit);
          if (temp < 34 || temp > 43) error = '体温超出合理范围（34–43℃）';
        }
      }
      if (_symptoms.any((s) => s.length > 20)) {
        error = '单个症状最多 20 字';
      }
      if (_illnessNote.text.trim().length > 500) {
        error = '病情备注最多 500 字';
      }
    }
    if (_type == CareType.note) {
      final text = _note.text.trim();
      if (text.isEmpty) {
        error = '写点什么再保存吧';
      } else if (text.length > 100) {
        error = '随手记最多 100 字';
      }
    } else if (error == null && _note.text.trim().length > 500) {
      error = '备注最多 500 字';
    }
    if (error != null) {
      setState(() => _error = error);
      return;
    }

    final isBackfill = widget.existing == null && !_store.selectedDateIsToday;
    if (isBackfill) {
      final confirmed = await confirmBackfillSave(context, _store.selectedDate);
      if (!confirmed || !mounted) return;
    }

    final existing = widget.existing;
    final record = CareRecord(
      id: existing?.id ?? const Uuid().v4(),
      type: _type,
      at: _at,
      recorder: existing?.recorder ?? _store.currentMemberName,
      version: existing?.version ?? 1,
      isBackfill: existing?.isBackfill ?? !isSameDate(_store.selectedDate, DateTime.now()),
      createdAt: existing?.createdAt,
      temperatureC: _type == CareType.temperature ? celsius : null,
      medicineName:
          _type == CareType.medicine ? _medicineName.text.trim() : null,
      medicineDose: _type == CareType.medicine
          ? (_medicineDose.text.trim().isEmpty ? null : _medicineDose.text.trim())
          : null,
      spitAmount: _type == CareType.spitUp ? _spitAmount : null,
      mood: _type == CareType.mood ? _mood : null,
      skinStatus: _type == CareType.skin ? _skin : null,
      illnessSymptoms:
          _type == CareType.illness ? _symptoms.toList() : const [],
      illnessTemperatureC: _type == CareType.illness &&
              _illnessTemperature.text.trim().isNotEmpty
          ? inputToCelsius(double.parse(_illnessTemperature.text.trim()),
              _store.settings.temperatureUnit)
          : null,
      illnessVisited: _type == CareType.illness && _illnessVisited,
      illnessNote: _type == CareType.illness &&
              _illnessNote.text.trim().isNotEmpty
          ? _illnessNote.text.trim()
          : null,
      note: _note.text.trim().isEmpty ? null : _note.text.trim(),
      tags: _tags.toList(),
      photos: _photos,
    );
    final ok = await saveCareRecordWithGuards(
      context,
      _store,
      record,
      isEdit: existing != null,
    );
    if (!ok || !mounted) return;
    Navigator.of(context).pop();
    showToast(
      context,
      saveSuccessMessage(
        _store,
        record.id,
        existing == null ? '已记录日常状况' : '已更新记录',
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final editing = widget.existing != null;
    final isPast = !editing && !_store.selectedDateIsToday;
    return SheetFrame(
      title: editing ? '编辑$_title' : (isPast ? '补录${careTypeLabel(_type)}' : _title),
      subtitle: isPast
          ? '补录 ${formatMonthDay(_store.selectedDate)} · 保存后单独归档'
          : '轻轻记下，家人都会看到',
      footer: SizedBox(
        width: double.infinity,
        child: FilledButton(
          onPressed: _save,
          child: Text(editing ? '保存修改' : '保存记录'),
        ),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (isPast) BackfillBanner(date: _store.selectedDate),
          if (!editing) _typePicker(palette),
          _typeBody(palette),
          const SizedBox(height: 14),
          TimeQuickPicker(
            value: _at,
            date: _store.selectedDate,
            isCustomSelected: _customTime,
            onCustomChanged: (value) => setState(() => _customTime = value),
            onChanged: (value) => setState(() => _at = value),
          ),
          const SizedBox(height: 14),
          _tagSection(palette),
          const SizedBox(height: 14),
          PhotoAttachmentPicker(
            photos: _photos,
            onAdd: () async {
              try {
                final added = await pickAndUploadCarePhotos(
                  context: context,
                  babyId: _store.baby.id,
                  category: 'status_note',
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
          const SizedBox(height: 14),
          TextField(
            controller: _note,
            minLines: 1,
            maxLines: 4,
            decoration: const InputDecoration(hintText: '备注（可选）'),
          ),
          if (_error != null) ...[
            const SizedBox(height: 10),
            Text(_error!, style: TextStyle(color: palette.danger, fontSize: 12.5)),
          ],
        ],
      ),
    );
  }

  Widget _typePicker(AppPalette palette) {
    final types = [
      CareType.temperature,
      CareType.medicine,
      CareType.mood,
      CareType.skin,
      CareType.illness,
      CareType.note,
    ];
    return Padding(
      padding: const EdgeInsets.only(bottom: 14),
      child: SingleChildScrollView(
        scrollDirection: Axis.horizontal,
        child: Row(
          children: [
            for (final type in types)
              Padding(
                padding: const EdgeInsets.only(right: 7),
                child: TagPill(
                  label: careTypeLabel(type),
                  dense: true,
                  isActive: _type == type,
                  onTap: () => setState(() {
                    _type = type;
                    _error = null;
                    _tags
                      ..clear()
                      ..addAll(
                        defaultCareTags.contains(careTypeLabel(type)) &&
                                careTypeLabel(type) != '其他'
                            ? [careTypeLabel(type)]
                            : const [],
                      );
                  }),
                ),
              ),
          ],
        ),
      ),
    );
  }

  Widget _typeBody(AppPalette palette) {
    switch (_type) {
      case CareType.temperature:
        final unit = _store.settings.temperatureUnit;
        return Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              '体温',
              style: TextStyle(fontSize: 12.5, color: palette.muted),
            ),
            const SizedBox(height: 7),
            TextField(
              controller: _temperature,
              keyboardType: const TextInputType.numberWithOptions(decimal: true),
              decoration: InputDecoration(
                suffixText: unit == TemperatureUnit.fahrenheit ? '℉' : '℃',
                hintText: unit == TemperatureUnit.fahrenheit ? '98.6' : '37.0',
              ),
            ),
            const SizedBox(height: 8),
            Wrap(
              spacing: 7,
              children: [
                for (final value in unit == TemperatureUnit.fahrenheit
                    ? [97.7, 98.6, 99.5, 100.4]
                    : [36.5, 37.0, 37.5, 38.0])
                  TagPill(
                    label: value.toStringAsFixed(1),
                    dense: true,
                    onTap: () => setState(
                        () => _temperature.text = value.toStringAsFixed(1)),
                  ),
              ],
            ),
            if (_temperatureValueCelsius != null && _temperatureValueCelsius! >= 38)
              Padding(
                padding: const EdgeInsets.only(top: 8),
                child: Text(
                  '体温偏高，建议持续观察；若宝宝精神不佳或持续发热，请及时就医。',
                  style: TextStyle(
                    fontSize: 11.5,
                    color: palette.danger,
                    height: 1.5,
                  ),
                ),
              ),
          ],
        );
      case CareType.medicine:
        return Column(
          children: [
            TextField(
              controller: _medicineName,
              decoration: const InputDecoration(labelText: '药品名称', hintText: '例如：维生素 D'),
            ),
            const SizedBox(height: 10),
            TextField(
              controller: _medicineDose,
              decoration: const InputDecoration(labelText: '剂量（可选）', hintText: '例如：1 滴 / 5ml'),
            ),
          ],
        );
      case CareType.spitUp:
        final spitOptions = [
          '少量',
          '较多',
          '喷射性',
          if (!['少量', '较多', '喷射性'].contains(_spitAmount)) _spitAmount,
        ];
        return _chipGroup(
          palette,
          '吐奶情况',
          spitOptions,
          _spitAmount,
          (value) => setState(() => _spitAmount = value),
        );
      case CareType.illness:
        return _illnessBody(palette);
      case CareType.mood:
        final moodOptions = [
          '开心',
          '烦躁',
          '哭闹',
          '困倦',
          if (!['开心', '烦躁', '哭闹', '困倦'].contains(_mood)) _mood,
        ];
        return _chipGroup(
          palette,
          '宝宝情绪',
          moodOptions,
          _mood,
          (value) => setState(() => _mood = value),
        );
      case CareType.skin:
        final customSelected =
            _customSkinValue.isNotEmpty && _skin == _customSkinValue;
        return Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              '皮肤状况',
              style: TextStyle(fontSize: 12.5, color: palette.muted),
            ),
            const SizedBox(height: 8),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                for (final item in _fixedSkins)
                  TagPill(
                    label: item,
                    isActive: _skin == item,
                    onTap: () => setState(() {
                      _skin = item;
                      _customSkinFormOpen = false;
                      _skinInlineError = null;
                    }),
                  ),
                TagPill(
                  label: _customSkinValue.isNotEmpty
                      ? _customSkinValue
                      : '＋自定义',
                  isActive: customSelected,
                  onTap: () => setState(() {
                    _customSkinFormOpen = true;
                    _customSkin.text = _customSkinValue;
                    _skinInlineError = null;
                  }),
                ),
              ],
            ),
            if (_customSkinFormOpen) ...[
              const SizedBox(height: 10),
              Container(
                padding: const EdgeInsets.all(10),
                decoration: BoxDecoration(
                  color: palette.bgDeep,
                  borderRadius: BorderRadius.circular(16),
                ),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    TextField(
                      controller: _customSkin,
                      maxLength: 20,
                      onChanged: (_) {
                        if (_skinInlineError != null) {
                          setState(() => _skinInlineError = null);
                        }
                      },
                      decoration: const InputDecoration(
                        hintText: '输入皮肤状况，最多 20 字（如：下巴口水疹）',
                        counterText: '',
                      ),
                    ),
                    if (_skinInlineError != null) ...[
                      const SizedBox(height: 6),
                      Text(
                        _skinInlineError!,
                        style: TextStyle(fontSize: 11.5, color: palette.danger),
                      ),
                    ],
                    const SizedBox(height: 8),
                    Row(
                      children: [
                        Expanded(
                          child: Text(
                            '仅属于当前记录，不进入全家标签池',
                            style: TextStyle(fontSize: 10.5, color: palette.muted2),
                          ),
                        ),
                        TextButton(
                          onPressed: () => setState(() {
                            _customSkinFormOpen = false;
                            _skinInlineError = null;
                          }),
                          style: TextButton.styleFrom(
                            minimumSize: const Size(0, 36),
                            padding: const EdgeInsets.symmetric(horizontal: 10),
                          ),
                          child: const Text('取消'),
                        ),
                        const SizedBox(width: 6),
                        FilledButton(
                          onPressed: _saveCustomSkinInline,
                          style: FilledButton.styleFrom(
                            minimumSize: const Size(0, 36),
                            padding: const EdgeInsets.symmetric(horizontal: 14),
                          ),
                          child: const Text('保存'),
                        ),
                      ],
                    ),
                  ],
                ),
              ),
            ],
          ],
        );
      default:
        return const SizedBox.shrink();
    }
  }

  void _saveCustomSkinInline() {
    final raw = _customSkin.text.trim();
    if (raw.isEmpty) {
      setState(() => _skinInlineError = '请输入皮肤状况');
      return;
    }
    setState(() {
      _applyCustomSkin(raw);
      _customSkinFormOpen = false;
      _skinInlineError = null;
    });
  }

  void _applyCustomSkin(String raw) {
    final trimmed = raw.length > 20 ? raw.substring(0, 20) : raw;
    if (_fixedSkins.contains(trimmed)) {
      _skin = trimmed;
      _customSkinValue = '';
    } else {
      _customSkinValue = trimmed;
      _skin = trimmed;
    }
  }

  double? get _temperatureValueCelsius {
    final value = double.tryParse(_temperature.text.trim());
    if (value == null) return null;
    return inputToCelsius(value, _store.settings.temperatureUnit);
  }

  Widget _illnessBody(AppPalette palette) {
    const symptomOptions = [
      '发烧',
      '咳嗽',
      '流鼻涕',
      '鼻塞',
      '腹泻',
      '呕吐',
      '皮疹',
      '精神差',
      '食欲差',
    ];
    final unit =
        _store.settings.temperatureUnit == TemperatureUnit.fahrenheit ? '℉' : '℃';
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text('症状（可多选）',
            style: TextStyle(fontSize: 12.5, color: palette.muted)),
        const SizedBox(height: 7),
        Wrap(
          spacing: 7,
          runSpacing: 7,
          children: [
            for (final symptom in symptomOptions)
              TagPill(
                label: symptom,
                dense: true,
                isActive: _symptoms.contains(symptom),
                onTap: () => setState(() {
                  if (!_symptoms.remove(symptom)) _symptoms.add(symptom);
                  _error = null;
                }),
              ),
          ],
        ),
        const SizedBox(height: 12),
        TextField(
          controller: _illnessTemperature,
          keyboardType: const TextInputType.numberWithOptions(decimal: true),
          decoration: InputDecoration(
            labelText: '体温（可选）',
            suffixText: unit,
            hintText: unit == '℉' ? '98.6' : '37.0',
          ),
        ),
        const SizedBox(height: 6),
        SwitchListTile(
          contentPadding: EdgeInsets.zero,
          title: const Text('已就医'),
          value: _illnessVisited,
          onChanged: (value) => setState(() => _illnessVisited = value),
        ),
        TextField(
          controller: _illnessNote,
          maxLines: 2,
          maxLength: 500,
          decoration: const InputDecoration(
            labelText: '病情备注（可选）',
            hintText: '例如：夜里开始低烧，精神状态尚可',
          ),
        ),
      ],
    );
  }

  Widget _chipGroup(
    AppPalette palette,
    String label,
    List<String> options,
    String value,
    ValueChanged<String> onSelected,
  ) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(label, style: TextStyle(fontSize: 12.5, color: palette.muted)),
        const SizedBox(height: 8),
        Wrap(
          spacing: 8,
          runSpacing: 8,
          children: [
            for (final option in options)
              TagPill(
                label: option,
                isActive: value == option,
                onTap: () => onSelected(option),
              ),
          ],
        ),
      ],
    );
  }

  Widget _tagSection(AppPalette palette) {
    final allTags = <String>{
      ...defaultCareTags,
      ..._store.settings.customTags,
      ...?widget.existing?.tags,
      ..._tags,
    }.toList();
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          children: [
            Text(
              '标签（最多 3 个）',
              style: TextStyle(
                fontSize: 12.5,
                fontWeight: FontWeight.w600,
                color: palette.inkSoft,
              ),
            ),
            const SizedBox(width: 6),
            Text(
              '${_tags.length}/3',
              style: TextStyle(fontSize: 11.5, color: palette.muted2),
            ),
            const Spacer(),
            TextButton(
              onPressed: () => _addCustomTag(context),
              style: TextButton.styleFrom(
                minimumSize: const Size(0, 32),
                padding: const EdgeInsets.symmetric(horizontal: 8),
                textStyle:
                    const TextStyle(fontSize: 11.5, fontWeight: FontWeight.w600),
              ),
              child: const Text('＋ 自定义标签'),
            ),
          ],
        ),
        const SizedBox(height: 4),
        Wrap(
          spacing: 7,
          runSpacing: 7,
          children: [
            for (final tag in allTags)
              TagPill(
                label: tag,
                dense: true,
                isActive: _tags.contains(tag),
                onTap: () => setState(() {
                  if (_tags.contains(tag)) {
                    _tags.remove(tag);
                  } else if (_tags.length >= 3) {
                    showToast(context, '每条记录最多选择 3 个标签');
                  } else {
                    _tags.add(tag);
                  }
                }),
              ),
          ],
        ),
      ],
    );
  }

  Future<void> _addCustomTag(BuildContext context) async {
    final name = await showTextInputDialog(
      context,
      title: '新增全家共用标签',
      hintText: '标签名，最多 8 字',
      maxLength: 8,
    );
    if (name == null || name.isEmpty) return;
    try {
      await _store.addCustomTag(name);
      if (mounted) setState(() => _tags.add(name));
    } on ArgumentError catch (error) {
      if (context.mounted) showToast(context, error.message.toString());
    } on ApiException catch (error) {
      if (context.mounted) showToast(context, error.message);
    }
  }
}
