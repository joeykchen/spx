package scratch

import (
	"math"
	"strconv"
	"testing"
)

func TestShortDecimalAndFallback(t *testing.T) {
	for _, text := range []string{"0", "00", "0123", "999999999999999", "9007199254740993", "-0", "1e3", "0.1", "10.", "+3"} {
		got, ok := parseNumber(text)
		want, err := strconv.ParseFloat(text, 64)
		if !ok || err != nil || math.Float64bits(got) != math.Float64bits(want) {
			t.Fatalf("parseNumber(%q) = %v, want %v", text, got, want)
		}
	}
	for _, text := range []string{"", "1x", "1_0", "2 4"} {
		if _, ok := parseNumber(text); ok {
			t.Fatalf("unexpected numeric %q", text)
		}
	}
}

func TestFastListComparisonMatchesGeneralRule(t *testing.T) {
	ints := []int{-1 << 30, -1, 0, 1, 1 << 30}
	if strconv.IntSize == 64 {
		large := int64(1 << 53)
		ints = append(ints, int(large-1), int(large), int(large+1))
	}
	for _, a := range ints {
		if Equal("", WrapValue(a)) || Equal(WrapValue(a), "") {
			t.Errorf("blank matched %d", a)
		}
		list := NewList(a)
		for _, b := range ints {
			want := nearlyEqual(float64(a), float64(b))
			if Equal(a, WrapValue(b)) != want || list.Contains(WrapValue(b)) != want {
				t.Errorf("comparison mismatch %d %d", a, b)
			}
		}
	}
}

func TestIndexOfFirstEquivalentItem(t *testing.T) {
	var l List
	l.Init(nil, "", false, 0, "1", 1, WrapValue("02"), 2, 3.0, 3)
	for n, want := range []int{2, 4, 6, 8, ListInvalid} {
		if got := l.IndexOf(WrapValue(n)); got != want {
			t.Errorf("IndexOf(%d) = %d, want %d", n, got, want)
		}
	}
}

func TestOutOfRangeComparison(t *testing.T) {
	l := NewList(0)
	blank := l.At(l.Len())
	for _, v := range []any{nil, "", Value{}, 0, -1, 1.5, false, math.NaN(), math.Inf(1), "0", "\x00", "ß", "中", "🟠"} {
		want := 1
		if ToString(UnwrapValue(v)) == "" {
			want = 0
		}
		if Equal(blank, v) != (want == 0) || Compare(v, blank) != want ||
			CompareExact(blank, v) != -want || CompareExact(v, blank) != want {
			t.Fatalf("unexpected comparison of blank and %#v", v)
		}
	}
}
