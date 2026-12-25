package com.easyzt.android.ui.theme

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

val BgDark = Color(0xFF0B1018)
val SurfaceDark = Color(0xFF121925)
val SurfaceVariantDark = Color(0xFF182233)
val PrimaryBlue = Color(0xFF3B82F6)
val AccentCyan = Color(0xFF06B6D4)
val SuccessGreen = Color(0xFF10B981)
val WarningAmber = Color(0xFFF59E0B)
val DangerRed = Color(0xFFEF4444)

private val EasyZtColorScheme = darkColorScheme(
    primary = PrimaryBlue,
    secondary = AccentCyan,
    background = BgDark,
    surface = SurfaceDark,
    surfaceVariant = SurfaceVariantDark,
    onPrimary = Color.White,
    onBackground = Color(0xFFE6EDF7),
    onSurface = Color(0xFFE6EDF7),
    onSurfaceVariant = Color(0xFF8EA0BA),
    error = DangerRed
)

@Composable
fun EasyZtTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = EasyZtColorScheme,
        content = content
    )
}
