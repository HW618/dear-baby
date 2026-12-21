import 'dart:typed_data';

import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:uuid/uuid.dart';
import 'package:url_launcher/url_launcher.dart';

import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/utils/cdn_image.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/core/widgets/photo_attachment_picker.dart';

/// V1.2.2 family health archive: browse/search documents, open PDFs and images,
/// create and edit documents with 1–12 images or a single PDF.
class HealthArchivePage extends StatefulWidget {
  const HealthArchivePage({super.key});

  @override
  State<HealthArchivePage> createState() => _HealthArchivePageState();
}

class _HealthArchivePageState extends State<HealthArchivePage> {
  final _search = TextEditingController();
  List<HealthDocument> _docs = const [];
  String _type = 'all';
  bool _loading = true;
  String? _error;
  int _loadSeq = 0;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _bootstrap());
  }

  @override
  void dispose() {
    _search.dispose();
    super.dispose();
  }

  Future<void> _bootstrap() async {
    await load();
    if (!mounted) return;
    final store = StoreProvider.of(context);
    if (!store.settings.healthArchivePrivacySeen) {
      await showDialog<void>(
        context: context,
        builder: (ctx) => AlertDialog(
          title: const Text('健康档案隐私提示'),
          content: const Text(
            '健康档案仅家庭内成员可见，平台不会预览文件内容。'
            '请勿上传与宝宝无关的他人资料。',
          ),
          actions: [
            FilledButton(
              onPressed: () => Navigator.pop(ctx),
              child: const Text('我知道了'),
            ),
          ],
        ),
      );
      await store.setHealthArchivePrivacySeen(true);
    }
  }

  Future<void> load() async {
    if (!mounted) return;
    final seq = ++_loadSeq;
    setState(() {
      _loading = _docs.isEmpty;
      _error = null;
    });
    final store = StoreProvider.of(context);
    try {
      final docs = await store.api.listHealthDocuments(
        store.baby.id,
        docType: _type,
        query: _search.text,
      );
      if (!mounted || seq != _loadSeq) return;
      setState(() {
        _docs = docs;
        _loading = false;
      });
    } on ApiException catch (e) {
      if (mounted && seq == _loadSeq) {
        setState(() {
          _error = _docs.isEmpty ? e.message : null;
          _loading = false;
        });
      }
    } catch (_) {
      if (mounted && seq == _loadSeq) {
        setState(() {
          _error = _docs.isEmpty ? '健康档案加载失败，请稍后重试' : null;
          _loading = false;
        });
      }
    }
  }

  Future<void> _create() async {
    final saved = await showModalBottomSheet<bool>(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.transparent,
      builder: (_) => const HealthDocumentSheet(),
    );
    if (saved == true) await load();
  }

  Future<void> _edit(HealthDocument doc) async {
    final saved = await showModalBottomSheet<bool>(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.transparent,
      builder: (_) => HealthDocumentSheet(existing: doc),
    );
    if (saved == true) await load();
  }

  @override
  Widget build(BuildContext context) {
    final store = StoreProvider.of(context);
    final palette = AppPalette.of(context);
    return Scaffold(
      backgroundColor: palette.bg,
      appBar: AppBar(
        title: const Text('健康档案'),
        backgroundColor: palette.bg,
        surfaceTintColor: Colors.transparent,
      ),
      floatingActionButton: store.canRecord
          ? FloatingActionButton.extended(
              backgroundColor: palette.coral,
              foregroundColor: Colors.white,
              onPressed: _create,
              icon: const Icon(Icons.add_rounded),
              label: const Text('新建档案'),
            )
          : null,
      body: SafeArea(
        child: Column(
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 4, 16, 6),
              child: TextField(
                controller: _search,
                textInputAction: TextInputAction.search,
                decoration: InputDecoration(
                  hintText: '搜索标题或医院',
                  prefixIcon: const Icon(Icons.search_rounded),
                  suffixIcon: IconButton(
                    icon: const Icon(Icons.refresh_rounded),
                    onPressed: load,
                  ),
                ),
                onSubmitted: (_) => load(),
              ),
            ),
            SizedBox(
              height: 36,
              child: ListView(
                scrollDirection: Axis.horizontal,
                padding: const EdgeInsets.symmetric(horizontal: 16),
                children: [
                  for (final type in const [
                    ('all', '全部'),
                    ('vaccine_book', '疫苗本'),
                    ('lab_report', '化验单'),
                    ('visit_record', '就诊记录'),
                    ('other', '其他'),
                  ])
                    Padding(
                      padding: const EdgeInsets.only(right: 7),
                      child: TagPill(
                        label: type.$2,
                        dense: true,
                        isActive: _type == type.$1,
                        onTap: () {
                          setState(() => _type = type.$1);
                          load();
                        },
                      ),
                    ),
                ],
              ),
            ),
            const SizedBox(height: 6),
            Expanded(child: _body(palette)),
          ],
        ),
      ),
    );
  }

  Widget _body(AppPalette palette) {
    if (_loading) return const Center(child: CircularProgressIndicator());
    if (_error != null) {
      return Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(_error!, style: TextStyle(color: palette.muted)),
            const SizedBox(height: 12),
            OutlinedButton(onPressed: load, child: const Text('重试')),
          ],
        ),
      );
    }
    if (_docs.isEmpty) {
      return ListView(
        children: [
          const SizedBox(height: 90),
          Icon(Icons.folder_open_rounded, size: 44, color: palette.muted),
          const SizedBox(height: 10),
          Center(
            child: Text(
              _search.text.trim().isEmpty ? '还没有健康档案，添加疫苗本或化验单吧' : '没有匹配的档案',
              style: TextStyle(color: palette.muted),
            ),
          ),
        ],
      );
    }
    return RefreshIndicator(
      onRefresh: load,
      child: ListView.separated(
        padding: const EdgeInsets.fromLTRB(16, 4, 16, 100),
        itemCount: _docs.length,
        separatorBuilder: (_, __) => const SizedBox(height: 10),
        itemBuilder: (context, index) {
          final doc = _docs[index];
          return _card(palette, doc);
        },
      ),
    );
  }

  Widget _card(AppPalette palette, HealthDocument doc) {
    final thumb = doc.files
        .where((f) => !f.isPdf && f.url.isNotEmpty)
        .map((f) => f.previewUrl)
        .firstOrNull;
    return GestureDetector(
      onTap: () async {
        final action = await Navigator.of(context).push<String>(
          MaterialPageRoute(
            builder: (_) => HealthDocumentDetailPage(document: doc),
          ),
        );
        if (!mounted) return;
        if (action == 'edit') {
          await _edit(doc);
        } else if (action == 'delete') {
          await _delete(doc);
        }
      },
      child: Container(
        padding: const EdgeInsets.all(12),
        decoration: BoxDecoration(
          color: palette.card,
          borderRadius: BorderRadius.circular(16),
        ),
        child: Row(
          children: [
            ClipRRect(
              borderRadius: BorderRadius.circular(10),
              child: SizedBox(
                width: 58,
                height: 58,
                child: doc.hasPdf
                    ? Container(
                        color: palette.coralSoft,
                        child: Icon(Icons.picture_as_pdf_rounded,
                            color: palette.coral),
                      )
                    : thumb == null
                        ? Container(
                            color: palette.bgDeep,
                            child: Icon(Icons.image_outlined,
                                color: palette.muted),
                          )
                        : CdnThumbnail(
                            url: thumb,
                            logicalWidth: 58,
                            maxWidth: 320,
                            fit: BoxFit.cover,
                            cacheWidth:
                                (58 * MediaQuery.devicePixelRatioOf(context))
                                    .round(),
                            errorBuilder: (_, __, ___) => Container(
                              color: palette.bgDeep,
                              child: Icon(Icons.broken_image_outlined,
                                  color: palette.muted),
                            ),
                          ),
              ),
            ),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      Container(
                        padding: const EdgeInsets.symmetric(
                            horizontal: 7, vertical: 2),
                        decoration: BoxDecoration(
                          color: palette.blueSoft,
                          borderRadius: BorderRadius.circular(99),
                        ),
                        child: Text(
                          doc.docType.label,
                          style: TextStyle(
                            fontSize: 10,
                            fontWeight: FontWeight.w700,
                            color: palette.blueInk,
                          ),
                        ),
                      ),
                      const SizedBox(width: 7),
                      Text(
                        formatDateLabel(doc.documentDate),
                        style: TextStyle(fontSize: 11, color: palette.muted),
                      ),
                    ],
                  ),
                  const SizedBox(height: 5),
                  Text(
                    doc.title,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      fontSize: 14.5,
                      fontWeight: FontWeight.w700,
                      color: palette.ink,
                    ),
                  ),
                  const SizedBox(height: 2),
                  Text(
                    [
                      if ((doc.organization ?? '').trim().isNotEmpty)
                        doc.organization!.trim(),
                      '${doc.files.length} 个附件',
                    ].join(' · '),
                    style: TextStyle(fontSize: 11, color: palette.muted),
                  ),
                ],
              ),
            ),
            Icon(Icons.chevron_right_rounded, color: palette.muted),
          ],
        ),
      ),
    );
  }

  Future<void> _delete(HealthDocument doc) async {
    final confirmed = await showConfirmDialog(
      context,
      title: '删除这份健康档案？',
      message: '家人也将看不到，且无法恢复。',
      confirmText: '删除',
      danger: true,
    );
    if (!confirmed || !mounted) return;
    try {
      await StoreProvider.of(context)
          .api
          .deleteHealthDocument(StoreProvider.of(context).baby.id, doc.id);
      await load();
      if (mounted) showToast(context, '健康档案已删除');
    } on ApiException catch (e) {
      if (mounted) showToast(context, e.message);
    }
  }
}

/// Thumbnail-first health photo preview (V1.4 §6.1): the server thumbnail
/// renders instantly; tapping loads the original diagnostic image.
class _HealthPhotoPreview extends StatefulWidget {
  const _HealthPhotoPreview({required this.file});

  final HealthDocFile file;

  @override
  State<_HealthPhotoPreview> createState() => _HealthPhotoPreviewState();
}

class _HealthPhotoPreviewState extends State<_HealthPhotoPreview> {
  bool _showOriginal = false;
  String? _freshUrl;
  bool _resigning = false;

  /// Signed URLs expire after 15 minutes and health documents are not part
  /// of the store's batch re-sign, so re-sign this file once on failure.
  Future<void> _resignOriginal() async {
    if (_resigning || _freshUrl != null) return;
    _resigning = true;
    try {
      final store = StoreProvider.of(context);
      final urls = await store.api.resolveMediaURLs(store.baby.id, [
        widget.file.storageObjectId,
      ]);
      final next = urls[widget.file.storageObjectId];
      if (mounted && next != null) setState(() => _freshUrl = next.url);
    } catch (_) {
      // Stay on the broken-image placeholder; the user can reopen.
    } finally {
      _resigning = false;
    }
  }

  @override
  Widget build(BuildContext context) {
    final file = widget.file;
    final showOriginal = _showOriginal || !file.hasThumb;
    return Dialog(
      backgroundColor: Colors.black,
      insetPadding: const EdgeInsets.all(10),
      child: GestureDetector(
        onTap: () {
          if (!showOriginal) setState(() => _showOriginal = true);
        },
        child: InteractiveViewer(
          child: showOriginal
              ? Image.network(
                  CdnImage.resolve(context, _freshUrl ?? file.url),
                  fit: BoxFit.contain,
                  errorBuilder: (_, __, ___) {
                    WidgetsBinding.instance.addPostFrameCallback(
                      (_) => _resignOriginal(),
                    );
                    return const Icon(
                      Icons.broken_image_outlined,
                      color: Colors.white54,
                      size: 44,
                    );
                  },
                )
              : CdnThumbnail(
                  url: file.thumbUrl!,
                  logicalWidth: MediaQuery.sizeOf(context).width,
                  maxWidth: 960,
                  fit: BoxFit.contain,
                  errorBuilder: (_, __, ___) => const Icon(
                    Icons.broken_image_outlined,
                    color: Colors.white54,
                    size: 44,
                  ),
                ),
        ),
      ),
    );
  }
}

class HealthDocumentDetailPage extends StatelessWidget {
  const HealthDocumentDetailPage({super.key, required this.document});

  final HealthDocument document;

  @override
  Widget build(BuildContext context) {
    final store = StoreProvider.of(context);
    final palette = AppPalette.of(context);
    final canEdit = store.canRecord;
    final images = document.files.where((f) => !f.isPdf).toList();
    final pdf = document.files.where((f) => f.isPdf).firstOrNull;
    return Scaffold(
      backgroundColor: palette.bg,
      appBar: AppBar(
        title: Text(document.docType.label),
        backgroundColor: palette.bg,
        surfaceTintColor: Colors.transparent,
        actions: [
          if (canEdit)
            PopupMenuButton<String>(
              onSelected: (value) => Navigator.pop(context, value),
              itemBuilder: (_) => [
                const PopupMenuItem(value: 'edit', child: Text('编辑')),
                PopupMenuItem(
                  value: 'delete',
                  child: Text('删除', style: TextStyle(color: palette.danger)),
                ),
              ],
            ),
        ],
      ),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(16, 4, 16, 24),
        children: [
          Text(
            document.title,
            style: TextStyle(
              fontSize: 20,
              fontWeight: FontWeight.w800,
              color: palette.ink,
            ),
          ),
          const SizedBox(height: 6),
          Text(
            [
              '${document.documentDate.year}-${twoDigits(document.documentDate.month)}-${twoDigits(document.documentDate.day)}',
              if ((document.organization ?? '').trim().isNotEmpty)
                document.organization!.trim(),
              document.creatorName,
            ].join(' · '),
            style: TextStyle(fontSize: 12, color: palette.muted),
          ),
          if ((document.note ?? '').trim().isNotEmpty) ...[
            const SizedBox(height: 12),
            Text(
              document.note!.trim(),
              style: TextStyle(fontSize: 13, height: 1.55, color: palette.ink),
            ),
          ],
          const SizedBox(height: 16),
          if (pdf != null)
            Container(
              padding: const EdgeInsets.all(18),
              decoration: BoxDecoration(
                color: palette.card,
                borderRadius: BorderRadius.circular(16),
              ),
              child: Column(
                children: [
                  Icon(Icons.picture_as_pdf_rounded,
                      size: 46, color: palette.coral),
                  const SizedBox(height: 8),
                  const Text('PDF 文件'),
                  const SizedBox(height: 10),
                  FilledButton.icon(
                    onPressed: () async {
                      final uri = Uri.tryParse(pdf.url);
                      if (uri == null) return;
                      final ok = await launchUrl(uri,
                          mode: LaunchMode.externalApplication);
                      if (!ok && context.mounted) {
                        showToast(context, '无法打开 PDF，请稍后重试');
                      }
                    },
                    icon: const Icon(Icons.open_in_new_rounded, size: 18),
                    label: const Text('打开 PDF'),
                  ),
                ],
              ),
            ),
          if (images.isNotEmpty)
            GridView.count(
              crossAxisCount: 3,
              shrinkWrap: true,
              physics: const NeverScrollableScrollPhysics(),
              mainAxisSpacing: 6,
              crossAxisSpacing: 6,
              children: [
                for (final file in images)
                  GestureDetector(
                    onTap: () => _preview(context, file),
                    child: ClipRRect(
                      borderRadius: BorderRadius.circular(10),
                      child: CdnThumbnail(
                        url: file.previewUrl,
                        logicalWidth: MediaQuery.sizeOf(context).width / 3,
                        maxWidth: 640,
                        fit: BoxFit.cover,
                        cacheWidth: (MediaQuery.sizeOf(context).width /
                                3 *
                                MediaQuery.devicePixelRatioOf(context))
                            .round(),
                        errorBuilder: (_, __, ___) => Container(
                          color: palette.bgDeep,
                          child: Icon(Icons.broken_image_outlined,
                              color: palette.muted),
                        ),
                      ),
                    ),
                  ),
              ],
            ),
        ],
      ),
    );
  }

  void _preview(BuildContext context, HealthDocFile file) {
    showDialog<void>(
      context: context,
      builder: (_) => _HealthPhotoPreview(file: file),
    );
  }
}

/// Create/edit sheet. Images and PDF are mutually exclusive.
class HealthDocumentSheet extends StatefulWidget {
  const HealthDocumentSheet({super.key, this.existing});

  final HealthDocument? existing;

  @override
  State<HealthDocumentSheet> createState() => _HealthDocumentSheetState();
}

class _HealthDocumentSheetState extends State<HealthDocumentSheet> {
  late final TextEditingController _title;
  late final TextEditingController _organization;
  late final TextEditingController _note;
  late HealthDocType _type;
  late DateTime _date;
  late List<MediaAttachment> _images;
  HealthDocFile? _pdfFile;
  String? _pdfObjectId;
  bool _busy = false;

  @override
  void initState() {
    super.initState();
    final existing = widget.existing;
    _type = existing?.docType ?? HealthDocType.labReport;
    _date = existing?.documentDate ?? DateTime.now();
    _title = TextEditingController(text: existing?.title ?? '');
    _organization = TextEditingController(text: existing?.organization ?? '');
    _note = TextEditingController(text: existing?.note ?? '');
    _images = (existing?.files ?? const [])
        .where((f) => !f.isPdf)
        .map((f) => MediaAttachment(
              storageObjectId: f.storageObjectId,
              contentType: f.contentType,
              sizeBytes: f.sizeBytes,
              url: f.url,
              thumbUrl: f.thumbUrl,
              thumbStatus: f.thumbStatus,
            ))
        .toList();
    _pdfFile = (existing?.files ?? const []).where((f) => f.isPdf).firstOrNull;
    // Keep the existing PDF in the save payload; otherwise editing any field of
    // a PDF-only document fails the "请添加图片或 PDF" check and cannot be saved.
    _pdfObjectId = _pdfFile?.storageObjectId;
  }

  @override
  void dispose() {
    _title.dispose();
    _organization.dispose();
    _note.dispose();
    super.dispose();
  }

  Future<void> _addImages() async {
    final store = StoreProvider.of(context);
    try {
      final uploaded = await pickAndUploadCarePhotos(
        context: context,
        babyId: store.baby.id,
        category: 'health_document',
        remaining: 12 - _images.length,
        upload: ({
          required babyId,
          required category,
          required bytes,
          required contentType,
        }) async {
          final objectId = await store.api.uploadHealthDocumentFile(
            babyId: babyId,
            bytes: bytes,
            contentType: contentType,
          );
          return MediaAttachment(
            storageObjectId: objectId,
            contentType: contentType,
            sizeBytes: bytes.length,
            localBytes: bytes,
          );
        },
      );
      if (!mounted) return;
      setState(() {
        _images = [..._images, ...uploaded];
        _pdfFile = null;
        _pdfObjectId = null;
      });
    } on CarePhotoException catch (e) {
      if (mounted) showToast(context, e.message);
    }
  }

  Future<void> _pickPdf() async {
    final file = await FilePicker.pickFile(
      type: FileType.custom,
      allowedExtensions: ['pdf'],
    );
    if (file == null) return;
    final knownLength = file.lengthSync() ?? await file.length();
    if (knownLength != null && knownLength > 20 * 1024 * 1024) {
      if (mounted) showToast(context, 'PDF 不能超过 20MB');
      return;
    }
    final bytes = await file.readAsBytes();
    if (bytes.length > 20 * 1024 * 1024) {
      if (mounted) showToast(context, 'PDF 不能超过 20MB');
      return;
    }
    if (!mounted) return;
    final store = StoreProvider.of(context);
    setState(() => _busy = true);
    try {
      final objectId = await store.api.uploadHealthDocumentFile(
        babyId: store.baby.id,
        bytes: Uint8List.fromList(bytes),
        contentType: 'application/pdf',
      );
      if (!mounted) return;
      setState(() {
        _pdfObjectId = objectId;
        _pdfFile = HealthDocFile(
          storageObjectId: objectId,
          contentType: 'application/pdf',
          sizeBytes: bytes.length,
          url: '',
          mediaKind: 'pdf',
          sortOrder: 0,
        );
        _images = const [];
      });
    } on ApiException catch (e) {
      if (mounted) {
        showToast(
          context,
          e.code == 'FILE_TOO_LARGE' ? 'PDF 不能超过 20MB' : e.message,
        );
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _save() async {
    final store = StoreProvider.of(context);
    final existing = widget.existing;
    final title = _title.text.trim();
    if (title.isEmpty || title.length > 80) {
      showToast(context, '标题需为 1–80 字');
      return;
    }
    final note = _note.text.trim();
    if (note.length > 500) {
      showToast(context, '备注最多 500 字');
      return;
    }
    final fileIds = <String>[
      if (_pdfObjectId != null) _pdfObjectId!,
      ..._images.map((p) => p.storageObjectId),
    ];
    if (_pdfObjectId != null && _images.isNotEmpty) {
      showToast(context, '图片与 PDF 不能混用');
      return;
    }
    if (fileIds.isEmpty) {
      showToast(context, '请添加图片或 PDF');
      return;
    }

    setState(() => _busy = true);
    try {
      if (existing == null) {
        await store.api.createHealthDocument(
          store.baby.id,
          id: const Uuid().v4(),
          docType: _type,
          title: title,
          organization: _organization.text,
          documentDate: _date,
          note: note,
          fileObjectIds: fileIds,
        );
      } else {
        await store.api.updateHealthDocument(
          store.baby.id,
          existing,
          docType: _type,
          title: title,
          organization: _organization.text,
          documentDate: _date,
          note: note,
          fileObjectIds: fileIds,
        );
      }
      if (!mounted) return;
      Navigator.pop(context, true);
      showToast(context, existing == null ? '健康档案已保存' : '健康档案已更新');
    } on ApiException catch (e) {
      if (mounted) showToast(context, e.message);
    } catch (_) {
      if (mounted) showToast(context, '保存失败，请重试');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return Container(
      constraints:
          BoxConstraints(maxHeight: MediaQuery.sizeOf(context).height * 0.92),
      decoration: BoxDecoration(
        color: palette.bg,
        borderRadius: const BorderRadius.vertical(top: Radius.circular(24)),
      ),
      child: SafeArea(
        top: false,
        child: SingleChildScrollView(
          padding: EdgeInsets.fromLTRB(
              18, 16, 18, 16 + MediaQuery.viewInsetsOf(context).bottom),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Center(
                child: Container(
                  width: 40,
                  height: 4,
                  decoration: BoxDecoration(
                    color: palette.muted.withValues(alpha: .3),
                    borderRadius: BorderRadius.circular(2),
                  ),
                ),
              ),
              const SizedBox(height: 12),
              Text(
                widget.existing == null ? '新建健康档案' : '编辑健康档案',
                style: TextStyle(
                    fontSize: 18,
                    fontWeight: FontWeight.w800,
                    color: palette.ink),
              ),
              const SizedBox(height: 12),
              Wrap(
                spacing: 7,
                runSpacing: 7,
                children: [
                  for (final type in HealthDocType.values)
                    TagPill(
                      label: type.label,
                      dense: true,
                      isActive: _type == type,
                      onTap: () => setState(() => _type = type),
                    ),
                ],
              ),
              const SizedBox(height: 10),
              TextField(
                controller: _title,
                maxLength: 80,
                decoration: const InputDecoration(
                  labelText: '标题',
                  hintText: '例如：6 月龄血常规',
                ),
              ),
              TextField(
                controller: _organization,
                maxLength: 80,
                decoration: const InputDecoration(
                  labelText: '医院 / 机构（可选）',
                ),
              ),
              TextButton.icon(
                onPressed: _pickDate,
                icon: const Icon(Icons.event_rounded, size: 18),
                label: Text('日期 ${formatDateLabel(_date)}'),
              ),
              TextField(
                controller: _note,
                maxLines: 3,
                maxLength: 500,
                decoration: const InputDecoration(
                  labelText: '备注（可选）',
                ),
              ),
              const SizedBox(height: 6),
              Row(
                children: [
                  Text('附件',
                      style: TextStyle(
                          fontSize: 13,
                          fontWeight: FontWeight.w700,
                          color: palette.ink)),
                  const Spacer(),
                  TextButton.icon(
                    onPressed:
                        _busy || _images.length >= 12 ? null : _addImages,
                    icon: const Icon(Icons.add_photo_alternate_outlined,
                        size: 18),
                    label: Text('图片 ${_images.length}/12'),
                  ),
                  TextButton.icon(
                    onPressed: _busy || _pdfFile != null ? null : _pickPdf,
                    icon: const Icon(Icons.picture_as_pdf_outlined, size: 18),
                    label: const Text('PDF'),
                  ),
                ],
              ),
              if (_pdfFile != null)
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  leading:
                      Icon(Icons.picture_as_pdf_rounded, color: palette.coral),
                  title: const Text('PDF 文件'),
                  subtitle: Text(_formatBytes(_pdfFile!.sizeBytes)),
                  trailing: IconButton(
                    icon: const Icon(Icons.close_rounded),
                    onPressed: () => setState(() {
                      _pdfFile = null;
                      _pdfObjectId = null;
                    }),
                  ),
                ),
              if (_images.isNotEmpty)
                GridView.count(
                  crossAxisCount: 4,
                  shrinkWrap: true,
                  physics: const NeverScrollableScrollPhysics(),
                  mainAxisSpacing: 5,
                  crossAxisSpacing: 5,
                  children: [
                    for (final image in _images)
                      Stack(
                        fit: StackFit.expand,
                        children: [
                          ClipRRect(
                            borderRadius: BorderRadius.circular(8),
                            child: _thumb(image, palette),
                          ),
                          Positioned(
                            top: 2,
                            right: 2,
                            child: GestureDetector(
                              onTap: () => setState(() => _images = _images
                                  .where((p) =>
                                      p.storageObjectId !=
                                      image.storageObjectId)
                                  .toList()),
                              child: Container(
                                padding: const EdgeInsets.all(2),
                                decoration: const BoxDecoration(
                                  color: Colors.black54,
                                  shape: BoxShape.circle,
                                ),
                                child: const Icon(Icons.close_rounded,
                                    size: 12, color: Colors.white),
                              ),
                            ),
                          ),
                        ],
                      ),
                  ],
                ),
              const SizedBox(height: 12),
              SizedBox(
                width: double.infinity,
                height: 50,
                child: FilledButton(
                  onPressed: _busy ? null : _save,
                  child: _busy
                      ? const SizedBox(
                          width: 20,
                          height: 20,
                          child: CircularProgressIndicator(strokeWidth: 2),
                        )
                      : const Text('保存'),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _thumb(MediaAttachment image, AppPalette palette) {
    final url = image.previewUrl;
    final cacheWidth = (100 * MediaQuery.devicePixelRatioOf(context)).round();
    if (url.isNotEmpty) {
      return CdnThumbnail(
        url: url,
        logicalWidth: 100,
        maxWidth: 480,
        fit: BoxFit.cover,
        cacheWidth: cacheWidth,
        errorBuilder: (_, __, ___) => _bytesThumb(image, palette),
      );
    }
    return _bytesThumb(image, palette);
  }

  Widget _bytesThumb(MediaAttachment image, AppPalette palette) {
    final bytes = image.localBytes;
    if (bytes == null) {
      return Container(
        color: palette.bgDeep,
        child: Icon(Icons.image_outlined, color: palette.muted),
      );
    }
    return Image.memory(
      bytes,
      fit: BoxFit.cover,
      cacheWidth: (100 * MediaQuery.devicePixelRatioOf(context)).round(),
    );
  }

  static String _formatBytes(int bytes) {
    if (bytes >= 1024 * 1024) {
      return '${(bytes / 1024 / 1024).toStringAsFixed(1)}MB';
    }
    if (bytes < 1024) return '${bytes}B';
    return '${(bytes / 1024).toStringAsFixed(0)}KB';
  }

  Future<void> _pickDate() async {
    final picked = await showDatePicker(
      context: context,
      initialDate: _date,
      firstDate: DateTime(2000),
      lastDate: DateTime.now().add(const Duration(days: 1)),
    );
    if (picked != null) setState(() => _date = picked);
  }
}
