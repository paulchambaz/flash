package xyz.chambaz.flash

import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.appcompat.app.AppCompatActivity
import androidx.compose.runtime.*
import androidx.core.view.WindowCompat
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.coroutines.launch
import xyz.chambaz.flash.api.FlashApi
import xyz.chambaz.flash.model.DayActivity
import xyz.chambaz.flash.model.DeckItem
import xyz.chambaz.flash.model.EvaluateResult
import xyz.chambaz.flash.model.NextCard
import xyz.chambaz.flash.store.Store
import xyz.chambaz.flash.ui.*

enum class Screen { Login, Settings, DeckList, Study, Stats }

class MainActivity : AppCompatActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        WindowCompat.setDecorFitsSystemWindows(window, false)

        val store = Store(this)

        setContent {
            var theme by remember { mutableStateOf(store.loadTheme()) }
            var accentIndex by remember { mutableIntStateOf(store.loadAccentIndex()) }

            FlashTheme(theme = theme, accentIndex = accentIndex) {
                val scope = rememberCoroutineScope()

                var screen by remember { mutableStateOf(if (store.hasConfig()) Screen.DeckList else Screen.Login) }

                var decks by remember { mutableStateOf<List<DeckItem>>(store.loadCachedDecks()) }
                var isRefreshing by remember { mutableStateOf(false) }

                var studyDeck by remember { mutableStateOf("") }
                var current by remember { mutableStateOf<NextCard?>(null) }
                // Bumped for every new question, so the answer field resets even
                // when the same card comes back.
                var questionKey by remember { mutableIntStateOf(0) }
                var studyState by remember { mutableStateOf(StudyState.Question) }
                var evalResult by remember { mutableStateOf<EvaluateResult?>(null) }
                var evalError by remember { mutableStateOf<String?>(null) }
                var submittedAnswer by remember { mutableStateOf("") }

                var activity by remember { mutableStateOf<List<DayActivity>>(emptyList()) }
                var isLoadingActivity by remember { mutableStateOf(false) }

                fun api() = FlashApi(store.baseUrl(), store.loadToken())

                fun loadDecks(showIndicator: Boolean = false) {
                    scope.launch {
                        if (showIndicator) isRefreshing = true
                        try {
                            val fetched = withContext(Dispatchers.IO) { api().listDecks() }
                            decks = fetched
                            store.saveDecks(fetched)
                        } catch (_: Exception) {}
                        isRefreshing = false
                    }
                }

                LaunchedEffect(screen) {
                    when (screen) {
                        Screen.DeckList -> loadDecks(showIndicator = false)
                        Screen.Stats -> {
                            isLoadingActivity = true
                            try {
                                activity = withContext(Dispatchers.IO) { api().activity() }
                            } catch (_: Exception) {}
                            isLoadingActivity = false
                        }
                        else -> {}
                    }
                }

                // The server decides what comes next; the session never runs dry,
                // it continues with early reviews until the user leaves.
                suspend fun loadNext(): Boolean {
                    return try {
                        val n = withContext(Dispatchers.IO) { api().next(studyDeck) }
                        if (n.card == null) return false
                        current = n
                        questionKey++
                        studyState = StudyState.Question
                        evalResult = null
                        evalError = null
                        true
                    } catch (e: Exception) {
                        evalError = "Error: ${e.message}"
                        studyState = StudyState.Result
                        false
                    }
                }

                fun startStudy(deck: DeckItem) {
                    scope.launch {
                        studyDeck = deck.name
                        current = null
                        if (loadNext()) screen = Screen.Study
                    }
                }

                fun submitAnswer(answer: String) {
                    val card = current?.card ?: return
                    submittedAnswer = answer
                    studyState = StudyState.Evaluating
                    evalResult = null
                    evalError = null
                    scope.launch {
                        try {
                            evalResult = withContext(Dispatchers.IO) {
                                api().evaluate(studyDeck, card.id, answer, store.loadThreshold())
                            }
                        } catch (e: Exception) {
                            evalError = "Error: ${e.message}"
                        }
                        studyState = StudyState.Result
                    }
                }

                fun continueStudy() {
                    scope.launch { loadNext() }
                }

                when (screen) {
                    Screen.Login -> LoginScreen(
                        onConnect = { url, token ->
                            val testApi = FlashApi(url.trimEnd('/'), token)
                            withContext(Dispatchers.IO) { testApi.listDecks() }
                            store.saveUrl(url.trimEnd('/'))
                            store.saveToken(token)
                            screen = Screen.DeckList
                        },
                    )
                    Screen.Settings -> SettingsScreen(
                        initialUrl = store.loadUrl(),
                        initialToken = store.loadToken(),
                        initialTheme = theme,
                        initialAccentIndex = accentIndex,
                        initialThreshold = store.loadThreshold(),
                        onBack = { screen = Screen.DeckList },
                        onSave = { url, token ->
                            val testApi = FlashApi(url.trimEnd('/'), token)
                            withContext(Dispatchers.IO) { testApi.listDecks() }
                            store.saveUrl(url.trimEnd('/'))
                            store.saveToken(token)
                        },
                        onThemeChange = { t -> theme = t; store.saveTheme(t) },
                        onAccentChange = { i -> accentIndex = i; store.saveAccentIndex(i) },
                        onThresholdChange = { store.saveThreshold(it) },
                    )
                    Screen.DeckList -> DeckListScreen(
                        decks = decks,
                        isRefreshing = isRefreshing,
                        onRefresh = { loadDecks(showIndicator = true) },
                        onDeckSelected = { startStudy(it) },
                        onStats = { screen = Screen.Stats },
                        onSettings = { screen = Screen.Settings },
                    )
                    Screen.Study -> StudyScreen(
                        deckName = studyDeck,
                        next = current,
                        questionKey = questionKey,
                        state = studyState,
                        result = evalResult,
                        error = evalError,
                        submittedAnswer = submittedAnswer,
                        threshold = store.loadThreshold(),
                        onSubmit = { submitAnswer(it) },
                        onContinue = { continueStudy() },
                        onBack = { screen = Screen.DeckList },
                    )
                    Screen.Stats -> StatsScreen(
                        activity = activity,
                        isLoading = isLoadingActivity,
                        onBack = { screen = Screen.DeckList },
                    )
                }
            }
        }
    }
}
