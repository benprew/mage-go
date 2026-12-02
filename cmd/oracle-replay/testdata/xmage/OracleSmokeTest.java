package org.mage.test;

import com.google.gson.JsonArray;
import com.google.gson.JsonObject;
import mage.cards.Card;
import mage.cards.decks.Deck;
import mage.constants.PhaseStep;
import mage.constants.Zone;
import mage.game.Game;
import mage.game.permanent.Permanent;
import mage.game.stack.Spell;
import mage.game.stack.StackObject;
import mage.players.Player;
import org.junit.Test;
import org.mage.test.player.TestComputerPlayer;
import org.mage.test.player.TestPlayer;
import org.mage.test.serverside.base.CardTestPlayerBase;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Paths;
import java.util.ArrayList;
import java.util.List;
import java.util.UUID;
import java.util.stream.Collectors;

// Copy this file to Mage.Tests/src/test/java/org/mage/test/ in XMage xmage_1.4.63V2.
// Run mvn -pl Mage.Tests -am -Dtest=OracleSmokeTest -Dsurefire.failIfNoSpecifiedTests=false test.
// The test writes xmage-one-turn.jsonl in the XMage root.
public class OracleSmokeTest extends CardTestPlayerBase {
    private final List<JsonObject> records = new ArrayList<>();

    @Test
    public void recordOneTurn() throws IOException {
        skipInitShuffling();
        setStrictChooseMode(true);
        addCard(Zone.HAND, playerA, "Mountain");
        addCard(Zone.HAND, playerA, "Lightning Bolt");
        addCard(Zone.LIBRARY, playerA, "Forest");
        addCard(Zone.LIBRARY, playerB, "Island");
        playLand(1, PhaseStep.PRECOMBAT_MAIN, playerA, "Mountain");
        castSpell(1, PhaseStep.END_TURN, playerA, "Lightning Bolt", playerB);
        setStopAt(2, PhaseStep.UNTAP);
        execute();
        assertLife(playerB, 17);
        assertGraveyardCount(playerA, "Lightning Bolt", 1);

        records.get(0).addProperty("totalEvents", records.size() - 1);
        List<String> lines = records.stream().map(JsonObject::toString).collect(Collectors.toList());
        Files.write(Paths.get("../xmage-one-turn.jsonl"), lines, StandardCharsets.UTF_8);
    }

    @Override
    protected TestPlayer createPlayer(Game game, String name, String deckName) {
        TestPlayer player = new TestPlayer(new TestComputerPlayer(name, game.getRangeOfInfluence())) {
            @Override
            public boolean priority(Game game) {
                if (records.isEmpty()) {
                    recordStart(game);
                }
                recordEvent(game, "PRIORITY", null);
                boolean acted = super.priority(game);
                if (acted) {
                    recordAction(game, this);
                }
                return acted;
            }
        };
        player.setTestMode(true);
        Deck deck = new Deck();
        game.addPlayer(player, deck);
        currentMatch.addPlayer(player, deck);
        return player;
    }

    private void recordAction(Game game, Player player) {
        switch (game.getTurnStepType()) {
            case PRECOMBAT_MAIN:
                Permanent land = game.getBattlefield().getAllActivePermanents().iterator().next();
                recordEvent(game, "LAND_PLAYED", object("kind", "PLAY_LAND", "playerId", player.getId().toString(),
                        "sourceId", land.getId().toString(), "sourceName", land.getName()));
                break;
            case END_TURN:
                StackObject spell = game.getStack().getFirstOrNull();
                JsonObject action = object("kind", "CAST_SPELL", "playerId", player.getId().toString(),
                        "sourceId", spell.getSourceId().toString(), "sourceName", spell.getName());
                JsonArray targets = new JsonArray();
                for (UUID id : spell.getStackAbility().getTargets().get(0).getTargets()) {
                    targets.add(object("id", id.toString(), "name", game.getPlayer(id).getName()));
                }
                action.add("chosenTargets", targets);
                recordEvent(game, "STACK_PUSH", action);
                break;
            default:
                throw new AssertionError("Unexpected action in " + game.getTurnStepType());
        }
    }

    private void recordStart(Game game) {
        JsonObject meta = object("record", "META", "gameId", game.getId().toString());
        JsonArray players = new JsonArray();
        for (Player player : game.getPlayers().values()) {
            JsonObject info = object("id", player.getId().toString(), "name", player.getName());
            info.addProperty("startingLife", player.getLife());
            info.addProperty("handSizeAtStart", player.getHand().size());
            JsonArray deck = names(player.getHand().getCards(game));
            deck.addAll(names(player.getLibrary().getCards(game)));
            info.add("deck", deck);
            players.add(info);
        }
        JsonObject extras = object("xmageVersion", "xmage_1.4.63V2");
        extras.addProperty("maxTurns", 1);
        meta.add("players", players);
        meta.add("extras", extras);
        records.add(meta);
    }

    private void recordEvent(Game game, String type, JsonObject action) {
        JsonObject event = object("record", "EVENT", "gameId", game.getId().toString(), "type", type);
        event.addProperty("seq", records.size());
        JsonObject snapshot = object("step", game.getTurnStepType().name(),
                "activePlayerId", game.getActivePlayerId().toString(),
                "priorityPlayerId", game.getPriorityPlayerId().toString());
        snapshot.addProperty("turn", game.getTurnNum());
        JsonArray players = new JsonArray();
        for (Player player : game.getPlayers().values()) {
            JsonObject state = object("id", player.getId().toString(), "name", player.getName());
            state.addProperty("life", player.getLife());
            state.addProperty("librarySize", player.getLibrary().size());
            state.add("hand", names(player.getHand().getCards(game)));
            state.add("graveyard", names(player.getGraveyard().getCards(game)));
            players.add(state);
        }
        JsonArray battlefield = new JsonArray();
        for (Permanent permanent : game.getBattlefield().getAllActivePermanents()) {
            JsonObject state = object("id", permanent.getId().toString(), "name", permanent.getName(),
                    "controllerId", permanent.getControllerId().toString());
            state.addProperty("tapped", permanent.isTapped());
            battlefield.add(state);
        }
        JsonArray stack = new JsonArray();
        for (StackObject item : game.getStack()) {
            stack.add(object("id", item.getId().toString(), "name", item.getName(),
                    "controllerId", item.getControllerId().toString(),
                    "kind", item instanceof Spell ? "SPELL" : "ABILITY"));
        }
        snapshot.add("players", players);
        snapshot.add("battlefield", battlefield);
        snapshot.add("stack", stack);
        event.add("snapshot", snapshot);
        if (action != null) {
            event.add("action", action);
        }
        records.add(event);
    }

    private static JsonArray names(Iterable<Card> cards) {
        JsonArray names = new JsonArray();
        for (Card card : cards) {
            names.add(card.getName());
        }
        return names;
    }

    private static JsonObject object(String... fields) {
        JsonObject value = new JsonObject();
        for (int i = 0; i < fields.length; i += 2) {
            value.addProperty(fields[i], fields[i + 1]);
        }
        return value;
    }
}
