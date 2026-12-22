# Text Interface Follow-ups

**Goal:** Remember the known gaps in text play (`pkg/mage/decision`, `pkg/mage/text`, `cmd/mtgtext`) after the first complete build. None of these block playing a game.

## Worth doing for real play

1. **Fizzled spells are announced as resolving.** A spell whose targets have all become illegal still passes through the before-resolve hook, so the narrator says "X resolves." Fixing this needs an engine signal that a spell didn't resolve (CR 608.2b).
2. **Banding isn't offered to the player.** `decision.Seat` doesn't implement `BandFormer` or `BandingDamageDistributor`, so the engine's defaults apply (marked `XXX` in `pkg/mage/decision/seat.go`). This matters for Legends-era cards.
3. **The attack and block dialogues accept only names, not numbers.** Every other list accepts "2", "two", or "second".
4. **After undo returns to a card choice, the numbered list isn't shown again.** The list was printed during the silent replay. `options` or `show my hand` brings it back.

## Small polish

5. **The mode question formats the card name as plain text**, so it isn't tagged or colored (`chooseFromList` takes a string).
6. **Pump effects are narrated only as "Giant Growth resolves."**, not what changed. The engine fires no event for stat changes; `read` shows the result.
7. **Typed play is plain line input**, with no tab completion or arrow-key history.

## On hold or outside the text layer

8. **Fuzzy name matching is on hold.** The analysis: match type lines as a fallback (low risk), tolerate misspellings with a confirmation question (moderate), or sounds-alike matching once there's real speech data (later). "play elves" already works through word-prefix matching.
9. ***Mathematics* and *Pia Nalaar, Consul of Revival* have no catalog data.** They need their sets refetched with `cmd/fetchcatalog` (marked `XXX` in `cards/catalog_test.go`).
10. **Possible engine bug: charge counters are cleared at cleanup.** The engine uses charge counters to count activations per turn and resets them for every permanent, which may wipe real charge counters printed on cards. Not investigated. The narrator skips charge counter changes because of this.
11. **Rejected actions in AI-only games.** The engine treats a rejected priority action as a pass unless the caller opts in with `SetOnPriorityActionRejected` (CR 732.2 says the player keeps priority). `decision.Attach` opts in; AI-only games don't.
12. **Duplicate code paths could be consolidated:**
    - `interactive.RunGameLoop` duplicates the engine's turn loop.
    - `cmd/pylib` has its own private decision API that could move onto `pkg/mage/decision`.
