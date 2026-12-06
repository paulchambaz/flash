# flash

Spaced repetition with typed answers: a CLI and TUI, an API server with a web UI,
an Android app, and a Go library under all of them.

    go install github.com/paulchambaz/flash/cmd/flash@latest

`flash help` lists the commands; `cmd/flash/flash.1.scd` is the manual.

## Library

    decks, err := flash.OpenCollection(dir, flash.DefaultParams())
    _, err = decks.Push("latin", content, true) // <dir>/latin.md and latin.db

    next, err := decks.Next("latin")
    card := next.Card // nil only for an empty deck

    grader := flash.NewEvaluator(flash.EvalConfig{OllamaURL: url, Model: model, Threshold: 0.7})
    result, err := grader.Grade(ctx, card.Concept, card.Reference, answer)
    schedule, err := decks.Record("latin", card.ID, card.Reps, result) // flash.ErrStale if already answered
    html, err := flash.RenderReference(card.Reference, answer, 0.7)

The API can be mounted in another server; it owns `/decks` and `/activity`:

    server.New(decks, evalConfig, token).Register(mux)

## Layout

    .            package flash: decks, scheduling, storage, grading, rendering
    server/      HTTP API
    cmd/flash/   CLI, TUI, remote client, web UI
    android/     Android app

## License

GPL-3.0. Components in `cmd/flash/web/components` are MIT, see their LICENSE.
