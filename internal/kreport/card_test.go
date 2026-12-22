package kreport_test

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"image/color"
	"image/png"
	"io"
	"strings"
	"testing"

	"github.com/kavachlabs/kavach/internal/kreport"
)

func renderCard(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	svg, err := kreport.Render(raw, kreport.RenderOptions{Format: kreport.FormatCard})
	if err != nil {
		t.Fatal(err)
	}
	dec := xml.NewDecoder(strings.NewReader(svg))
	for {
		if _, err := dec.Token(); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatalf("card is not well-formed XML: %v\n%s", err, svg)
		}
	}
	return svg
}

func diffReport(status, verdict string, reproducing, passing int) map[string]any {
	return map[string]any{
		"fixture": "/home/dev/private/incidents/null-amount.kavach",
		"verdict": verdict, "status": status,
		"old": "still_failing@32", "new": "ok",
		"old_bin": "/home/dev/bin/ledger --token=s3cret", "new_bin": "/home/dev/bin/ledger-fix",
		"variants":    map[string]any{"required": 10, "candidates": reproducing + 3, "reproducing": reproducing, "passing": passing, "checks": []any{}},
		"regressions": map[string]any{"neighbours": 2, "candidates": 12, "counted": 12, "passing": 12, "checks": []any{}},
		"wall_ms":     5.9,
	}
}

func TestCardNarrowFixRejected(t *testing.T) {
	svg := renderCard(t, diffReport("variant_failed", "variant_failed(4)@32", 47, 39))
	for _, want := range []string{
		"Narrow fix rejected",
		"Passes the recorded crash, but 8 of 47 variants still fail.",
		">39<", " / 47<",
		"variant_failed(4)@32",
		"null-amount.kavach",
		"12/12 earlier inputs unchanged",
		"5.9 ms",
	} {
		if !strings.Contains(svg, want) {
			t.Errorf("card missing %q:\n%s", want, svg)
		}
	}
	// The card gets posted publicly: no host commands, paths or flags.
	for _, leak := range []string{"/home/dev", "s3cret", "ledger-fix"} {
		if strings.Contains(svg, leak) {
			t.Errorf("card leaks %q", leak)
		}
	}
	if got := strings.Count(svg, `rx="3" fill="#1baf7a"`); got != 39 {
		t.Errorf("passing cells = %d, want 39", got)
	}
	if got := strings.Count(svg, `rx="3" fill="#e5484d"`); got != 8 {
		t.Errorf("failing cells = %d, want 8", got)
	}
	// The contour rings take the verdict's colour.
	if got := strings.Count(svg, `fill="none" stroke="#e5484d"`); got != 18 {
		t.Errorf("red contour rings = %d, want 18", got)
	}
	if fixed := renderCard(t, diffReport("fixed", "fixed", 5, 5)); strings.Count(fixed, `fill="none" stroke="#1baf7a"`) != 18 {
		t.Error("fixed card should draw green contour rings")
	}
}

func TestCardHeadlines(t *testing.T) {
	cases := []struct {
		status, verdict string
		reproducing     int
		passing         int
		want            []string
	}{
		{"fixed", "fixed", 47, 47, []string{"Fix verified", "every variant", ">47<"}},
		{"fixed", "fixed", 0, 0, []string{"Fix verified", "No variants were checked."}},
		{"still_failing", "still_failing@32", 0, 0, []string{"Fix rejected", "still fails on the new build"}},
		{"unverified", "unverified", 3, 3, []string{"Not proven yet", "only 3 variants reproduce the crash (10 needed)."}},
		{"regressed", "regressed(2)@9", 47, 47, []string{"Fix breaks earlier traffic", "earlier inputs unchanged by the fix"}},
	}
	for _, c := range cases {
		t.Run(c.verdict, func(t *testing.T) {
			svg := renderCard(t, diffReport(c.status, c.verdict, c.reproducing, c.passing))
			for _, want := range c.want {
				if !strings.Contains(svg, want) {
					t.Errorf("missing %q:\n%s", want, svg)
				}
			}
			if c.reproducing == 0 && strings.Contains(svg, "variants of the incident pass") {
				t.Error("drew a variant stat with no variants")
			}
		})
	}
}

func TestCardEscapesDetail(t *testing.T) {
	r := diffReport("invariant_violated", "invariant_violated@4", 10, 10)
	r["detail"] = `balance <0> & "rising"`
	svg := renderCard(t, r)
	if !strings.Contains(svg, "balance &lt;0&gt; &amp; &quot;rising&quot;") {
		t.Fatalf("detail not escaped:\n%s", svg)
	}
}

func TestCardManyVariantsUsesBar(t *testing.T) {
	svg := renderCard(t, diffReport("variant_failed", "variant_failed(1)@3", 200, 150))
	if strings.Count(svg, `rx="3"`) != 0 || !strings.Contains(svg, `height="18" rx="9" fill="#e5484d"`) {
		t.Fatalf("want a split bar for 200 variants:\n%s", svg)
	}
}

func TestCardMultiFixture(t *testing.T) {
	ok := diffReport("fixed", "fixed", 20, 20)
	ok["passed"] = true
	bad := diffReport("variant_failed", "variant_failed(2)@5", 30, 25)
	bad["passed"] = false
	svg := renderCard(t, map[string]any{"passed": false, "fixtures": []any{ok, bad}})
	for _, want := range []string{"Narrow fix rejected", "5 of 50 variants still fail", "2 fixtures"} {
		if !strings.Contains(svg, want) {
			t.Errorf("missing %q:\n%s", want, svg)
		}
	}
}

func TestCardPNG(t *testing.T) {
	raw, err := json.Marshal(diffReport("variant_failed", "variant_failed(4)@32", 47, 39))
	if err != nil {
		t.Fatal(err)
	}
	out, err := kreport.Render(raw, kreport.RenderOptions{Format: kreport.FormatCardPNG})
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(strings.NewReader(out))
	if err != nil {
		t.Fatalf("not a PNG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 1200 || b.Dy() != 630 {
		t.Fatalf("size = %v, want 1200x630", b)
	}
	// Same layout as the SVG: 18px cells from x=72, y=428, 5px apart, 30 a row.
	near := func(x, y int, want color.RGBA) {
		t.Helper()
		r, g, b, _ := img.At(x, y).RGBA()
		got := color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 255}
		d := func(a, b uint8) int { return max(int(a)-int(b), int(b)-int(a)) }
		if d(got.R, want.R)+d(got.G, want.G)+d(got.B, want.B) > 24 {
			t.Errorf("pixel (%d,%d) = %v, want about %v", x, y, got, want)
		}
	}
	green, red, brand := color.RGBA{0x1b, 0xaf, 0x7a, 255}, color.RGBA{0xe5, 0x48, 0x4d, 255}, color.RGBA{0xff, 0x4f, 0x00, 255}
	near(81, 437, green)          // first cell passes
	near(288, 437, green)         // tenth cell, first row
	near(288, 460, red)           // 40th cell fails (39 pass)
	near(1200-72-250, 576, brand) // site pill
	near(10, 10, color.RGBA{0, 0, 0, 255})

	again, _ := kreport.Render(raw, kreport.RenderOptions{Format: "png"})
	if again != out {
		t.Error("PNG output is not deterministic")
	}
}

func TestCardFormatFor(t *testing.T) {
	for name, want := range map[string]string{
		"card.png": kreport.FormatCardPNG, `out\CARD.PNG`: kreport.FormatCardPNG,
		"card.svg": kreport.FormatCard, "card": kreport.FormatCard, "png/card.svg": kreport.FormatCard,
	} {
		if got := kreport.CardFormatFor(name); got != want {
			t.Errorf("CardFormatFor(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestCardRejectsNonDiffReports(t *testing.T) {
	raw := []byte(`{"schedules_run": 3, "passed": true}`)
	for _, f := range []string{"card", "png"} {
		if _, err := kreport.Render(raw, kreport.RenderOptions{Format: f}); err == nil || !strings.Contains(err.Error(), "diff reports only") {
			t.Fatalf("%s: err = %v, want diff-only error", f, err)
		}
	}
}
