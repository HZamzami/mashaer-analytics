package web

// Go port of the measurable checks in the dataviz skill's validate_palette.js
// (OKLab ΔE×100, Machado 2009 CVD simulation, WCAG contrast). It guards the
// Kidana-kit colours used to encode data on the map and in the charts.

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
)

var machado = map[string][3][3]float64{
	"protan": {{0.152286, 1.052583, -0.204868}, {0.114503, 0.786281, 0.099216}, {-0.003882, -0.048116, 1.051998}},
	"deutan": {{0.367322, 0.860646, -0.227968}, {0.280085, 0.672501, 0.047413}, {-0.011820, 0.042940, 0.968881}},
	"tritan": {{1.255528, -0.076749, -0.178779}, {-0.078411, 0.930809, 0.147602}, {0.004733, 0.691367, 0.303900}},
}

func hexLin(h string) [3]float64 {
	h = strings.TrimPrefix(strings.TrimSpace(h), "#")
	var out [3]float64
	for i := range 3 {
		v, _ := strconv.ParseUint(h[i*2:i*2+2], 16, 8)
		c := float64(v) / 255
		if c <= 0.04045 {
			out[i] = c / 12.92
		} else {
			out[i] = math.Pow((c+0.055)/1.055, 2.4)
		}
	}
	return out
}

func oklabFromLin(c [3]float64) [3]float64 {
	l := math.Cbrt(0.4122214708*c[0] + 0.5363325363*c[1] + 0.0514459929*c[2])
	m := math.Cbrt(0.2119034982*c[0] + 0.6806995451*c[1] + 0.1073969566*c[2])
	s := math.Cbrt(0.0883024619*c[0] + 0.2817188376*c[1] + 0.6299787005*c[2])
	return [3]float64{
		0.2104542553*l + 0.7936177850*m - 0.0040720468*s,
		1.9779984951*l - 2.4285922050*m + 0.4505937099*s,
		0.0259040371*l + 0.7827717662*m - 0.8086757660*s,
	}
}

func simulate(h, kind string) [3]float64 {
	c, M := hexLin(h), machado[kind]
	var out [3]float64
	for i := range 3 {
		out[i] = math.Max(0, math.Min(1, M[i][0]*c[0]+M[i][1]*c[1]+M[i][2]*c[2]))
	}
	return out
}

func deltaE(a, b, kind string) float64 {
	var la, lb [3]float64
	if kind == "" {
		la, lb = oklabFromLin(hexLin(a)), oklabFromLin(hexLin(b))
	} else {
		la, lb = oklabFromLin(simulate(a, kind)), oklabFromLin(simulate(b, kind))
	}
	return 100 * math.Sqrt((la[0]-lb[0])*(la[0]-lb[0])+(la[1]-lb[1])*(la[1]-lb[1])+(la[2]-lb[2])*(la[2]-lb[2]))
}

func relLum(h string) float64 {
	c := hexLin(h)
	return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2]
}

func contrast(a, b string) float64 {
	x, y := relLum(a), relLum(b)
	if x < y {
		x, y = y, x
	}
	return (x + 0.05) / (y + 0.05)
}

type pairResult struct {
	worstCVD, worstNormal float64
	cvdPair, normalPair   string
}

func checkPairs(p []string, all bool) pairResult {
	r := pairResult{worstCVD: 999, worstNormal: 999}
	var pairs [][2]int
	for i := range len(p) {
		for j := i + 1; j < len(p); j++ {
			if all || j == i+1 {
				pairs = append(pairs, [2]int{i, j})
			}
		}
	}
	for _, pr := range pairs {
		a, b := p[pr[0]], p[pr[1]]
		for _, k := range []string{"protan", "deutan"} {
			if d := deltaE(a, b, k); d < r.worstCVD {
				r.worstCVD, r.cvdPair = d, fmt.Sprintf("%s↔%s (%s)", a, b, k)
			}
		}
		if d := deltaE(a, b, ""); d < r.worstNormal {
			r.worstNormal, r.normalPair = d, a+"↔"+b
		}
	}
	return r
}

// Kidana kit colours that encode data. Order matters (fixed, never cycled).
var (
	// Category pins & chart series: gold, green, ink — the only 3-colour set of
	// kit brand hues that clears the all-pairs gates (sky↔gold is ΔE 14.0 < 15;
	// ink-60/gold-50 sit on top of gold). "Other" is a hollow ring (shape, not
	// a 4th fill), never a generated hue.
	categorical = []string{"#B59666", "#627D4C", "#4C4F53"}
	// Priority pins: P1 = fail (brick), normal = sky.
	priority = []string{"#A65A4E", "#93BBCA"}
	// Diverging poles for response-vs-target: faster = sky, slower = fail.
	// (green↔fail collapses to ΔE 0.5 under deuteranopia — the classic
	// red/green trap — so green is not used as a pole.)
	diverging = []string{"#93BBCA", "#A65A4E"}
)

func TestPaletteSeparation(t *testing.T) {
	cases := []struct {
		name string
		p    []string
		all  bool // maps/scatter need all pairs separable
	}{
		{"categorical (map pins, all pairs)", categorical, true},
		{"priority (map pins)", priority, true},
		{"diverging poles", diverging, true},
	}
	for _, c := range cases {
		r := checkPairs(c.p, c.all)
		t.Logf("%-36s worst CVD ΔE %.1f %s · worst normal ΔE %.1f %s", c.name, r.worstCVD, r.cvdPair, r.worstNormal, r.normalPair)
		for _, h := range c.p {
			t.Logf("    %s contrast vs white %.2f:1", h, contrast(h, "#ffffff"))
		}
		if r.worstNormal < 15 {
			t.Errorf("%s: normal-vision ΔE %.1f below hard floor 15 (%s)", c.name, r.worstNormal, r.normalPair)
		}
		// CVD below 6 is a hard fail; 6–8 is legal only with secondary encoding,
		// which the dashboard always provides (ring/shape + legend + table view).
		if r.worstCVD < 6 {
			t.Errorf("%s: CVD ΔE %.1f below floor 6 (%s)", c.name, r.worstCVD, r.cvdPair)
		}
	}
}
