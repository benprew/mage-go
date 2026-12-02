# mtgish JSON input

Use `data/mtgish.lines.json` from the mtgish checkout directly. This file has
one tagged JSON card per line. Pass each record to `mtgish.ParseMtgishJSON`.
Mage-go does not need a converter or Rust to read this data.

The parser accepts one non-null `_OracleCard: "Card"` object. It rejects
duplicate keys at every depth, trailing values, unknown fields, incorrect
field spelling, and JSON container depth above 128. Other card forms return
`unsupported_construct` before their fields are decoded. `MtgishCard.Raw`
has been removed; the exported fields are the compiler's source of truth.

`Rules` keeps nested values as `json.RawMessage`. `ManaCost` contains
typed `MtgishManaSymbol` entries. Each entry has a `Kind` with the upstream
symbol tag and an optional `Amount` for generic mana. Generic zero keeps an
explicit amount. X, hybrid, snow, and Phyrexian symbols keep their own tags;
repeated symbols remain separate entries. Invalid symbols or arguments cause
an import error. A card requires a name and a type line with at least one
card type. A creature also requires printed power and toughness. The P/T
fields use `*int32` so a missing value differs from a printed zero. Negative
printed values are accepted. Optional arrays may be omitted but must not be
null. Rules remain source data until compilation.

An omitted mana cost differs from an explicit generic-zero symbol. An empty
mana-cost array is invalid. Lands may omit their cost. A nonland without a
cost returns `engine_gap`; the engine cannot yet preserve this distinction
when it casts the card. Mana totals must fit a signed 32-bit integer.

Pass the parsed card to `mtgish.Compile` from `pkg/mage/mtgish` to compile its
rules into an immutable `mage.CardDefinition`. The compiler currently supports
Flying, FirstStrike, DoubleStrike, Deathtouch, Defender, Flash, Haste, Hexproof,
Indestructible, Lifelink, Menace, Reach, Shroud, Trample, Vigilance, Banding, and
Fear. It also supports landwalk, protection from colors and creature subtypes,
rampage, and static effects that waive a landwalk blocking restriction.

The compiler lowers one `SpellActions` section per card and activated abilities
with fixed mana, self-tap, self-sacrifice, discard, and fixed counter removal
costs. It supports activation windows, activation limits, and selected player
and source conditions. Each action list can declare one target group. Supported
actions include fixed damage, life changes, draw, discard, tap, destruction,
countering, returning cards to hand, temporary P/T and keyword changes,
regeneration, mana production, counter placement, token creation, combat damage
prevention, and choosing a source for prevention.
The compiler supports entry, death, spell-cast, upkeep, draw-step, and end-step
triggers. It checks intervening source conditions at trigger and resolution.
Optional fixed mana payments can use the ability controller, the triggering
player, or the controller of a selected spell. The compiler also lowers entry
tapped, enchant restrictions, entry with counters, and static P/T and keyword effects.
Token creation supports creature tokens with fixed characteristics, Food, and Treasure.

Instances expose keywords through `card.Abilities()` and the normal engine
keyword attributes. Basic land subtypes supply their intrinsic mana abilities.
`definition.NewInstance(owner)` creates a playable instance. Unsupported rules
return `unsupported_construct`. Loyalty and defense metadata return
`engine_gap`. The compiler returns a definition only after every rule compiles.

Parser, metadata, and compiler failures return `*mtgish.CompileError`. Use
`errors.As` to read the card name, JSON Pointer path, diagnostic code, family,
tag, and message. The compiler also validates cards that callers construct
or change in Go.

`mtgish.LoadJSONL` reads one card per line with a 1 MiB scanner buffer limit.
It compiles the input before it publishes a batch to the supplied registry.
Load errors identify the source. Errors tied to a line include its physical
line number, starting at one.

Set packages use `mtgish.DefaultLoader` to load their embedded JSONL files.
Copy the same source record into each set that supplies a reprint. The loader
compiles the record once and reuses its definition when another set loads it.
A repeated name within one file, or a different record for a registered name,
causes the full batch to fail. Use `mtgish.NewLoader` to load into a separate registry.

Call `card.ToCardDefinitionSpec()` to copy the name, type line, supported mana
cost, printed power and toughness, and color indicator into a
`mage.CardDefinitionSpec`. Conversion does not create a card instance or ID.
The spec contains metadata only; a rules compiler must complete and validate
it before publication through `mage.NewCardDefinition`. Source rules remain
available in `MtgishCard.Rules`.

The conversion supports generic, colored, colorless, X, and two-color hybrid
mana. It returns an error for costs that the engine cannot represent, including
snow, Phyrexian, two-generic hybrid, and colorless hybrid mana. Unknown types
and card forms with multiple faces also return an error.

The fixtures come from top-level `Card` records in
`~/src/mtgish/data/mtgish.lines.json` at revision
`da793be0568aadfdf6e2a7c3154229c8f80406b4`. The source snapshot has SHA-256
`f2513283c1ffd32ab954bdc10a4bd78a495f297f532c68b8c69d6f05f1e95d06`.
The set-owned `cards/<set>/mtgish.jsonl` files contain original mtgish records.
The Mirage and Tempest blocks, Fifth Edition, Classic Sixth Edition, and Portal
use records from revision `edf770321d09dddfdb98946728579ceed2ed5d65`.
Tests use the checked fixtures.
[Migration gameplay fixtures](migration.jsonl)

| Fixture | Oracle text |
| --- | --- |
| [Lightning Bolt](lightning_bolt.json) | Lightning Bolt deals 3 damage to any target. |
| [Prodigal Sorcerer](prodigal_sorcerer.json) | {T}: This creature deals 1 damage to any target. |
| [Llanowar Elves](llanowar_elves.json) | {T}: Add {G}. |
| [Dark Ritual](dark_ritual.json) | Add {B}{B}{B}. |

To refresh the Lightning Bolt fixture, run this command from the mage-go root.

```sh
jq -s 'map(select(._OracleCard == "Card" and .Name == "Lightning Bolt")) | if length == 1 then .[0] else error("expected one Lightning Bolt record") end' \
  "$HOME/src/mtgish/data/mtgish.lines.json" \
  > pkg/mage/testdata/mtgish/lightning_bolt.json
```

The upstream checkout includes the JSON output. To regenerate that output in
mtgish, use its `just rust_build_all` and `just convert_to_json` recipes.
Its current `export_sets` script exports RON; use the full JSON file as the
input to mage-go instead.

Run the importer tests with this command.

```sh
go test ./pkg/mage/mtgish
```

## Corpus audit

The [compiled-card list](../../../../mtgish-compiled-cards.json) includes the
input checksums and test results. To regenerate it from the mage-go root, export
both data files from the pinned audit revision.

```sh
audit_data=$(mktemp -d)
revision=edf770321d09dddfdb98946728579ceed2ed5d65
git -C "$HOME/src/mtgish" show "$revision:data/mtgish.lines.json" > "$audit_data/mtgish.lines.json"
git -C "$HOME/src/mtgish" show "$revision:data/oracle.json" > "$audit_data/oracle.json"
MTGISH_AUDIT_DATA="$audit_data" \
MTGISH_AUDIT_REPORT="$PWD/mtgish-compiled-cards.json" \
  go test ./pkg/mage/mtgish -run '^TestMtgishCorpus$' -count=1
```

The audit checks printed characteristics, costs, and abilities against the
Oracle snapshot. It exercises mana production, fixed damage to any target,
token creation, upkeep and counterspell payments, draw-step conditions, and
activation timing through the game API. The report lists
successful audits in `cards`, failed audits in `failed_cards`, and compiled
cards whose Oracle text needs more audit support in `not_audited`.
