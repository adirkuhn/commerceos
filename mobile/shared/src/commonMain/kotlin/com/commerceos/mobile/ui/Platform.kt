package com.commerceos.mobile.ui

import androidx.compose.runtime.Composable
import com.commerceos.mobile.api.Upload

/** The camera reading a QR code; the first one read is handed over. Android: CameraX + ML Kit; iOS: AVFoundation. */
@Composable
expect fun QrScanner(onScanned: (String) -> Unit, onCancel: () -> Unit)

/**
 * The system document scanner (Android: ML Kit; iOS: VisionKit). Returns a
 * function that opens it; [onPages] gets the pages as JPEGs, [onUnavailable]
 * runs when the phone has no scanner.
 */
@Composable
expect fun rememberDocumentScanner(onPages: (List<Upload>) -> Unit, onUnavailable: () -> Unit): () -> Unit

/** The system file picker for PDFs and images; returns a function that opens it. */
@Composable
expect fun rememberFilePicker(onFiles: (List<Upload>) -> Unit): () -> Unit

/**
 * Opens a login page in the system browser (Android Custom Tab, iOS
 * ASWebAuthenticationSession). [onRedirect] gets the commerceos://auth link
 * it comes back with where the platform hands it over directly (iOS); on
 * Android it arrives as a link the activity opens.
 */
@Composable
expect fun rememberBrowser(onRedirect: (String) -> Unit): (url: String) -> Unit
