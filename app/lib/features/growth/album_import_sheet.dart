import 'dart:io';

import 'package:flutter/material.dart';

import 'package:dear_baby/core/media/photo_metadata.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/features/growth/album_import_controller.dart';

/// Confirms a mixed image/video batch before it enters the resumable upload
/// queue. Missing capture times are resolved once for the whole batch.
Future<bool> showAlbumImportSheet(
  BuildContext context,
  List<AlbumImportItem> items,
) async {
  if (items.isEmpty) return false;
  final store = StoreProvider.read(context);
  if (store.uploadQueue == null) {
    showToast(context, '请先连接家庭服务器，再导入相册');
    return false;
  }
  final result = await showAppSheet<bool>(
    context,
    _AlbumImportSheet(items: items),
  );
  return result == true;
}

class _AlbumImportSheet extends StatefulWidget {
  const _AlbumImportSheet({required this.items});

  final List<AlbumImportItem> items;

  @override
  State<_AlbumImportSheet> createState() => _AlbumImportSheetState();
}

class _AlbumImportSheetState extends State<_AlbumImportSheet> {
  MissingTimeChoice _choice = MissingTimeChoice.fileTime;
  DateTime? _pickedDate;
  bool _busy = false;

  int get _imageCount =>
      widget.items.where((item) => !item.isVideo).length;
  int get _videoCount => widget.items.where((item) => item.isVideo).length;
  int get _missingTimeCount =>
      widget.items.where((item) => !item.hasEmbeddedTime).length;

  Future<void> _pickDate() async {
    final now = DateTime.now();
    final picked = await showDatePicker(
      context: context,
      initialDate: _pickedDate ?? now,
      firstDate: DateTime(2000),
      lastDate: now,
      helpText: '选择这批照片的拍摄日期',
    );
    if (picked != null) {
      setState(() {
        _pickedDate = picked;
        _choice = MissingTimeChoice.pickDate;
      });
    }
  }

  Future<void> _enqueue() async {
    if (_busy) return;
    final store = StoreProvider.of(context);
    final queue = store.uploadQueue;
    if (queue == null) return;
    if (_choice == MissingTimeChoice.pickDate && _pickedDate == null) {
      showToast(context, '请先选择日期');
      return;
    }
    setState(() => _busy = true);
    try {
      final controller = AlbumImportController(api: store.api);
      final count = await controller.enqueue(
        queue: queue,
        babyId: store.baby.id,
        items: widget.items,
        missingTimeChoice: _choice,
        pickedDate: _pickedDate,
      );
      if (!mounted) return;
      Navigator.of(context).pop(true);
      showToast(context, '已加入上传队列 $count 项');
    } catch (_) {
      if (mounted) {
        setState(() => _busy = false);
        showToast(context, '加入上传队列失败，请重试');
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final subtitle = [
      '图片 $_imageCount',
      if (_videoCount > 0) '视频 $_videoCount',
      if (_missingTimeCount > 0) '$_missingTimeCount 项缺少拍摄时间',
    ].join(' · ');
    return SheetFrame(
      title: '导入到相册',
      subtitle: subtitle,
      maxHeightFactor: .92,
      footer: SizedBox(
        width: double.infinity,
        child: FilledButton.icon(
          onPressed: _busy ? null : _enqueue,
          icon: _busy
              ? const SizedBox(
                  width: 16,
                  height: 16,
                  child: CircularProgressIndicator(strokeWidth: 2),
                )
              : const Icon(Icons.cloud_upload_outlined, size: 18),
          label: Text(_busy
              ? '正在加入队列…'
              : '加入上传队列（${widget.items.length}）'),
        ),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (_missingTimeCount > 0) ...[
            _missingTimeCard(palette),
            const SizedBox(height: 12),
          ],
          Row(
            children: [
              Text(
                '本次选择 ${widget.items.length} 项',
                style: TextStyle(
                  fontSize: 12,
                  fontWeight: FontWeight.w700,
                  color: palette.inkSoft,
                ),
              ),
              const Spacer(),
              Text(
                '单批上限 ${AlbumImportController.maxBatchSize} 项',
                style: TextStyle(fontSize: 10.5, color: palette.muted2),
              ),
            ],
          ),
          const SizedBox(height: 8),
          ...widget.items.map((item) => _itemRow(palette, item)),
          const SizedBox(height: 12),
          Container(
            padding: const EdgeInsets.fromLTRB(11, 9, 11, 9),
            decoration: BoxDecoration(
              color: palette.cardSoft,
              borderRadius: BorderRadius.circular(12),
            ),
            child: Text(
              '上传会按拍摄时间排序，重复内容自动跳过；断网、锁屏或切后台后'
              '回到应用会从断点继续。城市/区县仅在本机离线库可用时补写。',
              style: TextStyle(
                fontSize: 10.5,
                height: 1.5,
                color: palette.muted,
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _missingTimeCard(AppPalette palette) {
    return Container(
      padding: const EdgeInsets.fromLTRB(12, 10, 10, 8),
      decoration: BoxDecoration(
        color: palette.amberSoft,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: palette.amber.withValues(alpha: .35)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(Icons.schedule_rounded, size: 17, color: palette.amberInk),
              const SizedBox(width: 6),
              Expanded(
                child: Text(
                  '$_missingTimeCount 项没有内嵌拍摄时间',
                  style: TextStyle(
                    fontSize: 12,
                    fontWeight: FontWeight.w800,
                    color: palette.amberInk,
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 2),
          Text(
            '统一选择一种处理方式，避免逐张确认。',
            style: TextStyle(fontSize: 10.5, color: palette.inkSoft),
          ),
          _option(palette, MissingTimeChoice.fileTime, '使用文件修改时间'),
          if (_choice == MissingTimeChoice.fileTime) _fileTimeHint(palette),
          _option(palette, MissingTimeChoice.today, '统一使用今天'),
          _option(
            palette,
            MissingTimeChoice.pickDate,
            _pickedDate == null
                ? '指定日期…'
                : '指定日期：${_pickedDate!.year}年${_pickedDate!.month}月${_pickedDate!.day}日',
            onTap: () {
              if (_choice == MissingTimeChoice.pickDate && _pickedDate != null) {
                return;
              }
              _pickDate();
            },
          ),
        ],
      ),
    );
  }

  Widget _fileTimeHint(AppPalette palette) {
    return Padding(
      padding: const EdgeInsets.only(left: 30, bottom: 2),
      child: Text(
        '部分相册会保留下载或导入时间，可能不是真实拍摄时间。',
        style: TextStyle(fontSize: 9.8, color: palette.amberInk, height: 1.4),
      ),
    );
  }

  Widget _option(
    AppPalette palette,
    MissingTimeChoice value,
    String label, {
    VoidCallback? onTap,
  }) {
    final selected = _choice == value;
    return InkWell(
      onTap: onTap ?? () => setState(() => _choice = value),
      borderRadius: BorderRadius.circular(10),
      child: Padding(
        padding: const EdgeInsets.fromLTRB(2, 5, 4, 5),
        child: Row(
          children: [
            Container(
              width: 17,
              height: 17,
              decoration: BoxDecoration(
                shape: BoxShape.circle,
                color: selected ? palette.coralInk : Colors.transparent,
                border: Border.all(
                  color: selected ? palette.coralInk : palette.muted2,
                  width: 1.4,
                ),
              ),
              child: selected
                  ? const Icon(Icons.check_rounded,
                      size: 12, color: Colors.white)
                  : null,
            ),
            const SizedBox(width: 9),
            Expanded(
              child: Text(
                label,
                style: TextStyle(
                  fontSize: 11.8,
                  fontWeight: selected ? FontWeight.w700 : FontWeight.w500,
                  color: palette.inkSoft,
                ),
              ),
            ),
            if (onTap != null)
              Icon(Icons.chevron_right_rounded,
                  size: 16, color: palette.muted),
          ],
        ),
      ),
    );
  }

  Widget _itemRow(AppPalette palette, AlbumImportItem item) {
    final time = item.embeddedTakenAt;
    final place = [item.city, item.district]
        .whereType<String>()
        .where((value) => value.trim().isNotEmpty)
        .join(' · ');
    return Padding(
      padding: const EdgeInsets.only(bottom: 8),
      child: Row(
        children: [
          ClipRRect(
            borderRadius: BorderRadius.circular(10),
            child: SizedBox(
              width: 44,
              height: 44,
              child: Stack(
                fit: StackFit.expand,
                children: [
                  if (item.isVideo)
                    Container(
                      color: palette.cardSoft,
                      child: Icon(Icons.videocam_outlined,
                          size: 20, color: palette.inkSoft),
                    )
                  else
                    Image.file(
                      File(item.path),
                      fit: BoxFit.cover,
                      cacheWidth: 120,
                      errorBuilder: (_, __, ___) => Container(
                        color: palette.cardSoft,
                        child: Icon(Icons.image_outlined,
                            size: 20, color: palette.inkSoft),
                      ),
                    ),
                  if (item.isVideo)
                    Align(
                      alignment: Alignment.bottomRight,
                      child: Container(
                        margin: const EdgeInsets.all(3),
                        padding: const EdgeInsets.symmetric(
                            horizontal: 4, vertical: 1),
                        decoration: BoxDecoration(
                          color: Colors.black54,
                          borderRadius: BorderRadius.circular(5),
                        ),
                        child: Text(
                          item.durationSec == null
                              ? '视频'
                              : '${item.durationSec}s',
                          style: const TextStyle(
                            fontSize: 7.5,
                            color: Colors.white,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                      ),
                    ),
                ],
              ),
            ),
          ),
          const SizedBox(width: 9),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  item.filename,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    fontSize: 11.5,
                    fontWeight: FontWeight.w600,
                    color: palette.ink,
                  ),
                ),
                const SizedBox(height: 1),
                Text(
                  [
                    time == null ? '缺少拍摄时间' : _formatTime(time),
                    if (place.isNotEmpty) place,
                  ].join(' · '),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    fontSize: 9.8,
                    color: time == null ? palette.amberInk : palette.muted,
                  ),
                ),
              ],
            ),
          ),
          Text(
            _sizeText(item.sizeBytes),
            style: TextStyle(fontSize: 9.5, color: palette.muted2),
          ),
        ],
      ),
    );
  }

  String _formatTime(DateTime time) {
    final local = time.toLocal();
    final month = local.month.toString().padLeft(2, '0');
    final day = local.day.toString().padLeft(2, '0');
    final hour = local.hour.toString().padLeft(2, '0');
    final minute = local.minute.toString().padLeft(2, '0');
    return '${local.year}-$month-$day $hour:$minute';
  }

  String _sizeText(int bytes) {
    if (bytes < 1024) {
      return '<1KB';
    }
    if (bytes >= 1024 * 1024) {
      return '${(bytes / (1024 * 1024)).toStringAsFixed(1)}MB';
    }
    return '${(bytes / 1024).toStringAsFixed(0)}KB';
  }
}
