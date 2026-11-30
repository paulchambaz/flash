package xyz.chambaz.flash.ui

import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.ArrowUpward
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import xyz.chambaz.flash.model.CardState
import xyz.chambaz.flash.model.EvaluateResult
import xyz.chambaz.flash.model.NextCard
import java.time.Duration
import java.time.ZonedDateTime
import java.time.format.DateTimeFormatter

enum class StudyState { Question, Evaluating, Result }

@Composable
fun StudyScreen(
    deckName: String,
    next: NextCard?,
    questionKey: Int,
    state: StudyState,
    result: EvaluateResult?,
    error: String?,
    submittedAnswer: String,
    threshold: Float,
    onSubmit: (answer: String) -> Unit,
    onContinue: () -> Unit,
    onBack: () -> Unit,
) {
    BackHandler { onBack() }

    val card = next?.card

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.background)
            .statusBarsPadding()
            .navigationBarsPadding()
            .padding(horizontal = Space.s4),
    ) {
        // The counts only matter while asking; they are noise next to a verdict.
        HeaderLine(if (state == StudyState.Result) null else deckName, if (state == StudyState.Result) null else next)

        if (card == null || next == null) {
            if (error != null) {
                Spacer(Modifier.height(Space.s5))
                Text("Error: $error", style = MaterialTheme.typography.bodyLarge, color = CurrentErrorText)
                Spacer(Modifier.height(Space.s3))
                ContinueButton("Retry", onContinue)
            }
            return@Column
        }

        // Question and Evaluating are one composition, so the field keeps focus
        // (and the keyboard stays open) while the answer is being graded.
        AnimatedContent(
            targetState = state == StudyState.Result,
            modifier = Modifier.weight(1f),
            transitionSpec = { fadeIn(tween(150)) togetherWith fadeOut(tween(150)) },
            label = "study-state",
        ) { showResult ->
            if (showResult) {
                ResultContent(
                    card = card,
                    result = result,
                    error = error,
                    submittedAnswer = submittedAnswer,
                    threshold = threshold,
                    onContinue = onContinue,
                )
            } else {
                key(questionKey) {
                    AskContent(
                        card = card,
                        criterion = next.criterion,
                        busy = state == StudyState.Evaluating,
                        initialAnswer = submittedAnswer,
                        onSubmit = onSubmit,
                    )
                }
            }
        }
    }
}

/** The deck on the left, the counts that are not zero on the right; both quiet. */
@Composable
private fun HeaderLine(deckName: String?, next: NextCard?) {
    val counts = next?.counts
    val text = when {
        next == null || counts == null -> ""
        next.isEarlyReview -> "early review"
        else -> listOf(
            counts.new to "new",
            counts.learning to "learning",
            counts.due to "due",
        ).filter { it.first > 0 }.joinToString("   ") { "${it.first} ${it.second}" }
    }
    Row(
        modifier = Modifier.fillMaxWidth().padding(top = Space.s3).heightIn(min = 24.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            deckName.orEmpty(),
            style = MaterialTheme.typography.titleSmall,
            color = Ink.secondary,
            maxLines = 1,
            overflow = androidx.compose.ui.text.style.TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        Spacer(Modifier.width(Space.s3))
        Text(text, style = MaterialTheme.typography.labelMedium, color = Ink.tertiary, maxLines = 1)
    }
}

/** Eyebrow, concept and answer line as one group anchored above the keyboard. */
@Composable
private fun AskContent(
    card: CardState,
    criterion: Int,
    busy: Boolean,
    initialAnswer: String,
    onSubmit: (String) -> Unit,
) {
    // Evaluating on first composition only happens in previews; in the app the
    // field is already holding the typed answer when grading starts.
    var answer by remember { mutableStateOf(if (busy) initialAnswer else "") }

    Column(modifier = Modifier.fillMaxSize().imePadding()) {
        Spacer(Modifier.weight(1f))
        Eyebrow(card, criterion)
        Spacer(Modifier.height(12.dp))
        Text(
            card.concept,
            style = MaterialTheme.typography.headlineLarge,
            color = MaterialTheme.colorScheme.onBackground,
        )
        Spacer(Modifier.height(Space.s4))
        AnswerLine(
            answer = answer,
            onChange = { answer = it },
            busy = busy,
            onSubmit = { onSubmit(answer) },
        )
        Spacer(Modifier.height(Space.s4))
    }
}

/** Stage of the card: one short segment per acquisition step, then the word. */
@Composable
private fun Eyebrow(card: CardState, criterion: Int) {
    val acquiring = (card.phase == 1 || card.phase == 3) && criterion > 0
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(Space.s2)) {
        if (acquiring) {
            val filled = card.step.coerceIn(0, criterion)
            Row(horizontalArrangement = Arrangement.spacedBy(3.dp)) {
                repeat(criterion) { i ->
                    Box(
                        modifier = Modifier
                            .size(width = 14.dp, height = 3.dp)
                            .clip(RoundedCornerShape(2.dp))
                            .background(if (i < filled) CurrentAccent else Ink.faint),
                    )
                }
            }
        }
        Text(
            when (card.phase) {
                1 -> "LEARNING"
                3 -> "RELEARNING"
                2 -> "REVIEW"
                else -> "NEW"
            },
            style = MaterialTheme.typography.labelSmall,
            color = Ink.tertiary,
        )
    }
}

/**
 * A bare answer line: no box, a hairline underneath, and a round send button
 * that only appears once there is something to send. Enter sends too.
 */
@Composable
private fun AnswerLine(
    answer: String,
    onChange: (String) -> Unit,
    busy: Boolean,
    onSubmit: () -> Unit,
) {
    val focus = remember { FocusRequester() }
    var focused by remember { mutableStateOf(false) }
    val canSend = answer.isNotBlank() && !busy
    val accent = CurrentAccent

    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }

    Row(verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(Space.s3)) {
        Column(modifier = Modifier.weight(1f)) {
            BasicTextField(
                value = answer,
                onValueChange = { if (!busy) onChange(it) },
                readOnly = busy,
                maxLines = 6,
                textStyle = AnswerStyle.copy(
                    color = MaterialTheme.colorScheme.onBackground,
                ),
                cursorBrush = SolidColor(accent),
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                keyboardActions = KeyboardActions(onSend = { if (canSend) onSubmit() }),
                modifier = Modifier
                    .fillMaxWidth()
                    .focusRequester(focus)
                    .onFocusChanged { focused = it.isFocused },
                decorationBox = { inner ->
                    Box(modifier = Modifier.padding(bottom = Space.s2)) {
                        if (answer.isEmpty()) {
                            Text("Answer", style = AnswerStyle, color = Ink.faint)
                        }
                        inner()
                    }
                },
            )
            val active = focused && answer.isNotEmpty() && !busy
            if (busy) {
                // The underline itself shows that the answer is being graded.
                LinearProgressIndicator(
                    modifier = Modifier.fillMaxWidth().height(2.dp),
                    color = accent,
                    trackColor = Ink.faint,
                )
            } else {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(if (active) 1.5.dp else 1.dp)
                        .background(if (active) accent else Ink.faint),
                )
            }
        }
        Box(modifier = Modifier.size(40.dp), contentAlignment = Alignment.Center) {
            if (!busy) {
                androidx.compose.animation.AnimatedVisibility(
                    visible = canSend,
                    enter = fadeIn(tween(120)) + scaleIn(tween(120), initialScale = 0.8f),
                    exit = fadeOut(tween(120)) + scaleOut(tween(120), targetScale = 0.8f),
                ) {
                    FilledIconButton(
                        onClick = onSubmit,
                        modifier = Modifier.size(40.dp),
                        colors = IconButtonDefaults.filledIconButtonColors(
                            containerColor = accent,
                            contentColor = accent.onAccent(),
                        ),
                    ) {
                        Icon(Icons.Filled.ArrowUpward, contentDescription = "Submit", modifier = Modifier.size(18.dp))
                    }
                }
            }
        }
    }
}

@Composable
private fun ResultContent(
    card: CardState,
    result: EvaluateResult?,
    error: String?,
    submittedAnswer: String,
    threshold: Float,
    onContinue: () -> Unit,
) {
    val scheme = MaterialTheme.colorScheme
    Column(modifier = Modifier.fillMaxSize()) {
        Column(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth()
                .verticalScroll(rememberScrollState()),
        ) {
            Spacer(Modifier.height(Space.s5))
            Text(card.concept, style = MaterialTheme.typography.titleLarge, color = scheme.onBackground)
            Spacer(Modifier.height(Space.s4))

            if (error != null) {
                VerdictRow(CurrentErrorText, "Could not grade", error)
            } else if (result != null) {
                VerdictRow(
                    color = if (result.correct) CurrentSuccess else CurrentErrorText,
                    title = if (result.correct) "Correct" else "Missed",
                    caption = if (result.reshowInSession) "again in 2 cards"
                    else "next review in ${formatInterval(result.nextDue)}",
                )
            }

            Spacer(Modifier.height(Space.s5))
            if (error == null && submittedAnswer.isNotBlank()) {
                SectionLabel("You")
                Spacer(Modifier.height(Space.s2))
                Text(
                    submittedAnswer,
                    style = MaterialTheme.typography.bodyMedium,
                    color = Ink.secondary,
                )
                HorizontalDivider(
                    modifier = Modifier.padding(vertical = Space.s4),
                    thickness = 1.dp,
                    color = Ink.faint,
                )
            }
            SectionLabel("Reference")
            Spacer(Modifier.height(Space.s2))
            ReferenceView(
                reference = card.reference,
                userAnswer = submittedAnswer,
                threshold = threshold.toDouble(),
                modifier = Modifier.fillMaxWidth(),
            )
            Spacer(Modifier.height(Space.s3))
        }

        ContinueButton("Continue", onContinue)
        Spacer(Modifier.height(Space.s3))
    }
}

/** A short bar in the verdict color, the verdict in words, and a quiet caption. */
@Composable
private fun VerdictRow(color: Color, title: String, caption: String) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Box(modifier = Modifier.size(width = 4.dp, height = 40.dp).clip(RoundedCornerShape(2.dp)).background(color))
        Spacer(Modifier.width(Space.s3))
        Column {
            Text(
                title,
                style = MaterialTheme.typography.titleLarge.copy(fontWeight = FontWeight.SemiBold, fontSize = 22.sp),
                color = color,
            )
            Text(caption, style = MaterialTheme.typography.labelMedium, color = Ink.secondary)
        }
    }
}

@Composable
private fun ContinueButton(text: String, onClick: () -> Unit) {
    val accent = CurrentAccent
    Button(
        onClick = onClick,
        shape = RoundedCornerShape(14.dp),
        modifier = Modifier.fillMaxWidth().height(48.dp),
        colors = ButtonDefaults.buttonColors(containerColor = accent, contentColor = accent.onAccent()),
    ) {
        Text(text, style = MaterialTheme.typography.labelLarge)
    }
}

@Composable
private fun SectionLabel(text: String) {
    Text(text, style = MaterialTheme.typography.labelMedium, color = Ink.tertiary)
}

/** Short relative time until [iso]: "3 min", "5 h", "1 day", "12 days", "3 months". */
private fun formatInterval(iso: String): String {
    return try {
        val dt = ZonedDateTime.parse(iso, DateTimeFormatter.ISO_DATE_TIME)
        val mins = Duration.between(ZonedDateTime.now(), dt).toMinutes().coerceAtLeast(1)
        val days = mins / 1440.0
        when {
            mins < 60 -> "$mins min"
            mins < 1440 -> "${mins / 60} h"
            days < 1.5 -> "1 day"
            days < 60 -> "${Math.round(days)} days"
            else -> "${Math.round(days / 30)} months"
        }
    } catch (_: Exception) {
        iso
    }
}
