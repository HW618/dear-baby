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
