class VoiceQuickRecordResult {
  const VoiceQuickRecordResult({
    required this.transcript,
    required this.provider,
    required this.savedRecordIds,
    required this.pendingDrafts,
  });

  final String transcript;
  final String provider;
  final List<String> savedRecordIds;
  final List<VoicePendingDraft> pendingDrafts;

  static VoiceQuickRecordResult fromJson(Map<String, dynamic> json) {
    final saved = (json['saved_records'] as List?) ?? const [];
    final drafts = (json['pending_drafts'] as List?) ?? const [];
    return VoiceQuickRecordResult(
      transcript: json['transcript'] as String? ?? '',
      provider: json['provider'] as String? ?? '',
      savedRecordIds: saved
          .whereType<Map>()
          .map((m) => m['id'] as String? ?? '')
          .where((id) => id.isNotEmpty)
          .toList(),
      pendingDrafts: drafts
          .whereType<Map>()
          .map((m) => VoicePendingDraft.fromJson(m.cast<String, dynamic>()))
          .toList(),
    );
  }
}

class VoicePendingDraft {
  const VoicePendingDraft({
    required this.summary,
    required this.raw,
    this.confirmReason,
  });

  final String summary;
  final String? confirmReason;
  final Map<String, dynamic> raw;

  static VoicePendingDraft fromJson(Map<String, dynamic> json) =>
      VoicePendingDraft(
        summary: json['summary'] as String? ?? '待确认记录',
        confirmReason: json['confirm_reason'] as String?,
        raw: json,
      );
}
