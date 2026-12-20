package com.commerceos.mobile.ui

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import com.commerceos.mobile.i18n.En
import com.commerceos.mobile.i18n.Texts

/** CommerceOS's colours, from the admin's "Ticket Wallet" look (frontend/src/index.css). */
object Brand {
    val Navy = Color(0xFF14284B)
    val Ink = Color(0xFF0F1D3A)
    val Ink3 = Color(0xFF46516C)
    val Canvas = Color(0xFFEEF0F3)
    val Danger = Color(0xFFC42B2B)
    val Warning = Color(0xFF9A5B0A)
    val Success = Color(0xFF1E7A46)
    val Figure = Color(0xFF4B2E83)
    /** The navy's light tint: selected chips, icon tiles. */
    val NavyTint = Color(0xFFDCE3F0)
    val WarningTint = Color(0xFFFFF1DB)
    val DangerTint = Color(0xFFFDECEC)
    val SuccessTint = Color(0xFFE3F3EA)
}

private val Light = lightColorScheme(
    primary = Brand.Navy,
    onPrimary = Color.White,
    primaryContainer = Color(0xFFDCE3F0),
    onPrimaryContainer = Brand.Ink,
    secondary = Brand.Figure,
    secondaryContainer = Brand.NavyTint,
    onSecondaryContainer = Brand.Ink,
    error = Brand.Danger,
    background = Brand.Canvas,
    surface = Brand.Canvas,
    surfaceContainer = Color.White,
    surfaceContainerLow = Color.White,
    surfaceContainerHigh = Color.White,
    surfaceContainerHighest = Color(0xFFE6E9EF),
    surfaceVariant = Color(0xFFE6E9EF),
    onSurface = Brand.Ink,
    onSurfaceVariant = Brand.Ink3,
    outline = Color(0xFFD8DCE3),
)

private val Dark = darkColorScheme(
    primary = Color(0xFF9DB6FF),
    onPrimary = Color(0xFF0A1224),
    primaryContainer = Color(0xFF2E4F9C),
    onPrimaryContainer = Color.White,
    secondary = Color(0xFFC6B3F0),
    secondaryContainer = Color(0xFF2E4F9C),
    onSecondaryContainer = Color.White,
    error = Color(0xFFFF8A80),
    background = Color(0xFF0A1224),
    surface = Color(0xFF0A1224),
    surfaceContainer = Color(0xFF142140),
    surfaceContainerLow = Color(0xFF142140),
    surfaceContainerHigh = Color(0xFF1A2849),
    surfaceContainerHighest = Color(0xFF223258),
    surfaceVariant = Color(0xFF223258),
    onSurface = Color(0xFFEEF1F8),
    onSurfaceVariant = Color(0xFFA3AECA),
    outline = Color(0xFF263A63),
)

val LocalTexts = staticCompositionLocalOf<Texts> { En }

@Composable
fun CommerceTheme(content: @Composable () -> Unit) {
    MaterialTheme(colorScheme = if (isSystemInDarkTheme()) Dark else Light, content = content)
}
