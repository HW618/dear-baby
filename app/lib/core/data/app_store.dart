import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:connectivity_plus/connectivity_plus.dart';
import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:package_info_plus/package_info_plus.dart';
import 'package:path_provider/path_provider.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:uuid/uuid.dart';

import 'package:dear_baby/core/config/app_config.dart';
import 'package:dear_baby/core/config/server_profile.dart';
import 'package:dear_baby/core/config/server_profile_store.dart';
import 'package:dear_baby/core/data/api_repository.dart';
import 'package:dear_baby/core/data/demo_data.dart';
import 'package:dear_baby/core/models/growth_album_models.dart';
import 'package:dear_baby/core/models/models.dart';
import 'package:dear_baby/core/models/voice_models.dart';
import 'package:dear_baby/core/network/api_client.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/network/server_certificate.dart';
import 'package:dear_baby/core/network/server_endpoint_resolver.dart';
import 'package:dear_baby/core/network/server_info.dart';
import 'package:dear_baby/core/network/server_tls_policy.dart';
import 'package:dear_baby/core/storage/certificate_pin_store.dart';
import 'package:dear_baby/core/notifications/reminder_service.dart';
import 'package:dear_baby/core/storage/media_cache.dart';
import 'package:dear_baby/core/storage/server_token_store.dart';
import 'package:dear_baby/core/storage/session_storage.dart';
import 'package:dear_baby/core/update/app_release.dart';
import 'package:dear_baby/core/update/update_preferences.dart';
import 'package:dear_baby/core/update/update_service.dart';
import 'package:dear_baby/core/upload/upload_queue.dart';
import 'package:dear_baby/core/upload/upload_task.dart';
import 'package:dear_baby/core/utils/date_helpers.dart';

const _storageKey = 'dear_baby_state_v1';
const _pendingCameraActionKey = 'dear_baby_pending_camera_action_v1';
const _uuid = Uuid();

/// Application state backed by [ApiRepository] + [SessionStorage] when running
/// connected to the Go server, or by local demo data in unit/widget tests.
class AppStore extends ChangeNotifier {
  AppStore({
    ApiRepository? api,
    bool enableRemote = false,
    AvatarCacheManager? avatarCache,
    MediaCacheManager? mediaCache,
    Stream<List<ConnectivityResult>>? connectivityStream,
    ServerInfoProbe? serverInfoProbe,
    ServerTlsPolicy? tlsPolicy,
    CertificatePinStore? certificatePinStore,
  })  : _injectedApi = api,
        _enableRemote = enableRemote || api != null,
        _avatarCache = avatarCache ?? AvatarCacheManager(),
        _mediaCache = mediaCache ?? MediaCacheManager(),
        _connectivityStream = connectivityStream,
        _serverInfoProbe = serverInfoProbe,
        _tlsPolicy = tlsPolicy ?? ServerTlsPolicy.instance,
        _pinStoreOverride = certificatePinStore;

  final ApiRepository? _injectedApi;
  final bool _enableRemote;
  final AvatarCacheManager _avatarCache;
  final MediaCacheManager _mediaCache;
  final Stream<List<ConnectivityResult>>? _connectivityStream;
  final ServerInfoProbe? _serverInfoProbe;
  final ServerTlsPolicy _tlsPolicy;
  final CertificatePinStore? _pinStoreOverride;

  /// Exposes the active repository to feature sheets. Throws when the store is
  /// running in local-only mode (unit tests / demo data).
  ApiRepository get api {
    final repo = _api;
    if (repo == null) {
      throw StateError('ApiRepository 尚未初始化');
    }
    return repo;
  }

  Future<VoiceQuickRecordResult> voiceQuickRecord(Uint8List bytes) {
    return api.voiceQuickRecord(
      babyId: baby.id,
      audioBytes: bytes,
      contentType: 'audio/mp4',
      asrProvider: settings.voiceAsrProvider,
      clientRecordIds: List.generate(3, (_) => _uuid.v4()),
    );
  }

  Future<VoiceQuickRecordResult> voiceQuickRecordText(String text) {
    return api.voiceQuickRecordText(
      babyId: baby.id,
      transcript: text,
      asrProvider: 'system',
      clientRecordIds: List.generate(3, (_) => _uuid.v4()),
    );
  }

  ApiRepository? _api;
  SessionStorage? _session;
  SharedPreferences? _prefs;
  ServerProfileStore? _profileStore;
  ServerTokenStore? _tokenStore;
  CertificatePinStore? _pinStore;
  Future<void>? _pinsLoadFuture;
  bool _pinsLoaded = false;
  ServerEndpointResolver? _endpointResolver;
  ServerProfile? _activeServer;
  ServerInfo? _serverInfo;
  List<ServerProbeResult> _serverProbes = const [];
  bool serverProbing = false;
  String? serverConnectionError;

  /// Current certificate block (untrusted first-connection certificate or a
  /// rotated fingerprint on a pinned endpoint). Null when TLS is fine.
  ServerCertificateUntrustedException? certificateError;
  Future<ServerResolution?>? _serverRefreshInFlight;
  String? _serverRefreshServerId;
  int _serverGeneration = 0;
  StreamSubscription<List<ConnectivityResult>>? _connectivitySub;
  Timer? _connectivityDebounce;
  UploadQueue? _uploadQueue;
  Timer? _ticker;
  int _lastMinuteBucket = DateTime.now().millisecondsSinceEpoch ~/ 60000;

  AppVersion? clientVersion;
  UpdateService? updateService;

  String get clientVersionLabel =>
      clientVersion == null ? AppConfig.appVersion : clientVersion.toString();

  /// Ticks for live countdown widgets (active sleep, elapsed feed time).
  /// Kept separate from [notifyListeners] so a running sleep does not rebuild
  /// every page that depends on the store.
  final ValueNotifier<DateTime> clockTick =
      ValueNotifier<DateTime>(DateTime.now());
  DateTime? _lastResumeSyncAt;
  bool _loading = true;
  bool _syncing = false;
  Map<String, String> _customTagIds = {};
  final Set<String> _hydratedDates = {};
  final Set<String> _pendingOfflineRecordIds = {};
  final List<String> _syncNotices = [];
  final List<DiaryEntry> _diaryEntries = [];
  final List<AlbumItem> _albumItems = [];
  List<MilestoneItem> _milestoneCatalog = const [];
  DateTime? _mediaURLsRefreshedAt;

  /// Last successful Growth Center refresh, shown as "已缓存 · 更新于 HH:MM".
  DateTime? growthCenterSyncedAt;

  bool loggedIn = false;
  bool mustChangePassword = false;
  PublicRegistrationPolicy? registrationPolicy;
  String currentMemberId = 'm1';
  late AppSettings settings;
  late FamilyInfo family;
  late BabyProfile baby;
  late List<FamilyMember> members;
  late List<CareRecord> records;
  late List<GrowthMeasurement> growthMeasurements;
  late List<VaccineRecord> vaccines;
  DateTime? lastWakeAt;
  DateTime selectedDate = dateOnly(DateTime.now());

  bool get loading => _loading;
  bool get syncing => _syncing;
  bool get isOnlineMode => _api != null;
  bool get isDemoMode => _api == null;

  // ------------------------------------------------------- server profiles

  ServerProfile? get serverProfile => _activeServer;
  List<ServerProfile> get serverProfiles =>
      _profileStore?.profiles ?? const <ServerProfile>[];
  ServerInfo? get activeServerInfo => _serverInfo;
  List<ServerProbeResult> get serverProbes =>
      List<ServerProbeResult>.unmodifiable(_serverProbes);
  bool get hasServerProfile => _activeServer != null;
  ServerTlsPolicy get tlsPolicy => _tlsPolicy;

  /// True when any endpoint of the active server runs on a user-pinned
  /// certificate instead of system validation. Drives the amber
  /// "未校验证书" badges on the login and settings entries.
  bool get hasUnverifiedCertificateEndpoint =>
      _activeServer != null &&
      _tlsPolicy.hasPinForServer(_activeServer!.serverId);

  CertificatePin? get activeCertificatePin {
    final profile = _activeServer;
    if (profile == null) return null;
    return _tlsPolicy.pinFor(profile.serverId, activeServerBaseUrl);
  }

  /// Certificate facts for the active endpoint. Always null for plain HTTP,
  /// so HTTP connections never render a fabricated HTTPS certificate.
  ServerCertificateInfo? get activeCertificate {
    final url = activeServerBaseUrl;
    final uri = Uri.tryParse(url);
    if (uri == null || uri.scheme != 'https') return null;
    return _tlsPolicy.certificateForOrigin(url);
  }

  bool get serverSetupRequired => _serverInfo?.setupRequired ?? false;
  UploadQueue? get uploadQueue => _uploadQueue;
  String get activeServerBaseUrl {
    final active = _endpointResolver?.activeBaseUrl ?? '';
    // No profile yet: the resolver reports '', and every consumer must fall
    // back to the compile-time endpoint (dart-define / platform default)
    // instead of resolving media and setup URLs against an empty base.
    return active.isNotEmpty ? active : AppConfig.apiBaseUrl;
  }

  String get serverConnectionLabel {
    if (_activeServer == null) return '未连接家庭服务器';
    final certError = certificateError;
    if (certError != null) {
      return certError.isFingerprintChanged
          ? '服务器证书已变更 · 已阻断'
          : 'HTTPS 证书不受信任';
    }
    if (serverProbing) return '正在检测地址…';
    final active = _endpointResolver?.activeBaseUrl ?? '';
    for (final probe in _serverProbes) {
      if (probe.candidate.url == active && probe.reachable) {
        return '${probe.candidate.kind.shortLabel} · ${probe.latencyMs}ms';
      }
    }
    final provisional = _activeServer!.preferredUrl;
    if (provisional.isEmpty) return '尚未检测';
    final uri = Uri.tryParse(provisional);
    if (uri != null && uri.scheme == 'http') return '内网直连 · 非加密';
    return '已保存服务器档案';
  }

  String get activeSetupUrl {
    final info = _serverInfo;
    if (info == null) return '';
    final path = info.resolvedSetupUrl;
    if (path.startsWith('http://') || path.startsWith('https://')) return path;
    final base = activeServerBaseUrl;
    return '$base$path';
  }

  String get _storageKeyForActive {
    final serverId = _activeServer?.serverId ?? '';
    return serverId.isEmpty ? _storageKey : '${_storageKey}_srv_$serverId';
  }

  int get pendingOfflineCount => _session?.readOfflineQueue().length ?? 0;
  List<OfflineSyncConflict> get pendingDuplicateConflicts =>
      _session?.readOfflineConflicts() ?? const [];
  List<String> get syncNotices => List.unmodifiable(_syncNotices);

  List<DiaryEntry> get diaryEntries => List.unmodifiable(_diaryEntries);
  List<AlbumItem> get albumItems => List.unmodifiable(_albumItems);
  List<MilestoneItem> get milestoneCatalog =>
      List.unmodifiable(_milestoneCatalog);
  bool get hasDiaryCache => _diaryEntries.isNotEmpty;
  bool get hasAlbumCache => _albumItems.isNotEmpty;

  Future<void> setPendingCameraAction(String action) async {
    await _prefs?.setString(_pendingCameraActionKey, action);
  }

  Future<String?> consumePendingCameraAction() async {
    final action = _prefs?.getString(_pendingCameraActionKey);
    if (action != null) {
      await _prefs?.remove(_pendingCameraActionKey);
    }
    return action;
  }

  Future<void> clearPendingCameraAction() async {
    await _prefs?.remove(_pendingCameraActionKey);
  }

  bool isRecordPendingSync(String recordId) =>
      _pendingOfflineRecordIds.contains(recordId);

  void dismissSyncNotices() {
    if (_syncNotices.isEmpty) return;
    _syncNotices.clear();
    notifyListeners();
  }

  void _refreshPendingOfflineIds() {
    _pendingOfflineRecordIds
      ..clear()
      ..addAll((_session?.readOfflineQueue() ?? const [])
          .map((item) => item.recordId))
      ..addAll((_session?.readOfflineConflicts() ?? const [])
          .map((c) => c.mutation.recordId));
  }

  Future<void> load() async {
    // Both reads are independent platform channels; start them together so the
    // version lookup hides inside the prefs load instead of following it.
    final packageInfoFuture = PackageInfo.fromPlatform()
        .then<PackageInfo?>((info) => info)
        .catchError((Object _) => null);
    _prefs = await SharedPreferences.getInstance();
    final info = await packageInfoFuture;
    if (info != null) {
      clientVersion = AppVersion(
        info.version.isEmpty ? AppConfig.appVersion : info.version,
        int.tryParse(info.buildNumber) ?? 0,
      );
    } else {
      clientVersion = const AppVersion(AppConfig.appVersion, 0);
    }
    if (_enableRemote) {
      _profileStore = ServerProfileStore(_prefs!);
      await _profileStore!.load();
      _activeServer = _profileStore!.activeProfile;
      _pinStore = _pinStoreOverride ?? CertificatePinStore(_prefs!);
      // Secure-storage reads must not block load() (same rationale as the
      // deferred upload-queue hydration): probe paths await `_ensurePinsLoaded`
      // before any trust decision, so correctness is preserved without
      // stalling first frame — or widget tests, where the platform channel
      // never answers inside the fake-async zone.
      _kickOffPinLoad();
      _tokenStore = ServerTokenStore(_prefs!);
      _session =
          SessionStorage(_prefs!, serverId: _activeServer?.serverId ?? '');
      _endpointResolver = ServerEndpointResolver(
        probe: _serverInfoProbe ??
            (url, timeout) =>
                ApiRepository.probeServerInfo(url, timeout, _tlsPolicy),
        profile: _activeServer,
      );
      _avatarCache.attachSession(_session!);
      _mediaCache.attachSession(_session!);
      _hydrateGrowthCaches();
      _api = _injectedApi ??
          ApiRepository.fromConfig(
            baseUrlProvider: () =>
                activeServerBaseUrl,
            readTokens: _readActiveTokens,
            writeTokens: _writeActiveTokens,
            onSessionExpired: _handleSessionExpired,
            onEndpointFailover: _failoverActiveEndpoint,
            tlsPolicy: _tlsPolicy,
            // V1.2 servers still expose the presigned endpoints; V1.3 servers
            // advertise TUS and reject the legacy paths. Unknown (probe
            // failed or not yet run) must assume modern: a probed V1.2 server
            // reports tusUpload=false explicitly, while defaulting to legacy
            // on unknown would silently send uploads to a presigned storage
            // URL phones typically cannot reach.
            tusUploadsEnabled: () =>
                _serverInfo?.capabilities.tusUpload ?? true,
          );
      updateService = UpdateService(
        dio: _tlsPolicy.createDio(),
        baseUrlProvider: () =>
            activeServerBaseUrl,
        preferences: UpdatePreferences(_prefs!),
        currentVersion: () =>
            clientVersion ?? const AppVersion(AppConfig.appVersion, 0),
      );
      _customTagIds = _session?.readCustomTagIds() ?? {};
      _refreshPendingOfflineIds();
    }

    final raw = _prefs?.getString(_storageKeyForActive);
    if (raw != null) {
      try {
        _apply(AppSnapshot.fromJson(
            (jsonDecode(raw) as Map).cast<String, dynamic>()));
      } catch (_) {
        _apply(_emptyOrDemoSnapshot());
        await _persist();
      }
    } else {
      _apply(_emptyOrDemoSnapshot());
      await _persist();
    }

    if (isOnlineMode) {
      final hasTokens = (await _readActiveTokens()) != null;
      final meta = _session?.readAuthMeta();
      if (!hasTokens || meta == null || meta.babyId.isEmpty) {
        loggedIn = false;
      } else {
        loggedIn = true;
        mustChangePassword = meta.mustChangePassword;
        if (baby.id.isEmpty) {
          baby = baby.copyWith(id: meta.babyId);
        }
        // Deliberately start with an empty hydrated set. Presigned photo URLs
        // expire, so each cold start re-reads viewed dates once on demand
        // instead of trusting URLs persisted in the local snapshot.
        _hydratedDates.clear();
      }
    }

    _loading = false;
    _lastMinuteBucket = DateTime.now().millisecondsSinceEpoch ~/ 60000;
    _ticker ??= Timer.periodic(const Duration(seconds: 1), (_) {
      final now = DateTime.now();
      final currentMinute = now.millisecondsSinceEpoch ~/ 60000;
      final minuteChanged = currentMinute != _lastMinuteBucket;
      if (minuteChanged) {
        _lastMinuteBucket = currentMinute;
      }
      // Live countdowns listen to this cheap notifier, so a running sleep no
      // longer rebuilds every page attached to the store once per second.
      if (activeSleepRecord != null || minuteChanged) {
        clockTick.value = now;
      }
      if (minuteChanged) {
        notifyListeners();
      }
    });
    notifyListeners();

    if (isOnlineMode) {
      unawaited(fetchRegistrationPolicy().catchError((_) {}));
      _startConnectivityListener();
      // Pick the endpoint before syncing: firing both concurrently would let
      // the sync race onto the stale (possibly dead) LAN/WAN address left
      // over from the previous network.
      unawaited((() async {
        if (_activeServer != null) {
          await refreshActiveServer(silent: true);
        }
        if (loggedIn) {
          try {
            await refreshFromServer();
          } catch (_) {}
        }
      })());
    }
  }

  Future<AppReleaseStatus?> checkForUpdate() async {
    return updateService?.check();
  }

  AppSnapshot _emptyOrDemoSnapshot() {
    if (!_enableRemote) {
      return buildDemoSnapshot();
    }
    return AppSnapshot(
      loggedIn: false,
      currentMemberId: '',
      settings: AppSettings(),
      family: FamilyInfo(
        name: '我的家庭',
        id: '',
        role: '',
        createdAt: DateTime.now(),
      ),
      baby: BabyProfile(
        name: '宝宝',
        fullName: '宝宝',
        birthday: DateTime.now(),
        sex: '未知',
      ),
      members: const [],
      records: const [],
      growthMeasurements: const [],
      vaccines: const [],
      lastWakeAt: null,
    );
  }

  Future<void> _handleSessionExpired() async {
    await _clearAllLocalData();
    notifyListeners();
  }

  // ------------------------------------------------------- server connection

  Future<AuthTokenPair?> _readActiveTokens() async {
    final profile = _activeServer;
    if (profile != null) {
      return _tokenStore?.read(profile.serverId);
    }
    return _session?.readTokens();
  }

  Future<void> _writeActiveTokens(AuthTokenPair? tokens) async {
    final profile = _activeServer;
    if (profile != null) {
      await _tokenStore?.write(profile.serverId, tokens);
      return;
    }
    await _session?.writeTokens(tokens);
  }

  /// Probes a draft without changing the active connection. The caller decides
  /// whether to persist it via [saveServerResolution].
  Future<ServerResolution> probeServer(
    ServerProfileDraft draft, {
    bool allowPlainHttp = false,
  }) async {
    final resolver = _endpointResolver;
    if (resolver == null) {
      throw StateError('服务器连接尚未初始化');
    }
    await _ensurePinsLoaded();
    final provisional = draft.toProvisionalProfile();
    _validateServerTransport(provisional, allowPlainHttp: allowPlainHttp);
    serverProbing = true;
    serverConnectionError = null;
    certificateError = null;
    notifyListeners();
    try {
      final resolution = await resolver.resolve(provisional, adopt: false);
      _serverInfo = resolution.info;
      _serverProbes = resolution.probes;
      serverProbing = false;
      notifyListeners();
      return resolution;
    } on ServerCertificateUntrustedException catch (error) {
      serverProbing = false;
      _serverProbes = resolver.lastProbes;
      certificateError = error;
      serverConnectionError = _serverErrorText(error);
      notifyListeners();
      rethrow;
    } catch (error) {
      serverProbing = false;
      _serverProbes = resolver.lastProbes;
      serverConnectionError = _serverErrorText(error);
      notifyListeners();
      rethrow;
    }
  }

  /// Stage one of first-connection trust: remember the presented certificate
  /// in memory only, so the next probe can read `server-info`. Nothing is
  /// persisted here — the pin is written by [saveServerResolution] after the
  /// user confirms the server identity (or explicitly re-trusts a saved
  /// server's rotated certificate).
  void trustCertificateTemporarily(ServerCertificateInfo certificate) {
    _tlsPolicy.setPending(certificate);
    certificateError = null;
    serverConnectionError = null;
    notifyListeners();
  }

  /// Drops a temporary approval without persisting it (user backed out of the
  /// first-connection flow).
  void clearPendingCertificate(String origin) {
    _tlsPolicy.clearPending(origin);
    notifyListeners();
  }

  /// Explicitly trusts the currently blocked certificate for the active
  /// server (rotated fingerprint after admin verification, or re-trust after
  /// disabling). Persists the pin for that exact endpoint, then re-probes.
  Future<ServerResolution?> approveCertificateForActiveServer() async {
    final error = certificateError;
    final profile = _activeServer;
    if (error == null || profile == null) return null;
    final cert = error.certificate;
    _tlsPolicy.addPin(
      CertificatePin(
        serverId: profile.serverId,
        endpointOrigin: error.endpointOrigin,
        fingerprint: cert.fingerprint,
        certificate: cert,
      ),
    );
    await _persistPins();
    _tlsPolicy.clearPending(error.endpointOrigin);
    certificateError = null;
    notifyListeners();
    return refreshActiveServer();
  }

  /// Removes the pin for one endpoint and immediately re-probes it. A
  /// self-signed endpoint blocks again with [certificateError] set — it is
  /// never relabeled as system-trusted.
  Future<ServerResolution?> disableCertificatePin(String origin) async {
    final profile = _activeServer;
    if (profile == null) return null;
    _tlsPolicy.removePinFor(profile.serverId, origin);
    await _persistPins();
    certificateError = null;
    notifyListeners();
    return refreshActiveServer();
  }

  Future<void> _persistPins() async {
    await _pinStore?.saveAll(_tlsPolicy.persistedPins);
  }

  void _kickOffPinLoad() {
    final store = _pinStore;
    if (store == null || _pinsLoadFuture != null) return;
    _pinsLoadFuture = () async {
      try {
        _tlsPolicy.setPersistedPins(await store.loadAll());
      } catch (_) {
        _tlsPolicy.setPersistedPins(const []);
      }
      _pinsLoaded = true;
      // A startup probe may have blocked on a certificate before the pins
      // arrived; retry once with the full pin set available.
      if (certificateError != null && _activeServer != null) {
        await refreshActiveServer(silent: true).catchError((_) => null);
      }
      notifyListeners();
    }();
    unawaited(_pinsLoadFuture!.catchError((_) {}));
  }

  Future<void> _ensurePinsLoaded() async {
    final future = _pinsLoadFuture;
    if (!_pinsLoaded && future != null) {
      await future;
    }
  }

  /// Persists a resolved server profile and makes it the active connection.
  ///
  /// [certificateToPin] is the certificate the user explicitly approved
  /// during the probe (stage one). It is persisted only now — after identity
  /// confirmation and the save tap — scoped to
  /// `(server_id, endpoint_origin)`. When omitted, a certificate accepted
  /// through the TLS callback for the active origin is pinned instead;
  /// system-valid certificates are never pinned.
  Future<void> saveServerResolution(
    ServerResolution resolution, {
    ServerCertificateInfo? certificateToPin,
  }) async {
    await _ensurePinsLoaded();
    final info = resolution.info;
    final merged = applyAdvertisedEndpoints(
      resolution.profile.copyWith(
        displayName: info.displayName.isEmpty
            ? resolution.profile.displayName
            : info.displayName,
        lastGoodUrl: resolution.activeBaseUrl,
      ),
      info,
    );
    await _profileStore?.upsert(merged);
    await _profileStore?.setActive(merged.serverId);
    _endpointResolver?.adopt(
      ServerResolution(
        profile: merged,
        info: info,
        activeBaseUrl: resolution.activeBaseUrl,
        probes: resolution.probes,
      ),
    );
    await _switchActiveServer(merged);
    final origin = ServerTlsPolicy.normalizeOrigin(resolution.activeBaseUrl);
    final activeUri = Uri.tryParse(origin);
    final certToPin = certificateToPin ??
        (activeUri != null && activeUri.scheme == 'https'
            ? _tlsPolicy.acceptedFor(origin)
            : null);
    if (certToPin != null &&
        activeUri != null &&
        activeUri.scheme == 'https' &&
        certToPin.endpointOrigin == origin) {
      _tlsPolicy.addPin(
        CertificatePin(
          serverId: merged.serverId,
          endpointOrigin: origin,
          fingerprint: certToPin.fingerprint,
          certificate: certToPin,
        ),
      );
      await _persistPins();
      _tlsPolicy.clearPending(origin);
    }
    _serverInfo = info;
    _serverProbes = resolution.probes;
    certificateError = null;
    serverConnectionError = null;
    notifyListeners();
  }

  /// Re-probes LAN/WAN for the active profile. With [silent] the caller ignores
  /// failures (startup / resume); the UI still sees [serverConnectionError].
  ///
  /// Single-flight per active server: startup, app-resume, connectivity changes
  /// and request failover share one probe round for the same server. Callers
  /// apply their own [silent] policy so a manual refresh still surfaces errors
  /// even when it joins an in-flight silent probe.
  Future<ServerResolution?> refreshActiveServer({bool silent = false}) async {
    final profile = _activeServer;
    final resolver = _endpointResolver;
    if (profile == null || resolver == null) return null;
    if (!silent && !serverProbing) {
      serverProbing = true;
      serverConnectionError = null;
      notifyListeners();
    }
    Future<ServerResolution?> future;
    if (_serverRefreshInFlight != null &&
        _serverRefreshServerId == profile.serverId) {
      future = _serverRefreshInFlight!;
    } else {
      final generation = _serverGeneration;
      late final Future<ServerResolution?> created;
      created = _refreshActiveServerRaw(profile, generation).whenComplete(() {
        if (identical(_serverRefreshInFlight, created)) {
          _serverRefreshInFlight = null;
          _serverRefreshServerId = null;
        }
      });
      _serverRefreshInFlight = created;
      _serverRefreshServerId = profile.serverId;
      future = created;
    }
    try {
      return await future;
    } catch (_) {
      if (!silent) rethrow;
      return null;
    }
  }

  /// Failover hook for [ApiClient]: re-probe candidates after a
  /// connection-level failure and report whether the active endpoint
  /// switched (only then is replaying the failed GET worthwhile).
  Future<bool> _failoverActiveEndpoint() async {
    final resolver = _endpointResolver;
    if (_activeServer == null || resolver == null) return false;
    final before = resolver.activeBaseUrl;
    await refreshActiveServer(silent: true);
    return resolver.activeBaseUrl != before;
  }

  /// Watches OS connectivity so a foreground Wi-Fi <-> cellular switch (or a
  /// router coming back) re-probes LAN/WAN immediately instead of waiting
  /// for the next app resume. Events are debounced because interface
  /// association typically flaps several times.
  void _startConnectivityListener() {
    unawaited(_cancelConnectivitySub());
    _connectivityDebounce?.cancel();
    var stream = _connectivityStream;
    if (stream == null) {
      // `Connectivity().onConnectivityChanged` resolves the binary messenger
      // lazily inside the stream's onListen, which throws as an uncaught
      // zone error when no ServicesBinding exists (plain unit tests).
      try {
        ServicesBinding.instance;
      } catch (_) {
        return;
      }
      stream = Connectivity().onConnectivityChanged;
    }
    try {
      _connectivitySub = stream.listen((results) {
        if (_activeServer == null) return;
        final hasLink =
            results.any((result) => result != ConnectivityResult.none);
        if (!hasLink) return;
        _connectivityDebounce?.cancel();
        _connectivityDebounce = Timer(const Duration(milliseconds: 800), () {
          unawaited(_onNetworkChanged());
        });
      }, onError: (_) {});
    } catch (_) {
      // No platform binding (unit tests) or no plugin: connectivity-based
      // re-probing is best-effort; resume/manual refresh still cover it.
      _connectivitySub = null;
    }
  }

  Future<void> _cancelConnectivitySub() async {
    final sub = _connectivitySub;
    _connectivitySub = null;
    if (sub == null) return;
    try {
      await sub.cancel();
    } catch (_) {}
  }

  Future<void> _onNetworkChanged() async {
    await refreshActiveServer(silent: true);
    if (loggedIn && !_syncing) {
      try {
        await refreshFromServer();
      } catch (_) {}
    }
  }

  Future<ServerResolution?> _refreshActiveServerRaw(
    ServerProfile profile,
    int generation,
  ) async {
    final resolver = _endpointResolver;
    if (resolver == null) return null;
    await _ensurePinsLoaded();
    bool isStale() =>
        generation != _serverGeneration ||
        _activeServer?.serverId != profile.serverId;
    try {
      final resolution = await resolver.resolve(profile, adopt: false);
      if (isStale()) return null;
      final updated = applyAdvertisedEndpoints(
        profile.copyWith(
          lastGoodUrl: resolution.activeBaseUrl,
          displayName: resolution.info.displayName.isEmpty
              ? profile.displayName
              : resolution.info.displayName,
        ),
        resolution.info,
      );
      final adopted = ServerResolution(
        profile: updated,
        info: resolution.info,
        activeBaseUrl: resolution.activeBaseUrl,
        probes: resolution.probes,
      );
      resolver.adopt(adopted);
      _activeServer = updated;
      await _profileStore?.upsert(updated);
      if (isStale()) return null;
      _serverInfo = resolution.info;
      _serverProbes = resolution.probes;
      serverProbing = false;
      certificateError = null;
      serverConnectionError = null;
      notifyListeners();
      return adopted;
    } catch (error) {
      if (isStale()) return null;
      serverProbing = false;
      _serverProbes = resolver.lastProbes;
      if (error is ServerCertificateUntrustedException) {
        certificateError = error;
      }
      serverConnectionError = _serverErrorText(error);
      notifyListeners();
      rethrow;
    }
  }

  Future<void> selectServer(String serverId) async {
    final profile = _profileStore?.byId(serverId);
    if (profile == null || profile.serverId == _activeServer?.serverId) return;
    await _profileStore?.setActive(serverId);
    await _switchActiveServer(profile);
    notifyListeners();
    await refreshActiveServer(silent: true);
  }

  Future<void> removeServer(String serverId) async {
    final wasActive = _activeServer?.serverId == serverId;
    await _tokenStore?.clear(serverId);
    _tlsPolicy.removePinsForServer(serverId);
    await _persistPins();
    if (wasActive) certificateError = null;
    if (wasActive) {
      _serverGeneration++;
      _serverRefreshInFlight = null;
      _serverRefreshServerId = null;
      await _session?.clearSession();
      _activeServer = null;
      _endpointResolver?.useProfile(null);
      _serverInfo = null;
      _serverProbes = const [];
      serverProbing = false;
      serverConnectionError = null;
      loggedIn = false;
      mustChangePassword = false;
      _apply(_emptyOrDemoSnapshot());
    }
    await _profileStore?.remove(serverId);
    await _prefs?.remove('${_storageKey}_srv_$serverId');
    notifyListeners();
  }

  Future<void> _switchActiveServer(ServerProfile profile) async {
    final previous = _activeServer;
    final changed = previous != null && previous.serverId != profile.serverId;
    if (changed) {
      _serverGeneration++;
      _serverRefreshInFlight = null;
      _serverRefreshServerId = null;
      _endpointResolver?.useProfile(profile);
      await _session?.clearSession();
    }
    _activeServer = profile;
    _session = SessionStorage(_prefs!, serverId: profile.serverId);
    await _initUploadQueue();
    _avatarCache.attachSession(_session!);
    _mediaCache.attachSession(_session!);
    _customTagIds = _session?.readCustomTagIds() ?? {};
    _hydratedDates.clear();
    _refreshPendingOfflineIds();
    if (changed) {
      _diaryEntries.clear();
      _albumItems.clear();
      _milestoneCatalog = const [];
      _mediaURLsRefreshedAt = null;
      growthCenterSyncedAt = null;
      _serverInfo = null;
      _serverProbes = const [];
      certificateError = null;
      loggedIn = false;
      mustChangePassword = false;
      _apply(_emptyOrDemoSnapshot());
    }
  }

  bool _deferredStartupStarted = false;

  /// Starts work the first frame does not need: restoring upload tokens from
  /// the secure store, resuming interrupted transfers, and listening for queue
  /// changes. Call it after `runApp` so that work cannot delay the first paint.
  void startDeferredStartup() {
    if (_deferredStartupStarted) return;
    _deferredStartupStarted = true;
    unawaited(_initUploadQueue());
  }

  Future<void> _initUploadQueue() async {
    _uploadQueue?.dispose();
    _uploadQueue = null;
    final api = _api;
    final prefs = _prefs;
    if (api == null || prefs == null) return;
    final serverId = _activeServer?.serverId ?? '';
    final queue = UploadQueue(
      api: api,
      store: UploadTaskStore(prefs, serverId: serverId),
      serverId: serverId,
      requestNotificationPermission:
          _enableRemote ? ReminderService.instance.requestPermission : null,
      showNotice: ({required id, required title, required body}) {
        return ReminderService.instance.showNow(
          id: id,
          title: title,
          body: body,
        );
      },
      onAlbumCreated: _enrichAlbumLocation,
    );
    _uploadQueue = queue;
    await queue.init();
    queue.addListener(notifyListeners);
  }

  /// Fills in city/district after the album row exists. Failure is silent: the
  /// item remains valid with GPS coordinates and `location_source=exif_gps`.
  Future<void> _enrichAlbumLocation(AlbumItem item, UploadTask task) async {
    // The upload just created the album row, so show it immediately instead of
    // making the open album wait for the next manual refresh or sync.
    mergeAlbumItems([item]);
    final api = _api;
    final album = task.album;
    if (api == null || album == null) return;
    if (item.locationLabel.isNotEmpty) return;
    if (album.latitude == null || album.longitude == null) return;
    try {
      final places = await api.reverseGeocode([
        GeoPoint(latitude: album.latitude!, longitude: album.longitude!),
      ]);
      final place = places.isEmpty ? null : places.first;
      if (place == null) return;
      final updated = await api.updateAlbumItemLocation(
        album.babyId.isEmpty ? baby.id : album.babyId,
        item.id,
        city: place.city,
        district: place.district,
        version: item.version,
        locationSource: 'exif_gps',
      );
      mergeAlbumItems([updated]);
    } catch (_) {
      // Location is enrichment only; never surface this as an upload failure.
    }
  }

  void _validateServerTransport(
    ServerProfile profile, {
    required bool allowPlainHttp,
  }) {
    for (final candidate in profile.candidates) {
      final uri = Uri.tryParse(candidate.url);
      if (uri == null || uri.scheme != 'http') continue;
      if (!ServerUrlPolicy.isPrivateHost(uri.host)) {
        throw ServerInsecureUrlException(candidate.url);
      }
      if (!allowPlainHttp) {
        throw ServerPlainHttpConsentRequiredException(candidate.url);
      }
    }
  }

  String _serverErrorText(Object error) {
    if (error is ServerCertificateUntrustedException) {
      return error.isFingerprintChanged
          ? '服务器证书已变更，已阻断连接。请先对照管理后台核对新指纹。'
          : 'HTTPS 证书不受信任，已阻断连接。';
    }
    if (error is ServerIdMismatchException) {
      return '连接到了另一台服务器（server_id 不一致），已阻断。';
    }
    if (error is ServerUnreachableException) {
      return '无法连接服务器，请检查地址、网络或服务是否已启动。';
    }
    if (error is ServerAppVersionException) {
      return '服务器要求客户端 ${error.requiredVersion}，当前版本 ${error.currentVersion}。';
    }
    if (error is ServerInsecureUrlException) {
      return '公网地址必须使用 HTTPS。';
    }
    if (error is ServerPlainHttpConsentRequiredException) {
      return '内网 HTTP 连接需要确认后才能继续。';
    }
    return '连接失败，请稍后重试。';
  }

  Future<void> _clearAllLocalData() async {
    await _session?.clearSession();
    await _writeActiveTokens(null);
    await ReminderService.instance.cancelAll();
    await _avatarCache.clearAll();
    await _mediaCache.clearAll();
    _diaryEntries.clear();
    _albumItems.clear();
    _milestoneCatalog = const [];
    _mediaURLsRefreshedAt = null;
    _customTagIds = {};
    _hydratedDates.clear();
    _pendingOfflineRecordIds.clear();
    _syncNotices.clear();
    selectedDate = dateOnly(DateTime.now());
    loggedIn = false;
    mustChangePassword = false;
    if (_enableRemote) {
      _apply(_emptyOrDemoSnapshot());
      await _prefs?.remove(_storageKeyForActive);
    } else {
      _apply(buildDemoSnapshot());
      settings = AppSettings();
      loggedIn = false;
      await _persist();
    }
  }

  void _apply(AppSnapshot snapshot) {
    loggedIn = snapshot.loggedIn;
    currentMemberId = snapshot.currentMemberId;
    settings = snapshot.settings;
    family = snapshot.family;
    baby = snapshot.baby;
    members = snapshot.members.isEmpty && !_enableRemote
        ? [
            FamilyMember(
              id: 'm1',
              name: '妈妈',
              role: '管理员',
              status: 'online',
              lastActive: '在线',
              isSelf: true,
            )
          ]
        : snapshot.members;
    records = snapshot.records;
    growthMeasurements = snapshot.growthMeasurements;
    vaccines = snapshot.vaccines;
    lastWakeAt = snapshot.lastWakeAt;
    selectedDate = dateOnly(DateTime.now());
    if (members.isNotEmpty &&
        !members.any((member) => member.id == currentMemberId)) {
      currentMemberId = members.first.id;
    }
  }

  AppSnapshot get snapshot => AppSnapshot(
        loggedIn: loggedIn,
        currentMemberId: currentMemberId,
        settings: settings,
        family: family,
        baby: baby,
        members: members,
        records: records,
        growthMeasurements: growthMeasurements,
        vaccines: vaccines,
        lastWakeAt: lastWakeAt,
      );

  Future<void> _persist() async {
    await _prefs?.setString(_storageKeyForActive, encodeSnapshot(snapshot));
  }

  Future<void> save() async {
    await _persist();
    notifyListeners();
  }

  // ---------------------------------------------------------------- identity

  FamilyMember get currentMember {
    if (members.isEmpty) {
      return FamilyMember(
        id: currentMemberId,
        name: '我',
        role: '记录者',
        status: 'online',
        lastActive: '在线',
        isSelf: true,
      );
    }
    return members.firstWhere(
      (member) => member.id == currentMemberId,
      orElse: () => members.first,
    );
  }

  String get currentMemberName => currentMember.name;

  String get currentRole => currentMember.role;

  bool get isAdmin => currentMember.role == '管理员';

  bool get canRecord => currentMember.role != '只读';

  bool canModifyRecord(CareRecord record) =>
      canRecord &&
      (isAdmin ||
          family.allowMutualEdit ||
          record.recorder == currentMemberName);

  bool canModifyGrowth(GrowthMeasurement measurement) =>
      canRecord &&
      (isAdmin ||
          family.allowMutualEdit ||
          measurement.recorder == currentMemberName);

  int get babyAgeMonths => ageInCompletedMonths(baby.birthday);

  bool get solidsVisible => babyAgeMonths >= 6;

  int get daysWithFamily =>
      calendarDaysBetween(family.createdAt, DateTime.now()) + 1;

  // ---------------------------------------------------------------- auth

  Future<void> fetchRegistrationPolicy() async {
    final api = _api;
    if (api == null) return;
    try {
      registrationPolicy = await api.getRegistrationPolicy();
      notifyListeners();
    } catch (_) {}
  }

  Future<int> sendVerificationCode({
    required String channel,
    required String target,
  }) async {
    final api = _api;
    if (api == null) return 60;
    return api.sendVerificationCode(channel: channel, target: target);
  }

  Future<PublicInvitePreview?> previewInvite(String tokenOrLink) async {
    final api = _api;
    if (api == null) {
      final token = ApiRepository.extractInviteToken(tokenOrLink);
      if (token == null) {
        throw ApiException(
          statusCode: 404,
          code: 'INVALID_INVITE_QR',
          message: '没有识别到可用的家庭邀请',
        );
      }
      if (token.toUpperCase().contains('EXPIRED')) {
        throw ApiException(
          statusCode: 410,
          code: 'INVITE_EXPIRED',
          message: '邀请已使用或超过 72 小时有效期',
        );
      }
      return PublicInvitePreview(
        familyName: family.name,
        inviterLabel: '妈妈',
        memberUsername: '小姨',
        memberRole: 'editor',
        babyNickname: baby.name,
        babyAgeLabel: formatAge(baby.birthday),
        expiresAt: DateTime.now().add(const Duration(hours: 72)),
      );
    }
    return api.getPublicInvite(tokenOrLink);
  }

  Future<({String captchaId, String imageDataUrl})?>
      fetchPublicCaptcha() async {
    final api = _api;
    if (api == null) return null;
    return api.getPublicCaptcha();
  }

  Future<FamilyCodeCheckResult> checkFamilyCode(String familyCode) async {
    final api = _api;
    if (api != null) {
      return api.checkFamilyCode(familyCode);
    }
    return _checkFamilyCodeLocally(familyCode);
  }

  FamilyCodeCheckResult _checkFamilyCodeLocally(String raw) {
    final norm = raw.trim().toLowerCase();
    final validFmt = RegExp(r'^[a-z0-9_]{6,20}$').hasMatch(norm) &&
        RegExp(r'[a-z0-9]').hasMatch(norm);
    if (!validFmt) {
      return FamilyCodeCheckResult(
        available: false,
        normalizedCode: norm,
        reason: 'INVALID_FORMAT',
        message: '需为 6–20 位字母、数字或下划线，且至少包含 1 个字母或数字',
      );
    }
    const reserved = {
      'admin',
      'administrator',
      'system',
      'root',
      'superuser',
      'platform',
      'official',
      'support',
      'service',
      'public',
      'private',
      'invite',
      'static',
      'healthz',
      'readyz',
      'well_known',
      'api_v1',
      'dearbaby',
      'dear_baby',
      'qinqin',
      'qinqinbaby',
      'qinqin_baby',
      'family',
      'login',
      'register',
      'help',
      'test',
    };
    if (reserved.contains(norm) ||
        norm.startsWith('admin_') ||
        norm.startsWith('system_') ||
        norm.startsWith('official_') ||
        norm.startsWith('dearbaby_')) {
      return FamilyCodeCheckResult(
        available: false,
        normalizedCode: norm,
        reason: 'RESERVED',
        message: '这个 ID 是系统保留词，请换一个',
        suggestions: _localFamilyCodeSuggestions(norm),
      );
    }
    if (norm == family.id.trim().toLowerCase() && norm.isNotEmpty) {
      return FamilyCodeCheckResult(
        available: false,
        normalizedCode: norm,
        reason: 'CONFLICT',
        message: '这个家庭 ID 已被占用',
        suggestions: _localFamilyCodeSuggestions(norm),
      );
    }
    return FamilyCodeCheckResult(
      available: true,
      normalizedCode: norm,
      message: '这个 ID 可用，家人可用它登录',
    );
  }

  List<String> _localFamilyCodeSuggestions(String raw) {
    final cleaned = raw.replaceAll(RegExp(r'[^a-z0-9_]'), '');
    final base = cleaned.length >= 3 ? cleaned : 'baby_home';
    String trimBase(int maxLen) =>
        base.length <= maxLen ? base : base.substring(0, maxLen);
    return [
      '${trimBase(15)}2026',
      '${trimBase(15)}_home',
      'qq${trimBase(18)}',
    ];
  }

  Future<void> registerFamily({
    required String email,
    required String password,
    required String familyCode,
    required String familyName,
    required String adminUsername,
    required String babyNickname,
    required DateTime babyBirthday,
    String babyGender = 'unknown',
    String? emailCode,
    String? phone,
    String? smsCode,
    String? registrationInviteCode,
  }) async {
    final api = _api;
    if (api == null) {
      throw StateError('Not in online mode');
    }
    final sess = await api.registerFamily(
      email: email,
      password: password,
      familyCode: familyCode,
      familyName: familyName,
      adminUsername: adminUsername,
      babyNickname: babyNickname,
      babyBirthday: babyBirthday,
      babyGender: babyGender,
      emailCode: emailCode,
      phone: phone,
      smsCode: smsCode,
      registrationInviteCode: registrationInviteCode,
    );
    await _applyAuthSession(sess);
  }

  Future<void> loginWithFamily({
    String familyCode = '',
    required String username,
    required String password,
    String? captchaId,
    String? captchaCode,
  }) async {
    final api = _api;
    if (api == null) {
      await loginAs(memberName: username, role: '管理员');
      return;
    }
    final sess = await api.loginFamily(
      familyCode: familyCode,
      username: username,
      password: password,
      captchaId: captchaId,
      captchaCode: captchaCode,
    );
    await _applyAuthSession(sess);
  }

  Future<void> loginWithInvite(
    String tokenOrLink, {
    String demoMemberName = '奶奶',
    String demoMemberRole = '记录者',
  }) async {
    final api = _api;
    if (api == null) {
      await loginAs(memberName: demoMemberName, role: demoMemberRole);
      final idx = members.indexWhere((m) => m.name == demoMemberName);
      if (idx >= 0) {
        replaceMember(
          members[idx].copyWith(status: 'online', lastActive: '刚刚加入'),
        );
        await save();
      }
      return;
    }
    final sess = await api.loginInvite(tokenOrLink);
    await _applyAuthSession(sess);
  }

  Future<void> _applyAuthSession(AuthSessionResult sess) async {
    // Signing in can complete before the startup probe (or a session-expiry
    // return to the login screen) has refreshed server capabilities. Without
    // this, TUS-gated UI such as album import silently falls back to the
    // legacy V1.2 presigned path even though the server advertises uploads.
    unawaited(refreshActiveServer(silent: true).catchError((_) => null));
    await _session?.clearSession();
    // Avatar files live in the same media directory and can be swept
    // asynchronously; media metadata must be gone before new family data lands.
    unawaited(_avatarCache.clearAll());
    await _mediaCache.clearAll();
    _diaryEntries.clear();
    _albumItems.clear();
    _milestoneCatalog = const [];
    _mediaURLsRefreshedAt = null;
    growthCenterSyncedAt = null;
    await _writeActiveTokens(sess.tokens);
    final selectedBaby = sess.babies.isNotEmpty
        ? sess.babies.first
        : BabyProfile(
            name: '宝宝',
            fullName: '宝宝',
            birthday: DateTime.now(),
            sex: '未知',
          );
    await _session?.writeAuthMeta(
      AuthMeta(
        familyId: sess.family.uuid,
        familyCode: sess.family.id,
        memberId: sess.member.id,
        babyId: selectedBaby.id,
        mustChangePassword: sess.mustChangePassword,
      ),
    );
    currentMemberId = sess.member.id;
    family = sess.family;
    baby = selectedBaby;
    members = [sess.member];
    records = [];
    growthMeasurements = [];
    vaccines = [];
    lastWakeAt = null;
    _customTagIds = {};
    _hydratedDates.clear();
    mustChangePassword = sess.mustChangePassword;
    loggedIn = true;
    selectedDate = dateOnly(DateTime.now());
    await save();
    await refreshFromServer();
  }

  Future<void> loginAs({
    required String memberName,
    String role = '管理员',
  }) async {
    final existing = members.where((member) => member.name == memberName);
    if (existing.isNotEmpty) {
      currentMemberId = existing.first.id;
    } else {
      members = [
        ...members,
        FamilyMember(
          id: _uuid.v4(),
          name: memberName,
          role: role,
          status: 'online',
          lastActive: '在线',
          isSelf: true,
        ),
      ];
      currentMemberId = members.last.id;
    }
    currentMemberId =
        members.firstWhere((member) => member.name == memberName).id;
    for (final member in members) {
      final isCurrent = member.id == currentMemberId;
      final update = member.copyWith(
        isSelf: isCurrent,
        status: isCurrent ? 'online' : member.status,
        lastActive: isCurrent ? '在线' : member.lastActive,
      );
      replaceMember(update, notify: false);
    }
    loggedIn = true;
    family = family.copyWith(role: '$memberName · $role');
    await save();
  }

  Future<void> changePassword({
    required String currentPassword,
    required String newPassword,
  }) async {
    final api = _api;
    if (api == null) {
      mustChangePassword = false;
      notifyListeners();
      return;
    }
    try {
      await flushOfflineQueue();
    } catch (_) {
      // Best effort flush before session tokens are revoked by password change.
    }
    await api.changePassword(
      currentPassword: currentPassword,
      newPassword: newPassword,
    );
    // Server bumps token_version and revokes all sessions on password change.
    await _clearAllLocalData();
    notifyListeners();
  }

  Future<void> logout() async {
    final api = _api;
    if (api != null) {
      final tokens = await _readActiveTokens();
      try {
        await api.logout(tokens?.refreshToken);
      } catch (_) {
        // Proceed with local cleanup even if token was already revoked.
      }
    }
    await _clearAllLocalData();
    notifyListeners();
  }

  // ---------------------------------------------------------------- sync

  String? get resolvedBabyAvatarPath {
    final resolved = resolveMediaUrl(baby.avatarPath ?? '');
    return _avatarCache.resolveCachedPath(baby.id, resolved) ?? resolved;
  }

  Future<void> _syncBabyAvatar() async {
    if (!isOnlineMode || baby.id.isEmpty) return;
    final resolved = resolveMediaUrl(baby.avatarPath ?? '');
    final previous = _avatarCache.resolveCachedPath(baby.id, resolved);
    final next = await _avatarCache.syncAvatar(baby.id, resolved);
    if (next != previous) {
      notifyListeners();
    }
  }

  // ------------------------------------------------------------------ media & growth cache

  /// Resolves a relative `/api/v1/media/...` URL against the active LAN/WAN
  /// endpoint. Absolute URLs are returned unchanged.
  String resolveMediaUrl(String url) {
    if (url.isEmpty) return url;
    final uri = Uri.tryParse(url);
    if (uri != null && uri.hasScheme) return url;
    // Local files (cached avatar/media paths) are not server-relative.
    if (!url.startsWith('/api/')) return url;
    final base = activeServerBaseUrl;
    if (base.isEmpty) return url;
    return '$base$url';
  }

  String? resolveCachedMediaPath(String url) =>
      _mediaCache.resolveCachedPath(baby.id, resolveMediaUrl(url));

  Future<String?> cacheVideo(AlbumItem item) async {
    final babyId = item.babyId.isNotEmpty ? item.babyId : baby.id;
    final path = await _mediaCache.cacheMedia(
      babyId,
      resolveMediaUrl(item.url),
      contentType: item.contentType,
    );
    if (path != null) notifyListeners();
    return path;
  }

  Future<void> removeCachedVideo(AlbumItem item) async {
    final babyId = item.babyId.isNotEmpty ? item.babyId : baby.id;
    await _mediaCache.removeMedia(babyId, resolveMediaUrl(item.url));
    notifyListeners();
  }

  /// Clears downloaded media files plus the growth metadata caches and sync
  /// cursors, so the next refresh rebuilds them from the server.
  Future<void> clearLocalCache() async {
    await _mediaCache.clearAll();
    _diaryEntries.clear();
    _albumItems.clear();
    _milestoneCatalog = const [];
    _mediaURLsRefreshedAt = null;
    growthCenterSyncedAt = null;
    await _session?.writeDiaryCache(const []);
    await _session?.writeMilestoneCatalogCache(const []);
    await _session?.writeAlbumCache(const []);
    await _session?.writeAlbumSyncCursor(null);
    await _session?.writeGrowthSyncCursor(null);
    notifyListeners();
    // Metadata is cheap to rebuild; refresh so returning to the growth tab is
    // not blank after a manual cache clear.
    unawaited(refreshFromServer());
  }

  /// On-disk bytes of one cache partition ('thumb' / 'original') for the
  /// current baby, backing the 设置页分区统计.
  Future<int> mediaCachePartitionBytes(String partition) =>
      _mediaCache.partitionBytes(baby.id, partition);

  /// Clears one cache partition for the current baby; files are re-fetched
  /// from the server on next display.
  Future<void> clearMediaPartition(String partition) =>
      _mediaCache.clearPartition(baby.id, partition);

  /// Synchronous disk-cache lookup for managed images (null on miss).
  String? cachedImagePath(String babyId, String? url, String partition) =>
      _mediaCache.resolveCachedImage(babyId, url, partition);

  /// Downloads [url] into the managed disk cache under [partition] and
  /// returns the local path (also used before saving to the system album).
  Future<String?> ensureImageCached(
    String babyId,
    String url, {
    required String partition,
    void Function(int received, int total)? onProgress,
    CancelToken? cancelToken,
  }) =>
      _mediaCache.cacheImage(
        babyId,
        url,
        partition: partition,
        onProgress: onProgress,
        cancelToken: cancelToken,
      );

  /// Partition names re-exported for UI code.
  static const String cachePartitionThumb = MediaCacheManager.partitionThumb;
  static const String cachePartitionOriginal =
      MediaCacheManager.partitionOriginal;

  void _hydrateGrowthCaches() {
    final session = _session;
    if (session == null) return;
    _diaryEntries
      ..clear()
      ..addAll(session.readDiaryCache().map(DiaryEntry.fromJson));
    _albumItems
      ..clear()
      ..addAll(session.readAlbumCache().map(AlbumItem.fromJson));
    _milestoneCatalog = session
        .readMilestoneCatalogCache()
        .map(MilestoneItem.fromJson)
        .toList();
    _sortDiaryEntries();
    _sortAlbumItems();
  }

  Future<void> _persistDiaryCache() async {
    await _session?.writeDiaryCache(
      _diaryEntries.map((e) => e.toJson()).toList(),
    );
  }

  Future<void> _persistMilestoneCatalogCache() async {
    await _session?.writeMilestoneCatalogCache(
      _milestoneCatalog.map((m) => m.toJson()).toList(),
    );
  }

  Future<void> _persistAlbumCache() async {
    await _session?.writeAlbumCache(
      _albumItems.map((e) => e.toJson()).toList(),
    );
  }

  static int _compareDiary(DiaryEntry a, DiaryEntry b) {
    final byDate = b.entryDate.compareTo(a.entryDate);
    if (byDate != 0) return byDate;
    final at = a.updatedAt ?? DateTime.fromMillisecondsSinceEpoch(0);
    final bt = b.updatedAt ?? DateTime.fromMillisecondsSinceEpoch(0);
    return bt.compareTo(at);
  }

  static int _compareAlbum(AlbumItem a, AlbumItem b) =>
      b.takenAt.compareTo(a.takenAt);

  void _sortDiaryEntries() => _diaryEntries.sort(_compareDiary);

  void _sortAlbumItems() => _albumItems.sort(_compareAlbum);

  /// Upserts diary entries into the local cache; tombstoned entries are removed.
  void mergeDiaryEntries(Iterable<DiaryEntry> entries) {
    final byId = <String, DiaryEntry>{for (final e in _diaryEntries) e.id: e};
    var catalogDirty = false;
    final catalog = List<MilestoneItem>.from(_milestoneCatalog);
    for (final e in entries) {
      if (e.isDeleted) {
        byId.remove(e.id);
        for (var i = 0; i < catalog.length; i++) {
          if (catalog[i].achievedEntryId == e.id) {
            catalog[i] = catalog[i].copyWith(
              achieved: false,
              clearAchievedEntryId: true,
              clearAchievedDate: true,
            );
            catalogDirty = true;
          }
        }
      } else {
        byId[e.id] = e;
        if (e.isMilestone && e.catalogCode != null) {
          for (var i = 0; i < catalog.length; i++) {
            if (catalog[i].code == e.catalogCode) {
              catalog[i] = catalog[i].copyWith(
                achieved: true,
                achievedEntryId: e.id,
                achievedDate: e.entryDate,
              );
              catalogDirty = true;
            }
          }
        }
      }
    }
    _diaryEntries
      ..clear()
      ..addAll(byId.values);
    _sortDiaryEntries();
    if (catalogDirty) {
      _milestoneCatalog = catalog;
      unawaited(_persistMilestoneCatalogCache());
    }
    unawaited(_persistDiaryCache());
    notifyListeners();
  }

  /// Removes a deleted diary entry from the local cache immediately.
  void removeDiaryEntryFromCache(String entryId) {
    _diaryEntries.removeWhere((e) => e.id == entryId);
    var catalogDirty = false;
    final catalog = List<MilestoneItem>.from(_milestoneCatalog);
    for (var i = 0; i < catalog.length; i++) {
      if (catalog[i].achievedEntryId == entryId) {
        catalog[i] = catalog[i].copyWith(
          achieved: false,
          clearAchievedEntryId: true,
          clearAchievedDate: true,
        );
        catalogDirty = true;
      }
    }
    if (catalogDirty) {
      _milestoneCatalog = catalog;
      unawaited(_persistMilestoneCatalogCache());
    }
    unawaited(_persistDiaryCache());
    notifyListeners();
  }

  /// Removes deleted album items from the local cache immediately.
  void removeAlbumItemsFromCache(Iterable<String> itemIds) {
    final ids = itemIds.toSet();
    if (ids.isEmpty) return;
    _albumItems.removeWhere((a) => ids.contains(a.id));
    unawaited(_persistAlbumCache());
    notifyListeners();
  }

  /// Upserts album items into the local cache; tombstoned items are removed.
  void mergeAlbumItems(Iterable<AlbumItem> items) {
    final byId = <String, AlbumItem>{for (final a in _albumItems) a.id: a};
    for (final a in items) {
      if (a.isDeleted) {
        byId.remove(a.id);
      } else {
        byId[a.id] = a;
      }
    }
    _albumItems
      ..clear()
      ..addAll(byId.values);
    _sortAlbumItems();
    unawaited(_persistAlbumCache());
    notifyListeners();
  }

  /// Loads and caches the milestone catalog with a single lightweight request.
  Future<void> refreshMilestoneCatalog(ApiRepository api, String babyId) async {
    _milestoneCatalog = await api.listMilestoneCatalog(babyId);
    await _persistMilestoneCatalogCache();
    notifyListeners();
  }

  Future<void> refreshMilestoneCatalogNow() async {
    final api = _api;
    if (api == null || !loggedIn || baby.id.isEmpty) return;
    try {
      await refreshMilestoneCatalog(api, baby.id);
    } catch (_) {}
  }

  /// Ensures the milestone catalog is populated once when opening an editor.
  Future<void> ensureMilestoneCatalogLoaded() async {
    if (_milestoneCatalog.isNotEmpty) return;
    await refreshMilestoneCatalogNow();
  }

  /// Syncs growth measurements, milestone diary, album and media URLs in
  /// parallel when the user explicitly triggers a refresh in Growth Center.
  Future<void> refreshGrowthCenter() async {
    final api = _api;
    if (api == null || !loggedIn || baby.id.isEmpty || _syncing) return;
    _syncing = true;
    notifyListeners();
    try {
      await flushOfflineQueue();
      await Future.wait([
        _syncGrowthLoop(api, baby.id),
        _syncAlbumLoop(api, baby.id),
        refreshMilestoneCatalog(api, baby.id),
      ]);
      // Bypass the 1-minute throttle on explicit manual refresh.
      _mediaURLsRefreshedAt = null;
      try {
        await _refreshMediaURLs(api, baby.id);
      } catch (_) {}
      growthCenterSyncedAt = DateTime.now();
      await save();
    } finally {
      _syncing = false;
      notifyListeners();
    }
  }

  Future<void> _syncAlbumLoop(ApiRepository api, String babyId) async {
    var cursor = _session?.readAlbumSyncCursor();
    var pages = 0;
    while (pages < 50) {
      pages++;
      final res = await api.syncAlbum(
        babyId,
        since: cursor?.since,
        sinceId: cursor?.sinceId,
        limit: cursor == null ? 200 : 100,
      );
      mergeAlbumItems(res.upsertedItems);
      if (res.deletedItemIds.isNotEmpty) {
        final deleted = res.deletedItemIds.toSet();
        _albumItems.removeWhere((a) => deleted.contains(a.id));
        _sortAlbumItems();
      }
      if (res.nextSince.isNotEmpty) {
        cursor = SyncCursor(since: res.nextSince, sinceId: res.nextSinceId);
        await _session?.writeAlbumSyncCursor(cursor);
      }
      if (!res.hasMore) break;
    }
    await _persistAlbumCache();
    notifyListeners();
  }

  /// Re-signs every cached diary/album media URL immediately, bypassing the
  /// one-minute throttle. Used when a signed original URL has expired
  /// (V1.4 §6.2). Returns false when offline or not logged in.
  Future<bool> forceRefreshMediaURLs() async {
    final api = _api;
    if (api == null || !loggedIn || baby.id.isEmpty) return false;
    _mediaURLsRefreshedAt = null;
    try {
      await _refreshMediaURLs(api, baby.id);
    } catch (_) {
      return false;
    }
    return _mediaURLsRefreshedAt != null;
  }

  AlbumItem? albumItemById(String id) {
    for (final item in _albumItems) {
      if (item.id == id) return item;
    }
    return null;
  }

  DiaryPhoto? diaryPhotoByObjectId(String storageObjectId) {
    if (storageObjectId.isEmpty) return null;
    for (final entry in _diaryEntries) {
      for (final photo in entry.photos) {
        if (photo.storageObjectId == storageObjectId) return photo;
      }
    }
    return null;
  }

  /// Re-signs cached media URLs in batches of up to 100. Throttled to once a
  /// minute so ordinary refreshes do not re-sign unchanged URLs.
  Future<void> _refreshMediaURLs(ApiRepository api, String babyId) async {
    final now = DateTime.now();
    final last = _mediaURLsRefreshedAt;
    if (last != null && now.difference(last) < const Duration(seconds: 60)) {
      return;
    }
    final ids = <String>{};
    for (final entry in _diaryEntries) {
      for (final photo in entry.photos) {
        if (photo.storageObjectId.isNotEmpty) ids.add(photo.storageObjectId);
      }
    }
    for (final item in _albumItems) {
      if (item.storageObjectId.isNotEmpty) ids.add(item.storageObjectId);
    }
    if (ids.isEmpty) return;
    final idList = ids.toList();
    final urls = <String, BatchMediaUrl>{};
    var refreshed = false;
    for (var i = 0; i < idList.length; i += 100) {
      final chunk = idList.sublist(i, min(i + 100, idList.length));
      try {
        urls.addAll(await api.resolveMediaURLs(babyId, chunk));
        refreshed = true;
      } catch (_) {}
    }
    // Only throttle after a call actually succeeded; otherwise a transient
    // failure would keep stale signed URLs for another full minute.
    if (!refreshed) return;
    _mediaURLsRefreshedAt = now;
    if (urls.isEmpty) return;

    var changed = false;
    for (var i = 0; i < _diaryEntries.length; i++) {
      final entry = _diaryEntries[i];
      var entryChanged = false;
      final photos = entry.photos.map((p) {
        final next = urls[p.storageObjectId];
        if (next == null) return p;
        if (next.url == p.url &&
            next.thumbUrl == p.thumbUrl &&
            next.thumbStatus == p.thumbStatus) {
          return p;
        }
        entryChanged = true;
        return p.copyWith(
          url: next.url,
          thumbUrl: next.thumbUrl,
          thumbStatus: next.thumbStatus,
          clearThumbUrl: next.thumbUrl == null,
        );
      }).toList();
      if (entryChanged) {
        _diaryEntries[i] = entry.copyWith(photos: photos);
        changed = true;
      }
    }
    for (var i = 0; i < _albumItems.length; i++) {
      final item = _albumItems[i];
      final next = urls[item.storageObjectId];
      if (next == null) continue;
      if (next.url == item.url &&
          next.thumbUrl == item.thumbUrl &&
          next.thumbStatus == item.thumbStatus) {
        continue;
      }
      _albumItems[i] = item.copyWith(
        url: next.url,
        thumbUrl: next.thumbUrl,
        thumbStatus: next.thumbStatus,
        clearThumbUrl: next.thumbUrl == null,
      );
      changed = true;
    }
    if (changed) {
      await _persistDiaryCache();
      await _persistAlbumCache();
      notifyListeners();
    }
  }

  Future<void> refreshFromServer() async {
    final api = _api;
    if (api == null || !loggedIn || _syncing) return;
    _syncing = true;
    notifyListeners();
    try {
      await flushOfflineQueue();

      final famDetail = await api.getFamilyDetail();
      currentMemberId = famDetail.currentMember.id;
      family = famDetail.family;
      if (famDetail.babies.isNotEmpty) {
        final match = famDetail.babies.where((b) => b.id == baby.id).toList();
        baby = match.isNotEmpty ? match.first : famDetail.babies.first;
      }

      try {
        members = await api.listMembers(currentMemberId);
      } catch (_) {
        members = [famDetail.currentMember];
      }

      if (baby.id.isNotEmpty) {
        await Future.wait([
          () async {
            try {
              vaccines = await api.listVaccines(baby.id);
            } catch (_) {}
          }(),
          _syncRecordsLoop(api, baby.id).then((_) => _refreshSelectedDate()),
          () async {
            try {
              await _syncGrowthLoop(api, baby.id);
            } catch (_) {}
          }(),
          () async {
            try {
              await _syncAlbumLoop(api, baby.id);
            } catch (_) {}
          }(),
          if (_milestoneCatalog.isEmpty)
            () async {
              try {
                await refreshMilestoneCatalog(api, baby.id);
              } catch (_) {}
            }(),
        ]);
        try {
          await _refreshMediaURLs(api, baby.id);
        } catch (_) {}
        unawaited(_syncBabyAvatar());
      }

      await save();
    } finally {
      _syncing = false;
      notifyListeners();
    }
  }

  Future<void> syncNow() async {
    await refreshFromServer();
  }

  Future<void> onAppResumed() async {
    unawaited(_uploadQueue?.resumeWaiting() ?? Future<void>.value());
    if (!isOnlineMode) return;
    // Re-probe LAN/WAN after the OS might have moved the device between
    // networks while the app was in the background, and let that finish
    // before syncing so the sync does not race onto the stale endpoint.
    if (_activeServer != null) {
      await refreshActiveServer(silent: true);
    }
    if (!loggedIn || _syncing) return;
    final now = DateTime.now();
    if (_lastResumeSyncAt != null &&
        now.difference(_lastResumeSyncAt!) < const Duration(seconds: 3)) {
      return;
    }
    _lastResumeSyncAt = now;
    try {
      await refreshFromServer();
    } catch (_) {}
  }

  Future<void> _syncRecordsLoop(ApiRepository api, String babyId) async {
    var cursor = _session?.readSyncCursor();
    var pages = 0;
    while (pages < 10) {
      pages++;
      final res = await api.syncCareRecords(
        babyId,
        since: cursor?.since,
        sinceId: cursor?.sinceId,
      );
      _mergeSyncResult(res);
      if (res.nextSince.isNotEmpty) {
        cursor = SyncCursor(since: res.nextSince, sinceId: res.nextSinceId);
        await _session?.writeSyncCursor(cursor);
      }
      if (!res.hasMore) break;
    }
  }

  void _mergeSyncResult(SyncResult res) {
    final byId = <String, CareRecord>{
      for (final r in records) r.id: r,
    };
    for (final delId in res.deletedRecordIds) {
      byId.remove(delId);
    }
    for (final r in res.upsertedRecords) {
      if (r.isDeleted) {
        byId.remove(r.id);
      } else {
        byId[r.id] = r;
      }
    }
    if (res.activeSleep != null && !res.activeSleep!.isDeleted) {
      byId[res.activeSleep!.id] = res.activeSleep!;
    }
    records = byId.values.toList();
    lastWakeAt = lastCompletedSleepOverall()?.endAt ?? lastWakeAt;

    _customTagIds = res.customTagIds;
    unawaited(_session?.writeCustomTagIds(_customTagIds));
    settings = settings.copyWith(customTags: res.customTags);
  }

  Future<void> _syncGrowthLoop(ApiRepository api, String babyId) async {
    var cursor = _session?.readGrowthSyncCursor();
    var pages = 0;
    while (pages < 50) {
      pages++;
      final res = await api.syncGrowthDiary(
        babyId,
        since: cursor?.since,
        sinceId: cursor?.sinceId,
        limit: cursor == null ? 500 : 200,
        includeDiary: true,
      );
      _mergeGrowthSyncResult(res);
      if (res.nextSince.isNotEmpty) {
        cursor = SyncCursor(since: res.nextSince, sinceId: res.nextSinceId);
        await _session?.writeGrowthSyncCursor(cursor);
      }
      if (!res.hasMore) break;
    }
    growthCenterSyncedAt = DateTime.now();
  }

  void _mergeGrowthSyncResult(GrowthSyncResult res) {
    final byId = <String, GrowthMeasurement>{
      for (final g in growthMeasurements) g.id: g,
    };
    for (final delId in res.deletedMeasurementIds) {
      byId.remove(delId);
    }
    for (final g in res.upsertedMeasurements) {
      if (g.isDeleted) {
        byId.remove(g.id);
      } else {
        byId[g.id] = g;
      }
    }
    growthMeasurements = byId.values.toList();

    final diaryById = <String, DiaryEntry>{
      for (final e in _diaryEntries) e.id: e,
    };
    for (final delId in res.deletedDiaryEntryIds) {
      diaryById.remove(delId);
    }
    for (final e in res.upsertedDiaryEntries) {
      if (e.isDeleted) {
        diaryById.remove(e.id);
      } else {
        diaryById[e.id] = e;
      }
    }
    _diaryEntries
      ..clear()
      ..addAll(diaryById.values);
    _sortDiaryEntries();
    unawaited(_persistDiaryCache());
  }

  Future<void> flushOfflineQueue() async {
    final api = _api;
    final session = _session;
    if (api == null || session == null) return;
    final queue = session.readOfflineQueue();
    if (queue.isEmpty) return;

    final remaining = <OfflineMutation>[];
    final conflicts = List<OfflineSyncConflict>.from(
      session.readOfflineConflicts(),
    );
    var stateChanged = false;
    var conflictsChanged = false;
    var noticeAdded = false;
    for (var i = 0; i < queue.length; i++) {
      final item = queue[i];
      try {
        switch (item.type) {
          case OfflineOpType.createCare:
            final rec = CareRecord.fromJson(item.payload);
            final saved = await api.createCareRecord(
              item.babyId,
              rec,
              force: item.force,
            );
            _upsertLocalRecord(saved);
            await _deletePendingPhotoFiles(rec);
            break;
          case OfflineOpType.updateCare:
            final rec = CareRecord.fromJson(item.payload);
            final saved = await api.updateCareRecord(item.babyId, rec);
            _upsertLocalRecord(saved);
            break;
          case OfflineOpType.deleteCare:
            await api.deleteCareRecord(item.babyId, item.recordId);
            records = records.where((r) => r.id != item.recordId).toList();
            break;
          case OfflineOpType.startSleep:
            final rec = CareRecord.fromJson(item.payload);
            final saved = await api.startSleep(
              item.babyId,
              recordId: rec.id,
              startTime: rec.at,
              note: rec.note,
            );
            _upsertLocalRecord(saved);
            break;
          case OfflineOpType.stopSleep:
            final endAt =
                DateTime.tryParse(item.payload['endAt'] as String? ?? '') ??
                    DateTime.now();
            final keep = item.payload['keep'] as bool? ?? true;
            final res = await api.stopSleep(
              item.babyId,
              recordId: item.recordId,
              endTime: endAt,
              discard: !keep,
            );
            if (res.record != null) {
              _upsertLocalRecord(res.record!);
            } else if (res.discarded) {
              records = records.where((r) => r.id != item.recordId).toList();
            }
            break;
          case OfflineOpType.createGrowth:
            final m = GrowthMeasurement.fromJson(item.payload);
            final saved = await api.createGrowthMeasurement(item.babyId, m);
            _upsertLocalGrowth(saved);
            break;
          case OfflineOpType.updateGrowth:
            final m = GrowthMeasurement.fromJson(item.payload);
            final saved = await api.updateGrowthMeasurement(item.babyId, m);
            _upsertLocalGrowth(saved);
            break;
          case OfflineOpType.deleteGrowth:
            await api.deleteGrowthMeasurement(item.babyId, item.recordId);
            growthMeasurements =
                growthMeasurements.where((g) => g.id != item.recordId).toList();
            break;
        }
      } on ApiException catch (e) {
        if (e.isNetworkError || e.isUnauthorized) {
          remaining.addAll(queue.sublist(i));
          break;
        }
        // Preserve unforced 5-minute duplicate care records for explicit user confirmation.
        if (item.type == OfflineOpType.createCare &&
            !item.force &&
            e.isDuplicateWithin5Min) {
          final creator = e.previousRecord?['creator_name'] as String? ?? '家人';
          if (!conflicts.any((c) => c.mutation.recordId == item.recordId)) {
            conflicts.add(
              OfflineSyncConflict(
                mutation: item,
                creatorName: creator,
                minutesAgo: e.minutesAgo,
                message: e.message,
              ),
            );
            conflictsChanged = true;
          }
          continue;
        }
        if (_rollbackFailedMutation(item, e)) {
          stateChanged = true;
        }
        if (_recordSyncNotice(item, e)) {
          noticeAdded = true;
        }
      }
    }
    await session.writeOfflineQueue(remaining);
    if (conflictsChanged) {
      await session.writeOfflineConflicts(conflicts);
    }
    _refreshPendingOfflineIds();
    if (stateChanged) {
      await save();
    } else if (conflictsChanged || noticeAdded) {
      notifyListeners();
    }
  }

  bool _rollbackFailedMutation(OfflineMutation item, ApiException e) {
    switch (item.type) {
      case OfflineOpType.createCare:
      case OfflineOpType.startSleep:
        final before = records.length;
        records = records.where((r) => r.id != item.recordId).toList();
        if (records.length != before) {
          if (item.type == OfflineOpType.startSleep) {
            lastWakeAt = lastCompletedSleepOverall()?.endAt;
          }
          return true;
        }
        return false;
      case OfflineOpType.stopSleep:
        if (item.rollbackSnapshot != null) {
          _upsertLocalRecord(CareRecord.fromJson(item.rollbackSnapshot!));
          lastWakeAt = lastCompletedSleepOverall()?.endAt;
          return true;
        }
        final before = records.length;
        records = records.where((r) => r.id != item.recordId).toList();
        if (records.length != before) {
          lastWakeAt = lastCompletedSleepOverall()?.endAt;
          return true;
        }
        return false;
      case OfflineOpType.updateCare:
        if (item.rollbackSnapshot != null &&
            records.any((r) => r.id == item.recordId)) {
          _upsertLocalRecord(CareRecord.fromJson(item.rollbackSnapshot!));
          return true;
        }
        return false;
      case OfflineOpType.deleteCare:
        if (e.statusCode == 404) return false;
        if (item.rollbackSnapshot != null) {
          _upsertLocalRecord(CareRecord.fromJson(item.rollbackSnapshot!));
          return true;
        }
        return false;
      case OfflineOpType.createGrowth:
        final before = growthMeasurements.length;
        growthMeasurements =
            growthMeasurements.where((g) => g.id != item.recordId).toList();
        return growthMeasurements.length != before;
      case OfflineOpType.updateGrowth:
        if (item.rollbackSnapshot != null &&
            growthMeasurements.any((g) => g.id == item.recordId)) {
          _upsertLocalGrowth(
              GrowthMeasurement.fromJson(item.rollbackSnapshot!));
          return true;
        }
        return false;
      case OfflineOpType.deleteGrowth:
        if (e.statusCode == 404) return false;
        if (item.rollbackSnapshot != null) {
          _upsertLocalGrowth(
              GrowthMeasurement.fromJson(item.rollbackSnapshot!));
          return true;
        }
        return false;
    }
  }

  bool _recordSyncNotice(OfflineMutation item, ApiException e) {
    if ((item.type == OfflineOpType.deleteCare ||
            item.type == OfflineOpType.deleteGrowth) &&
        e.statusCode == 404) {
      return false;
    }
    final String msg;
    if (e.isPreconditionFailed) {
      msg = '离线修改未同步：数据已被家人更新，已为你恢复最新状态';
    } else if (e.isForbidden) {
      msg = '离线操作被拒绝：${e.message}';
    } else {
      msg = '离线操作同步失败（${e.message}），已恢复本地状态';
    }
    if (!_syncNotices.contains(msg)) {
      _syncNotices.add(msg);
    }
    return true;
  }

  Future<void> resolveDuplicateConflict(
    OfflineSyncConflict conflict, {
    required bool forceSave,
  }) async {
    final session = _session;
    final api = _api;
    final conflicts = List<OfflineSyncConflict>.from(
      session?.readOfflineConflicts() ?? const [],
    )..removeWhere((c) => c.mutation.opId == conflict.mutation.opId);

    if (!forceSave) {
      records =
          records.where((r) => r.id != conflict.mutation.recordId).toList();
      await session?.writeOfflineConflicts(conflicts);
      _refreshPendingOfflineIds();
      await save();
      return;
    }

    if (api == null) return;
    final rec = CareRecord.fromJson(conflict.mutation.payload);
    try {
      final saved = await api.createCareRecord(
        conflict.mutation.babyId,
        rec,
        force: true,
      );
      _upsertLocalRecord(saved);
      await session?.writeOfflineConflicts(conflicts);
      _refreshPendingOfflineIds();
      await save();
    } on ApiException catch (e) {
      if (e.isNetworkError) {
        await _enqueueMutation(
          OfflineMutation(
            opId: conflict.mutation.opId,
            type: OfflineOpType.createCare,
            babyId: conflict.mutation.babyId,
            recordId: conflict.mutation.recordId,
            payload: conflict.mutation.payload,
            createdAt: conflict.mutation.createdAt,
            force: true,
          ),
        );
        await session?.writeOfflineConflicts(conflicts);
        _refreshPendingOfflineIds();
        notifyListeners();
        return;
      }
      rethrow;
    }
  }

  Future<CareRecord> _withPersistedPhotoBytes(CareRecord record) async {
    final pending = record.photos.where(
      (p) => p.localBytes != null && p.url == null && p.localPath == null,
    );
    if (pending.isEmpty) return record;
    Directory? dir;
    try {
      final root = await getApplicationDocumentsDirectory();
      dir = Directory('${root.path}/pending_photos');
      await dir.create(recursive: true);
    } catch (_) {
      // No plugin (tests) or no writable directory: the base64 fallback in
      // MediaAttachment.toJson still keeps the preview after a restart.
      dir = null;
    }
    final photos = <MediaAttachment>[];
    for (final p in record.photos) {
      if (p.localBytes == null || p.url != null || p.localPath != null) {
        photos.add(p);
        continue;
      }
      String? path;
      if (dir != null) {
        try {
          final file = File('${dir.path}/${p.storageObjectId}.bin');
          await file.writeAsBytes(p.localBytes!, flush: true);
          path = file.path;
        } catch (_) {
          path = null;
        }
      }
      photos.add(MediaAttachment(
        storageObjectId: p.storageObjectId,
        url: p.url,
        contentType: p.contentType,
        sizeBytes: p.sizeBytes,
        localBytes: p.localBytes,
        localPath: path,
      ));
    }
    return record.copyWith(photos: photos);
  }

  Future<void> _deletePendingPhotoFiles(CareRecord record) async {
    for (final p in record.photos) {
      final path = p.localPath;
      if (path == null) continue;
      try {
        final file = File(path);
        if (await file.exists()) await file.delete();
      } catch (_) {}
    }
  }

  Future<void> _enqueueMutation(OfflineMutation mutation) async {
    final session = _session;
    if (session == null) return;
    final queue = session.readOfflineQueue();
    queue.add(mutation);
    await session.writeOfflineQueue(queue);
    _refreshPendingOfflineIds();
  }

  void _upsertLocalRecord(CareRecord record) {
    final idx = records.indexWhere((r) => r.id == record.id);
    if (idx >= 0) {
      records = [
        for (var i = 0; i < records.length; i++)
          if (i == idx) record else records[i],
      ];
    } else {
      records = [...records, record];
    }
    if (record.type == CareType.sleep) {
      lastWakeAt = lastCompletedSleepOverall()?.endAt ?? lastWakeAt;
    }
  }

  void _upsertLocalGrowth(GrowthMeasurement measurement) {
    final idx = growthMeasurements.indexWhere((g) => g.id == measurement.id);
    if (idx >= 0) {
      growthMeasurements = [
        for (var i = 0; i < growthMeasurements.length; i++)
          if (i == idx) measurement else growthMeasurements[i],
      ];
    } else {
      growthMeasurements = [...growthMeasurements, measurement];
    }
  }

  // ------------------------------------------------------------------- dates

  void selectDate(DateTime date) {
    final first = dateOnly(baby.birthday);
    final last = dateOnly(DateTime.now());
    var next = dateOnly(date);
    if (next.isBefore(first)) next = first;
    if (next.isAfter(last)) next = last;
    selectedDate = next;
    notifyListeners();

    if (isOnlineMode && baby.id.isNotEmpty) {
      final key = dateKey(next);
      if (!_hydratedDates.contains(key)) {
        _hydratedDates.add(key);
        unawaited(_hydrateDate(next));
      }
    }
  }

  Future<void> _refreshSelectedDate() async {
    final api = _api;
    if (api == null || baby.id.isEmpty) return;
    try {
      final items = await api.listCareRecordsForDate(baby.id, selectedDate);
      for (final item in items) {
        _upsertLocalRecord(item);
      }
      _hydratedDates.add(dateKey(selectedDate));
    } catch (_) {
      // Keep the local copy when the extra read fails; the next resume retries.
    }
  }

  Future<void> _hydrateDate(DateTime date) async {
    final api = _api;
    if (api == null || baby.id.isEmpty) return;
    final key = dateKey(date);
    try {
      final items = await api.listCareRecordsForDate(baby.id, date);
      for (final item in items) {
        _upsertLocalRecord(item);
      }
      await _session?.writeHydratedDates(baby.id, _hydratedDates);
      await save();
    } catch (_) {
      _hydratedDates.remove(key);
    }
  }

  Future<void> ensureDateRangeLoaded(DateTime start, DateTime end) async {
    if (!isOnlineMode || baby.id.isEmpty) return;
    final first = dateOnly(baby.birthday);
    final today = dateOnly(DateTime.now());
    var from = dateOnly(start);
    var to = dateOnly(end);
    if (from.isBefore(first)) from = first;
    if (to.isAfter(today)) to = today;
    if (from.isAfter(to)) return;

    final missing = <DateTime>[];
    for (var d = from;
        !d.isAfter(to);
        d = DateTime(d.year, d.month, d.day + 1)) {
      final key = dateKey(d);
      if (!_hydratedDates.contains(key)) {
        _hydratedDates.add(key);
        missing.add(d);
      }
    }
    if (missing.isEmpty) return;

    final api = _api;
    if (api == null) return;
    var updated = false;
    for (final day in missing) {
      final key = dateKey(day);
      try {
        final items = await api.listCareRecordsForDate(baby.id, day);
        for (final item in items) {
          _upsertLocalRecord(item);
        }
        updated = true;
      } catch (_) {
        _hydratedDates.remove(key);
      }
    }
    await _session?.writeHydratedDates(baby.id, _hydratedDates);
    if (updated) {
      await save();
    }
  }

  void goToToday() {
    // Route through selectDate so the birthday/today clamp and the
    // per-date hydration trigger apply exactly as for calendar picks
    // (V1.4 §4.1: switching back to 宝宝养成 reuses selectDate(today)).
    selectDate(dateOnly(DateTime.now()));
  }

  bool get selectedDateIsToday => isSameDate(selectedDate, DateTime.now());

  // ---------------------------------------------------------------- summaries

  List<CareRecord> get activeRecords =>
      records.where((record) => !record.isDeleted).toList();

  List<CareRecord> recordsOn(DateTime date) =>
      recordsOnDate(activeRecords, date);

  CareRecord? get activeSleepRecord => activeSleep(activeRecords);

  bool get isSleeping => activeSleepRecord != null;

  CareRecord? lastFeedOn(DateTime date) => latestFeedOn(activeRecords, date);

  /// Latest feeding before now, regardless of the selected calendar date.
  CareRecord? get lastFeedOverall {
    final now = DateTime.now();
    final feeds = activeRecords
        .where((record) =>
            record.type == CareType.feeding && !record.at.isAfter(now))
        .toList()
      ..sort((a, b) => b.at.compareTo(a.at));
    return feeds.isEmpty ? null : feeds.first;
  }

  CareRecord? lastCompletedSleepEndingOn(DateTime date) =>
      latestCompletedSleepEndingOn(activeRecords, date);

  CareRecord? lastCompletedSleepOverall() {
    final completed = activeRecords
        .where(
            (record) => record.type == CareType.sleep && record.endAt != null)
        .toList()
      ..sort((a, b) => b.endAt!.compareTo(a.endAt!));
    return completed.isEmpty ? null : completed.first;
  }

  DateTime? get effectiveLastWakeAt {
    final latest = lastCompletedSleepOverall()?.endAt;
    if (latest != null) return latest;
    return lastWakeAt;
  }

  String? get lastFormulaBrand {
    final formulas = activeRecords
        .where((record) =>
            record.type == CareType.feeding &&
            record.feedingMethod == FeedingMethod.formula &&
            record.formulaBrand != null &&
            record.formulaBrand!.trim().isNotEmpty)
        .toList()
      ..sort((a, b) => b.at.compareTo(a.at));
    return formulas.isEmpty ? null : formulas.first.formulaBrand!.trim();
  }

  int milkMlOn(DateTime date) => activeRecords
      .where((record) =>
          record.type == CareType.feeding &&
          isSameDate(record.at, date) &&
          (record.feedingMethod == FeedingMethod.formula ||
              record.feedingMethod == FeedingMethod.bottle) &&
          record.amountMl != null)
      .fold<double>(0, (sum, record) => sum + record.amountMl!)
      .round();

  int peeCountOn(DateTime date) => activeRecords
      .where((record) =>
          record.type == CareType.diaper &&
          isSameDate(record.at, date) &&
          (record.diaperKind == DiaperKind.pee ||
              record.diaperKind == DiaperKind.both))
      .length;

  int poopCountOn(DateTime date) => activeRecords
      .where((record) =>
          record.type == CareType.diaper &&
          isSameDate(record.at, date) &&
          (record.diaperKind == DiaperKind.poop ||
              record.diaperKind == DiaperKind.both))
      .length;

  int sleepMinutesOn(DateTime date) => totalSleepMinutesOn(activeRecords, date);

  List<CareRecord> feedingRecordsOn(DateTime date) => activeRecords
      .where((record) =>
          record.type == CareType.feeding &&
          isSameDate(record.at, date) &&
          record.feedingMethod != FeedingMethod.breast &&
          record.feedingMethod != FeedingMethod.solids)
      .toList()
    ..sort((a, b) => b.at.compareTo(a.at));

  List<CareRecord> diaperRecordsOn(DateTime date, {required bool pee}) =>
      activeRecords
          .where((record) =>
              record.type == CareType.diaper &&
              isSameDate(record.at, date) &&
              (pee
                  ? record.diaperKind == DiaperKind.pee ||
                      record.diaperKind == DiaperKind.both
                  : record.diaperKind == DiaperKind.poop ||
                      record.diaperKind == DiaperKind.both))
          .toList()
        ..sort((a, b) => b.at.compareTo(a.at));

  List<CareRecord> sleepRecordsOn(DateTime date) => activeRecords
      .where((record) =>
          record.type == CareType.sleep &&
          record.endAt != null &&
          isSameDate(record.endAt!, date))
      .toList()
    ..sort((a, b) => b.endAt!.compareTo(a.endAt!));

  // ------------------------------------------------------------------ writing

  CareRecord? findRecentDuplicate(CareType type, DateTime at) {
    if (type != CareType.feeding && type != CareType.diaper) return null;
    CareRecord? candidate;
    for (final record in activeRecords) {
      if (record.type != type) continue;
      final delta = at.difference(record.at).inSeconds.abs();
      if (delta <= 300) {
        if (candidate == null || record.at.isAfter(candidate.at)) {
          candidate = record;
        }
      }
    }
    return candidate;
  }

  Future<CareRecord> addRecord(
    CareRecord record, {
    bool force = false,
  }) async {
    var saved = record;
    var createdOnServer = false;
    final api = _api;
    if (api != null && baby.id.isNotEmpty) {
      try {
        saved = await api.createCareRecord(baby.id, record, force: force);
        createdOnServer = true;
      } on ApiException catch (e) {
        if (e.isNetworkError) {
          final queued = await _withPersistedPhotoBytes(record);
          await _enqueueMutation(
            OfflineMutation(
              opId: _uuid.v4(),
              type: OfflineOpType.createCare,
              babyId: baby.id,
              recordId: queued.id,
              payload: queued.toJson(),
              createdAt: DateTime.now(),
              force: force,
            ),
          );
        } else {
          rethrow;
        }
      }
      if (createdOnServer) {
        await _deletePendingPhotoFiles(record);
      }
    }

    _upsertLocalRecord(saved);
    if (saved.type == CareType.feeding && saved.feedingMethod != null) {
      settings = settings.copyWith(lastFeedingMethod: saved.feedingMethod);
    }
    await save();
    return saved;
  }

  Future<void> updateRecord(CareRecord record) async {
    var updated = record;
    final api = _api;
    if (api != null && baby.id.isNotEmpty) {
      final existing = records.where((r) => r.id == record.id).toList();
      try {
        updated = await api.updateCareRecord(baby.id, record);
      } on ApiException catch (e) {
        if (e.isPreconditionFailed) {
          await syncNow();
          rethrow;
        }
        if (e.isNetworkError) {
          await _enqueueMutation(
            OfflineMutation(
              opId: _uuid.v4(),
              type: OfflineOpType.updateCare,
              babyId: baby.id,
              recordId: record.id,
              payload: record.toJson(),
              createdAt: DateTime.now(),
              rollbackSnapshot:
                  existing.isNotEmpty ? existing.first.toJson() : null,
            ),
          );
          updated = record.copyWith(version: record.version + 1);
        } else {
          rethrow;
        }
      }
    } else {
      final existing = records.where((r) => r.id == record.id).toList();
      final nextVer =
          existing.isNotEmpty ? existing.first.version + 1 : record.version + 1;
      updated = record.copyWith(version: nextVer);
    }

    _upsertLocalRecord(updated);
    await save();
  }

  Future<void> deleteRecord(String id) async {
    final target = records.where((r) => r.id == id).toList();
    final api = _api;
    if (api != null && baby.id.isNotEmpty) {
      try {
        await api.deleteCareRecord(baby.id, id);
      } on ApiException catch (e) {
        if (e.isNetworkError) {
          await _enqueueMutation(
            OfflineMutation(
              opId: _uuid.v4(),
              type: OfflineOpType.deleteCare,
              babyId: baby.id,
              recordId: id,
              payload: const {},
              createdAt: DateTime.now(),
              rollbackSnapshot:
                  target.isNotEmpty ? target.first.toJson() : null,
            ),
          );
        } else {
          rethrow;
        }
      }
    }

    records = records.where((record) => record.id != id).toList();
    if (target.isNotEmpty && target.first.type == CareType.sleep) {
      lastWakeAt = lastCompletedSleepOverall()?.endAt;
    }
    await save();
  }

  Future<void> startSleep({DateTime? at}) async {
    if (isSleeping) return;
    final start = at ?? DateTime.now();
    final night = start.hour >= 20 || start.hour < 6;
    var record = CareRecord(
      id: _uuid.v4(),
      type: CareType.sleep,
      at: start,
      recorder: currentMemberName,
      isBackfill: at != null,
      sleepKind: night ? '夜间睡眠' : '小睡',
    );

    final api = _api;
    if (api != null && baby.id.isNotEmpty) {
      try {
        record = await api.startSleep(
          baby.id,
          recordId: record.id,
          startTime: start,
        );
      } on ApiException catch (e) {
        if (e.isActiveSleepExists) {
          await syncNow();
          rethrow;
        }
        if (e.isNetworkError) {
          await _enqueueMutation(
            OfflineMutation(
              opId: _uuid.v4(),
              type: OfflineOpType.startSleep,
              babyId: baby.id,
              recordId: record.id,
              payload: record.toJson(),
              createdAt: DateTime.now(),
            ),
          );
        } else {
          rethrow;
        }
      }
    }

    _upsertLocalRecord(record);
    await save();
  }

  Future<void> stopSleep({required bool keep, DateTime? endAt}) async {
    final active = activeSleepRecord;
    if (active == null) return;
    final end = endAt ?? DateTime.now();

    final api = _api;
    if (api != null && baby.id.isNotEmpty) {
      try {
        final res = await api.stopSleep(
          baby.id,
          recordId: active.id,
          endTime: end,
          discard: !keep,
        );
        if (res.discarded || !keep) {
          records = records.where((r) => r.id != active.id).toList();
        } else if (res.record != null) {
          _upsertLocalRecord(res.record!);
        }
        lastWakeAt =
            lastCompletedSleepOverall()?.endAt ?? (keep ? end : lastWakeAt);
        await save();
        return;
      } on ApiException catch (e) {
        if (e.isNetworkError) {
          await _enqueueMutation(
            OfflineMutation(
              opId: _uuid.v4(),
              type: OfflineOpType.stopSleep,
              babyId: baby.id,
              recordId: active.id,
              payload: {
                'endAt': end.toUtc().toIso8601String(),
                'keep': keep,
              },
              createdAt: DateTime.now(),
              rollbackSnapshot: active.toJson(),
            ),
          );
        } else {
          rethrow;
        }
      }
    }

    if (!keep) {
      records = records.where((record) => record.id != active.id).toList();
    } else {
      records = [
        for (final record in records)
          if (record.id == active.id)
            record.copyWith(endAt: end, endedBy: currentMemberName)
          else
            record,
      ];
    }
    lastWakeAt = end;
    await save();
  }

  Future<void> addCompletedSleep(CareRecord record,
      {bool force = false}) async {
    await addRecord(record, force: force);
  }

  // ------------------------------------------------------------------ growth

  List<GrowthMeasurement> get activeGrowthMeasurements =>
      growthMeasurements.where((g) => !g.isDeleted).toList()
        ..sort((a, b) => a.measuredAt.compareTo(b.measuredAt));

  List<GrowthMeasurement> growthMeasurementsOn(DateTime date) =>
      activeGrowthMeasurements
          .where((g) => isSameDate(g.measuredAt, date))
          .toList()
        ..sort((a, b) => b.measuredAt.compareTo(a.measuredAt));

  GrowthMeasurement? latestGrowth({String? metric}) {
    final list = activeGrowthMeasurements.where((g) {
      switch (metric) {
        case 'weight':
          return g.weightKg != null;
        case 'height':
          return g.heightCm != null;
        case 'head':
          return g.headCm != null;
        default:
          return g.weightKg != null || g.heightCm != null || g.headCm != null;
      }
    }).toList();
    return list.isEmpty ? null : list.last;
  }

  Future<GrowthMeasurement> addGrowthMeasurement(
    GrowthMeasurement measurement,
  ) async {
    var saved = measurement;
    final api = _api;
    if (api != null && baby.id.isNotEmpty) {
      try {
        saved = await api.createGrowthMeasurement(baby.id, measurement);
      } on ApiException catch (e) {
        if (e.isNetworkError) {
          await _enqueueMutation(
            OfflineMutation(
              opId: _uuid.v4(),
              type: OfflineOpType.createGrowth,
              babyId: baby.id,
              recordId: measurement.id,
              payload: measurement.toJson(),
              createdAt: DateTime.now(),
            ),
          );
        } else {
          rethrow;
        }
      }
    }
    _upsertLocalGrowth(saved);
    await save();
    return saved;
  }

  Future<void> updateGrowthMeasurement(GrowthMeasurement measurement) async {
    var updated = measurement;
    final api = _api;
    if (api != null && baby.id.isNotEmpty) {
      final existing =
          growthMeasurements.where((g) => g.id == measurement.id).toList();
      try {
        updated = await api.updateGrowthMeasurement(baby.id, measurement);
      } on ApiException catch (e) {
        if (e.isPreconditionFailed) {
          await syncNow();
          rethrow;
        }
        if (e.isNetworkError) {
          await _enqueueMutation(
            OfflineMutation(
              opId: _uuid.v4(),
              type: OfflineOpType.updateGrowth,
              babyId: baby.id,
              recordId: measurement.id,
              payload: measurement.toJson(),
              createdAt: DateTime.now(),
              rollbackSnapshot:
                  existing.isNotEmpty ? existing.first.toJson() : null,
            ),
          );
          updated = measurement.copyWith(version: measurement.version + 1);
        } else {
          rethrow;
        }
      }
    } else {
      final existing =
          growthMeasurements.where((g) => g.id == measurement.id).toList();
      final nextVer = existing.isNotEmpty
          ? existing.first.version + 1
          : measurement.version + 1;
      updated = measurement.copyWith(version: nextVer);
    }
    _upsertLocalGrowth(updated);
    await save();
  }

  Future<void> deleteGrowthMeasurement(String id) async {
    final target = growthMeasurements.where((g) => g.id == id).toList();
    final api = _api;
    if (api != null && baby.id.isNotEmpty) {
      try {
        await api.deleteGrowthMeasurement(baby.id, id);
      } on ApiException catch (e) {
        if (e.isNetworkError) {
          await _enqueueMutation(
            OfflineMutation(
              opId: _uuid.v4(),
              type: OfflineOpType.deleteGrowth,
              babyId: baby.id,
              recordId: id,
              payload: const {},
              createdAt: DateTime.now(),
              rollbackSnapshot:
                  target.isNotEmpty ? target.first.toJson() : null,
            ),
          );
        } else {
          rethrow;
        }
      }
    }
    growthMeasurements =
        growthMeasurements.where((item) => item.id != id).toList();
    await save();
  }

  // ------------------------------------------------------------------ members

  void replaceMember(FamilyMember member, {bool notify = true}) {
    members = [
      for (final existing in members)
        if (existing.id == member.id) member else existing,
    ];
    if (notify) notifyListeners();
  }

  Future<FamilyMember> addMember({
    required String name,
    required String role,
    bool customRole = false,
  }) async {
    final api = _api;
    if (api != null) {
      final created = await api.createMember(username: name, uiRole: role);
      members = [...members, created];
      await save();
      return created;
    }

    final password = (100000 + Random().nextInt(900000)).toString();
    final demoCode =
        'INV-DEMO${DateTime.now().millisecondsSinceEpoch.toRadixString(36).toUpperCase()}';
    final member = FamilyMember(
      id: _uuid.v4(),
      name: name,
      role: role,
      status: 'pending',
      lastActive: '未登录过',
      initialPassword: password,
      customRole: customRole,
      inviteUrl: 'https://dearbaby.app/invite/$demoCode',
      inviteCode: demoCode,
    );
    members = [...members, member];
    await save();
    return member;
  }

  Future<void> updateMember(FamilyMember member) async {
    final api = _api;
    if (api != null) {
      final prev = members.where((m) => m.id == member.id).toList();
      final version = prev.isNotEmpty ? prev.first.version : member.version;
      final updated = await api.updateMember(
        memberId: member.id,
        currentMemberId: currentMemberId,
        uiRole: member.role,
        isActive: member.status != 'disabled',
        version: version,
      );
      replaceMember(updated, notify: false);
      await save();
      return;
    }
    replaceMember(member, notify: false);
    await save();
  }

  Future<void> removeMember(String id) async {
    if (id == currentMemberId) return;
    final api = _api;
    if (api != null) {
      await api.deleteMember(id);
      members = await api.listMembers(currentMemberId);
      await save();
      return;
    }
    members = members.where((member) => member.id != id).toList();
    await save();
  }

  Future<String> resetMemberPassword(String id) async {
    final api = _api;
    if (api != null) {
      final tempPwd = await api.resetMemberPassword(id);
      members = [
        for (final member in members)
          if (member.id == id)
            member.copyWith(initialPassword: tempPwd, status: 'pending')
          else
            member,
      ];
      await save();
      return tempPwd;
    }
    final password = (100000 + Random().nextInt(900000)).toString();
    members = [
      for (final member in members)
        if (member.id == id)
          member.copyWith(initialPassword: password, status: 'pending')
        else
          member,
    ];
    await save();
    return password;
  }

  Future<({String inviteUrl, String inviteCode})?> issueMemberInviteLink(
      String memberId) async {
    final api = _api;
    if (api == null) {
      final demoCode =
          'INV-DEMO${DateTime.now().millisecondsSinceEpoch.toRadixString(36).toUpperCase()}';
      final res = (
        inviteUrl: 'https://dearbaby.app/invite/$demoCode',
        inviteCode: demoCode,
      );
      members = [
        for (final m in members)
          if (m.id == memberId)
            m.copyWith(inviteUrl: res.inviteUrl, inviteCode: res.inviteCode)
          else
            m,
      ];
      await save();
      return res;
    }
    final res = await api.issueInviteToken(memberId);
    members = [
      for (final m in members)
        if (m.id == memberId)
          m.copyWith(inviteUrl: res.inviteUrl, inviteCode: res.inviteCode)
        else
          m,
    ];
    await save();
    return res;
  }

  Future<void> clearMemberInitialPassword(String memberId) async {
    var changed = false;
    final next = <FamilyMember>[];
    for (final m in members) {
      if (m.id == memberId && m.initialPassword != null) {
        changed = true;
        next.add(m.copyWith(clearInitialPassword: true));
      } else {
        next.add(m);
      }
    }
    if (changed) {
      members = next;
      await save();
    }
  }

  // ------------------------------------------------------------------ vaccines

  Future<VaccineRecord> addVaccine(VaccineRecord vaccine) async {
    final api = _api;
    var created = vaccine;
    if (api != null && baby.id.isNotEmpty) {
      created = await api.createCustomVaccine(baby.id, vaccine);
    }
    vaccines = [...vaccines, created];
    await save();
    return created;
  }

  Future<void> updateVaccine(VaccineRecord vaccine) async {
    final api = _api;
    var updated = vaccine;
    if (api != null && baby.id.isNotEmpty) {
      final prevList = vaccines.where((v) => v.id == vaccine.id).toList();
      final prev = prevList.isNotEmpty ? prevList.first : null;
      updated = await api.patchVaccine(baby.id, vaccine, prev);
    }
    vaccines = [
      for (final existing in vaccines)
        if (existing.id == updated.id) updated else existing,
    ];
    await save();
  }

  List<String> get _todayDismissedBannerIds {
    final today = dateKey(DateTime.now());
    if (settings.bannerDismissedOn != today) return const [];
    return settings.bannerDismissedIds;
  }

  bool get _isBannerMuted {
    final muted = settings.bannerMutedUntil;
    return muted != null && muted.isAfter(DateTime.now());
  }

  List<HomeReminder> get activeHomeReminders {
    if (_isBannerMuted) return const [];
    final dismissed = _todayDismissedBannerIds.toSet();
    final reminders = <HomeReminder>[];

    final vaccineCandidates = vaccines
        .where((v) =>
            v.status == VaccineStatus.overdue || v.status == VaccineStatus.due)
        .toList()
      ..sort((a, b) => a.dueDate.compareTo(b.dueDate));
    final urgentVaccines = vaccineCandidates.where((v) {
      final days = daysUntil(v.dueDate);
      return v.status == VaccineStatus.overdue || days <= 3;
    }).take(2);
    final selectedVaccines =
        urgentVaccines.isNotEmpty ? urgentVaccines : vaccineCandidates.take(1);

    for (final vaccine in selectedVaccines) {
      final id = 'vaccine:${vaccine.id}';
      if (dismissed.contains(id)) continue;
      final days = daysUntil(vaccine.dueDate);
      final when = days < 0
          ? '已逾期 ${-days} 天'
          : days == 0
              ? '就是今天'
              : '还有 $days 天';
      reminders.add(
        HomeReminder(
          id: id,
          kind: 'vaccine',
          title: days < 0 ? '疫苗已逾期' : '疫苗倒计时',
          copy:
              '${vaccine.name}第 ${vaccine.dose} 针$when · ${vaccine.dueDate.month}月${vaccine.dueDate.day}日',
          vaccine: vaccine,
        ),
      );
    }

    final cutoff = DateTime.now().subtract(const Duration(hours: 72));
    final foodCandidates = activeRecords
        .where((record) =>
            record.type == CareType.feeding &&
            record.firstTry &&
            record.at.isAfter(cutoff))
        .toList()
      ..sort((a, b) => b.at.compareTo(a.at));
    for (final food in foodCandidates.take(3)) {
      final id = 'food:${food.id}';
      if (dismissed.contains(id)) continue;
      reminders.add(
        HomeReminder(
          id: id,
          kind: 'food',
          title: '辅食观察',
          copy: '${food.foodName ?? '新食材'} 观察期 72 小时，注意皮疹与便便变化',
          foodRecord: food,
        ),
      );
    }

    return reminders;
  }

  bool get bannerVisible => activeHomeReminders.isNotEmpty;

  Future<void> dismissBanner({
    required bool forOneWeek,
    String? reminderId,
  }) async {
    final today = dateKey(DateTime.now());
    if (forOneWeek) {
      settings = settings.copyWith(
        bannerDismissedOn: today,
        bannerMutedUntil: DateTime.now().add(const Duration(days: 7)),
      );
      await save();
      return;
    }
    final existingIds = settings.bannerDismissedOn == today
        ? settings.bannerDismissedIds
        : const <String>[];
    final nextIds = <String>{
      ...existingIds,
      if (reminderId != null && reminderId.isNotEmpty)
        reminderId
      else
        ...activeHomeReminders.map((r) => r.id),
    }.toList();
    settings = settings.copyWith(
      bannerDismissedOn: today,
      bannerDismissedIds: nextIds,
    );
    await save();
  }

  // -------------------------------------------------------------------- baby

  Future<void> updateBaby(BabyProfile profile) async {
    final api = _api;
    var updated = profile;
    if (api != null && profile.id.isNotEmpty) {
      updated = await api.updateBaby(profile);
    }
    baby = updated;
    await save();
  }

  Future<void> setAvatar(String? path) async {
    final api = _api;
    if (api != null && baby.id.isNotEmpty && path == null) {
      baby = await api.clearBabyAvatar(baby.id);
      await _avatarCache.clearBabyAvatar(baby.id);
      await save();
      return;
    }
    if (path == null) {
      await _avatarCache.clearBabyAvatar(baby.id);
    }
    baby = baby.copyWith(avatarPath: path, clearAvatar: path == null);
    await save();
  }

  Future<void> uploadBabyAvatarBytes(
    Uint8List bytes, {
    String contentType = 'image/png',
  }) async {
    final api = _api;
    if (api == null || baby.id.isEmpty) return;
    baby = await api.uploadBabyAvatar(
      babyId: baby.id,
      bytes: bytes,
      contentType: contentType,
    );
    await _avatarCache.saveAvatarBytes(baby.id, baby.avatarPath, bytes);
    await save();
  }

  Future<void> updateFamilySettings({
    String? name,
    bool? allowMutualEdit,
  }) async {
    final api = _api;
    if (api != null) {
      await api.updateFamily(name: name, allowMutualEdit: allowMutualEdit);
    }
    family = family.copyWith(
      name: name ?? family.name,
      allowMutualEdit: allowMutualEdit ?? family.allowMutualEdit,
    );
    await save();
  }

  Future<void> submitFeedback({
    String category = 'other',
    required String content,
    List<String> screenshotObjectIds = const [],
  }) async {
    final api = _api;
    if (api == null) return;
    await api.submitFeedback(
      category: category,
      content: content,
      contactName: currentMemberName,
      screenshotObjectIds: screenshotObjectIds,
    );
  }

  Future<String> uploadFeedbackScreenshot(
    Uint8List bytes, {
    required String contentType,
  }) async {
    final api = _api;
    if (api == null) {
      throw StateError('feedback screenshot upload requires an online server');
    }
    return api.uploadFeedbackScreenshot(
      bytes: bytes,
      contentType: contentType,
    );
  }

  // ---------------------------------------------------------------- settings

  Future<void> setThemePreference(ThemePreference preference) async {
    settings = settings.copyWith(themePreference: preference);
    await save();
  }

  Future<void> toggleNightMode() async {
    final isDark = _isDarkNow;
    await setThemePreference(isDark ? ThemePreference.off : ThemePreference.on);
  }

  bool get _isDarkNow {
    switch (settings.themePreference) {
      case ThemePreference.on:
        return true;
      case ThemePreference.off:
        return false;
      case ThemePreference.system:
        final brightness =
            WidgetsBinding.instance.platformDispatcher.platformBrightness;
        return brightness == Brightness.dark;
      case ThemePreference.scheduled:
        final now = DateTime.now().hour;
        final start = settings.nightStartHour;
        final end = settings.nightEndHour;
        if (start <= end) return now >= start && now < end;
        return now >= start || now < end;
    }
  }

  ThemeMode get themeMode {
    switch (settings.themePreference) {
      case ThemePreference.system:
        return ThemeMode.system;
      case ThemePreference.on:
        return ThemeMode.dark;
      case ThemePreference.off:
        return ThemeMode.light;
      case ThemePreference.scheduled:
        return _isDarkNow ? ThemeMode.dark : ThemeMode.light;
    }
  }

  bool get isDarkNow => _isDarkNow;

  Future<void> setElderMode(bool enabled) async {
    settings = settings.copyWith(elderMode: enabled);
    await save();
  }

  Future<void> setVolumeUnit(VolumeUnit unit) async {
    settings = settings.copyWith(volumeUnit: unit);
    await save();
  }

  Future<void> setTemperatureUnit(TemperatureUnit unit) async {
    settings = settings.copyWith(temperatureUnit: unit);
    await save();
  }

  Future<void> setCellularVideoReminder(bool enabled) async {
    settings = settings.copyWith(cellularVideoReminder: enabled);
    await save();
  }

  Future<void> setWeightUnit(GrowthWeightUnit unit) async {
    settings = settings.copyWith(weightUnit: unit);
    await save();
  }

  Future<void> setFeedPreference(FeedPreference preference) async {
    settings = settings.copyWith(feedPreference: preference);
    await save();
  }

  Future<void> setBreastSideLimitMin(int minutes) async {
    final normalized = minutes <= 0 ? 0 : minutes.clamp(1, 60);
    settings = settings.copyWith(breastSideLimitMin: normalized);
    await save();
  }

  Future<void> setRemindersEnabled(bool enabled) async {
    settings = settings.copyWith(remindersEnabled: enabled);
    await save();
  }

  Future<void> setVaccineReminders(bool enabled) async {
    settings = settings.copyWith(vaccineReminders: enabled);
    await save();
  }

  Future<void> setBreastSideReminders(bool enabled) async {
    settings = settings.copyWith(breastSideReminders: enabled);
    await save();
  }

  Future<void> setFoodObservationReminders(bool enabled) async {
    settings = settings.copyWith(foodObservationReminders: enabled);
    await save();
  }

  Future<void> setReminderIntervalSec(int seconds) async {
    final normalized = const [3, 5, 8, 10].contains(seconds) ? seconds : 5;
    if (settings.reminderIntervalSec == normalized) return;
    settings = settings.copyWith(reminderIntervalSec: normalized);
    await save();
  }

  Future<void> setVoicePrivacyAccepted(bool accepted) async {
    settings = settings.copyWith(voicePrivacyAccepted: accepted);
    await save();
  }

  Future<void> setVoiceAsrProvider(String provider) async {
    final normalized = provider == 'server' ? 'server' : 'system';
    if (settings.voiceAsrProvider == normalized) return;
    settings = settings.copyWith(voiceAsrProvider: normalized);
    await save();
  }

  Future<void> setHealthArchivePrivacySeen(bool seen) async {
    if (settings.healthArchivePrivacySeen == seen) return;
    settings = settings.copyWith(healthArchivePrivacySeen: seen);
    await save();
  }

  Future<void> setQuickActions({
    required List<String> main,
    required List<String> extras,
  }) async {
    settings = settings.copyWith(quickMain: main, quickExtras: extras);
    await save();
  }

  Future<void> markQuickStripHintSeen() async {
    if (settings.quickStripHintSeen) return;
    settings = settings.copyWith(quickStripHintSeen: true);
    await save();
  }

  Future<void> markFoodHintSeen() async {
    if (settings.foodHintSeen) return;
    settings = settings.copyWith(foodHintSeen: true);
    await save();
  }

  Future<void> addCustomTag(String raw) async {
    final tag = raw.trim();
    if (tag.isEmpty || tag.length > 8) {
      throw ArgumentError('标签需为 1–8 个字');
    }
    if (settings.customTags.contains(tag) || defaultCareTags.contains(tag)) {
      throw ArgumentError('该标签已存在');
    }
    if (settings.customTags.length >= 20) {
      throw ArgumentError('自定义标签最多 20 个');
    }
    final api = _api;
    if (api != null) {
      final created = await api.createCustomTag(tag);
      _customTagIds[created.name] = created.id;
      await _session?.writeCustomTagIds(_customTagIds);
    }
    settings = settings.copyWith(
      customTags: [...settings.customTags, tag],
    );
    await save();
  }

  Future<void> removeCustomTag(String tag) async {
    final api = _api;
    if (api != null) {
      final id = _customTagIds[tag];
      if (id != null && id.isNotEmpty) {
        await api.deleteCustomTag(id);
        _customTagIds.remove(tag);
        await _session?.writeCustomTagIds(_customTagIds);
      }
    }
    settings = settings.copyWith(
      customTags: settings.customTags.where((item) => item != tag).toList(),
    );
    await save();
  }

  /// 记住一条本机自定义症状候选（仅当前宝宝、最近 20 个、去重）。
  /// 只写入本机偏好，不调用服务端接口。
  Future<void> rememberCustomSymptom(String raw) async {
    final symptom = raw.trim();
    if (symptom.isEmpty || symptom.length > 20) {
      throw ArgumentError('自定义症状需为 1–20 个字');
    }
    final babyId = baby.id;
    final current = settings.customSymptomsByBaby[babyId] ?? const <String>[];
    final next = <String>[
      symptom,
      ...current.where((item) => item != symptom),
    ].take(20).toList();
    settings = settings.copyWith(
      customSymptomsByBaby: {
        ...settings.customSymptomsByBaby,
        babyId: next,
      },
    );
    await save();
  }

  @override
  void dispose() {
    _ticker?.cancel();
    unawaited(_cancelConnectivitySub());
    _connectivityDebounce?.cancel();
    _uploadQueue?.dispose();
    clockTick.dispose();
    super.dispose();
  }
}

const List<String> defaultCareTags = [
  '随手记',
  '体温',
  '吃药',
  '情绪',
  '皮肤',
  '其他',
];

class HomeReminder {
  const HomeReminder({
    required this.id,
    required this.kind,
    required this.title,
    required this.copy,
    this.vaccine,
    this.foodRecord,
  });

  final String id;
  final String kind;
  final String title;
  final String copy;
  final VaccineRecord? vaccine;
  final CareRecord? foodRecord;
}
