import 'dart:async';
import 'dart:typed_data';

import 'package:dio/dio.dart';

import 'package:dear_baby/core/config/app_config.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/network/server_tls_policy.dart';

class AuthTokenPair {
  AuthTokenPair({
    required this.accessToken,
    required this.refreshToken,
    required this.expiresInSeconds,
  });

  final String accessToken;
  final String refreshToken;
  final int expiresInSeconds;

  factory AuthTokenPair.fromJson(Map<String, dynamic> json) => AuthTokenPair(
        accessToken: json['access_token'] as String? ?? '',
        refreshToken: json['refresh_token'] as String? ?? '',
        expiresInSeconds: (json['expires_in_seconds'] as num?)?.toInt() ?? 7200,
      );
}

typedef TokenPairReader = Future<AuthTokenPair?> Function();
typedef TokenPairWriter = Future<void> Function(AuthTokenPair? tokens);
typedef SessionExpiredCallback = Future<void> Function();

/// Returns the currently active server base URL (LAN/WAN endpoint).
typedef BaseUrlProvider = String Function();

/// Re-probes the LAN/WAN candidates after a connection-level failure.
/// Returns `true` when the active endpoint changed, which is the only case
/// where replaying the failed request can succeed.
typedef EndpointFailoverCallback = Future<bool> Function();

/// HTTP client wrapping Dio with Bearer JWT injection, single-flight
/// Refresh Token rotation on 401, and structured [ApiException] mapping.
class ApiClient {
  ApiClient({
    String? baseUrl,
    BaseUrlProvider? baseUrlProvider,
    Dio? dio,
    TokenPairReader? readTokens,
    TokenPairWriter? writeTokens,
    SessionExpiredCallback? onSessionExpired,
    EndpointFailoverCallback? onEndpointFailover,
    ServerTlsPolicy? tlsPolicy,
  })  : baseUrl = _normalizeBaseUrl(baseUrl ?? AppConfig.apiBaseUrl),
        _tlsPolicy = tlsPolicy ?? ServerTlsPolicy.instance,
        _baseUrlProvider = baseUrlProvider,
        _readTokens = readTokens,
        _writeTokens = writeTokens,
        _onSessionExpired = onSessionExpired,
        _onEndpointFailover = onEndpointFailover,
        _dio = dio ??
            (tlsPolicy ?? ServerTlsPolicy.instance).createDio(
              options: BaseOptions(
                baseUrl: _normalizeBaseUrl(baseUrl ?? AppConfig.apiBaseUrl),
                connectTimeout: const Duration(seconds: 10),
                receiveTimeout: const Duration(seconds: 20),
                sendTimeout: const Duration(seconds: 20),
                headers: const {'Accept': 'application/json'},
              ),
            ) {
    _dio.interceptors.add(
      InterceptorsWrapper(
        onRequest: (options, handler) async {
          // Relative API paths follow the active LAN/WAN endpoint. Absolute
          // URLs (media proxy URLs, presigned test URLs) are left untouched.
          if (!options.path.startsWith('http://') &&
              !options.path.startsWith('https://')) {
            final dynamicBase = _baseUrlProvider?.call();
            if (dynamicBase != null && dynamicBase.trim().isNotEmpty) {
              options.baseUrl = _normalizeBaseUrl(dynamicBase);
            }
          }
          final skipAuth = options.extra['skipAuth'] == true;
          if (!skipAuth &&
              !options.headers.containsKey('Authorization') &&
              _readTokens != null) {
            final tokens = await _readTokens();
            if (tokens != null && tokens.accessToken.isNotEmpty) {
              options.headers['Authorization'] = 'Bearer ${tokens.accessToken}';
            }
          }
          handler.next(options);
        },
        onError: (err, handler) async {
          final req = err.requestOptions;
          final status = err.response?.statusCode ?? 0;
          final alreadyRetried = req.extra['_retried'] == true;
          final skipRefresh = req.extra['skipAuth'] == true ||
              req.extra['skipRefresh'] == true ||
              req.path.endsWith('/auth/refresh') ||
              req.path.endsWith('/auth/logout') ||
              req.path.contains('/auth/login/');

          if (status == 401 && !alreadyRetried && !skipRefresh) {
            final refreshed = await _refreshSingleFlight();
            if (refreshed != null && refreshed.accessToken.isNotEmpty) {
              final retryOpts = req.copyWith(
                headers: {
                  ...req.headers,
                  'Authorization': 'Bearer ${refreshed.accessToken}',
                },
                extra: {
                  ...req.extra,
                  '_retried': true,
                },
              );
              try {
                final response = await _dio.fetch<dynamic>(retryOpts);
                handler.resolve(response);
                return;
              } on DioException catch (retryErr) {
                handler.next(retryErr);
                return;
              }
            }
            if (_onSessionExpired != null) {
              await _onSessionExpired();
            }
          }
          handler.next(err);
        },
      ),
    );
  }

  final String baseUrl;
  final Dio _dio;
  // One retained client for byte transfers. The TUS protocol sends many
  // PATCH chunks to the same host, so a per-request Dio would throw away the
  // keep-alive connection and pay a fresh TCP/TLS handshake per chunk.
  final ServerTlsPolicy _tlsPolicy;
  late final Dio _uploadClient = _tlsPolicy.createDio(
    options: BaseOptions(
      connectTimeout: const Duration(seconds: 15),
      receiveTimeout: const Duration(minutes: 5),
      sendTimeout: const Duration(minutes: 5),
    ),
  );
  final BaseUrlProvider? _baseUrlProvider;
  final TokenPairReader? _readTokens;
  final TokenPairWriter? _writeTokens;
  final SessionExpiredCallback? _onSessionExpired;
  final EndpointFailoverCallback? _onEndpointFailover;
  Completer<AuthTokenPair?>? _refreshInFlight;

  static String _normalizeBaseUrl(String raw) {
    var trimmed = raw.trim();
    if (trimmed.isEmpty) trimmed = AppConfig.apiBaseUrl;
    while (trimmed.endsWith('/')) {
      trimmed = trimmed.substring(0, trimmed.length - 1);
    }
    return trimmed;
  }

  Future<AuthTokenPair?> _refreshSingleFlight() async {
    if (_refreshInFlight != null) {
      return _refreshInFlight!.future;
    }
    final completer = Completer<AuthTokenPair?>();
    _refreshInFlight = completer;
    try {
      final current = _readTokens != null ? await _readTokens() : null;
      if (current == null || current.refreshToken.isEmpty) {
        completer.complete(null);
        return null;
      }
      final resp = await _dio.post<Map<String, dynamic>>(
        '/api/v1/auth/refresh',
        data: {'refresh_token': current.refreshToken},
        options: Options(extra: const {'skipAuth': true, 'skipRefresh': true}),
      );
      final data = resp.data;
      if (data == null) {
        completer.complete(null);
        return null;
      }
      final next = AuthTokenPair.fromJson(data);
      if (next.accessToken.isEmpty || next.refreshToken.isEmpty) {
        completer.complete(null);
        return null;
      }
      if (_writeTokens != null) {
        await _writeTokens(next);
      }
      completer.complete(next);
      return next;
    } catch (_) {
      if (_writeTokens != null) {
        await _writeTokens(null);
      }
      completer.complete(null);
      return null;
    } finally {
      _refreshInFlight = null;
    }
  }

  Future<Map<String, dynamic>> getJson(
    String path, {
    Map<String, dynamic>? query,
    bool skipAuth = false,
  }) async {
    try {
      final resp = await _dio.get<dynamic>(
        path,
        queryParameters: query,
        options: Options(extra: {'skipAuth': skipAuth}),
      );
      return _asMap(resp.data);
    } on DioException catch (e) {
      // Foreground network switch (Wi-Fi <-> cellular, router restart): the
      // active LAN/WAN endpoint may be dead while another candidate works.
      // Re-probe once and replay this idempotent GET only when the endpoint
      // actually changed. Writes are never auto-replayed: they rely on the
      // client-UUID idempotency + offline queue instead.
      final failover = _onEndpointFailover;
      final canFailover = failover != null &&
          _isConnectionFailure(e) &&
          !path.startsWith('http://') &&
          !path.startsWith('https://');
      if (!canFailover) {
        throw _toApiException(e);
      }
      var switched = false;
      try {
        switched = await failover();
      } catch (_) {
        switched = false;
      }
      if (!switched) {
        throw _toApiException(e);
      }
      try {
        final resp = await _dio.get<dynamic>(
          path,
          queryParameters: query,
          options: Options(extra: {'skipAuth': skipAuth}),
        );
        return _asMap(resp.data);
      } on DioException catch (retryError) {
        throw _toApiException(retryError);
      }
    }
  }

  bool _isConnectionFailure(DioException e) {
    if (e.response != null || e.type == DioExceptionType.cancel) {
      return false;
    }
    return true;
  }

  Future<Map<String, dynamic>> postJson(
    String path, {
    Map<String, dynamic>? body,
    Map<String, dynamic>? headers,
    bool skipAuth = false,
  }) async {
    try {
      final resp = await _dio.post<dynamic>(
        path,
        data: body ?? const <String, dynamic>{},
        options: Options(
          headers: headers,
          extra: {'skipAuth': skipAuth},
        ),
      );
      return _asMap(resp.data);
    } on DioException catch (e) {
      throw _toApiException(e);
    }
  }

  Future<Map<String, dynamic>> putJson(
    String path, {
    Map<String, dynamic>? body,
    Map<String, dynamic>? headers,
  }) async {
    try {
      final resp = await _dio.put<dynamic>(
        path,
        data: body ?? const <String, dynamic>{},
        options: Options(headers: headers),
      );
      return _asMap(resp.data);
    } on DioException catch (e) {
      throw _toApiException(e);
    }
  }

  Future<Map<String, dynamic>> patchJson(
    String path, {
    required Map<String, dynamic> body,
    int? ifMatchVersion,
  }) async {
    try {
      final headers = <String, dynamic>{};
      if (ifMatchVersion != null) {
        headers['If-Match'] = '"$ifMatchVersion"';
      }
      final resp = await _dio.patch<dynamic>(
        path,
        data: body,
        options: Options(headers: headers),
      );
      return _asMap(resp.data);
    } on DioException catch (e) {
      throw _toApiException(e);
    }
  }

  Future<Map<String, dynamic>> deleteJson(String path) async {
    try {
      final resp = await _dio.delete<dynamic>(path);
      return _asMap(resp.data);
    } on DioException catch (e) {
      throw _toApiException(e);
    }
  }

  Future<void> putRawBytes(
    String presignedUrl,
    Uint8List bytes,
    String contentType,
  ) async {
    final uploadDio = _uploadClient;
    try {
      await uploadDio.put<void>(
        presignedUrl,
        data: Stream.fromIterable(<List<int>>[bytes]),
        options: Options(
          headers: {
            'Content-Type': contentType,
            'Content-Length': bytes.length,
          },
        ),
      );
    } on DioException catch (e) {
      throw _toApiException(e);
    }
  }

  /// Resolves a TUS relative upload URL against the current LAN/WAN endpoint.
  String resolveUploadUrl(String uploadUrl) {
    if (uploadUrl.startsWith('http://') || uploadUrl.startsWith('https://')) {
      return uploadUrl;
    }
    final base = (_baseUrlProvider?.call() ?? baseUrl).trim();
    final normalized = _normalizeBaseUrl(base);
    final path = uploadUrl.startsWith('/') ? uploadUrl : '/$uploadUrl';
    return '$normalized$path';
  }

  Future<Response<dynamic>> tusHead(
    String uploadUrl,
    String uploadToken,
  ) async {
    final dio = _uploadClient;
    try {
      return await dio.head<dynamic>(
        resolveUploadUrl(uploadUrl),
        options: Options(
          headers: {
            'Tus-Resumable': '1.0.0',
            'Upload-Token': uploadToken,
          },
        ),
      );
    } on DioException catch (e) {
      throw _toApiException(e);
    }
  }

  Future<Response<dynamic>> tusPatch(
    String uploadUrl,
    String uploadToken,
    int offsetBytes,
    Uint8List chunk,
  ) async {
    final dio = _uploadClient;
    try {
      return await dio.patch<dynamic>(
        resolveUploadUrl(uploadUrl),
        data: Stream.fromIterable(<List<int>>[chunk]),
        options: Options(
          contentType: 'application/offset+octet-stream',
          headers: {
            'Tus-Resumable': '1.0.0',
            'Upload-Token': uploadToken,
            'Upload-Offset': offsetBytes,
            'Content-Length': chunk.length,
          },
          responseType: ResponseType.plain,
        ),
      );
    } on DioException catch (e) {
      throw _toApiException(e);
    }
  }

  Future<Map<String, dynamic>> tusComplete(
    String uploadUrl,
    String uploadToken,
    String? sha256,
  ) async {
    final dio = _uploadClient;
    try {
      final response = await dio.post<dynamic>(
        resolveUploadUrl(
            '${uploadUrl.replaceAll(RegExp(r'/+$'), '')}/complete'),
        data: <String, dynamic>{
          if (sha256 != null && sha256.isNotEmpty) 'sha256': sha256,
        },
        options: Options(
          headers: {
            'Tus-Resumable': '1.0.0',
            'Upload-Token': uploadToken,
          },
        ),
      );
      return _asMap(response.data);
    } on DioException catch (e) {
      throw _toApiException(e);
    }
  }

  Future<void> tusDelete(String uploadUrl, String uploadToken) async {
    final dio = _uploadClient;
    try {
      await dio.delete<dynamic>(
        resolveUploadUrl(uploadUrl),
        options: Options(
          headers: {
            'Tus-Resumable': '1.0.0',
            'Upload-Token': uploadToken,
          },
        ),
      );
    } on DioException catch (e) {
      throw _toApiException(e);
    }
  }

  Future<Map<String, dynamic>> postMultipart(
    String path, {
    required List<int> bytes,
    required String filename,
    required String contentType,
    Map<String, String> fields = const {},
  }) async {
    final form = FormData.fromMap({
      ...fields,
      'audio': MultipartFile.fromBytes(
        bytes,
        filename: filename,
        contentType: DioMediaType.parse(contentType),
      ),
    });
    try {
      final resp = await _dio.post<dynamic>(path, data: form);
      return _asMap(resp.data);
    } on DioException catch (e) {
      throw _toApiException(e);
    }
  }

  Map<String, dynamic> _asMap(dynamic data) {
    if (data is Map<String, dynamic>) return data;
    if (data is Map) return data.cast<String, dynamic>();
    return <String, dynamic>{};
  }

  ApiException _toApiException(DioException e) {
    final status = e.response?.statusCode ?? 0;
    final body = e.response?.data;
    if (body is Map) {
      final map = body.cast<String, dynamic>();
      final code = map['code'] as String? ?? 'HTTP_$status';
      final message = map['message'] as String? ?? _fallbackMessage(status);
      final details = (map['details'] as Map?)?.cast<String, dynamic>();
      return ApiException(
        statusCode: status,
        code: code,
        message: message,
        details: details,
      );
    }
    if (status == 0) {
      return ApiException(
        statusCode: 0,
        code: 'NETWORK_ERROR',
        message: '网络连接失败，已保存至离线队列或请检查网络后重试',
      );
    }
    return ApiException(
      statusCode: status,
      code: 'HTTP_$status',
      message: _fallbackMessage(status),
    );
  }

  String _fallbackMessage(int status) {
    switch (status) {
      case 401:
        return '登录状态已失效，请重新登录';
      case 403:
        return '当前身份没有权限执行该操作';
      case 404:
        return '请求的资源不存在或已被删除';
      case 412:
        return '数据已被家庭成员修改，请刷新后重试';
      case 429:
        return '操作过于频繁，请稍后再试';
      default:
        return '请求失败（$status）';
    }
  }
}
