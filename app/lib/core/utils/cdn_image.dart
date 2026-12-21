import 'dart:async';
import 'dart:io';

import 'package:dio/dio.dart';
import 'package:flutter/widgets.dart';

import 'package:dear_baby/core/store_provider.dart';

/// Builds image URLs for the Alibaba Cloud ESA image-conversion CDN.
///
/// ESA accepts one `image_process` query parameter. Operations are separated
/// with `/`, parameters inside an operation with `,`:
/// `?image_process=resize,w_200/quality,Q_80`.
///
/// Only photos go through this helper. Avatars keep their original URL.
class CdnImage {
  const CdnImage._();

  static const _processKey = 'image_process';

  static const _nonImageSuffixes = <String>[
    '.pdf',
    '.mp4',
    '.mov',
    '.m4v',
    '.webm',
    '.svg',
    '.json',
    '.heic',
    '.heif',
    '.tif',
    '.tiff',
  ];

  /// Resolves a V1.3 relative media proxy path against the active LAN/WAN
  /// endpoint. Absolute URLs and data/file URLs are returned unchanged.
  static String resolve(BuildContext context, String url) {
    if (url.isEmpty) return url;
    final uri = Uri.tryParse(url);
    if (uri != null && uri.hasScheme) return url;
    // Only server API paths are relative. Local filesystem paths (avatars
    // cached by the app) must not be prefixed with the active base URL.
    if (!url.startsWith('/api/')) return url;
    final store = StoreProvider.maybeRead(context);
    final base = store?.activeServerBaseUrl ?? '';
    if (base.isEmpty) return url;
    return '$base$url';
  }

  /// Returns [url] with an ESA resize + quality operation, leaving the source
  /// URL untouched for local files, media-proxy paths, non-image paths and
  /// already-processed URLs.
  static String thumb(
    String url, {
    required int width,
    int quality = 80,
  }) {
    if (url.isEmpty) return url;
    final uri = Uri.tryParse(url);
    if (uri == null || uri.scheme.isEmpty) return url;
    if (uri.scheme == 'data' || uri.scheme == 'file') return url;
    // V1.3 media proxy URLs are signed for the exact path; adding CDN query
    // parameters would break signature verification and is not needed.
    if (uri.path.contains('/api/v1/media/')) return url;
    if (uri.queryParameters.containsKey(_processKey)) return url;

    final path = uri.path.toLowerCase();
    if (_nonImageSuffixes.any(path.endsWith)) return url;

    final target = width.clamp(16, 2048);
    final roundedQuality = ((quality / 5).round() * 5).clamp(5, 95);
    final process = 'resize,w_$target/quality,Q_$roundedQuality';

    final hashIndex = url.indexOf('#');
    final fragment = hashIndex >= 0 ? url.substring(hashIndex) : '';
    final base = hashIndex >= 0 ? url.substring(0, hashIndex) : url;
    final separator = base.contains('?') ? '&' : '?';
    return '$base$separator$_processKey=$process$fragment';
  }

  /// Thumbnail sized for [logicalWidth] at the current device pixel ratio.
  static String forWidth(
    BuildContext context,
    String url, {
    required double logicalWidth,
    int maxWidth = 1080,
    int quality = 80,
  }) {
    final ratio = MediaQuery.devicePixelRatioOf(context);
    final physical = (logicalWidth * ratio).round().clamp(16, maxWidth);
    return thumb(url, width: physical, quality: quality);
  }
}

/// Loads an ESA thumbnail and falls back to the original URL when conversion
/// is unavailable (for example a direct MinIO/S3 endpoint during development).
class CdnThumbnail extends StatelessWidget {
  const CdnThumbnail({
    super.key,
    required this.url,
    required this.logicalWidth,
    this.maxWidth = 1080,
    this.quality = 80,
    this.fit = BoxFit.cover,
    this.width,
    this.height,
    this.cacheWidth,
    this.errorBuilder,
  });

  final String url;
  final double logicalWidth;
  final int maxWidth;
  final int quality;
  final BoxFit fit;
  final double? width;
  final double? height;
  final int? cacheWidth;
  final ImageErrorWidgetBuilder? errorBuilder;

  @override
  Widget build(BuildContext context) {
    final resolved = CdnImage.resolve(context, url);
    final fallback = Image.network(
      resolved,
      width: width,
      height: height,
      fit: fit,
      cacheWidth: cacheWidth,
      errorBuilder: errorBuilder,
    );
    if (resolved.isEmpty) return fallback;
    return Image.network(
      CdnImage.forWidth(
        context,
        resolved,
        logicalWidth: logicalWidth,
        maxWidth: maxWidth,
        quality: quality,
      ),
      width: width,
      height: height,
      fit: fit,
      cacheWidth: cacheWidth,
      errorBuilder: (context, error, stackTrace) => fallback,
    );
  }
}

/// Image backed by the managed on-disk cache (V1.4 §7): server media-proxy
/// URLs are downloaded once into their partition (thumb/original, LRU
/// capped) and served from disk thereafter; the network image renders
/// identically while the download runs. All other URLs fall through to
/// [CdnThumbnail] unchanged, so legacy ESA/S3 behaviour is untouched.
class ManagedCachedImage extends StatefulWidget {
  const ManagedCachedImage({
    super.key,
    required this.url,
    required this.babyId,
    required this.partition,
    this.logicalWidth,
    this.maxWidth = 1080,
    this.quality = 80,
    this.fit = BoxFit.cover,
    this.width,
    this.height,
    this.cacheWidth,
    this.errorBuilder,
    this.onDownloadProgress,
    this.cancelToken,
    this.onDownloadFailed,
  });

  final String url;
  final String babyId;
  final String partition;
  final double? logicalWidth;
  final int maxWidth;
  final int quality;
  final BoxFit fit;
  final double? width;
  final double? height;
  final int? cacheWidth;
  final ImageErrorWidgetBuilder? errorBuilder;

  /// Download progress for this widget's managed fetch (original loads).
  final void Function(int received, int total)? onDownloadProgress;

  /// Cancels this widget's managed download (e.g. swiping away in the
  /// lightbox discards the partial original instead of caching it).
  final CancelToken? cancelToken;

  /// Called once when the managed download fails (not when cancelled), so
  /// the owner can re-sign an expired URL and rebuild with the fresh one.
  final VoidCallback? onDownloadFailed;

  @override
  State<ManagedCachedImage> createState() => _ManagedCachedImageState();
}

class _ManagedCachedImageState extends State<ManagedCachedImage> {
  String? _localPath;
  // Same object's previous file (e.g. the thumbnail while its original
  // loads), shown until the current request resolves.
  String? _placeholderPath;
  String? _requestKey;
  bool _downloadFailed = false;
  bool _initialized = false;

  bool _isManageable(String resolved) =>
      resolved.contains('/api/v1/media/') && widget.babyId.isNotEmpty;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_initialized) return;
    _initialized = true;
    _init();
  }

  @override
  void didUpdateWidget(ManagedCachedImage oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.url != widget.url ||
        oldWidget.partition != widget.partition ||
        oldWidget.babyId != widget.babyId) {
      final sameObject = oldWidget.babyId == widget.babyId &&
          Uri.tryParse(oldWidget.url)?.path == Uri.tryParse(widget.url)?.path;
      _placeholderPath = sameObject ? (_localPath ?? _placeholderPath) : null;
      _localPath = null;
      _downloadFailed = false;
      _init();
    }
  }

  void _init() {
    final store = StoreProvider.maybeRead(context);
    if (store == null) return;
    final resolved = CdnImage.resolve(context, widget.url);
    if (!_isManageable(resolved)) return;
    final key = '${widget.babyId}|${widget.partition}|$resolved';
    _requestKey = key;
    final hit = store.cachedImagePath(widget.babyId, resolved, widget.partition);
    if (hit != null) {
      _localPath = hit;
      _placeholderPath = null;
      return;
    }
    unawaited(_download(resolved, key));
  }

  Future<void> _download(String resolved, String key) async {
    final store = StoreProvider.maybeRead(context);
    if (store == null) return;
    final cancelToken = widget.cancelToken;
    // Grid tiles pass no recovery callback: a failed download usually means
    // the signed URL expired, so default to re-signing instead of falling
    // back to Image.network with the same stale URL.
    final onFailed = widget.onDownloadFailed ??
        () => unawaited(store.forceRefreshMediaURLs());
    String? path;
    try {
      path = await store.ensureImageCached(
        widget.babyId,
        resolved,
        partition: widget.partition,
        onProgress: widget.onDownloadProgress,
        cancelToken: cancelToken,
      );
    } catch (_) {
      // A cache-layer throw (dir creation, index persist, write) must
      // reach the same failure path as a null result instead of leaving the
      // widget blank on an unhandled async error.
      path = null;
    }
    if (!mounted || key != _requestKey) return;
    if (cancelToken?.isCancelled == true) return;
    if (path != null) {
      setState(() {
        _localPath = path;
        _placeholderPath = null;
      });
      return;
    }
    if (cancelToken?.isCancelled == true) return;
    setState(() => _downloadFailed = true);
    onFailed.call();
  }

  /// The cached file was deleted (cache cleared or LRU-evicted) while this
  /// widget stayed mounted: fetch it again instead of rendering nothing.
  void _reloadEvicted() {
    _localPath = null;
    _requestKey = null;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted && _requestKey == null) setState(_init);
    });
  }

  Widget _networkFallback(BuildContext context, String resolved) {
    final networkUrl = widget.logicalWidth != null
        ? CdnImage.forWidth(
            context,
            resolved,
            logicalWidth: widget.logicalWidth!,
            maxWidth: widget.maxWidth,
            quality: widget.quality,
          )
        : resolved;
    return Image.network(
      networkUrl,
      width: widget.width,
      height: widget.height,
      fit: widget.fit,
      cacheWidth: widget.cacheWidth,
      errorBuilder: widget.errorBuilder,
    );
  }

  @override
  Widget build(BuildContext context) {
    final resolved = CdnImage.resolve(context, widget.url);
    if (!_isManageable(resolved)) {
      return CdnThumbnail(
        url: widget.url,
        logicalWidth: widget.logicalWidth ?? MediaQuery.sizeOf(context).width,
        maxWidth: widget.maxWidth,
        quality: widget.quality,
        fit: widget.fit,
        width: widget.width,
        height: widget.height,
        cacheWidth: widget.cacheWidth,
        errorBuilder: widget.errorBuilder,
      );
    }
    final localPath = _localPath;
    if (localPath != null) {
      if (File(localPath).existsSync()) {
        return Image.file(
          File(localPath),
          width: widget.width,
          height: widget.height,
          fit: widget.fit,
          cacheWidth: widget.cacheWidth,
          errorBuilder: (context, error, stackTrace) =>
              _networkFallback(context, resolved),
        );
      }
      _reloadEvicted();
    }
    if (_downloadFailed) {
      return _networkFallback(context, resolved);
    }
    final placeholder = _placeholderPath;
    if (placeholder != null && File(placeholder).existsSync()) {
      return Image.file(
        File(placeholder),
        width: widget.width,
        height: widget.height,
        fit: widget.fit,
        cacheWidth: widget.cacheWidth,
        gaplessPlayback: true,
        errorBuilder: (_, __, ___) =>
            SizedBox(width: widget.width, height: widget.height),
      );
    }
    return SizedBox(width: widget.width, height: widget.height);
  }
}
