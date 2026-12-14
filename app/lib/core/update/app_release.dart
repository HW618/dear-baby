import 'package:dear_baby/core/config/server_profile.dart' show compareAppVersions;

class AppVersion {
  const AppVersion(this.version, this.buildNumber);

  final String version;
  final int buildNumber;

  @override
  String toString() => '$version ($buildNumber)';
}

int compareReleaseVersion(
  String candidateVersion,
  int candidateBuild,
  String currentVersion,
  int currentBuild,
) {
  if (candidateBuild != currentBuild) {
    return candidateBuild.compareTo(currentBuild);
  }
  return compareAppVersions(candidateVersion, currentVersion);
}

/// Mirrors the server: Android's versionCode is authoritative, while iOS
/// releases are compared by semantic version only (its CFBundleVersion is not
/// part of the public manifest contract).
int compareReleaseVersionFor(
  String platform,
  String candidateVersion,
  int candidateBuild,
  String currentVersion,
  int currentBuild,
) {
  if (platform == 'ios') {
    return compareAppVersions(candidateVersion, currentVersion);
  }
  return compareReleaseVersion(
    candidateVersion,
    candidateBuild,
    currentVersion,
    currentBuild,
  );
}

class AppReleaseInfo {
  const AppReleaseInfo({
    required this.id,
    required this.version,
    required this.buildNumber,
    required this.sizeBytes,
    required this.sha256,
    required this.releaseNotes,
    required this.publishedAt,
    this.downloadUrl = '',
    this.externalUrl = '',
  });

  final String id;
  final String version;
  final int buildNumber;
  final int sizeBytes;
  final String sha256;
  final String releaseNotes;
  final String publishedAt;
  final String downloadUrl;
  final String externalUrl;

  factory AppReleaseInfo.fromJson(Map<String, dynamic> json) => AppReleaseInfo(
        id: (json['id'] as String? ?? '').trim(),
        version: (json['version'] as String? ?? '').trim(),
        buildNumber: (json['build_number'] as num?)?.toInt() ?? 0,
        sizeBytes: (json['size_bytes'] as num?)?.toInt() ?? 0,
        sha256: (json['sha256'] as String? ?? '').trim().toLowerCase(),
        releaseNotes: (json['release_notes'] as String? ?? '').trim(),
        publishedAt: (json['published_at'] as String? ?? '').trim(),
        downloadUrl: (json['download_url'] as String? ?? '').trim(),
        externalUrl: (json['external_url'] as String? ?? '').trim(),
      );
}

class AppReleaseStatus {
  const AppReleaseStatus({
    required this.platform,
    required this.channel,
    required this.minSupportedVersion,
    required this.mandatory,
    required this.updateAvailable,
    this.latest,
  });

  final String platform;
  final String channel;
  final String minSupportedVersion;
  final bool mandatory;
  final bool updateAvailable;
  final AppReleaseInfo? latest;

  factory AppReleaseStatus.fromJson(Map<String, dynamic> json) {
    final rawLatest = json['latest'];
    return AppReleaseStatus(
      platform: (json['platform'] as String? ?? '').trim(),
      channel: (json['channel'] as String? ?? 'stable').trim(),
      minSupportedVersion:
          (json['min_supported_version'] as String? ?? '1.3.0').trim(),
      mandatory: json['mandatory'] as bool? ?? false,
      updateAvailable: json['update_available'] as bool? ?? false,
      latest: rawLatest is Map
          ? AppReleaseInfo.fromJson(rawLatest.cast<String, dynamic>())
          : null,
    );
  }

  AppReleaseStatus copyWith({bool? updateAvailable}) => AppReleaseStatus(
        platform: platform,
        channel: channel,
        minSupportedVersion: minSupportedVersion,
        mandatory: mandatory,
        updateAvailable: updateAvailable ?? this.updateAvailable,
        latest: latest,
      );
}
