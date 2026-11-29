package xyz.chambaz.flash.model

import com.google.gson.annotations.SerializedName

data class CardState(
    @SerializedName("ID") val id: Long,
    @SerializedName("Concept") val concept: String,
    @SerializedName("Reference") val reference: String,
)

data class SessionCounts(
    @SerializedName("new") val new: Int,
    @SerializedName("learning") val learning: Int,
    @SerializedName("due") val due: Int,
)

/** Next card chosen by the server. `card` is null only for an empty deck. */
data class NextCard(
    @SerializedName("card") val card: CardState?,
    @SerializedName("source") val source: String,
    @SerializedName("counts") val counts: SessionCounts,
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
