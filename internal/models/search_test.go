package models

import "testing"

func TestNormalizeSearch(t *testing.T) {
	for in, want := range map[string]string{
		"إسعاف":            "اسعاف",
		"أَمْنُ  السلامة":  "امن السلامه",
		"مستشفى":           "مستشفي",
		"Air  Conditioner": "air conditioner",
		"مـــكيف":          "مكيف",
		"٩٧":               "97",
		" مربع 97":         "مربع 97",
	} {
		if got := NormalizeSearch(in); got != want {
			t.Errorf("NormalizeSearch(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSearchCond(t *testing.T) {
	c, a := searchCond("50%_off")
	if c != `(search_norm LIKE ? ESCAPE '\')` || a[0] != `%50\%\_off%` {
		t.Errorf("wildcards not escaped: %s %v", c, a)
	}
	c, a = searchCond("44718")
	if len(a) != 2 || a[0] != "44718" {
		t.Errorf("numeric query should also match sr_id: %s %v", c, a)
	}
	if c, _ := searchCond("   "); c != "1 = 1" {
		t.Errorf("blank query: %s", c)
	}
}

func TestParseFilterPowerFields(t *testing.T) {
	f := ParseFilter(map[string][]string{"q": {"  مكيف   مربع  "}, "out": {"ignore"}, "fence": {"24h"}})
	if f.Q != "مكيف مربع" || f.Out != OutIgnore || f.Fence != "24h" {
		t.Errorf("parsed %+v", f)
	}
	f = ParseFilter(map[string][]string{"out": {"drop table"}, "fence": {"1y"}})
	if f.Out != "" || f.Fence != "" {
		t.Errorf("unknown values must be dropped: %+v", f)
	}
	long := ParseFilter(map[string][]string{"q": {string(make([]rune, 200))}})
	if n := len([]rune(long.Q)); n > 80 {
		t.Errorf("q not capped: %d runes", n)
	}
	if v := (Filter{Q: "x", Out: OutOnly, Fence: "3d"}).Values().Encode(); v != "fence=3d&out=only&q=x" {
		t.Errorf("Values = %s", v)
	}
}
