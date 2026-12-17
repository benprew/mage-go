/*
Package decision turns the engine's player callbacks into one stream of
decisions, so that a text interface, a replay script, or a test can answer
them in a uniform way.

The engine asks players for choices by calling methods on [mage.Player]
(ChooseTargets, DeclareBlockers, ChooseMode, ...) and asks for priority
actions through [mage.Game.SetOnPriority]. A [Seat] implements both: each
request becomes a [Decision] value, which the seat's [Decider] answers with an
[Answer].

	you := decision.NewSeat("You", decider)
	g := mage.NewGame(you, opponent)
	decision.Attach(g, decision.AutoPriority)
	g.Run(maxTurns, core.Cleanup, maxTurns)

The seat refuses illegal answers and asks again; [Request.Problem] says what
was wrong. A rejected priority action leaves the seat with priority
(CR 732.2) and the engine's error becomes the next request's Problem. An
answer with Quit set stops the game at the seat's next priority.

Deciders run synchronously on the game's goroutine, so a decider can read
the game freely while it decides.
*/
package decision
