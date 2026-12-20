package com.commerceos.mobile.ui

import android.Manifest
import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import android.provider.OpenableColumns
import androidx.activity.ComponentActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.IntentSenderRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.browser.customtabs.CustomTabsIntent
import androidx.camera.core.CameraSelector
import androidx.camera.core.ExperimentalGetImage
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.Preview
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import com.commerceos.mobile.api.Upload
import com.google.mlkit.vision.barcode.BarcodeScannerOptions
import com.google.mlkit.vision.barcode.BarcodeScanning
import com.google.mlkit.vision.barcode.common.Barcode
import com.google.mlkit.vision.common.InputImage
import com.google.mlkit.vision.documentscanner.GmsDocumentScannerOptions
import com.google.mlkit.vision.documentscanner.GmsDocumentScanning
import com.google.mlkit.vision.documentscanner.GmsDocumentScanningResult
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.ByteArrayOutputStream
import java.time.LocalDate
import java.util.concurrent.Executors

private tailrec fun Context.activity(): ComponentActivity? = when (this) {
    is ComponentActivity -> this
    is ContextWrapper -> baseContext.activity()
    else -> null
}

@Composable
actual fun QrScanner(onScanned: (String) -> Unit, onCancel: () -> Unit) =
    CodeScanner(LocalTexts.current.scanHint, intArrayOf(Barcode.FORMAT_QR_CODE), onScanned, onCancel)

/** The barcodes on retail goods. */
private val PRODUCT_FORMATS = intArrayOf(
    Barcode.FORMAT_EAN_13, Barcode.FORMAT_EAN_8, Barcode.FORMAT_UPC_A, Barcode.FORMAT_UPC_E,
    Barcode.FORMAT_CODE_128, Barcode.FORMAT_CODE_39, Barcode.FORMAT_ITF,
)

@Composable
actual fun BarcodeScanner(onScanned: (String) -> Unit, onCancel: () -> Unit) =
    CodeScanner(LocalTexts.current.barcodeHint, PRODUCT_FORMATS, onScanned, onCancel)

@Composable
actual fun SystemBack(enabled: Boolean, onBack: () -> Unit) = androidx.activity.compose.BackHandler(enabled, onBack)

/** The camera reading codes of [formats], with [hint] under the picture. */
@Composable
private fun CodeScanner(hint: String, formats: IntArray, onScanned: (String) -> Unit, onCancel: () -> Unit) {
    val t = LocalTexts.current
    val context = LocalContext.current
    var allowed by remember {
        mutableStateOf(ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED)
    }
    val ask = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { allowed = it }
    LaunchedEffect(Unit) { if (!allowed) ask.launch(Manifest.permission.CAMERA) }

    Box(Modifier.fillMaxSize().safeDrawingPadding()) {
        if (allowed) {
            CameraPreview(formats, onScanned)
            Text(
                hint,
                color = Color.White,
                style = MaterialTheme.typography.bodyLarge,
                modifier = Modifier.align(Alignment.BottomCenter).padding(24.dp),
            )
        } else {
            OnboardingPage(t.scanTitle, t.scanNoCamera) {
                Button(onClick = { ask.launch(Manifest.permission.CAMERA) }, modifier = Modifier.fillMaxWidth()) { Text(t.scanAllow) }
            }
        }
        IconButton(onClick = onCancel, modifier = Modifier.align(Alignment.TopEnd).padding(8.dp)) {
            Icon(Icons.Filled.Close, contentDescription = t.close, tint = if (allowed) Color.White else MaterialTheme.colorScheme.onSurface)
        }
    }
}

/** The back camera with ML Kit reading codes of [formats] from its frames. */
@androidx.annotation.OptIn(ExperimentalGetImage::class)
@Composable
private fun CameraPreview(formats: IntArray, onScanned: (String) -> Unit) {
    val context = LocalContext.current
    val owner = context.activity() ?: return
    val scanned by rememberUpdatedState(onScanned)
    val executor = remember { Executors.newSingleThreadExecutor() }
    val scanner = remember {
        BarcodeScanning.getClient(BarcodeScannerOptions.Builder().setBarcodeFormats(formats.first(), *formats.drop(1).toIntArray()).build())
    }
    var done by remember { mutableStateOf(false) }
    DisposableEffect(Unit) {
        onDispose {
            executor.shutdown()
            scanner.close()
        }
    }
    AndroidView(
        modifier = Modifier.fillMaxSize(),
        factory = { ctx ->
            val view = PreviewView(ctx)
            val future = ProcessCameraProvider.getInstance(ctx)
            future.addListener({
                val provider = future.get()
                val preview = Preview.Builder().build().also { it.surfaceProvider = view.surfaceProvider }
                val analysis = ImageAnalysis.Builder().setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST).build()
                analysis.setAnalyzer(executor) { frame ->
                    val media = frame.image
                    if (media == null || done) {
                        frame.close()
                        return@setAnalyzer
                    }
                    scanner.process(InputImage.fromMediaImage(media, frame.imageInfo.rotationDegrees))
                        .addOnSuccessListener { codes ->
                            val text = codes.firstNotNullOfOrNull { it.rawValue }
                            if (text != null && !done) {
                                done = true
                                scanned(text)
                            }
                        }
                        .addOnCompleteListener { frame.close() }
                }
                provider.unbindAll()
                provider.bindToLifecycle(owner, CameraSelector.DEFAULT_BACK_CAMERA, preview, analysis)
            }, ContextCompat.getMainExecutor(ctx))
            view
        },
    )
}

@Composable
actual fun rememberDocumentScanner(onPages: (List<Upload>) -> Unit, onUnavailable: () -> Unit): () -> Unit {
    val context = LocalContext.current
    val pages by rememberUpdatedState(onPages)
    val unavailable by rememberUpdatedState(onUnavailable)
    val scope = rememberCoroutineScope()
    val client = remember {
        GmsDocumentScanning.getClient(
            GmsDocumentScannerOptions.Builder()
                .setGalleryImportAllowed(true)
                .setPageLimit(10)
                .setResultFormats(GmsDocumentScannerOptions.RESULT_FORMAT_JPEG)
                .setScannerMode(GmsDocumentScannerOptions.SCANNER_MODE_FULL)
                .build(),
        )
    }
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.StartIntentSenderForResult()) { result ->
        if (result.resultCode != Activity.RESULT_OK) return@rememberLauncherForActivityResult
        val uris = GmsDocumentScanningResult.fromActivityResultIntent(result.data)?.pages.orEmpty().map { it.imageUri }
        if (uris.isNotEmpty()) scope.launch { pages(withContext(Dispatchers.IO) { photoUploads(context, uris) }) }
    }
    return remember(client) {
        {
            val activity = context.activity()
            if (activity == null) {
                unavailable()
            } else {
                client.getStartScanIntent(activity)
                    .addOnSuccessListener { launcher.launch(IntentSenderRequest.Builder(it).build()) }
                    .addOnFailureListener { unavailable() }
            }
        }
    }
}

@Composable
actual fun rememberFilePicker(onFiles: (List<Upload>) -> Unit): () -> Unit {
    val context = LocalContext.current
    val files by rememberUpdatedState(onFiles)
    val scope = rememberCoroutineScope()
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris ->
        if (uris.isNotEmpty()) scope.launch { files(withContext(Dispatchers.IO) { uris.mapNotNull { fileUpload(context, it) } }) }
    }
    return remember(launcher) { { launcher.launch(arrayOf("application/pdf", "image/*")) } }
}

@Composable
actual fun rememberBrowser(onRedirect: (String) -> Unit): (url: String) -> Unit {
    val context = LocalContext.current
    // The login comes back as a commerceos://auth link the activity opens.
    return remember(context) { { url -> CustomTabsIntent.Builder().build().launchUrl(context, Uri.parse(url)) } }
}

/** The longest side a photo is sent at: sharp enough to read, small enough to send. */
private const val MAX_SIDE = 2400

/** The scanned pages as JPEGs, named after today: scan-2026-12-20.jpg, scan-2026-12-20-2.jpg, … */
private fun photoUploads(context: Context, pages: List<Uri>): List<Upload> {
    val day = LocalDate.now().toString()
    return pages.mapIndexedNotNull { i, uri ->
        val name = if (i == 0) "scan-$day.jpg" else "scan-$day-${i + 1}.jpg"
        jpeg(context, uri)?.let { Upload(name, "image/jpeg", it) }
    }
}

private fun jpeg(context: Context, uri: Uri): ByteArray? = runCatching {
    val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
    context.contentResolver.openInputStream(uri).use { BitmapFactory.decodeStream(it, null, bounds) }
    var sample = 1
    while (maxOf(bounds.outWidth, bounds.outHeight) / (sample * 2) >= MAX_SIDE) sample *= 2
    val bitmap = context.contentResolver.openInputStream(uri).use {
        BitmapFactory.decodeStream(it, null, BitmapFactory.Options().apply { inSampleSize = sample })
    } ?: return null
    val scale = MAX_SIDE.toFloat() / maxOf(bitmap.width, bitmap.height)
    val sized = if (scale < 1f) Bitmap.createScaledBitmap(bitmap, (bitmap.width * scale).toInt(), (bitmap.height * scale).toInt(), true) else bitmap
    ByteArrayOutputStream().use { out ->
        sized.compress(Bitmap.CompressFormat.JPEG, 88, out)
        out.toByteArray()
    }
}.getOrNull()

/** A picked file as it is: its name, type and bytes. */
private fun fileUpload(context: Context, uri: Uri): Upload? = runCatching {
    val resolver = context.contentResolver
    val name = resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
        if (c.moveToFirst()) c.getString(0) else null
    } ?: uri.lastPathSegment ?: "document"
    val type = resolver.getType(uri) ?: if (name.endsWith(".pdf", ignoreCase = true)) "application/pdf" else "application/octet-stream"
    val data = resolver.openInputStream(uri)?.use { it.readBytes() } ?: return null
    Upload(name, type, data)
}.getOrNull()
