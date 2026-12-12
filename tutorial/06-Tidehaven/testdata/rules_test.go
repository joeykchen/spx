package main

import (
	"slices"
	"testing"
)

// Run these tests with an XGo-generated main package. No renderer is needed.
func newHarbor() *Game {
	g := new(Game).XGo_Init()
	g.muted = true
	g.resetHarbor()
	return g
}

// A 1/16s tick is below the game's delta cap and lands exactly on meal boundaries.
func tick(g *Game, n int) {
	for range n {
		g.advance(1.0 / 16)
	}
}

func click(g *Game, x, y float64) {
	g.pointAt(x, y)
	g.tap(x, y)
}

func stop(g *Game, i int) {
	x, y := g.stopPosition(float64(i))
	click(g, x, y)
}

func visit(t *testing.T, g *Game, i int) {
	t.Helper()
	for range 16 * 15 {
		if g.available(i) {
			break
		}
		tick(g, 1)
	}
	stop(g, i)
	if g.orderOf(i) != 1 {
		t.Fatalf("stop %d unavailable at %.2fs (%s)", i, g.elapsed, g.notice)
	}
	for range 16 * 5 {
		if len(g.route) == 0 && g.boatPos == float64(i) {
			return
		}
		tick(g, 1)
	}
	t.Fatalf("never reached %d, position %.2f, queue %v", i, g.boatPos, g.route)
}

func buildAt(t *testing.T, g *Game, kind, plot int) {
	t.Helper()
	click(g, float64(115+150*(kind-1)), 650)
	if g.choice != kind {
		t.Fatalf("cannot select %d (%s), wood %d, metal %d", kind, g.notice, g.timber, g.metal)
	}
	click(g, g.plotX[plot], g.plotY[plot])
	if g.buildings[plot] != kind || g.choice != 0 {
		t.Fatalf("failed to place %d at %d (%s)", kind, plot, g.notice)
	}
}

func TestVoyageToVictory(t *testing.T) {
	// Only click and wait. The starting cargo suffices regardless of which bundles respawn.
	g := newHarbor()
	if g.objective() != "salvage" {
		t.Fatal(g.objective())
	}
	visit(t, g, 4)
	if g.objective() != "rescue" {
		t.Fatal(g.objective())
	}
	visit(t, g, 5)
	visit(t, g, 6)
	if g.objective() != "lodge" {
		t.Fatal(g.objective())
	}
	buildAt(t, g, lodge, 0)
	if g.capacity() != 6 || g.objective() != "four" {
		t.Fatal("lodge did not unlock more crew")
	}
	for _, i := range []int{7, 8, 9, 10, 0, 1, 2, 6} {
		visit(t, g, i)
	}
	if g.objective() != "explore" || g.crew != 4 || g.collected != 9 {
		t.Fatal("wreck should be reachable with four crew")
	}
	visit(t, g, 11)
	if !g.hasLens || g.objective() != "six" || g.blocked(wreck) != "searched" {
		t.Fatal("wreck reward not unique")
	}
	g.dismantle(0)
	if g.buildings[0] != lodge || g.notice != "inUse" {
		t.Fatal("occupied lodge must remain in place")
	}
	visit(t, g, 6)
	visit(t, g, 6)
	if g.crew != 6 || g.cargo[6] != 0 || g.objective() != "light" {
		t.Fatal("crew objective did not finish")
	}
	buildAt(t, g, beacon, 1)
	if g.mode != won || g.timber != 0 || g.metal != 1 {
		t.Fatalf("outcome %d, resources %d/%d", g.mode, g.timber, g.metal)
	}
	t.Logf("Won after %.2fs, day %d, hull %d, rations %d", g.elapsed, g.day, g.hull, g.food)
	then := g.elapsed
	tick(g, 16*dayLength)
	if g.elapsed != then || g.mode != won {
		t.Fatal("terminal state advanced")
	}
	click(g, 753, 510)
	if g.mode != playing || g.hasLens || g.crew != 2 || !g.available(6) || g.countBuildings(beacon) != 0 || g.collected != 0 {
		t.Fatal("victory restart retained progress")
	}
}

func TestRouteChangesAndSupplyCooldown(t *testing.T) {
	g := newHarbor()
	for _, i := range []int{0, 1, 2, 4} {
		stop(g, i)
	}
	if !slices.Equal(g.route, []int{0, 1, 2}) || g.notice != "busy" {
		t.Fatalf("queue limit: %v %s", g.route, g.notice)
	}
	tick(g, 2)
	stop(g, 1)
	if g.orderOf(2) != 2 {
		t.Fatal("cancelling middle stop did not renumber later stops")
	}
	stop(g, 0)
	if !slices.Equal(g.route, []int{2}) {
		t.Fatalf("cancelling current destination: %v", g.route)
	}
	tick(g, 16)
	if len(g.route) != 0 || g.boatPos != 2 || g.metal != 7 || g.food != 14 || g.timber != 12 || g.collected != 1 {
		t.Fatal("wrong pickup after rerouting")
	}
	stop(g, 2)
	if len(g.route) != 0 || g.available(2) {
		t.Fatal("depleted cargo is selectable")
	}
	tick(g, 8*16)
	if !g.available(2) || g.cargo[2] < wood || g.cargo[2] > rations {
		t.Fatal("cargo did not replenish")
	}
}

func TestIdleAndPause(t *testing.T) {
	g := newHarbor()
	tick(g, 16*dayLength)
	if g.started || g.elapsed != 0 || g.hull != 100 || g.day != 1 {
		t.Fatal("survival timer ran before first action")
	}
	stop(g, 0)
	tick(g, 2)
	elapsed, clock, pos := g.elapsed, g.clockTime, g.boatPos
	click(g, 1190, 40)
	click(g, 190, 650)
	g.choose(mill)
	tick(g, 16*dayLength)
	if g.mode != guide || g.choice != 0 || g.elapsed != elapsed || g.clockTime != clock || g.boatPos != pos || g.orderOf(0) != 1 {
		t.Fatal("pause allowed movement, orders or time to advance")
	}
	click(g, 510, 510)
	tick(g, 16*2)
	if g.mode != playing || g.collected != 1 || g.timber != 16 {
		t.Fatal("resume lost pending order")
	}
}

func TestStormLossAndReset(t *testing.T) {
	g := newHarbor()
	stop(g, 0)
	for _, want := range []int{80, 55, 25, 0} {
		tick(g, dayLength*16)
		if g.hull != want || g.food != 14 {
			t.Fatalf("day %d hull %d want %d, food %d", g.day, g.hull, want, g.food)
		}
	}
	if g.mode != lost {
		t.Fatal("hull depletion did not end the game")
	}
	g.choose(repair)
	if g.hull != 0 {
		t.Fatal("repairs still allowed after loss")
	}
	click(g, 640, 510)
	if !g.muted || g.mode != playing || g.started || g.hull != 100 || g.timber != 12 || g.elapsed != 0 || g.day != 1 || g.nextMeal != 9 || g.stormIn != dayLength || g.boatPos != 3 || len(g.route) != 0 || g.readyAt[0] != 0 {
		t.Fatal("restart failed to restore initial state")
	}
}

func TestEconomyAndRepairs(t *testing.T) {
	g := newHarbor()
	g.choose(repair)
	if g.notice != "healthy" || g.started || g.timber != 12 {
		t.Fatal("spent on unnecessary repair")
	}
	g.choose(mill)
	g.place(4)
	if g.notice != "occupied" || g.timber != 12 || g.buildings[4] != pier {
		t.Fatal("occupied plot accepted replacement")
	}
	g.place(0)
	if g.timber != 3 || g.metal != 1 || !g.started {
		t.Fatal("wrong mill cost")
	}
	g.choose(farm)
	if g.notice != "poor" || g.choice != 0 {
		t.Fatal("unaffordable purchase accepted")
	}
	tick(g, 9*16)
	if g.timber != 5 || g.metal != 2 || g.food != 14 {
		t.Fatal("mill or pier yield incorrect")
	}
	g.dismantle(0)
	if g.timber != 9 || g.metal != 3 || g.buildings[0] != 0 {
		t.Fatal("expected rounded-down half refund")
	}
	tick(g, 27*16)
	g.choose(repair)
	if g.timber != 5 || g.metal != 2 || g.hull != 100 || g.notice != "fixed" {
		t.Fatal("wrong repair cost or HP cap")
	}
}

func TestCrewAndFoodChecksOnArrival(t *testing.T) {
	g := newHarbor()
	stop(g, 11)
	if g.notice != "needCrew" || g.started || len(g.route) != 0 || g.buildError(beacon) != "locked" {
		t.Fatal("wreck or beacon unlocked early")
	}
	visit(t, g, 6)
	tick(g, 14*16)
	stop(g, 6)
	if g.notice != "full" || len(g.route) != 0 || g.crew != 3 {
		t.Fatal("rescued without a bed")
	}
	buildAt(t, g, lodge, 0)
	visit(t, g, 6)
	if g.buildError(lodge) != "enoughBeds" {
		t.Fatal("duplicate lodge allowed")
	}
	// Leave with exactly six rations half a second before a meal is due.
	g.food = 6
	tick(g, 16*g.nextMeal-int(16*g.elapsed)-8)
	visit(t, g, 11)
	if g.notice != "needFood" || g.hasLens || g.food != 4 {
		t.Fatal("wreck was not revalidated after eating in transit")
	}
	tick(g, 27*16)
	if g.hull != 70 || g.food != 0 || g.notice != "hungry" {
		t.Fatalf("starvation plus storm: hull %d food %d note %s", g.hull, g.food, g.notice)
	}
}

func TestFarmAndStorageLimits(t *testing.T) {
	g := newHarbor()
	buildAt(t, g, farm, 2)
	tick(g, 9*16)
	if g.food != 18 {
		t.Fatalf("farm + pier - crew produced %d", g.food-14)
	}
	g.timber, g.metal, g.food = 98, 98, 98
	for _, i := range []int{0, 1, 2} {
		visit(t, g, i)
	}
	if g.timber != 99 || g.metal != 99 || g.food != 99 {
		t.Fatal("salvage exceeded storage")
	}
	g.dismantle(2)
	if g.timber != 99 || g.metal != 99 {
		t.Fatal("refund exceeded storage")
	}
}

func TestGuardAndTrade(t *testing.T) {
	g := newHarbor()
	g.timber, g.metal, g.food = 28, 12, 40
	buildAt(t, g, lodge, 0)
	g.crew, g.hasLens, g.cargo[rescueStop] = 6, true, 0
	buildAt(t, g, beacon, 1)
	click(g, 500, 515)
	if !g.escorting || g.objective() != "sendFood" || g.buildError(beacon) != "lit" {
		t.Fatal("expected guard mode after selecting continue")
	}
	visit(t, g, islandStop)
	if g.timber != 5 || g.metal != 3 || g.food != 32 {
		t.Fatal("incorrect trade rate")
	}
	visit(t, g, rescueStop)
	if g.shipsAided != 1 || g.food != 26 || g.objective() != "sendWood" {
		t.Fatal("food delivery did not advance to timber")
	}
	tick(g, 16*12)
	stop(g, rescueStop)
	if g.notice != "sendWood" || len(g.route) != 0 {
		t.Fatal("insufficient wood still scheduled a delivery")
	}
	visit(t, g, islandStop)
	visit(t, g, rescueStop)
	if g.shipsAided != 2 || g.timber != 4 || g.objective() != "sendParts" {
		t.Fatal("wood delivery did not advance to parts")
	}
	visit(t, g, rescueStop)
	if g.shipsAided != 3 || g.metal != 2 || g.objective() != "sendFood" {
		t.Fatal("parts delivery did not reset the request cycle")
	}
	g.resetHarbor()
	if g.escorting || g.shipsAided != 0 || g.cargo[islandStop] != wreck {
		t.Fatal("restart retained guard state")
	}
}

func TestSupplyRunWhileChoosingPlot(t *testing.T) {
	g := newHarbor()
	g.escorting, g.shipsAided, g.cargo[rescueStop] = true, 1, relief
	// Start a delivery via the SOS label, then preview a workshop before arrival.
	click(g, 124, 287)
	g.choose(mill)
	tick(g, 2*16)
	if g.shipsAided != 2 || g.timber != 6 || g.choice != mill {
		t.Fatal("expected the aid delivery to use six wood during the preview")
	}
	click(g, g.plotX[1], g.plotY[1])
	if g.timber != 6 || g.choice != 0 || g.notice != "poor" || g.buildings[1] != 0 {
		t.Fatal("placing a building spent materials already delivered")
	}
}
