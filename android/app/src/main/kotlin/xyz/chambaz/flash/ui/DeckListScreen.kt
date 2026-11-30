package xyz.chambaz.flash.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.ShowChart
import androidx.compose.material3.*
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import xyz.chambaz.flash.model.DeckItem

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun DeckListScreen(
    decks: List<DeckItem>,
    isRefreshing: Boolean,
    onRefresh: () -> Unit,
    onDeckSelected: (DeckItem) -> Unit,
    onStats: () -> Unit,
    onSettings: () -> Unit,
) {
    val scheme = MaterialTheme.colorScheme
    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(scheme.background)
            .statusBarsPadding()
            .navigationBarsPadding(),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = Space.s4, end = Space.s2, top = Space.s3),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                "Flash",
                style = MaterialTheme.typography.headlineMedium,
                color = scheme.onBackground,
                modifier = Modifier.weight(1f),
            )
            IconButton(onClick = onStats) {
                Icon(Icons.Outlined.ShowChart, contentDescription = "Stats", tint = Ink.secondary)
            }
            IconButton(onClick = onSettings) {
                Icon(Icons.Outlined.Settings, contentDescription = "Settings", tint = Ink.secondary)
            }
        }

        PullToRefreshBox(
            isRefreshing = isRefreshing,
            onRefresh = onRefresh,
            modifier = Modifier.fillMaxSize(),
        ) {
            if (decks.isEmpty() && !isRefreshing) {
                Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                    Text("No decks on server", style = MaterialTheme.typography.bodyMedium, color = Ink.tertiary)
                }
            } else {
                LazyColumn(modifier = Modifier.fillMaxSize()) {
                    itemsIndexed(decks) { i, deck ->
                        if (i > 0) {
                            HorizontalDivider(
                                modifier = Modifier.padding(horizontal = Space.s4),
                                thickness = 1.dp,
                                color = scheme.onBackground.copy(alpha = 0.10f),
                            )
                        }
                        DeckRow(deck, onClick = { onDeckSelected(deck) })
                    }
                }
            }
        }
    }
}

/**
 * A deck row: the name and the number due on the right, always the same
 * height. The accent means "act now"; zero fades out.
 */
@Composable
private fun DeckRow(deck: DeckItem, onClick: () -> Unit) {
    val scheme = MaterialTheme.colorScheme
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .heightIn(min = 72.dp)
            .padding(horizontal = Space.s4, vertical = Space.s3),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            deck.name,
            style = MaterialTheme.typography.titleLarge,
            color = scheme.onBackground,
            modifier = Modifier.weight(1f),
        )
        Text(
            "${deck.due}",
            style = MaterialTheme.typography.titleLarge.copy(fontWeight = FontWeight.SemiBold, fontFeatureSettings = "tnum"),
            color = if (deck.due > 0) CurrentAccent else Ink.faint,
        )
    }
}
