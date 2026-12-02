package org.mage.test;

import com.google.gson.Gson;
import com.google.gson.GsonBuilder;
import mage.Mana;
import mage.MageObject;
import mage.ObjectColor;
import mage.abilities.Ability;
import mage.abilities.ActivatedAbility;
import mage.abilities.Mode;
import mage.abilities.Modes;
import mage.abilities.TriggeredAbility;
import mage.abilities.common.SimpleStaticAbility;
import mage.abilities.costs.VariableCost;
import mage.abilities.costs.mana.ManaCost;
import mage.abilities.effects.common.InfoEffect;
import mage.abilities.mana.ActivatedManaAbilityImpl;
import mage.cards.Card;
import mage.cards.Cards;
import mage.cards.decks.Deck;
import mage.cards.repository.CardInfo;
import mage.cards.repository.CardRepository;
import mage.choices.Choice;
import mage.constants.AbilityType;
import mage.constants.Outcome;
import mage.constants.PhaseStep;
import mage.constants.Zone;
import mage.counters.CounterType;
import mage.game.ExileZone;
import mage.game.Game;
import mage.game.combat.CombatGroup;
import mage.game.events.GameEvent;
import mage.game.permanent.Permanent;
import mage.game.stack.Spell;
import mage.game.stack.StackObject;
import mage.players.Player;
import mage.target.Target;
import mage.target.TargetAmount;
import mage.target.TargetCard;
import mage.util.CardUtil;
import org.junit.Assume;
import org.junit.Test;
import org.mage.test.player.TestComputerPlayer;
import org.mage.test.player.TestPlayer;
import org.mage.test.serverside.base.CardTestPlayerBase;

import java.io.Serializable;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Paths;
import java.security.MessageDigest;
import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.Collections;
import java.util.Comparator;
import java.util.HashMap;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.UUID;
import java.util.function.Function;
import java.util.stream.Collectors;

public class OracleScriptTest extends CardTestPlayerBase {
    private static final Gson JSON = new GsonBuilder().setPrettyPrinting().create();
    private final Map<String, UUID> ids = new HashMap<>();
    private final Map<UUID, String> labels = new HashMap<>();
    private final Set<String> stackIds = new HashSet<>();
    private final List<Map<String, Object>> checkpoints = new ArrayList<>();
    private Script script;
    private int next;

    @Test
    public void replayScript() throws Exception {
        String input = System.getProperty("oracle.script");
        String output = System.getProperty("oracle.trace");
        Assume.assumeNotNull(input, output);
        byte[] data = Files.readAllBytes(Paths.get(input));
        script = JSON.fromJson(new String(data, StandardCharsets.UTF_8), Script.class);
        String status = "complete";
        String detail = "";
        try {
            if (script == null || script.version != 1 || script.turns < 1
                    || list(script.players).size() != 2 || script.decisions == null) {
                throw unsupported("invalid script version or setup");
            }
            skipInitShuffling();
            setStrictChooseMode(true);
            currentGame.setStartingPlayerId(playerA.getId());
            setup(script.players.get(0), playerA);
            setup(script.players.get(1), playerB);
            setStopAt(script.turns + 1, PhaseStep.UNTAP);
            execute();
            if (next != script.decisions.size()) {
                throw rejected("game stopped before decision " + (next + 1));
            }
            String result = "turn_limit";
            if (currentGame.hasEnded()) {
                result = currentGame.getPlayers().values().stream().filter(Player::hasWon).findFirst()
                        .map(player -> "winner:" + label(player.getId())).orElse("draw");
            }
            record(currentGame, null, result);
        } catch (Stop e) {
            status = e.status;
            detail = e.getMessage();
        }
        Map<String, Object> trace = fields("version", 1, "engine", "XMage", "revision", "xmage_1.4.63V2",
                "script", sha256(data), "status", status, "checkpoints", checkpoints);
        if (!detail.isEmpty()) {
            trace.put("detail", detail);
        }
        Files.write(Paths.get(output), (JSON.toJson(trace) + "\n").getBytes(StandardCharsets.UTF_8));
    }

    @Override
    protected TestPlayer createPlayer(Game game, String name, String unusedDeckName) {
        TestPlayer player = new ScriptPlayer(name, game);
        player.setTestMode(true);
        Deck deck = new Deck();
        game.addPlayer(player, deck);
        currentMatch.addPlayer(player, deck);
        return player;
    }

    private void setup(Seat seat, Player player) {
        bind(seat.id, player.getId());
        player.initLife(seat.life);
        for (Entry entry : list(seat.hand)) {
            Card card = loadCard(entry, player);
            card.setZone(Zone.HAND, currentGame);
            player.getHand().add(card);
        }
        for (Entry entry : list(seat.library)) {
            player.getLibrary().putOnBottom(loadCard(entry, player), currentGame);
        }
        for (Entry entry : list(seat.battlefield)) {
            Card card = loadCard(entry, player);
            Ability source = new SimpleStaticAbility(Zone.OUTSIDE, new InfoEffect("fixture setup"));
            source.setSourceId(card.getId());
            source.setControllerId(player.getId());
            CardUtil.putCardOntoBattlefieldWithEffects(source, currentGame, card, player, false);
        }
    }

    private Card loadCard(Entry entry, Player player) {
        CardInfo info = CardRepository.instance.findPreferredCoreExpansionCard(entry.name);
        if (info == null) {
            throw unsupported("card " + entry.name);
        }
        Card card = info.createCard();
        currentGame.loadCards(Collections.singleton(card), player.getId());
        bind(entry.id, card.getId());
        return card;
    }

    private class ScriptPlayer extends TestPlayer {
        private Decision action;
        private final ArrayDeque<Payment> payments = new ArrayDeque<>();
        private boolean choseMode;
        private boolean choseX;

        ScriptPlayer(String name, Game game) {
            super(new TestComputerPlayer(name, game.getRangeOfInfluence()));
        }

        @Override
        public boolean priority(Game game) {
            String seat = label(getId());
            record(game, seat, null);
            Decision d = peek();
            if (!at(d, game, seat)) {
                throw rejected(position(game, seat) + " has priority at decision " + (next + 1) + ". Next decision " + d);
            }
            next++;
            if ("pass".equals(d.kind)) {
                pass(game);
                return false;
            }

            action = d;
            choseMode = false;
            choseX = false;
            payments.addAll(list(d.mana));
            ActivatedAbility ability = findAbility(game, d);
            if (!activateAbility(ability.copy(), game)) {
                throw rejected(d + " was rejected by XMage");
            }
            if (!payments.isEmpty() || d.mode != null && !choseMode || d.x != null && !choseX) {
                throw rejected(d + " has unused announcement or payment choices");
            }
            if (d.stack != null) {
                StackObject item = game.getStack().stream()
                        .filter(object -> object.getSourceId().equals(id(d.source)) && !labels.containsKey(object.getId()))
                        .filter(object -> (object instanceof Spell) == "cast".equals(d.kind))
                        .findFirst().orElseThrow(() -> rejected(d + " did not produce its stack object"));
                bind(d.stack, item.getId());
                stackIds.add(d.stack);
            }
            action = null;
            return true;
        }

        private ActivatedAbility findAbility(Game game, Decision d) {
            UUID source = id(d.source);
            switch (d.kind) {
                case "cast":
                case "land":
                    AbilityType type = "cast".equals(d.kind) ? AbilityType.SPELL : AbilityType.PLAY_LAND;
                    return getPlayable(game, true).stream()
                            .filter(ability -> ability.getSourceId().equals(source) && ability.getAbilityType() == type)
                            .findFirst().orElseThrow(() -> rejected(d + " is not playable"));
                case "activate":
                    Permanent perm = game.getPermanent(source);
                    if (perm == null) {
                        throw rejected(d + " has no permanent");
                    }
                    List<ActivatedAbility> abilities = perm.getAbilities(game).stream()
                            .filter(ability -> ability.getAbilityType().isNonManaActivatedAbility())
                            .map(ability -> (ActivatedAbility) ability).collect(Collectors.toList());
                    if (d.ability < 0 || d.ability >= abilities.size()) {
                        throw unsupported(d + " has no matching activated ability");
                    }
                    return abilities.get(d.ability);
                default:
                    throw unsupported(d + " needs an unsupported priority action");
            }
        }

        @Override
        public boolean addTargets(Ability ability, Game game) {
            if (action == null || !id(action.source).equals(ability.getSourceId())) {
                return true;
            }
            List<Target> slots = targetSlots(ability);
            if (slots.size() != list(action.targets).size()) {
                throw rejected(action + " needs " + slots.size() + " target groups");
            }
            for (int i = 0; i < slots.size(); i++) {
                Target slot = slots.get(i);
                List<String> chosen = list(action.targets.get(i));
                if (chosen.size() < slot.getMinNumberOfTargets() || chosen.size() > slot.getMaxNumberOfTargets()) {
                    throw rejected(action + " has the wrong number of targets in group " + (i + 1));
                }
                for (String label : chosen) {
                    UUID target = targetId(label, game);
                    if (slot.getTargets().contains(target) || !slot.canTarget(getId(), target, ability, game)) {
                        throw rejected(action + " has illegal target " + label);
                    }
                    slot.addTarget(target, ability, game);
                }
            }
            return true;
        }

        @Override
        public Mode chooseMode(Modes modes, Ability source, Game game) {
            Decision d = action != null && !choseMode && action.mode != null ? action : need(game, getId(), "mode");
            if (d.mode == null || d.mode < 0 || d.mode >= modes.size()) {
                throw rejected(d + " needs a legal mode");
            }
            choseMode = d == action;
            return new ArrayList<>(modes.values()).get(d.mode);
        }

        @Override
        public int announceX(int min, int max, String message, Game game, Ability source, boolean mana) {
            if (action == null || action.x == null || choseX) {
                throw unsupported(position(game, label(getId())) + " requires an X value");
            }
            choseX = true;
            return bounded(action.x, min, max, action);
        }

        @Override
        public boolean playMana(Ability ability, ManaCost unpaid, String prompt, Game game) {
            Decision d = peek();
            if (payments.isEmpty() && matches(d, game, getId(), "mana")) {
                payments.addAll(list(need(game, getId(), "mana").mana));
            }
            Payment payment = payments.poll();
            if (payment == null) {
                throw rejected(position(game, label(getId())) + " has insufficient scripted mana for " + unpaid.getText());
            }
            Permanent source = game.getPermanent(id(payment.source));
            if (source == null || !getId().equals(source.getControllerId())) {
                throw rejected("invalid mana source " + payment.source);
            }
            for (Ability candidate : source.getAbilities(game).getAvailableActivatedManaAbilities(Zone.BATTLEFIELD, getId(), game)) {
                ActivatedManaAbilityImpl mana = (ActivatedManaAbilityImpl) candidate;
                if (mana.getNetMana(game).stream().anyMatch(value -> manaAmounts(value).size() == 1
                        && manaAmounts(value).containsKey(payment.color))) {
                    if (!activateAbility(mana.copy(), game)) {
                        throw rejected("XMage rejected mana activation " + payment.source);
                    }
                    return true;
                }
            }
            throw unsupported("no supported " + payment.color + " mana ability on " + payment.source);
        }

        @Override
        public void selectAttackers(Game game, UUID attacker) {
            for (String ref : list(need(game, attacker, "attack").cards)) {
                UUID defender = game.getOpponents(attacker).iterator().next();
                declareAttacker(id(ref), defender, game, false);
                if (game.getCombat().findGroup(id(ref)) == null) {
                    throw rejected("XMage rejected attacking with " + ref);
                }
            }
        }

        @Override
        public void selectBlockers(Ability source, Game game, UUID defender) {
            if (!matches(peek(), game, defender, "block") && game.getBattlefield().getAllActivePermanents(defender).stream()
                    .noneMatch(perm -> perm.isCreature(game) && !perm.isTapped())) {
                return;
            }
            for (Block block : list(need(game, defender, "block").blocks)) {
                declareBlocker(defender, id(block.blocker), id(block.attacker), game, false);
                CombatGroup group = game.getCombat().findGroup(id(block.attacker));
                if (group == null || !group.getBlockers().contains(id(block.blocker))) {
                    throw rejected("XMage rejected block " + block.blocker + " on " + block.attacker);
                }
            }
        }

        @Override
        public boolean chooseUse(Outcome outcome, String text, Ability source, Game game) {
            return chooseUse(outcome, text, null, null, null, source, game);
        }

        @Override
        public boolean chooseUse(Outcome outcome, String text, String more, String yes, String no, Ability source, Game game) {
            Decision d = need(game, getId(), "may");
            if (d.yes == null) {
                throw rejected(d + " needs a yes value");
            }
            return d.yes;
        }

        @Override
        public int getAmount(int min, int max, String message, Ability source, Game game) {
            Decision d = need(game, getId(), "number");
            return bounded(d.number, min, max, d);
        }

        @Override
        public boolean choose(Outcome outcome, Choice choice, Game game) {
            Decision d = peek();
            if (matches(d, game, getId(), "color")) {
                d = need(game, getId(), "color");
            } else {
                d = need(game, getId(), "text");
            }
            choice.setChoice(d.text, false);
            if (!choice.isChosen()) {
                throw rejected(d + " has invalid choice " + d.text);
            }
            return true;
        }

        @Override
        public boolean chooseTarget(Outcome outcome, Target target, Ability source, Game game) {
            if (action != null && source != null && id(action.source).equals(source.getSourceId())
                    && target.getTargets().size() >= target.getMinNumberOfTargets()) {
                return false;
            }
            return select(target, source, game, null, true);
        }

        @Override
        public boolean chooseTarget(Outcome outcome, Cards candidates, TargetCard target, Ability source, Game game) {
            return select(target, source, game, candidates, true);
        }

        @Override
        public boolean choose(Outcome outcome, Target target, Ability source, Game game, Map<String, Serializable> options) {
            return select(target, source, game, null, false);
        }

        @Override
        public boolean choose(Outcome outcome, Cards candidates, TargetCard target, Ability source, Game game) {
            return select(target, source, game, candidates, false);
        }

        private boolean select(Target target, Ability source, Game game, Cards candidates, boolean targeting) {
            Decision d = need(game, getId(), "select");
            for (String ref : list(d.cards)) {
                UUID choice = targetId(ref, game);
                if (target.getTargets().contains(choice)
                        || (candidates != null && !candidates.contains(choice))
                        || !target.canTarget(getId(), choice, source, game)) {
                    throw rejected(d + " has invalid selection " + ref);
                }
                if (targeting && source != null) {
                    target.addTarget(choice, source, game);
                } else {
                    target.add(choice, game);
                }
            }
            if (target.getTargets().size() < target.getMinNumberOfTargets()
                    || target.getTargets().size() > target.getMaxNumberOfTargets()) {
                throw rejected(d + " has an invalid number of selections");
            }
            return !list(d.cards).isEmpty();
        }

        @Override
        public void shuffleLibrary(Ability source, Game game) {
            GameEvent before = GameEvent.getEvent(GameEvent.EventType.SHUFFLE_LIBRARY, getId(), source, getId());
            if (game.replaceEvent(before)) {
                return;
            }
            Decision d = need(game, getId(), "shuffle");
            List<UUID> current = getLibrary().getCardList();
            List<UUID> ordered = list(d.cards).stream().map(OracleScriptTest.this::id).collect(Collectors.toList());
            if (ordered.size() != current.size() || !new HashSet<>(ordered).equals(new HashSet<>(current))) {
                throw rejected(d + " must order the cards in the library exactly once");
            }
            for (UUID card : ordered) {
                getLibrary().putOnBottom(game.getCard(card), game);
            }
            game.fireEvent(GameEvent.getEvent(GameEvent.EventType.LIBRARY_SHUFFLED, getId(), source, getId()));
        }

        @Override
        public boolean flipCoinResult(Game game) {
            throw unsupported(position(game, label(getId())) + " requires a coin flip");
        }

        @Override
        public int rollDieResult(int sides, Game game) {
            throw unsupported(position(game, label(getId())) + " requires a die roll");
        }

        @Override
        public boolean scry(int amount, Ability source, Game game) {
            if (amount <= 0 || getLibrary().size() == 0 || game.getStep() == null) {
                return false;
            }
            throw unsupported(position(game, label(getId())) + " requires a scry order");
        }

        @Override
        public SurveilResult doSurveil(int amount, Ability source, Game game) {
            throw unsupported(position(game, label(getId())) + " requires a surveil order");
        }

        @Override
        public TriggeredAbility chooseTriggeredAbility(List<TriggeredAbility> abilities, Game game) {
            throw unsupported(position(game, label(getId())) + " requires a trigger order");
        }

        @Override
        public int chooseReplacementEffect(Map<String, String> effects, Map<String, MageObject> objects, Game game) {
            throw unsupported(position(game, label(getId())) + " requires a replacement effect choice");
        }

        @Override
        public boolean chooseTargetAmount(Outcome outcome, TargetAmount target, Ability source, Game game) {
            throw unsupported(position(game, label(getId())) + " requires a divided target amount");
        }
    }

    private void record(Game game, String priority, String result) {
        boolean limit = "turn_limit".equals(result);
        Map<String, Object> checkpoint = fields("turn", limit ? script.turns : game.getTurnNum(),
                "step", limit ? "cleanup" : step(game), "active", limit ? "" : label(game.getActivePlayerId()),
                "decision", next, "state", state(game));
        if (priority != null) {
            checkpoint.put("priority", priority);
        }
        if (result != null) {
            checkpoint.put("result", result);
        }
        checkpoints.add(checkpoint);
    }

    private Map<String, Object> state(Game game) {
        List<Map<String, Object>> players = new ArrayList<>();
        for (Seat seat : script.players) {
            Player player = game.getPlayer(id(seat.id));
            List<String> hand = cardLabels(player.getHand().getCards(game));
            Collections.sort(hand);
            players.add(fields("id", seat.id, "life", player.getLife(), "poison", player.getCountersCount(CounterType.POISON),
                    "hand", hand, "library", cardLabels(player.getLibrary().getCards(game)),
                    "graveyard", cardLabels(player.getGraveyard().getCards(game)),
                    "mana", manaAmounts(player.getManaPool().getMana())));
        }
        List<Map<String, Object>> battlefield = game.getBattlefield().getAllPermanents().stream()
                .map(perm -> permanent(perm, game)).collect(Collectors.toList());
        battlefield.sort(Comparator.comparing(perm -> (String) perm.get("id")));

        List<String> exile = new ArrayList<>();
        for (ExileZone zone : game.getExile().getExileZones()) {
            for (Card card : zone.getCards(game)) {
                if (card.isFaceDown(game)) {
                    throw unsupported("face-down exile");
                }
                exile.add(label(card.getId()));
            }
        }
        Collections.sort(exile);

        List<Map<String, Object>> stack = new ArrayList<>();
        game.getStack().descendingIterator().forEachRemaining(item -> stack.add(stackItem(item)));
        List<Map<String, Object>> combat = new ArrayList<>();
        for (CombatGroup group : game.getCombat().getGroups()) {
            List<String> blockers = objectLabels(group.getBlockers());
            Collections.sort(blockers);
            for (UUID attacker : group.getAttackers()) {
                combat.add(fields("attacker", label(attacker), "defender", label(group.getDefenderId()),
                        "blockers", blockers, "blocked", group.getBlocked()));
            }
        }
        combat.sort(Comparator.comparing(group -> (String) group.get("attacker")));
        return fields("players", players, "battlefield", battlefield, "exile", exile, "stack", stack, "combat", combat);
    }

    private Map<String, Object> permanent(Permanent perm, Game game) {
        List<String> types = perm.getCardType(game).stream().map(Object::toString)
                .map(OracleScriptTest::lower).sorted().collect(Collectors.toList());
        List<String> subtypes = perm.getSubtype(game).stream().map(Object::toString)
                .map(OracleScriptTest::lower).sorted().collect(Collectors.toList());
        Map<String, Integer> counters = new LinkedHashMap<>();
        perm.getCounters(game).values().forEach(counter -> counters.put(lower(counter.getName()), counter.getCount()));
        Map<String, Object> state = fields("id", label(perm.getId()), "name", perm.getName(),
                "owner", label(perm.getOwnerId()), "controller", label(perm.getControllerId()),
                "types", types, "subtypes", subtypes, "colors", colors(perm.getColor(game)),
                "tapped", perm.isTapped(), "phasedOut", !perm.isPhasedIn(), "faceDown", perm.isFaceDown(game),
                "damage", perm.getDamage(), "counters", counters);
        if (perm.isCreature(game)) {
            state.put("power", perm.getPower().getValue());
            state.put("toughness", perm.getToughness().getValue());
        }
        if (perm.getAttachedTo() != null) {
            state.put("attachedTo", label(perm.getAttachedTo()));
        }
        return state;
    }

    private Map<String, Object> stackItem(StackObject item) {
        Ability ability = item.getStackAbility();
        List<List<String>> targets = targetSlots(ability).stream().map(slot -> objectLabels(slot.getTargets()))
                .collect(Collectors.toList());
        int x = ability.getManaCostsToPay().getVariableCosts().stream().findFirst().map(VariableCost::getAmount).orElse(0);
        boolean spell = item instanceof Spell;
        Map<String, Object> state = fields("id", label(item.getId()), "kind", spell ? "spell" : "ability",
                "name", spell ? item.getName() : "", "source", label(item.getSourceId()),
                "controller", label(item.getControllerId()), "targets", targets, "x", x);
        Modes modes = ability.getModes();
        if (modes.size() > 1) {
            if (modes.getSelectedModes().size() != 1) {
                throw unsupported("stack objects with multiple selected modes");
            }
            state.put("mode", new ArrayList<>(modes.keySet()).indexOf(modes.getSelectedModes().get(0)));
        }
        return state;
    }

    private static List<Target> targetSlots(Ability ability) {
        return ability.getModes().getSelectedModes().stream()
                .flatMap(mode -> ability.getModes().get(mode).getTargets().stream())
                .collect(Collectors.toList());
    }

    private static List<String> colors(ObjectColor color) {
        List<String> result = new ArrayList<>();
        if (color.isWhite()) result.add("White");
        if (color.isBlue()) result.add("Blue");
        if (color.isBlack()) result.add("Black");
        if (color.isRed()) result.add("Red");
        if (color.isGreen()) result.add("Green");
        Collections.sort(result);
        return result;
    }

    private static Map<String, Integer> manaAmounts(Mana mana) {
        Map<String, Integer> counts = new LinkedHashMap<>();
        counts.put("White", mana.getWhite());
        counts.put("Blue", mana.getBlue());
        counts.put("Black", mana.getBlack());
        counts.put("Red", mana.getRed());
        counts.put("Green", mana.getGreen());
        counts.put("Colorless", mana.getColorless());
        counts.values().removeIf(amount -> amount == 0);
        return counts;
    }

    private List<String> cardLabels(Iterable<Card> cards) {
        return labels(cards, Card::getId);
    }

    private List<String> objectLabels(Iterable<UUID> ids) {
        return labels(ids, Function.identity());
    }

    private <T> List<String> labels(Iterable<T> values, Function<T, UUID> getId) {
        List<String> result = new ArrayList<>();
        values.forEach(value -> result.add(label(getId.apply(value))));
        return result;
    }

    private void bind(String label, UUID id) {
        ids.put(label, id);
        labels.put(id, label);
    }

    private UUID id(String ref) {
        UUID id = ids.get(ref);
        if (id == null) {
            throw rejected("unknown ID " + ref + " at decision " + next);
        }
        return id;
    }

    private UUID targetId(String ref, Game game) {
        UUID id = id(ref);
        if (stackIds.contains(ref) && game.getStack().getStackObject(id) == null) {
            throw rejected("stack target " + ref + " has left the stack");
        }
        return id;
    }

    private String label(UUID id) {
        if (id == null) {
            return "";
        }
        String label = labels.get(id);
        if (label == null) {
            throw unsupported("XMage has an object without a script ID at decision " + (next + 1));
        }
        return label;
    }

    private Decision peek() {
        return next < script.decisions.size() ? script.decisions.get(next) : null;
    }

    private Decision need(Game game, UUID player, String kind) {
        Decision d = peek();
        if (!matches(d, game, player, kind)) {
            throw unsupported(position(game, label(player)) + " requires " + kind + " at decision " + (next + 1) + ". Next decision " + d);
        }
        next++;
        return d;
    }

    private boolean matches(Decision d, Game game, UUID player, String kind) {
        return at(d, game, label(player)) && kind.equals(d.kind);
    }

    private boolean at(Decision d, Game game, String player) {
        return d != null && player.equals(d.player) && d.turn == game.getTurnNum() && step(game).equals(d.step);
    }

    private static String step(Game game) {
        PhaseStep step = game.getTurnStepType();
        if (step == null) {
            return "setup";
        }
        switch (step) {
            case END_TURN: return "end_step";
            case FIRST_COMBAT_DAMAGE: return "first_strike_damage";
            default: return lower(step.name());
        }
    }

    private static String position(Game game, String seat) {
        return "T" + game.getTurnNum() + " " + step(game) + " " + seat;
    }

    private static String lower(String text) {
        return text.toLowerCase(Locale.ROOT);
    }

    private static <T> List<T> list(List<T> values) {
        return values == null ? Collections.emptyList() : values;
    }

    private static int bounded(Integer value, int min, int max, Decision d) {
        if (value == null || value < min || value > max) {
            throw rejected(d + " requires a number in [" + min + ", " + max + "]");
        }
        return value;
    }

    private static String sha256(byte[] bytes) throws Exception {
        StringBuilder result = new StringBuilder();
        for (byte value : MessageDigest.getInstance("SHA-256").digest(bytes)) {
            result.append(String.format("%02x", value & 255));
        }
        return result.toString();
    }

    private static Map<String, Object> fields(Object... pairs) {
        Map<String, Object> result = new LinkedHashMap<>();
        for (int i = 0; i < pairs.length; i += 2) {
            result.put((String) pairs[i], pairs[i + 1]);
        }
        return result;
    }

    private static Stop unsupported(String detail) {
        return new Stop("unsupported", detail);
    }

    private static Stop rejected(String detail) {
        return new Stop("rejected", detail);
    }

    private static class Stop extends AssertionError {
        final String status;
        Stop(String status, String detail) {
            super(detail);
            this.status = status;
        }
    }

    private static class Script {
        int version;
        int turns;
        List<Seat> players = Collections.emptyList();
        List<Decision> decisions = Collections.emptyList();
    }

    private static class Seat {
        String id;
        int life;
        List<Entry> hand = Collections.emptyList();
        List<Entry> library = Collections.emptyList();
        List<Entry> battlefield = Collections.emptyList();
    }

    private static class Entry {
        String id;
        String name;
    }

    private static class Decision {
        int turn;
        String step;
        String player;
        String kind;
        String source;
        String stack;
        int ability;
        Integer mode;
        Integer x;
        Boolean yes;
        Integer number;
        String text;
        List<Payment> mana = Collections.emptyList();
        List<List<String>> targets = Collections.emptyList();
        List<String> cards = Collections.emptyList();
        List<Block> blocks = Collections.emptyList();

        @Override
        public String toString() {
            return "T" + turn + " " + step + " " + player + " " + kind + (source == null ? "" : " " + source);
        }
    }

    private static class Payment {
        String source;
        String color;
    }

    private static class Block {
        String blocker;
        String attacker;
    }
}
