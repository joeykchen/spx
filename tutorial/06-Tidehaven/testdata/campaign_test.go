package main

import (
	"slices"
	"testing"
)

// Follow one captain through every chapter. Only the first pickup at each
// salvage stop is used, so this route is independent of random respawns.
func TestCampaignToFinalStorm(t *testing.T) {
	t.Setenv("TIDEHAVEN_SAVE_DIR", t.TempDir())
	g := newHarbor()
	paths := []func(*testing.T, *Game){
		lightFirstBeacon, supplyConvoy, recoverChests, rescueFromIce, withstandStorms,
	}
	medals := g.logbook.Stars
	for chapter, play := range paths {
		g.startLevel(chapter, 0)
		tick(g, 16*40)
		if g.chapter != chapter || g.mode != playing || g.started || g.elapsed != 0 ||
			len(g.route) != 0 || g.choice != 0 || g.logbook.Stars != medals {
			t.Fatalf("chapter %d did not start idle with previous medals intact", chapter+1)
		}
		play(t, g)
		earned := g.logbook.Stars[chapter]
		if g.mode != won || earned < 1 || earned > 3 {
			t.Fatalf("chapter %d ended in mode %d with %d stars (%s)", chapter+1, g.mode, earned, g.notice)
		}
		medals[chapter] = earned
		if g.logbook.Stars != medals {
			t.Fatalf("chapter %d changed unrelated medals: %v", chapter+1, g.logbook.Stars)
		}
		t.Logf("chapter %d: %.2fs, %d hull, %d stars", chapter+1, g.elapsed, g.hull, earned)
	}
	click(g, 640, 444)
	if g.mode != ending {
		t.Fatal("last chapter should lead to the campaign ending")
	}
	click(g, 640, 510)
	if g.mode != chart || g.selected != cape || g.inVoyage {
		t.Fatal("ending did not return to a completed chart")
	}
	// Failing a replay must not revoke victories or unlocks.
	g.startLevel(0, 0)
	stop(g, 4)
	tick(g, 16*180)
	if g.mode != lost || g.logbook.Stars != medals {
		t.Fatalf("replay outcome %d with medals %v, expected loss and %v", g.mode, g.logbook.Stars, medals)
	}
}

func lightFirstBeacon(t *testing.T, g *Game) {
	for _, i := range []int{4, 5, 6} {
		visit(t, g, i)
	}
	buildAt(t, g, lodge, 0)
	for _, i := range []int{7, 8, 9, 10, 0, 1, 2, rescueStop, islandStop, rescueStop, rescueStop} {
		visit(t, g, i)
	}
	buildAt(t, g, beacon, 1)
}

func supplyConvoy(t *testing.T, g *Game) {
	buildAt(t, g, farm, 0)
	for _, i := range []int{4, 7, 2} {
		visit(t, g, i)
	}
	for delivery := 1; delivery <= 5; delivery++ {
		visit(t, g, rescueStop)
		if g.shipsAided != delivery {
			t.Fatalf("delivery %d failed (%s)", delivery, g.notice)
		}
		if delivery < 5 && (g.mode != playing || g.available(rescueStop)) {
			t.Fatalf("missing convoy cooldown after delivery %d", delivery)
		}
	}
}

func requireBlockedStop(t *testing.T, g *Game, i int) {
	t.Helper()
	stop(g, i)
	if len(g.route) != 0 || g.mode != playing {
		t.Fatalf("chapter %d allowed early access to stop %d", g.chapter+1, i)
	}
}

func recoverChests(t *testing.T, g *Game) {
	requireBlockedStop(t, g, 0)
	buildAt(t, g, radar, 1)
	visit(t, g, 2)
	visit(t, g, 0)
	visit(t, g, 5)
	requireBlockedStop(t, g, islandStop)
	for _, i := range []int{9, 4, 7, 8, 10, 1, 6, islandStop} {
		visit(t, g, i)
	}
	// The arch replaces three stops in a different order on each run.
	for _, rune := range []int{runeOne, runeTwo, runeThree} {
		i := slices.Index(g.cargo, rune)
		if i < 0 {
			t.Fatalf("missing seal %d after opening the arch", rune)
		}
		if rune == runeOne {
			last := slices.Index(g.cargo, runeThree)
			if last < 0 {
				t.Fatal("the final seal was not visible")
			}
			requireBlockedStop(t, g, last)
		}
		visit(t, g, i)
	}
}

func rescueFromIce(t *testing.T, g *Game) {
	requireBlockedStop(t, g, 0)
	buildAt(t, g, lodge, 1)
	for _, i := range []int{4, 7, 2} {
		visit(t, g, i)
	}
	for _, i := range []int{0, 5, 9} {
		before := g.crew
		visit(t, g, i)
		if g.crew != before+1 {
			t.Fatalf("iceberg %d did not release a survivor", i)
		}
	}
	visit(t, g, islandStop)
	if g.mode != playing || g.cargo[islandStop] != fire {
		t.Fatal("reaching the cabin should start the campfire phase")
	}
	// An operating mill can keep the camp warm without random drops.
	tick(g, 16*50)
	if g.recovered != 3 {
		t.Fatalf("camp supplied for %d intervals instead of three", g.recovered)
	}
}

func withstandStorms(t *testing.T, g *Game) {
	g.choose(beacon)
	if g.choice != 0 {
		t.Fatal("final beacon available before activating the buoys")
	}
	buildAt(t, g, wall, 1)
	for _, i := range []int{4, 7, 6, 5, 9, 10, 0, 2, 1, 8} {
		visit(t, g, i)
	}
	// Wait for the mill to finish producing the beacon materials.
	tick(g, 16*46-int(g.elapsed*16))
	buildAt(t, g, beacon, 2)
	tick(g, 16*60-int(g.elapsed*16)-1)
	if g.mode != playing || g.hull <= 0 {
		t.Fatal("beacon bypassed the third storm or defenses failed")
	}
	tick(g, 1)
}

func TestChartAndBriefing(t *testing.T) {
	g := newHarbor()
	g.openChart()
	click(g, portX[shoals], portY[shoals])
	if g.mode != chart || g.selected != bay || g.lockedTime <= 0 {
		t.Fatal("clicking a locked port should leave the chart open with feedback")
	}
	tick(g, 16*2)
	if g.lockedTime > 0 {
		t.Fatal("lock feedback did not expire")
	}
	g.numberKey(5)
	if g.mode != chart || g.selected != bay {
		t.Fatal("number shortcut bypassed a locked chapter")
	}
	click(g, portX[bay], portY[bay])
	if g.mode != brief || g.selected != bay {
		t.Fatal("first port did not open the departure briefing")
	}
	click(g, 450, 540) // Back
	if g.mode != chart || g.started {
		t.Fatal("back started a new voyage")
	}
	click(g, 640, 650) // Inspect selected port
	click(g, 840, 410) // Builder
	click(g, 720, 540) // Depart
	if g.mode != playing || g.chapter != bay || g.perk != builder || g.started {
		t.Fatal("departure ignored the selected port or perk")
	}
}

func TestChartPreservesVoyage(t *testing.T) {
	g := newHarbor()
	g.startLevel(bay, captain)
	stop(g, 4)
	tick(g, 2)
	g.numberKey(farm)
	if g.choice != farm {
		t.Fatal("number shortcut did not select a building")
	}
	elapsed, pos := g.elapsed, g.boatPos
	g.openChart() // Same action as M during play.
	g.numberKey(1)
	g.numberKey(2)
	tick(g, 16*g.period)
	if g.mode != brief || g.chosenPerk != cook || g.perk != captain || g.choice != 0 ||
		g.elapsed != elapsed || g.boatPos != pos || g.orderOf(4) != 1 {
		t.Fatal("chart or briefing advanced the trip, lost orders or changed the active perk")
	}
	click(g, 450, 540)
	click(g, 1050, 655) // Resume the original voyage.
	tick(g, 16)
	if g.mode != playing || g.collected != 1 || g.perk != captain {
		t.Fatal("resume did not complete the original route")
	}
	click(g, 70, 205) // HUD map button
	if g.mode != chart {
		t.Fatal("map button did not return to the chart")
	}
}

func TestRetryKeepsBestMedalAndUnlock(t *testing.T) {
	t.Setenv("TIDEHAVEN_SAVE_DIR", t.TempDir())
	g := newHarbor()
	g.saveFile = profilePath()
	log, ok := readProfile(g.saveFile)
	if !ok {
		t.Fatal("fresh campaign save unavailable")
	}
	g.logbook = log
	g.startLevel(bay, captain)
	lightFirstBeacon(t, g)
	best := g.medals
	if best != 3 || !g.unlocked(shoals) || g.unlocked(ruins) || g.inVoyage {
		t.Fatal("first win should grant three stars and unlock only the next port")
	}
	click(g, 753, 510) // Retry
	if g.mode != playing || g.perk != captain || g.medals != 0 || !g.inVoyage {
		t.Fatal("retry did not reset the result and keep the crew perk")
	}
	// Cancel the first order, then wait out an extra storm for a weaker win.
	stop(g, 4)
	stop(g, 4)
	tick(g, 16*g.period)
	lightFirstBeacon(t, g)
	if g.mode != won || g.medals >= best || g.logbook.Stars[bay] != best {
		t.Fatal("lower scoring replay replaced the best medal")
	}
	saved, ok := readProfile(g.saveFile)
	if !ok || saved.Stars[bay] != best || saved.Recent != shoals {
		t.Fatalf("saved campaign lost the best medal or next chapter: %+v", saved)
	}
	click(g, 640, 444) // Next chapter
	if g.mode != brief || g.selected != shoals {
		t.Fatal("next chapter skipped its briefing")
	}
	g.numberKey(2)
	click(g, 720, 540)
	if g.chapter != shoals || g.perk != cook || g.started || g.mode != playing || g.hasLens {
		t.Fatal("new chapter retained the previous voyage or perk")
	}
	requireBlockedStop(t, g, rescueStop) // Supply requires an operating farm.
}

func TestPerksAndBreakwater(t *testing.T) {
	// Compare the same route, meals and weather under each recruitment choice.
	run := func(perk int, fortify bool) (float64, int, int) {
		g := newHarbor()
		g.startLevel(bay, perk)
		if fortify {
			buildAt(t, g, wall, 0)
		}
		visit(t, g, 4)
		arrival := g.elapsed
		tick(g, 16*g.period-int(g.elapsed*16))
		return arrival, g.food, g.hull
	}
	fast, food, hull := run(captain, false)
	normal, stocked, _ := run(cook, false)
	_, _, braced := run(builder, false)
	_, _, fortified := run(builder, true)
	if fast >= normal || stocked <= food || braced != hull+5 || fortified != braced+15 {
		t.Fatalf("speed %.2f/%.2f, food %d/%d, hull %d/%d/%d", fast, normal, food, stocked, hull, braced, fortified)
	}
}

func TestRadarExtendsRoute(t *testing.T) {
	g := newHarbor()
	buildAt(t, g, radar, 0)
	for _, stopID := range []int{4, 5, 7, 8, 9} {
		stop(g, stopID)
	}
	if g.orderOf(8) != 4 || g.orderOf(9) != 0 {
		t.Fatalf("radar should allow four queued stops, got %v", g.route)
	}
	stop(g, 5)
	stop(g, 9)
	if g.orderOf(9) != 4 || g.orderOf(8) != 3 {
		t.Fatalf("radar route could not be reordered: %v", g.route)
	}
}

func TestCostsRecheckedAtArrival(t *testing.T) {
	g := newHarbor()
	g.startLevel(ruins, captain)
	buildAt(t, g, radar, 1)
	g.food, g.metal = 4, 2
	stop(g, 0)
	stop(g, 5)
	if len(g.route) != 2 || g.food != 4 || g.metal != 2 {
		t.Fatal("queueing must not spend any supplies")
	}
	tick(g, 16*5)
	if g.food != 0 || g.metal != 0 || g.recovered != 1 || g.cargo[5] != chest ||
		!g.available(5) || g.notice != "diveCost" {
		t.Fatal("the second dive must be left available until the player restocks")
	}
}

func TestRadarCannotBeDismantledWithFourOrders(t *testing.T) {
	g := newHarbor()
	buildAt(t, g, radar, 0)
	for _, i := range []int{0, 1, 2, 4} {
		stop(g, i)
	}
	g.dismantle(0)
	if g.buildings[0] != radar || len(g.route) != 4 {
		t.Fatal("removing a radar would leave the route over capacity")
	}
	stop(g, 4)
	g.dismantle(0)
	if g.buildings[0] != 0 || g.timber != 8 || g.metal != 2 {
		t.Fatal("expected half the radar's construction cost after cancelling the last order")
	}
}

func TestChapterStartsWithFreshLayout(t *testing.T) {
	g := newHarbor()
	for chapter, plan := range voyages {
		g.startLevel(chapter, cook)
		g.cargo[0], g.buildings[0], g.collected = 0, wall, 5
		g.startLevel(chapter, builder)
		if !slices.Equal(g.cargo, plan.stops[:]) || !slices.Equal(g.buildings, plan.plots[:]) || g.collected != 0 || g.stormIn != plan.period {
			t.Fatalf("chapter %d retained a previous attempt", chapter)
		}
	}
}

// A route to all 15 stars that does not require a lucky random respawn.
// Delay the final beacon until repairs are complete after the third storm.
func TestPerfectCampaignAndGuardRecord(t *testing.T) {
	t.Setenv("TIDEHAVEN_SAVE_DIR", t.TempDir())
	g := newHarbor()
	g.saveFile = profilePath()
	g.logbook = CaptainLog{Version: 1, Muted: true}
	for chapter, play := range []func(*testing.T, *Game){lightFirstBeacon, supplyConvoy, recoverChests} {
		g.startLevel(chapter, captain)
		play(t, g)
		if g.medals != 3 {
			t.Fatalf("chapter %d earned %d stars", chapter+1, g.medals)
		}
	}
	g.startLevel(fjord, builder)
	buildAt(t, g, lodge, 1)
	for _, i := range []int{4, 7, 2, 0, 5, 9, 11, 1, 8} {
		visit(t, g, i)
	}
	tick(g, 16*48)
	if g.mode != won || g.medals != 3 {
		t.Fatalf("fjord ended with %d stars, %d hull at %.2fs", g.medals, g.hull, g.elapsed)
	}
	g.startLevel(cape, builder)
	buildAt(t, g, wall, 1)
	for _, i := range []int{4, 7, 6, 5, 9, 10, 0, 2, 1, 8} {
		visit(t, g, i)
	}
	if g.cargo[2] != supplies {
		t.Fatal("fifth salvage should leave a supply cache")
	}
	visit(t, g, 2)
	tick(g, 16*42-int(g.elapsed*16))
	g.choose(repair)
	tick(g, 16*22)
	g.choose(repair)
	buildAt(t, g, beacon, 2)
	if g.mode != won || g.logbook.Stars != [5]int{3, 3, 3, 3, 3} {
		t.Fatalf("campaign %v, hull %d, day %d", g.logbook.Stars, g.hull, g.day)
	}
	click(g, 640, 444)
	click(g, 770, 520)
	if !g.escorting || !g.inVoyage || g.mode != playing || g.objective() != "sendFood" {
		t.Fatal("epilogue did not start a watch")
	}
	visit(t, g, rescueStop)
	saved, ok := readProfile(g.saveFile)
	if !ok || saved.BestAid != 1 || saved.Stars != g.logbook.Stars || g.mode != playing {
		t.Fatalf("first guard delivery lost its record or milestones: %+v", saved)
	}
}

func TestChartPinsAndToolbarHitAreas(t *testing.T) {
	g := newHarbor()
	for i := range voyages {
		if portAt(portX[i], portY[i]) != i {
			t.Fatalf("port %d cannot be selected", i)
		}
	}
	for kind := 1; kind < len(recipes); kind++ {
		g.pointAt(cardCenter(kind), 650)
		if g.hoverCard != kind {
			t.Fatalf("tool %d matched %d", kind, g.hoverCard)
		}
	}
	stop(g, 7)
	x, y := g.stopPosition(7)
	click(g, x, y-g.markerHeight(7))
	if len(g.route) != 0 || y-g.markerHeight(7) <= 228 {
		t.Fatal("stop seven is obscured or its pin cannot be cancelled")
	}
}
