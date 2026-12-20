package com.commerceos.mobile.ui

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
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.UIKitView
import com.commerceos.mobile.api.Upload
import com.commerceos.mobile.connect.AuthRedirect
import com.commerceos.mobile.platform.toByteArray
import kotlinx.cinterop.convert
import platform.AVFoundation.AVAuthorizationStatusAuthorized
import platform.AVFoundation.AVCaptureConnection
import platform.AVFoundation.AVCaptureDevice
import platform.AVFoundation.AVCaptureDeviceInput
import platform.AVFoundation.AVCaptureMetadataOutput
import platform.AVFoundation.AVCaptureMetadataOutputObjectsDelegateProtocol
import platform.AVFoundation.AVCaptureOutput
import platform.AVFoundation.AVCaptureSession
import platform.AVFoundation.AVCaptureVideoPreviewLayer
import platform.AVFoundation.AVLayerVideoGravityResizeAspectFill
import platform.AVFoundation.AVMediaTypeVideo
import platform.AVFoundation.AVMetadataMachineReadableCodeObject
import platform.AVFoundation.AVMetadataObjectTypeQRCode
import platform.AVFoundation.AVMetadataObjectTypeInterleaved2of5Code
import platform.AVFoundation.AVMetadataObjectTypeITF14Code
import platform.AVFoundation.AVMetadataObjectTypeCode39Code
import platform.AVFoundation.AVMetadataObjectTypeCode128Code
import platform.AVFoundation.AVMetadataObjectTypeUPCECode
import platform.AVFoundation.AVMetadataObjectTypeEAN8Code
import platform.AVFoundation.AVMetadataObjectTypeEAN13Code
import platform.AVFoundation.authorizationStatusForMediaType
import platform.AVFoundation.requestAccessForMediaType
import platform.AuthenticationServices.ASPresentationAnchor
import platform.AuthenticationServices.ASWebAuthenticationPresentationContextProvidingProtocol
import platform.AuthenticationServices.ASWebAuthenticationSession
import platform.CoreGraphics.CGRectMake
import platform.Foundation.NSData
import platform.Foundation.NSDate
import platform.Foundation.NSDateFormatter
import platform.Foundation.NSURL
import platform.Foundation.dataWithContentsOfURL
import platform.UIKit.UIApplication
import platform.UIKit.UIDocumentPickerDelegateProtocol
import platform.UIKit.UIDocumentPickerViewController
import platform.UIKit.UIImage
import platform.UIKit.UIImageJPEGRepresentation
import platform.UIKit.UIImagePickerController
import platform.UIKit.UIImagePickerControllerSourceType
import platform.UIKit.UIView
import platform.UIKit.UIViewController
import platform.UIKit.UIWindow
import platform.UniformTypeIdentifiers.UTTypeImage
import platform.UniformTypeIdentifiers.UTTypePDF
import platform.VisionKit.VNDocumentCameraScan
import platform.VisionKit.VNDocumentCameraViewController
import platform.VisionKit.VNDocumentCameraViewControllerDelegateProtocol
import platform.darwin.DISPATCH_QUEUE_PRIORITY_DEFAULT
import platform.darwin.NSObject
import platform.darwin.dispatch_async
import platform.darwin.dispatch_get_global_queue
import platform.darwin.dispatch_get_main_queue

/** The view controller on top, to present the system's own screens from. */
internal fun topViewController(): UIViewController? {
    var top = UIApplication.sharedApplication.keyWindow?.rootViewController
    while (top?.presentedViewController != null) top = top.presentedViewController
    return top
}

@Composable
actual fun QrScanner(onScanned: (String) -> Unit, onCancel: () -> Unit) =
    CodeScanner(LocalTexts.current.scanHint, listOf(AVMetadataObjectTypeQRCode!!), onScanned, onCancel)

@Composable
actual fun BarcodeScanner(onScanned: (String) -> Unit, onCancel: () -> Unit) =
    CodeScanner(
        LocalTexts.current.barcodeHint,
        // UPC-A is read as EAN-13 with a leading 0; the lookup tries both (scanCandidates).
        listOfNotNull(
            AVMetadataObjectTypeEAN13Code, AVMetadataObjectTypeEAN8Code, AVMetadataObjectTypeUPCECode,
            AVMetadataObjectTypeCode128Code, AVMetadataObjectTypeCode39Code, AVMetadataObjectTypeITF14Code,
            AVMetadataObjectTypeInterleaved2of5Code,
        ),
        onScanned,
        onCancel,
    )

@Composable
actual fun SystemBack(enabled: Boolean, onBack: () -> Unit) = Unit

@Composable
private fun CodeScanner(hint: String, types: List<String>, onScanned: (String) -> Unit, onCancel: () -> Unit) {
    val t = LocalTexts.current
    val scanned by rememberUpdatedState(onScanned)
    var allowed by remember { mutableStateOf(AVCaptureDevice.authorizationStatusForMediaType(AVMediaTypeVideo!!) == AVAuthorizationStatusAuthorized) }
    var asked by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        if (!allowed) {
            AVCaptureDevice.requestAccessForMediaType(AVMediaTypeVideo!!) { granted ->
                dispatch_async(dispatch_get_main_queue()) {
                    allowed = granted
                    asked = true
                }
            }
        }
    }
    Box(Modifier.fillMaxSize().safeDrawingPadding()) {
        if (allowed) {
            UIKitView(
                factory = { CodeCameraView(types) { text -> scanned(text) } },
                modifier = Modifier.fillMaxSize(),
                onRelease = { it.stop() },
            )
            Text(hint, color = Color.White, style = MaterialTheme.typography.bodyLarge, modifier = Modifier.align(Alignment.BottomCenter).padding(24.dp))
        } else if (asked) {
            OnboardingPage(t.scanTitle, t.scanNoCamera) {
                // iOS asks only once; after a no, the camera is allowed in Settings.
                Button(onClick = onCancel, modifier = Modifier.fillMaxWidth()) { Text(t.close) }
            }
        }
        IconButton(onClick = onCancel, modifier = Modifier.align(Alignment.TopEnd).padding(8.dp)) {
            Icon(Icons.Filled.Close, contentDescription = t.close, tint = if (allowed) Color.White else MaterialTheme.colorScheme.onSurface)
        }
    }
}

/** The back camera's picture, reading codes of [types] with AVFoundation; the first one read is handed over. */
private class CodeCameraView(private val types: List<String>, private val onScanned: (String) -> Unit) :
    UIView(frame = CGRectMake(0.0, 0.0, 0.0, 0.0)), AVCaptureMetadataOutputObjectsDelegateProtocol {
    private val session = AVCaptureSession()
    private val preview = AVCaptureVideoPreviewLayer(session = session)
    private var done = false

    init {
        val camera = AVCaptureDevice.defaultDeviceWithMediaType(AVMediaTypeVideo!!)
        if (camera != null) {
            val input = AVCaptureDeviceInput(device = camera, error = null)
            if (session.canAddInput(input)) session.addInput(input)
            val output = AVCaptureMetadataOutput()
            if (session.canAddOutput(output)) {
                session.addOutput(output)
                output.setMetadataObjectsDelegate(this, dispatch_get_main_queue())
                output.metadataObjectTypes = types
            }
        }
        preview.videoGravity = AVLayerVideoGravityResizeAspectFill!!
        layer.addSublayer(preview)
        dispatch_async(dispatch_get_global_queue(DISPATCH_QUEUE_PRIORITY_DEFAULT.convert(), 0u)) { session.startRunning() }
    }

    override fun layoutSubviews() {
        super.layoutSubviews()
        preview.frame = bounds
    }

    override fun captureOutput(output: AVCaptureOutput, didOutputMetadataObjects: List<*>, fromConnection: AVCaptureConnection) {
        if (done) return
        val text = didOutputMetadataObjects.firstNotNullOfOrNull { (it as? AVMetadataMachineReadableCodeObject)?.stringValue } ?: return
        done = true
        stop()
        onScanned(text)
    }

    fun stop() {
        dispatch_async(dispatch_get_global_queue(DISPATCH_QUEUE_PRIORITY_DEFAULT.convert(), 0u)) { session.stopRunning() }
    }
}

/** Hands VisionKit's scan over as JPEG pages. */
private class ScanDelegate : NSObject(), VNDocumentCameraViewControllerDelegateProtocol {
    var onPages: (List<Upload>) -> Unit = {}

    override fun documentCameraViewController(controller: VNDocumentCameraViewController, didFinishWithScan: VNDocumentCameraScan) {
        val day = today()
        val pages = (0 until didFinishWithScan.pageCount.toInt()).mapNotNull { i ->
            val data = UIImageJPEGRepresentation(didFinishWithScan.imageOfPageAtIndex(i.convert()), 0.85) ?: return@mapNotNull null
            Upload(if (i == 0) "scan-$day.jpg" else "scan-$day-${i + 1}.jpg", "image/jpeg", data.toByteArray())
        }
        controller.dismissViewControllerAnimated(true, null)
        if (pages.isNotEmpty()) onPages(pages)
    }

    override fun documentCameraViewControllerDidCancel(controller: VNDocumentCameraViewController) {
        controller.dismissViewControllerAnimated(true, null)
    }

    override fun documentCameraViewController(controller: VNDocumentCameraViewController, didFailWithError: platform.Foundation.NSError) {
        controller.dismissViewControllerAnimated(true, null)
    }
}

private fun today(): String = NSDateFormatter().apply { dateFormat = "yyyy-MM-dd" }.stringFromDate(NSDate())

@Composable
actual fun rememberDocumentScanner(onPages: (List<Upload>) -> Unit, onUnavailable: () -> Unit): () -> Unit {
    val pages by rememberUpdatedState(onPages)
    val unavailable by rememberUpdatedState(onUnavailable)
    // The controller holds its delegate weakly: it lives here.
    val delegate = remember { ScanDelegate() }
    return remember(delegate) {
        {
            val top = topViewController()
            if (top == null || !UIImagePickerController.isSourceTypeAvailable(UIImagePickerControllerSourceType.UIImagePickerControllerSourceTypeCamera)) {
                unavailable()
            } else {
                delegate.onPages = { pages(it) }
                val controller = VNDocumentCameraViewController()
                controller.delegate = delegate
                top.presentViewController(controller, animated = true, completion = null)
            }
        }
    }
}

/** Hands the picked files over, images other than JPEG and PNG (such as HEIC) turned into JPEG. */
private class PickDelegate : NSObject(), UIDocumentPickerDelegateProtocol {
    var onFiles: (List<Upload>) -> Unit = {}

    override fun documentPicker(controller: UIDocumentPickerViewController, didPickDocumentsAtURLs: List<*>) {
        val files = didPickDocumentsAtURLs.mapNotNull { (it as? NSURL)?.let(::upload) }
        if (files.isNotEmpty()) onFiles(files)
    }

    private fun upload(url: NSURL): Upload? {
        val name = url.lastPathComponent ?: "document"
        val data = NSData.dataWithContentsOfURL(url) ?: return null
        return when (name.substringAfterLast('.', "").lowercase()) {
            "pdf" -> Upload(name, "application/pdf", data.toByteArray())
            "png" -> Upload(name, "image/png", data.toByteArray())
            "jpg", "jpeg" -> Upload(name, "image/jpeg", data.toByteArray())
            else -> {
                val image = UIImage.imageWithData(data) ?: return null
                val jpeg = UIImageJPEGRepresentation(image, 0.85) ?: return null
                Upload(name.substringBeforeLast('.') + ".jpg", "image/jpeg", jpeg.toByteArray())
            }
        }
    }
}

@Composable
actual fun rememberFilePicker(onFiles: (List<Upload>) -> Unit): () -> Unit {
    val files by rememberUpdatedState(onFiles)
    val delegate = remember { PickDelegate() }
    return remember(delegate) {
        {
            delegate.onFiles = { files(it) }
            val picker = UIDocumentPickerViewController(forOpeningContentTypes = listOf(UTTypePDF, UTTypeImage), asCopy = true)
            picker.allowsMultipleSelection = true
            picker.delegate = delegate
            topViewController()?.presentViewController(picker, animated = true, completion = null)
        }
    }
}

/** Shows the login sheet over the app's window. */
private class AnchorProvider : NSObject(), ASWebAuthenticationPresentationContextProvidingProtocol {
    override fun presentationAnchorForWebAuthenticationSession(session: ASWebAuthenticationSession): ASPresentationAnchor =
        UIApplication.sharedApplication.keyWindow ?: UIWindow()
}

@Composable
actual fun rememberBrowser(onRedirect: (String) -> Unit): (url: String) -> Unit {
    val redirect by rememberUpdatedState(onRedirect)
    val anchor = remember { AnchorProvider() }
    // The session must stay referenced while the sheet is open.
    val holder = remember { arrayOfNulls<ASWebAuthenticationSession>(1) }
    return remember(anchor) {
        { url ->
            val session = ASWebAuthenticationSession(NSURL(string = url), "commerceos") { callback: NSURL?, _: platform.Foundation.NSError? ->
                val link = callback?.absoluteString
                dispatch_async(dispatch_get_main_queue()) {
                    holder[0] = null
                    // No callback: the user closed the sheet -- the same as Cancel on the page.
                    redirect(link ?: AuthRedirect.CANCELLED)
                }
            }
            session.presentationContextProvider = anchor
            holder[0] = session
            session.start()
        }
    }
}
