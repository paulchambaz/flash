package xyz.chambaz.flash.model

import com.google.gson.annotations.SerializedName

data class CardState(
    @SerializedName("ID") val id: Long,
    @SerializedName("Concept") val concept: String,
    @SerializedName("Reference") val reference: String,
    /** 0 new, 1 learning, 2 review, 3 relearning (Go's `phase` is an int). */
    @SerializedName("Phase") val phase: Int = 0,
    /** Successes so far in the current acquisition run. */
    @SerializedName("Step") val step: Int = 0,
) {
    /** Where the card is in its life, in ASCII: `learning [##-]`, `review`... */
    fun stage(criterion: Int): String {
        val bar = { name: String ->
            if (criterion <= 0) name
            else {
                val s = step.coerceIn(0, criterion)
                "$name [${"#".repeat(s)}${"-".repeat(criterion - s)}]"
            }
        }
        return when (phase) {
            1 -> bar("learning")
            3 -> bar("relearning")
            2 -> "review"
            else -> "new"
        }
    }
}

data class SessionCounts(
    @SerializedName("new") val new: Int,
    @SerializedName("learning") val learning: Int,
    @SerializedName("due") val due: Int,
    @SerializedName("working") val working: Int = 0,
    @SerializedName("working_max") val workingMax: Int = 0,
)

/** Next card chosen by the server. `card` is null only for an empty deck. */
data class NextCard(
    @SerializedName("card") val card: CardState?,
    @SerializedName("source") val source: String,
    @SerializedName("counts") val counts: SessionCounts,
    /** Successes that validate a card in the learning phase. */
    @SerializedName("criterion") val criterion: Int = 0,
) {
    /** Everything due is done: the session continues with early reviews. */
    val isEarlyReview: Boolean get() = source == "early"
}

data class EvaluateResult(
    @SerializedName("correct") val correct: Boolean,
    @SerializedName("accuracy") val accuracy: Double,
    @SerializedName("keywords_score") val keywordsScore: Double,
    @SerializedName("phase") val phase: String,
    @SerializedName("reshow_in_session") val reshowInSession: Boolean,
    @SerializedName("next_due") val nextDue: String,
)
