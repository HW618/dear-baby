package com.dearbaby.dear_baby

import android.content.ContentValues
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import android.provider.Settings
import androidx.core.content.FileProvider
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel
import java.io.File

class MainActivity : FlutterActivity() {
    companion object {
        private const val EXPORT_CHANNEL = "com.dearbaby.dear_baby/export"
        private const val SYSTEM_CHANNEL = "com.dearbaby.dear_baby/system"
    }

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, EXPORT_CHANNEL)
            .setMethodCallHandler { call, result ->
                if (call.method == "deliverReport") {
                    val sourcePath = call.argument<String>("path")
                    val fileName = call.argument<String>("fileName")
                    val mimeType = call.argument<String>("mimeType") ?: "application/octet-stream"
                    val kind = call.argument<String>("kind") ?: "file"
                    val openShare = call.argument<Boolean>("openShare") ?: true
                    val shareTitle = call.argument<String>("shareTitle") ?: "分享就医报告"
                    if (sourcePath.isNullOrBlank() || fileName.isNullOrBlank()) {
                        result.error("INVALID_ARGS", "Missing path or fileName", null)
                        return@setMethodCallHandler
                    }
                    try {
                        val payload = deliverReport(File(sourcePath), fileName, mimeType, kind, openShare, shareTitle)
                        result.success(payload)
                    } catch (e: Exception) {
                        result.error("EXPORT_FAILED", e.message ?: "Export failed", null)
                    }
                } else {
                    result.notImplemented()
                }
            }
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, SYSTEM_CHANNEL)
            .setMethodCallHandler { call, result ->
                if (call.method == "openAppSettings") {
                    try {
                        val intent = Intent(
                            Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                            Uri.fromParts("package", packageName, null)
                        ).apply { addFlags(Intent.FLAG_ACTIVITY_NEW_TASK) }
                        startActivity(intent)
                        result.success(true)
                    } catch (e: Exception) {
                        result.success(false)
                    }
                } else {
                    result.notImplemented()
                }
            }
    }

    private fun deliverReport(
        sourceFile: File,
        fileName: String,
        mimeType: String,
        kind: String,
        openShare: Boolean,
        shareTitle: String
    ): Map<String, Any?> {
        if (!sourceFile.exists()) {
            throw IllegalStateException("Report file not found")
        }

        val (savedLocation, savedUri) = saveToUserAccessibleLocation(sourceFile, fileName, mimeType, kind)

        val shareUri: Uri = FileProvider.getUriForFile(
            this,
            "${applicationContext.packageName}.fileprovider",
            sourceFile
        )

        var shared = false
        if (openShare) {
            val sendIntent = Intent(Intent.ACTION_SEND).apply {
                type = mimeType
                putExtra(Intent.EXTRA_STREAM, shareUri)
                putExtra(Intent.EXTRA_SUBJECT, fileName)
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            }
            val chooser = Intent.createChooser(sendIntent, shareTitle).apply {
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            }
            if (sendIntent.resolveActivity(packageManager) != null) {
                startActivity(chooser)
                shared = true
            }
        }

        return mapOf(
            "savedLocation" to savedLocation,
            "savedUri" to savedUri?.toString(),
            "shared" to shared
        )
    }

    private fun saveToUserAccessibleLocation(
        sourceFile: File,
        fileName: String,
        mimeType: String,
        kind: String
    ): Pair<String, Uri?> {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            val isImage = kind == "png"
            val collection = if (isImage) {
                MediaStore.Images.Media.EXTERNAL_CONTENT_URI
            } else {
                MediaStore.Downloads.EXTERNAL_CONTENT_URI
            }
            val relativePath = if (isImage) {
                "${Environment.DIRECTORY_PICTURES}/亲亲宝贝"
            } else {
                "${Environment.DIRECTORY_DOWNLOADS}/亲亲宝贝"
            }
            val values = ContentValues().apply {
                put(MediaStore.MediaColumns.DISPLAY_NAME, fileName)
                put(MediaStore.MediaColumns.MIME_TYPE, mimeType)
                put(MediaStore.MediaColumns.RELATIVE_PATH, relativePath)
                put(MediaStore.MediaColumns.IS_PENDING, 1)
            }
            val uri = contentResolver.insert(collection, values)
            if (uri != null) {
                contentResolver.openOutputStream(uri)?.use { out ->
                    sourceFile.inputStream().use { input ->
                        input.copyTo(out)
                    }
                }
                val doneValues = ContentValues().apply {
                    put(MediaStore.MediaColumns.IS_PENDING, 0)
                }
                contentResolver.update(uri, doneValues, null, null)
                val label = if (isImage) "相册（Pictures/亲亲宝贝）" else "下载目录（Download/亲亲宝贝）"
                return Pair(label, uri)
            }
        }

        val fallbackBase = getExternalFilesDir(
            if (kind == "png") Environment.DIRECTORY_PICTURES else Environment.DIRECTORY_DOWNLOADS
        ) ?: filesDir
        val outDir = File(fallbackBase, "亲亲宝贝").apply { mkdirs() }
        val target = File(outDir, fileName)
        sourceFile.copyTo(target, overwrite = true)
        return Pair(target.name, Uri.fromFile(target))
    }
}
