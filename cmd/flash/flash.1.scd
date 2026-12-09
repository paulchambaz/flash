FLASH(1)

# NAME

flash - spaced-repetition flashcard CLI

# SYNOPSIS

*flash* [flags] _deck.md_++
*flash* [flags] _host:deck.md_++
*flash* push _host:deck.md_++
*flash* serve

# DESCRIPTION

*flash* is a terminal flashcard program that uses spaced repetition to
schedule reviews.  Cards are stored in a plain Markdown file; progress is
persisted in a SQLite database.

A *serve* subcommand exposes a REST API so card state lives on a shared
server.  Remote clients connect via the *host:deck.md* syntax.

# COMMANDS

*flash* _deck.md_
	Study a local deck.  Parses _deck.md_, opens (or creates) _deck_.db,
	and launches the interactive TUI.

*flash* _host:deck.md_
	Study a remote deck.  Card state is managed by the server; evaluation
	(keyword matching + LLM) runs locally.

*flash push* _host:deck.md_
	Upload the local file _deck.md_ to the server and sync its card list.

*flash serve*
	Start the HTTP API server.  Requires *serve_token* to be set.

	With *serve_web* (or *FLASH_SERVE_WEB*, *-serve-web true*), a browser UI is
	served at _/_. It has no authentication of its own: put it behind a
	reverse proxy that protects everything but _/decks_ and _/activity_.

# FLAGS

*-db* _path_
	Override the SQLite database path (default: _deck_.db next to the deck).

*-reset*
	Reset all card progress for the deck, then exit.

# DECK FORMAT

A deck is a UTF-8 Markdown file.  Cards are separated by blank lines.
The first line of each card is the *concept*; remaining lines are the
*reference* (supports Markdown bold for keywords).

```
What is spaced repetition?
A learning technique that schedules reviews at **increasing intervals**.

What is FSRS?
A modern spaced-repetition algorithm based on **memory stability** and
**difficulty**.
```

# SCHEDULING

Each card goes through two regimes, on its own.

*Acquisition.* A new card enters the _working set_, at most *working_set*
cards learned at the same time.  A failed card comes back after two other
cards; after the first success it comes back after 1 minute, after the
second after 10 minutes (it then leaves the working set so a new card can
enter).  After *criterion* spaced successes in a row the card is validated;
a failure starts the run again.

*Memorisation.* Validated cards follow a DSR model (difficulty, stability,
retrievability; FSRS-6 form).  The next review is scheduled when the
predicted probability of recall drops to *retention*, never later than
*max_interval*.  A forgotten card goes through the same acquisition as a new
one (*criterion* spaced successes), then returns to the DSR model with at
least the stability of a freshly validated card, so it never comes back
within hours of a failure.

A session never runs dry: once everything due is done, *flash* keeps going
with early reviews (cards most at risk first) until you quit.  Early reviews
barely move the schedule.

# DECK SETTINGS

The defaults come from *flash.cfg*; a deck can override them with a front
matter at the very top of the file:

```
---
retention: 0.9
working_set: 4
criterion: 3
max_interval: 90d
difficulty: medium
---
```

*retention* (0.70–0.97, default 0.90)
	Probability of remembering a card when it comes back.  Higher means
	more reviews; the workload grows fast above 0.95.

*working_set* (1–10, default 4)
	New cards learned at the same time.  3 for dense cards, 5–6 for
	vocabulary.

*criterion* (1–4, default 3)
	Spaced successes needed to validate a new card.

*max_interval* (≥ 1d, default 90d)
	Longest review interval.

*difficulty* (easy, medium, hard or 1–10, default medium)
	Prior difficulty of the deck; only used to start, the data takes over.

# CONFIGURATION

Settings are resolved in this order (later overrides earlier):

. Built-in defaults
. *flash.cfg* next to the deck file, then *./flash.cfg* (TOML)
. Environment variables
. Command-line flags

## Config file (flash.cfg)

```
ollama_url   = "http://localhost:11434/v1/systemone"
ollama_user  = ""
ollama_pass  = ""
ollama_model = "d3:4b"
threshold    = 0.7

# default deck settings (see DECK SETTINGS)
# retention    = 0.9
# working_set  = 4
# criterion    = 3
# max_interval = "90d"
# difficulty   = "medium"

# db = "deck.db"

# --- server (flash serve) ---
# serve_host  = "0.0.0.0"
# serve_port  = 8765
# serve_token = "change-me"
# serve_data  = "."
# serve_web   = false     # browser UI on /, NOT authenticated by flash

# --- client remote (flash host:deck.md) ---
# remote_port  = 8765
# remote_token = "change-me"
```

## Environment variables

[[ *Variable*
:[ *Config key*
|  FLASH_OLLAMA_URL
:  ollama_url
|  FLASH_OLLAMA_USER
:  ollama_user
|  FLASH_OLLAMA_PASS
:  ollama_pass
|  FLASH_OLLAMA_MODEL
:  ollama_model
|  FLASH_DB
:  db
|  FLASH_RETENTION
:  retention
|  FLASH_WORKING_SET
:  working_set
|  FLASH_CRITERION
:  criterion
|  FLASH_MAX_INTERVAL
:  max_interval
|  FLASH_DIFFICULTY
:  difficulty
|  FLASH_SERVE_HOST
:  serve_host
|  FLASH_SERVE_PORT
:  serve_port
|  FLASH_SERVE_TOKEN
:  serve_token
|  FLASH_SERVE_DATA
:  serve_data
|  FLASH_REMOTE_PORT
:  remote_port
|  FLASH_REMOTE_TOKEN
:  remote_token

# TUI KEYS

[[ *Key*
:[ *Action*
|  _Enter_
:  Submit answer / next card
|  _q_
:  Quit (after an answer)
|  _Ctrl+C_
:  Quit

# SEE ALSO

*scdoc*(1)

# AUTHORS

Paul Chambaz <paul.chambaz@tutanota.com>
