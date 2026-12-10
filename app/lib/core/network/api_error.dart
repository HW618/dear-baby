class ApiException implements Exception {
  ApiException({
    required this.statusCode,
    required this.code,
    required this.message,
    this.details,
  });

  final int statusCode;
  final String code;
  final String message;
  final Map<String, dynamic>? details;

  bool get isDuplicateWithin5Min =>
      statusCode == 409 && code == 'DUPLICATE_WITHIN_5_MINUTES';

  bool get isRecordIdConflict =>
      statusCode == 409 && code == 'RECORD_ID_CONFLICT';

  bool get isActiveSleepExists =>
      statusCode == 409 && code == 'ACTIVE_SLEEP_EXISTS';

  bool get isFamilyCodeConflict =>
      statusCode == 409 && code == 'FAMILY_CODE_CONFLICT';

  bool get isCaptchaRequired => code == 'CAPTCHA_REQUIRED';

  bool get isPreconditionFailed => statusCode == 412;

  bool get isUnauthorized => statusCode == 401;

  bool get isForbidden => statusCode == 403;

  bool get isNotFound => statusCode == 404;

  bool get isGone => statusCode == 410;

  bool get isRateLimited => statusCode == 429;

  bool get isNetworkError => statusCode == 0;

  int? get minutesAgo => (details?['minutes_ago'] as num?)?.toInt();

  Map<String, dynamic>? get previousRecord =>
      (details?['previous_record'] as Map?)?.cast<String, dynamic>();

  List<String> get suggestions => ((details?['suggestions'] as List?) ?? const [])
      .whereType<String>()
      .toList();

  @override
  String toString() => 'ApiException($statusCode, $code): $message';
}
