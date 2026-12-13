import 'dart:async';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:path_provider/path_provider.dart';
import 'package:record/record.dart';
import 'package:speech_to_text/speech_to_text.dart';

import 'package:dear_baby/core/data/api_mapper.dart';
import 'package:dear_baby/core/data/app_store.dart';
import 'package:dear_baby/core/models/voice_models.dart';
import 'package:dear_baby/core/network/api_error.dart';
import 'package:dear_baby/core/store_provider.dart';
import 'package:dear_baby/core/theme/app_theme.dart';
import 'package:dear_baby/core/widgets/common.dart';
import 'package:dear_baby/features/care/record_utils.dart';

class VoiceRecordSheet extends StatefulWidget {
  const VoiceRecordSheet({super.key});

  @override
  State<VoiceRecordSheet> createState() => _VoiceRecordSheetState();
}

class _VoiceRecordSheetState extends State<VoiceRecordSheet> {
  late AppStore _store;
  final AudioRecorder _recorder = AudioRecorder();
  final SpeechToText _speech = SpeechToText();
  bool _systemListening = false;
  String _transcript = '';
  Completer<String>? _finalTranscript;
  bool _recording = false;
  bool _busy = false;
  String _status = '点击开始说话';
  String? _error;
  final List<VoicePendingDraft> _drafts = [];
  bool _showDrafts = false;
  Timer? _limitTimer;
  int _elapsedSeconds = 0;
  bool _serverFallbackToSystem = false;
  static const _maxRecordSeconds = 60;

  @override
  void initState() {
    super.initState();
    _store = StoreProvider.read(context);
  }

  bool get _useSystemAsr =>
      _serverFallbackToSystem || _store.settings.voiceAsrProvider != 'server';

  @override
  void dispose() {
    _limitTimer?.cancel();
    if (_speech.isListening) {
      unawaited(_speech.cancel());
    }
    _recorder.dispose();
    super.dispose();
  }

  Future<bool> _ensurePrivacyConsent() async {
    if (_store.settings.voicePrivacyAccepted) return true;
    final accepted = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('语音快记隐私说明'),
        content: const Text('录音仅用于本次识别，服务端不保存音频正文。是否继续使用语音快记？'),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('暂不使用'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('同意并使用'),
          ),
        ],
      ),
    );
    if (accepted != true) {
      if (mounted) {
        setState(() {
          _status = '已改为文字快记';
          _error = '未同意语音隐私说明，可使用文字记录';
        });
      }
      return false;
    }
    await _store.setVoicePrivacyAccepted(true);
    return true;
  }

  Future<void> _toggle() async {
    if (_busy) return;
    if (_useSystemAsr) {
      if (_systemListening) {
        await _stopSystemAndSend();
      } else {
        await _startSystem();
      }
      return;
    }
    if (!_recording) {
      if (!_store.settings.voicePrivacyAccepted &&
          !await _ensurePrivacyConsent()) {
        return;
      }
      if (!await _recorder.hasPermission()) {
        setState(() {
          _status = '点击开始说话';
          _error = '未获得麦克风权限，请在系统设置中开启';
        });
        return;
      }
      final dir = await getTemporaryDirectory();
      final path =
          '${dir.path}/voice-${DateTime.now().millisecondsSinceEpoch}.m4a';
      await _recorder.start(
        const RecordConfig(encoder: AudioEncoder.aacLc),
        path: path,
      );
      _limitTimer?.cancel();
      _limitTimer = Timer.periodic(const Duration(seconds: 1), (timer) {
        if (!mounted || !_recording) {
          timer.cancel();
          return;
        }
        _elapsedSeconds += 1;
        if (_elapsedSeconds >= _maxRecordSeconds) {
          timer.cancel();
          setState(() => _status = '已达 60 秒上限，正在结束');
          unawaited(_stopAndRecognize());
          return;
        }
        setState(() {
          _status = '正在录音 $_elapsedSeconds/$_maxRecordSeconds 秒，再次点击结束';
        });
      });
      setState(() {
        _recording = true;
        _elapsedSeconds = 0;
        _status = '正在录音 0/$_maxRecordSeconds 秒，再次点击结束';
        _error = null;
      });
      return;
    }

    await _stopAndRecognize();
  }

  Future<void> _startSystem() async {
    setState(() {
      _busy = true;
      _status = '正在启动系统语音…';
      _error = null;
      _transcript = '';
    });
    try {
      final ready = await _speech.initialize(
        onError: (error) {
          if (!mounted) return;
          if (error.permanent) {
            setState(() {
              _systemListening = false;
              _busy = false;
              _status = '系统语音不可用';
              _error = '系统语音不可用，可点「改用文字」继续';
            });
          }
        },
      );
      if (!ready) {
        if (!mounted) return;
        setState(() {
          _busy = false;
          _status = '系统语音不可用';
          _error = '本机未提供系统语音引擎，可点「改用文字」继续';
        });
        return;
      }
      _finalTranscript = Completer<String>();
      await _speech.listen(
        onResult: (result) {
          _transcript = result.recognizedWords;
          if (!mounted) return;
          setState(() => _status = _transcript.isEmpty
              ? '正在听…'
              : '$_transcript\n再次点击结束');
          if (result.finalResult && !(_finalTranscript?.isCompleted ?? true)) {
            _finalTranscript?.complete(_transcript);
          }
        },
        listenOptions: SpeechListenOptions(
          partialResults: true,
          listenMode: ListenMode.dictation,
          cancelOnError: true,
          listenFor: const Duration(seconds: _maxRecordSeconds),
          pauseFor: const Duration(seconds: 8),
        ),
      );
      if (!mounted) return;
      setState(() {
        _busy = false;
        _systemListening = true;
        _status = '正在听…';
      });
    } catch (_) {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _systemListening = false;
        _status = '系统语音不可用';
        _error = '系统语音不可用，可点「改用文字」继续';
      });
    }
  }

  Future<void> _stopSystemAndSend() async {
    setState(() {
      _busy = true;
      _systemListening = false;
      _status = '正在识别…';
    });
    try {
      await _speech.stop();
      final text = await (_finalTranscript?.future ?? Future.value(_transcript))
          .timeout(
        const Duration(seconds: 4),
        onTimeout: () => _transcript,
      );
      if (text.trim().isEmpty) {
        if (!mounted) return;
        setState(() {
          _busy = false;
          _status = '没有听清，再试一次';
          _error = '没有识别到内容，可再说一次或改用文字';
        });
        return;
      }
      await _submitSystemTranscript(text);
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _status = '点击开始说话';
        _error = _voiceErrorText(e);
      });
    }
  }

  Future<void> _submitSystemTranscript(String text) async {
    if (!mounted) return;
    setState(() {
      _busy = true;
      _status = '正在识别…';
      _error = null;
    });
    try {
      final result = await _store.voiceQuickRecordText(text);
      await _safeSync();
      if (!mounted) return;
      await _applyResult(result);
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _status = '点击开始说话';
        _error = _voiceErrorText(e);
      });
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _stopAndRecognize() async {
    _limitTimer?.cancel();
    setState(() {
      _busy = true;
      _recording = false;
      _status = '正在识别…';
      _error = null;
    });
    try {
      final path = await _recorder.stop();
      if (path == null) throw StateError('录音文件不存在');
      final bytes = await File(path).readAsBytes();
      final result = await _store.voiceQuickRecord(bytes);
      await _safeSync();
      if (!mounted) return;
      await _applyResult(result);
    } on ApiException catch (e) {
      if (!mounted) return;
      if (e.statusCode == 503 && !_serverFallbackToSystem) {
        // The contract requires a fallback to system ASR when server-side
        // transcription is unavailable. Audio cannot be transcribed on-device
        // from the recording, so switch modes and ask the user to speak again.
        setState(() {
          _serverFallbackToSystem = true;
          _status = '服务器语音暂不可用';
          _error = '已切换本机语音，请再说一次';
        });
        await _startSystem();
        if (mounted && _systemListening) {
          setState(() => _error = '服务器语音暂不可用，已切换本机语音');
        }
        return;
      }
      setState(() {
        _status = '点击开始说话';
        _error = _voiceErrorText(e);
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _status = '点击开始说话';
        _error = _voiceErrorText(e);
      });
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  String _voiceErrorText(Object error) {
    if (error is ApiException) {
      switch (error.code) {
        case 'QUOTA_EXCEEDED':
          return '今日 AI 语音配额已用完，请改用文字记录';
        case 'VOICE_DISABLED':
        case 'FEATURE_DISABLED':
          return '管理员已关闭语音快记，请改用文字记录';
        case 'PERMISSION_DENIED':
          return '当前成员无记录权限';
      }
      if (error.isNetworkError) {
        return '网络连接失败，请重试或改用文字';
      }
      return error.message.isNotEmpty ? error.message : '识别失败，请重试或改用文字';
    }
    return '识别失败，请重试或改用文字';
  }

  Future<void> _useText() async {
    final controller = TextEditingController();
    final text = await showDialog<String>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('改用文字快记'),
        content: TextField(
          controller: controller,
          maxLines: 3,
          maxLength: 500,
          decoration: const InputDecoration(hintText: '例如：奶粉120毫升，刚换过尿布'),
        ),
        actions: [
          TextButton(
              onPressed: () => Navigator.pop(ctx), child: const Text('取消')),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, controller.text.trim()),
            child: const Text('识别并保存'),
          ),
        ],
      ),
    );
    if (text == null || text.isEmpty || !mounted) return;
    setState(() {
      _busy = true;
      _status = '正在识别…';
      _error = null;
    });
    try {
      final result = await _store.voiceQuickRecordText(text);
      await _safeSync();
      if (!mounted) return;
      await _applyResult(result);
    } catch (e) {
      if (mounted) {
        setState(() {
          _status = '点击开始说话';
          _error = _voiceErrorText(e);
        });
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _safeSync() async {
    try {
      await _store.syncNow();
    } catch (_) {
      // 同步失败不影响已落库结果，下次回前台会继续增量同步。
    }
  }

  Future<void> _applyResult(VoiceQuickRecordResult result) async {
    final ids = result.savedRecordIds;
    final messenger = ScaffoldMessenger.of(context);
    if (ids.isNotEmpty) {
      messenger.showSnackBar(
        SnackBar(
          content: Text(ids.length == 1 ? '已记录 1 条' : '已记录 ${ids.length} 条'),
          duration: const Duration(seconds: 5),
          // Flutter defaults a SnackBar with an action to persist forever,
          // which would leave this bar covering the bottom navigation until
          // the user swipes it away. The undo action is a convenience, not a
          // blocking confirmation, so it should time out like a normal toast.
          persist: false,
          action: SnackBarAction(
            label: '撤销',
            onPressed: () async {
              for (final id in ids) {
                try {
                  await _store.deleteRecord(id);
                } catch (_) {}
              }
              await _safeSync();
            },
          ),
        ),
      );
    }
    if (result.pendingDrafts.isNotEmpty) {
      setState(() {
        _drafts
          ..clear()
          ..addAll(result.pendingDrafts);
        _showDrafts = true;
        _status = '有 ${_drafts.length} 条需要确认';
      });
      return;
    }
    if (!mounted) return;
    Navigator.of(context).pop();
    if (ids.isEmpty) {
      messenger.showSnackBar(
        const SnackBar(content: Text('没有识别到可保存的记录')),
      );
    }
  }

  Future<void> _confirmDraft(VoicePendingDraft draft) async {
    final record = ApiMapper.careRecordFromVoiceDraft(draft.raw);
    if (record == null) {
      showToast(context, '请到睡眠面板手动记录');
      return;
    }
    setState(() => _busy = true);
    final ok = await saveCareRecordWithGuards(
      context,
      _store,
      record,
      isEdit: false,
    );
    if (!mounted) return;
    setState(() => _busy = false);
    if (!ok) return;
    await _safeSync();
    if (!mounted) return;
    setState(() => _drafts.remove(draft));
    showToast(context, '已保存');
    if (_drafts.isEmpty && mounted) Navigator.of(context).pop();
  }

  void _ignoreDraft(VoicePendingDraft draft) {
    setState(() => _drafts.remove(draft));
    if (_drafts.isEmpty && mounted) Navigator.of(context).pop();
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return SheetFrame(
      title: '语音快记',
      subtitle: _useSystemAsr
          ? '系统语音在本机识别；说完自动保存'
          : '服务器语音识别；说完自动保存',
      child: Column(
        children: [
          const SizedBox(height: 12),
          GestureDetector(
            onTap: _busy ? null : _toggle,
            child: CircleAvatar(
              radius: 44,
              backgroundColor:
                  _recording || _systemListening ? palette.coral : palette.cardSoft,
              child: Icon(
                _recording || _systemListening
                    ? Icons.stop_rounded
                    : Icons.mic_rounded,
                size: 40,
                color: _recording || _systemListening
                    ? Colors.white
                    : palette.coralInk,
              ),
            ),
          ),
          const SizedBox(height: 14),
          Text(_status, style: TextStyle(color: palette.ink)),
          if (_error != null) ...[
            const SizedBox(height: 10),
            Text(_error!,
                style: TextStyle(color: palette.danger, fontSize: 12)),
          ],
          const SizedBox(height: 16),
          TextButton(
            onPressed: _busy ? null : _useText,
            child: const Text('改用文字'),
          ),
          const SizedBox(height: 8),
          Text(
            _useSystemAsr
                ? '系统语音在本机识别，不上传音频'
                : '音频仅用于本次识别，服务端不保存音频正文',
            style: TextStyle(fontSize: 11, color: palette.muted),
          ),
          if (_showDrafts && _drafts.isNotEmpty) ...[
            const SizedBox(height: 12),
            for (final draft in _drafts)
              Card(
                margin: const EdgeInsets.only(bottom: 8),
                child: ListTile(
                  title: Text(draft.summary),
                  subtitle: Text(draft.confirmReason ?? '请确认是否保存'),
                  trailing: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      TextButton(
                        onPressed: () => _ignoreDraft(draft),
                        child: const Text('忽略'),
                      ),
                      FilledButton(
                        onPressed: _busy ? null : () => _confirmDraft(draft),
                        child: const Text('确认保存'),
                      ),
                    ],
                  ),
                ),
              ),
          ],
        ],
      ),
    );
  }
}
