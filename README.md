# mage-go

A Magic: The Gathering rules engine written in Go, inspired by [XMage](https://github.com/magefree/mage)'s approach to open-source rules enforcement. The engine is a ground-up reimplementation — not a port — using idiomatic Go patterns: flat interfaces, composition over inheritance, and functional options instead of deep class hierarchies.

The engine is 2-player only. The card pool targets early Magic, from Alpha through roughly the Odyssey/Onslaught block era.

## How the Engine Works

**Effects** are the core abstraction. One-shot effects (deal damage, draw cards, destroy target) implement a simple `Effect` interface and resolve immediately from the stack. Continuous effects (lord boosts, aura enchantments, control-change) re-apply from scratch every cycle in MTG layer order (copy → control → type → color → ability → P/T), ensuring correct interaction regardless of timestamp.

**Abilities** come in three flavors — activated (`{cost}: effect`), triggered (`when/whenever...`), and static (continuous effects that apply while the source is on the battlefield). Triggered abilities listen for typed game events and filter via condition predicates, so new triggers don't require engine changes.

**The attr system** unifies keywords, capabilities, and type identity into additive integer counts on each permanent. `HasAttr(Flying)` replaces scattered boolean flags; granting and revoking compose naturally (base flying + "loses flying" = net zero). The entire granted-attr map resets and recomputes each effect cycle.

**GameMutator** is the interface boundary between effects and game state. Effects never touch `*Game` directly — they call explicit mutation methods, keeping the engine's internals shielded and the set of legal mutations auditable.

**The stack** is a standard LIFO queue unifying spells and abilities. Priority passes between players; when both pass with objects on the stack, the top resolves. State-based actions run between each resolution.

**Combat** handles banding, first/double strike, trample, and damage assignment with prevention/redirection/reflection via the DamageSystem subsystem.

## Status

The rules engine (`pkg/mage/`) is relatively stable and heavily tested — 800+ tests cover card interactions, combat, triggered abilities, continuous effects, banding, protection, and more. Every card is implemented test-first.

The TUI and SSH server (`cmd/tui/`, `cmd/server/`) are rough prototypes. They work well enough to play games against the AI or another human over SSH, but the interface is bare-bones and the AI is basic.

## Package Layout

```
pkg/mage/              # engine (package mage)
pkg/mage/core/         # enums, value types (package core)
pkg/mage/mtgish/        # tagged JSON parser and compiler
pkg/mage/gametest/     # test harness DSL (package gametest)
pkg/mage/interactive/  # TUI/AI player layer
cards/limited/         # Alpha (Limited Edition)
cards/arabian/         # Arabian Nights
cards/antiquities/     # Antiquities
cards/legends/         # Legends
cards/custom/          # custom/test cards
cmd/tui/               # terminal UI
cmd/server/            # SSH multiplayer server
cmd/fetchset/          # set data fetcher
cmd/fetchrulings/      # Scryfall rulings snapshot updater
cmd/genset/            # stub generator from Scryfall JSON
data/                  # set list, preconstructed decks, tokenizer data
cards/rulings/         # Scryfall rulings indexed by card name
.agents/skills/        # Agent skills for the repo
```

## Card Definitions and Sets

Use the sibling mtgish checkout to inspect card definitions from the mage-go root.

```bash
../mtgish/show_card "Sol Ring"
```

Migrated cards load when their set packages are imported. Each package embeds
its records in `cards/<set>/mtgish.jsonl` and registers the compiled definitions
as a batch. Sets that contain the same mtgish record share one compiled
definition. Use the Scryfall catalogs for printing metadata.
[mtgish input format and source revision](pkg/mage/testdata/mtgish/README.md)

Use Scryfall JSON for the expected set roster and Oracle text. The repo skills cover [rules and card support](.agents/skills/implement-engine/SKILL.md), [set implementation](.agents/skills/implement-set/SKILL.md), and [set validation](.agents/skills/validate-set/SKILL.md).

### Card rulings

Start with the local Scryfall rulings in `cards/rulings/`. Use them with Oracle text
and the Comprehensive Rules when you implement or audit a card. Look up the
exact card name in `index.json` and read the listed `<oracle-id>.json` file in the
same directory. Reprints share one file. [Rulings index](cards/rulings/index.json)

The record's `retrieved_at` field gives the date and time when the stored rulings
were retrieved. Each item in `rulings` stores the text in `comment`, the
publication date in `published_at`, and the source in `source`. A source of
`wotc` identifies Wizards of the Coast, and `scryfall` identifies a Scryfall note.
An empty `rulings` array means Scryfall had no rulings for the card at retrieval
time. Consult Scryfall online for rulings only if the card or file is missing
or the task requires current rulings.

Run this from the repository root to refresh the snapshot.

```bash
go run ./cmd/fetchrulings
```

The command downloads the latest bulk export and updates the cards listed in
`index.json` by Oracle ID. It writes a card file when its ruling list changes,
including when Scryfall removes rulings. [Scryfall bulk rulings](https://api.scryfall.com/bulk-data/rulings)

## Build & Test

```bash
make test        # Unit tests.
go build ./...   # Build check.
go vet ./...     # Vet.
```

`go run ./cmd/aibench` compares the working tree AI with committed `HEAD`. Each run
resolves and prints the full HEAD commit hash. It copies the committed
interactive packages into a separate package tree in a temporary directory.
Historical AI, combat solver, evaluation, personality inference, and player
methods use that tree. No historical package can import current interactive
code. Both opponents use the committed HEAD rules engine and card implementations.
This also pins engine-level decision helpers. Working tree changes outside
the interactive packages do not change the engine or cards in this comparison.
An incompatible historical API causes a build failure.

The command first runs a HEAD-versus-HEAD control, then the working tree
comparison. Set `SIM_GAMES` to a positive even number of games per suite. Each pair
uses the same opening deck orders and swaps the AI strategies between seats. The limit
is 200 individual turns. Reports separate actual draws from turn-limit games
and use game pairs to calculate confidence intervals.

The primary suite uses WG Aggro, RB Burn, Aga Galneer, Guardian of the Tusk,
and the existing Merfolk Shaman rogue deck. `SIM_INCLUDE_PRIESTESS=1` adds
Priestess for slow-game stress tests. Use `SIM_MAX_TURNS` and `SIM_SEED`
to override the turn limit and opening shuffle seed.
For a smoke test, run `SIM_GAMES=10 go run ./cmd/aibench`.
Each opponent infers its own personality from the deck with its own version
of the inference code and presets. The report lists both personality names
for each deck. This inference does not search for the best personality.
The temporary source tree is removed after the run.

### Cross-engine replay

`oracle-replay -script` runs a duel from a versioned file. The script supplies
starting zones, priority passes, actions, mana sources, targets, and choices.
Each action identifies its turn, step, and seat. Card IDs distinguish copies
with the same name. Each cast or activation uses a separate stack ID. Library
orders run from top to bottom. Both engines execute the rules independently.

Run a checked-in reference case from the repository root. `make test` also
checks the reference fixtures with Go alone.

```bash
go run ./cmd/oracle-replay -script internal/oracle/testdata/counterspell.json \
  internal/oracle/testdata/counterspell.xmage.json
```

Capture AI games after their mulligans. `gametest` saves each script after it
reproduces the original mage-go checkpoints. Add `-check-invariants` to check
the live game as well.

```bash
go run ./cmd/gametest -quiet -seed 42 -deck-a 0 -deck-b 1 -turns 4 \
  -check-invariants -record-oracle /tmp/mage-go-oracle
```

To generate a fresh reference, use a scratch checkout of [XMage xmage_1.4.63V2](https://github.com/magefree/mage/releases/tag/xmage_1.4.63V2)
with Java and Maven. Copy [OracleScriptTest.java](cmd/oracle-replay/testdata/xmage/OracleScriptTest.java)
to `Mage.Tests/src/test/java/org/mage/test/` in that checkout. Run this command
from the XMage root with absolute paths to the script and output file.

```bash
mvn -pl Mage.Tests -am -Dtest=OracleScriptTest \
  -Dsurefire.failIfNoSpecifiedTests=false \
  -Dsurefire.forkedProcessTimeoutInSeconds=120 \
  -Doracle.script=/tmp/mage-go-oracle/game-42-1.json \
  -Doracle.trace=/tmp/mage-go-oracle/game-42-1.xmage.json test
```

Run the Go comparison with the same script. `-out` saves mage-go's trace for
inspection. `-timeout` bounds the Go replay.

```bash
go run ./cmd/oracle-replay -timeout 30s \
  -script /tmp/mage-go-oracle/game-42-1.json \
  -out /tmp/mage-go-oracle/game-42-1.mage-go.json \
  /tmp/mage-go-oracle/game-42-1.xmage.json
```

The comparison requires a trace from the exact script bytes. It reports the
first differing field with the turn, step, priority seat, and preceding action.
Priority checkpoints compare zones, battlefield characteristics, combat,
mana, and the ordered stack with grouped targets. A turn cap compares the
state after cleanup. A game that ends compares its result, life, and poison.
The raw final state is available in the trace because engines can clean up
zones differently after a player loses.

The built command exits with `0` for a match, `1` for a divergence or rejected
action, `2` for invalid input, `3` for unsupported replay, and `124` for a timeout.
Version 1 covers fixed-color mana activations, single-mode spells and
abilities, explicit selections, combat declarations, and library shuffle
orders. Use cases with known starting cards and stack IDs. New objects and
choices such as trigger ordering, divided damage, or coin flips require
additional adapter support. Legacy XMage JSONL and JSONL.GZ recordings still
work with `oracle-replay <recording>`.

### Text play

`mtgtext` plays a game against the computer through plain commands, typed or
spoken ("cast bolt", "attack", "end turn"). `--speech` spells out symbols for
text-to-speech. `--color auto|always|never` colors card names and turn
headings; `auto` colors only an interactive terminal and honors `NO_COLOR`. Type `help` in a game for the commands.

```bash
go build -o mtgtext ./cmd/mtgtext
./mtgtext --seed 42 --deck rogue_dck/aga_galneer.dck
```

On Windows, build `mtgtext.exe` instead:

```powershell
go build -o mtgtext.exe ./cmd/mtgtext
.\mtgtext.exe --seed 42 --deck rogue_dck\aga_galneer.dck
```

A game is reproducible from its seed and the lines typed. `save` writes them
with a `#!mtgtext` header; `--script FILE` replays the file and then continues
from the keyboard. `undo` replays the game without the last decision.

`cmd/mtgtext/testdata/games` holds saved sessions with `.golden` transcripts
of everything each game printed. `make test` replays them, so a change to the
engine, the AI, or the text layer that alters a game shows up as a transcript
difference. After an intended change, regenerate and review the diff:

```bash
go test ./cmd/mtgtext -run TestGoldenGames -update
git diff cmd/mtgtext/testdata/games
```

Add a session from a real game with `save`, then move it into that directory
and run the update command.

The rules engine uses only the Go standard library.

## Credits

This project is inspired by [XMage](https://github.com/magefree/mage), which pioneered open-source MTG rules enforcement in Java. The engine's architectural bones — layered continuous effects, event-driven triggers, stack-based resolution — are drawn from XMage's design, reimplemented from scratch in idiomatic Go. XMage's card implementations were consulted as a reference for rules correctness throughout development.

Magic: The Gathering is a trademark of Wizards of the Coast LLC.

## License

GPL-2.0. See [LICENSE.txt](LICENSE.txt) for full text.
