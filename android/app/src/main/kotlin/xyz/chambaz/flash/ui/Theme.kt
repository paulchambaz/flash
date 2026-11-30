package xyz.chambaz.flash.ui

import android.app.Activity
import android.content.ContextWrapper
import android.graphics.drawable.ColorDrawable
import android.os.Build
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalView
import androidx.core.view.WindowCompat
import androidx.compose.ui.text.ExperimentalTextApi
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontVariation
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import xyz.chambaz.flash.R

/** Spacing scale: every margin in the app is one of these. */
object Space {
    val s1 = 4.dp
    val s2 = 8.dp
    val s3 = 16.dp
    val s4 = 24.dp
    val s5 = 32.dp
}

@OptIn(ExperimentalTextApi::class)
private fun inter(weight: Int) = Font(
    R.font.inter,
    weight = FontWeight(weight),
    variationSettings = FontVariation.Settings(FontVariation.weight(weight)),
)

val InterFamily = FontFamily(inter(400), inter(500), inter(600), inter(700))

private fun style(
    size: Int,
    line: Int,
    weight: Int,
    tracking: Float = 0f,
    tabular: Boolean = false,
) = TextStyle(
    fontFamily = InterFamily,
    fontWeight = FontWeight(weight),
    fontSize = size.sp,
    lineHeight = line.sp,
    letterSpacing = tracking.sp,
    fontFeatureSettings = if (tabular) "tnum" else null,
)

/** One reading scale, used by every screen. Bold (700) is only for figures. */
val FlashTypography = Typography(
    displayLarge = style(48, 56, 700),
    displayMedium = style(40, 48, 700),
    displaySmall = style(28, 34, 500, tabular = true), // big figures
    headlineLarge = style(32, 40, 600, tracking = -0.4f), // the concept
    headlineMedium = style(28, 34, 600, tracking = -0.5f), // screen titles
    headlineSmall = style(24, 30, 600),
    titleLarge = style(20, 28, 500),
    titleMedium = style(16, 24, 500),
    titleSmall = style(14, 20, 500),
    bodyLarge = style(18, 27, 400), // reading text
    bodyMedium = style(17, 26, 400),
    bodySmall = style(13, 18, 400, tabular = true), // captions and counts
    labelLarge = style(15, 20, 600),
    labelMedium = style(13, 18, 400, tabular = true),
    labelSmall = style(11, 14, 600, tracking = 1.2f), // eyebrow
)

/** The answer line: a little larger than reading text. */
val AnswerStyle = style(22, 30, 400)

/** Four levels of ink on the background: primary is onBackground itself. */
object Ink {
    val secondary: Color @Composable @ReadOnlyComposable get() = MaterialTheme.colorScheme.onBackground.copy(alpha = 0.70f)
    val tertiary: Color @Composable @ReadOnlyComposable get() = MaterialTheme.colorScheme.onBackground.copy(alpha = 0.55f)
    val faint: Color @Composable @ReadOnlyComposable get() = MaterialTheme.colorScheme.onBackground.copy(alpha = 0.22f)
}

/** Text color that stays readable on top of this accent. */
fun Color.onAccent(): Color = if (luminance() > 0.4f) Color(0xFF0B0B0B) else Color.White

val LocalAccent = staticCompositionLocalOf { Color(0xFF5A83E9) }

val CurrentAccent: Color
    @Composable
    @ReadOnlyComposable
    get() = LocalAccent.current

/** Success green and the text color that sits on success/error badges. */
val LocalSuccess = staticCompositionLocalOf { Color(0xFF5FCF8A) }
val LocalOnBadge = staticCompositionLocalOf { Color(0xFF0B0B0B) }

val CurrentSuccess: Color
    @Composable
    @ReadOnlyComposable
    get() = LocalSuccess.current

val CurrentOnBadge: Color
    @Composable
    @ReadOnlyComposable
    get() = LocalOnBadge.current

/** Red for text on the app background: lighter than the scheme's error on dark themes. */
val LocalErrorText = staticCompositionLocalOf { Color(0xFFEF7B7B) }

val CurrentErrorText: Color
    @Composable
    @ReadOnlyComposable
    get() = LocalErrorText.current

val accentColors = listOf(
    Color(0xFFD5632A),
    Color(0xFFC67200),
    Color(0xFF719905),
    Color(0xFF07A459),
    Color(0xFF00A387),
    Color(0xFF0099CB),
    Color(0xFF5A83E9),
    Color(0xFF9570DC),
    Color(0xFFC45EAA),
)

@Composable
fun FlashTheme(theme: String = "black", accentIndex: Int = 6, content: @Composable () -> Unit) {
    val accent = accentColors.getOrElse(accentIndex) { accentColors[6] }
    val colors = when (theme) {
        "dark" -> darkColorScheme(
            primary = accent,
            onPrimary = Color.White,
            secondary = accent,
            onSecondary = Color.White,
            background = Color(0xFF222222),
            onBackground = Color(0xFFEBEBEB),
            surface = Color(0xFF2E2E2E),
            onSurface = Color.White,
            surfaceVariant = Color(0xFF2B2B2B),
            onSurfaceVariant = Color(0xFFAAAAAA),
            surfaceTint = Color.Transparent,
            outline = Color(0xFF555555),
            outlineVariant = Color(0xFF333333),
            error = Color(0xFFC1454F),
            onError = Color.White,
        )
        "light" -> lightColorScheme(
            primary = accent,
            onPrimary = Color.White,
            secondary = accent,
            onSecondary = Color.White,
            background = Color.White,
            onBackground = Color(0xFF111111),
            surface = Color(0xFFF0F0F0),
            onSurface = Color(0xFF111111),
            surfaceVariant = Color(0xFFE5E5E5),
            onSurfaceVariant = Color(0xFF666666),
            surfaceTint = Color.Transparent,
            outline = Color(0xFF999999),
            outlineVariant = Color(0xFFCCCCCC),
            error = Color(0xFFC1454F),
            onError = Color.White,
        )
        else -> darkColorScheme(
            primary = accent,
            onPrimary = Color.White,
            secondary = accent,
            onSecondary = Color.White,
            background = Color.Black,
            onBackground = Color(0xFFEBEBEB),
            surface = Color(0xFF111111),
            onSurface = Color.White,
            surfaceVariant = Color(0xFF1A1A1A),
            onSurfaceVariant = Color(0xFFBBBBBB),
            surfaceTint = Color.Transparent,
            outline = Color(0xFF444444),
            outlineVariant = Color(0xFF222222),
            error = Color(0xFFC1454F),
            onError = Color.White,
        )
    }
    val light = theme == "light"

    // The system bars take the screen's color, and their icons follow its brightness.
    val view = LocalView.current
    if (!view.isInEditMode) {
        SideEffect {
            var ctx = view.context
            while (ctx is ContextWrapper && ctx !is Activity) ctx = ctx.baseContext
            val window = (ctx as? Activity)?.window ?: return@SideEffect
            window.setBackgroundDrawable(ColorDrawable(colors.background.toArgb()))
            window.statusBarColor = android.graphics.Color.TRANSPARENT
            window.navigationBarColor = android.graphics.Color.TRANSPARENT
            if (Build.VERSION.SDK_INT >= 29) window.isNavigationBarContrastEnforced = false
            val controller = WindowCompat.getInsetsController(window, view)
            controller.isAppearanceLightStatusBars = light
            controller.isAppearanceLightNavigationBars = light
        }
    }
    CompositionLocalProvider(
        LocalAccent provides accent,
        LocalSuccess provides (if (light) Color(0xFF1A7F37) else Color(0xFF5FCF8A)),
        LocalErrorText provides (if (light) Color(0xFFC1454F) else Color(0xFFEF7B7B)),
        LocalOnBadge provides (if (light) Color.White else Color(0xFF0B0B0B)),
    ) {
        MaterialTheme(colorScheme = colors, typography = FlashTypography, content = content)
    }
}
