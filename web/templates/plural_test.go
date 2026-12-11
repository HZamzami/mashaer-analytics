package templates

import "testing"

func TestCountText(t *testing.T) {
	cases := []struct {
		lang string
		n    int
		key  string
		want string
	}{
		{"ar", 0, "n.request", "0 بلاغ"},
		{"ar", 1, "n.request", "بلاغ واحد"},
		{"ar", 2, "n.request", "بلاغان"},
		{"ar", 2, "n.request.gen", "بلاغين"},
		{"ar", 3, "n.request", "3 بلاغات"},
		{"ar", 10, "n.request", "10 بلاغات"},
		{"ar", 11, "n.request", "11 بلاغًا"},
		{"ar", 99, "n.request", "99 بلاغًا"},
		{"ar", 100, "n.request", "100 بلاغ"},
		{"ar", 102, "n.request", "102 بلاغ"},
		{"ar", 103, "n.request", "103 بلاغات"},
		{"ar", 7747, "n.request", "7,747 بلاغًا"},
		{"ar", 15, "n.contractor.gen", "15 مقاولًا"},
		{"ar", 163, "n.xtime", "163 زمنًا متطرفًا"},
		{"ar", 5, "n.xtime", "5 أزمنة متطرفة"},
		{"en", 1, "n.request", "1 request"},
		{"en", 2, "n.request", "2 requests"},
	}
	for _, c := range cases {
		if got := CountText(c.lang, c.n, c.key); got != c.want {
			t.Errorf("CountText(%s, %d, %s) = %q, want %q", c.lang, c.n, c.key, got, c.want)
		}
	}
	if got := UnitNoun("ar", 1, "n.day"); got != "يوم" {
		t.Errorf("UnitNoun 1 day = %q", got)
	}
}
