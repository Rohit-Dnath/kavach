package kreport

import (
	_ "embed"
	"fmt"
	"math"
	"path"
	"regexp"
	"strings"

	"github.com/kavachlabs/kavach/replay"
)

// FormatCard renders a `kavach diff` report as a 1200x630 SVG verdict card:
// one image that says whether the fix was accepted, and if not, why.
// FormatCardPNG renders the same card as a PNG, for places that refuse SVG
// (X, LinkedIn, Slack previews, GitHub comments).
const (
	FormatCard    = "card"
	FormatCardPNG = "png"
)

// CardFormatFor picks the card format from an output file name: PNG for
// .png, SVG otherwise.
func CardFormatFor(name string) string {
	if strings.EqualFold(path.Ext(strings.ReplaceAll(name, `\`, "/")), ".png") {
		return FormatCardPNG
	}
	return FormatCard
}

// The card follows the site's share image (web: app/og/home): black canvas,
// contour rings on the right fading out under the text (in the verdict's
// colour), the kavachlabs wordmark, and the orange site pill.
const (
	cardW, cardH = 1200, 630
	cardPad      = 72
	cardMeterW   = 700
	cardMaxCells = 60
	cardRowCells = 30

	cardBG    = "#000000"
	cardText  = "#f5f5f4"
	cardMuted = "#b8b8b6"
	cardDim   = "#a8a8a6"
	cardBrand = "#ff4f00"
	cardGreen = "#1baf7a"
	cardRed   = "#e5484d"
	cardAmber = "#eda100"
	cardEmpty = "#2a2a2a"

	cardSans = `'Instrument Sans', Inter, ui-sans-serif, system-ui, -apple-system, 'Segoe UI', Roboto, Helvetica, Arial, sans-serif`
	cardMono = `'Geist Mono', 'JetBrains Mono', ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`
)

//go:embed assets/kavachlabs-banner.svg
var cardLogoSVG string

// cardStory is what the card says: a headline, one line of why, and the
// numbers behind it.
type cardStory struct {
	tone      string
	headline  string
	sub       string
	pass, all int
	statLabel string
}

func diffStory(d *DiffJSON) cardStory {
	v, r := d.Variants, d.Regressions
	failing := v.Reproducing - v.Passing
	s := cardStory{tone: cardRed, headline: "Fix rejected", sub: d.Verdict,
		pass: v.Passing, all: v.Reproducing, statLabel: "variants of the incident pass on the new build"}

	switch replay.Status(d.Status) {
	case replay.StatusFixed, replay.StatusOK:
		s.tone, s.headline = cardGreen, "Fix verified"
		s.sub = "Passes the recorded incident and every variant of it."
		if v.Reproducing == 0 {
			s.sub = "Passes the recorded incident. No variants were checked."
		}
	case replay.StatusVariantFailed:
		s.headline = "Narrow fix rejected"
		s.sub = fmt.Sprintf("Passes the recorded crash, but %d of %d %s still fail.", failing, v.Reproducing, plural(v.Reproducing, "variant", "variants"))
	case replay.StatusStillFailing:
		s.sub = "The recorded incident still fails on the new build."
	case replay.StatusRegressed:
		s.headline = "Fix breaks earlier traffic"
		s.sub = fmt.Sprintf("%d of %d earlier, similar inputs now behave differently.", r.Counted-r.Passing, r.Counted)
		s.pass, s.all, s.statLabel = r.Passing, r.Counted, "earlier inputs unchanged by the fix"
	case replay.StatusUnverified:
		s.tone, s.headline = cardAmber, "Not proven yet"
		s.sub = fmt.Sprintf("Passes, but only %d %s reproduce the crash (%d needed).", v.Reproducing, plural(v.Reproducing, "variant", "variants"), v.Required)
		// The new build replays "ok", not "fixed", when no failure was recorded.
		if v.Candidates == 0 && d.New == string(replay.StatusOK) {
			s.sub = "The capsule recorded no failure, so no variants could be built."
		}
	case replay.StatusInvariantViolated:
		s.headline = "Fix breaks an invariant"
		if d.Detail != "" {
			s.sub = d.Detail
		}
	case replay.StatusReorderedEffects:
		s.tone, s.headline = cardAmber, "Fix reorders side effects"
		s.sub = "The new build changes the order of mutating effects."
	case replay.StatusDiverged:
		s.sub = "Outputs before the incident no longer match production."
	case replay.StatusNondeterministic:
		s.tone, s.headline = cardAmber, "Replay is not deterministic"
		s.sub = "The same journal gave different results on repeat runs."
	}
	return s
}

// cardInvariantRE matches a verdict that names the invariant it broke, e.g.
// "invariant_violated(balance_non_negative)@7".
var cardInvariantRE = regexp.MustCompile(`^` + string(replay.StatusInvariantViolated) + `\((.+)\)(@\d+)?$`)

// cardInvariant returns which build broke the invariant behind the verdict and
// its name, or "" when none was broken (a plain panic, say). A rejected fix
// names what the new build broke; a passing one names what the old build
// broke. It uses rule names only: details can hold recorded data.
func cardInvariant(d *DiffJSON) (build, broken string) {
	var lead string
	var verdicts []string
	switch replay.Status(d.Status) {
	case replay.StatusVariantFailed, replay.StatusStillFailing, replay.StatusInvariantViolated:
		build, lead = "new build", d.Verdict
		verdicts = append(verdicts, d.New)
		for _, c := range d.Variants.Checks {
			if c.Reproduces && !c.Passed {
				verdicts = append(verdicts, c.New)
			}
		}
	case replay.StatusFixed, replay.StatusOK, replay.StatusUnverified:
		build = "old build"
		verdicts = append(verdicts, d.Old)
		for _, c := range d.Variants.Checks {
			if c.Reproduces {
				verdicts = append(verdicts, c.Old)
			}
		}
	}

	// The invariant in the verdict itself leads, else the most frequent one.
	var top string
	counts := map[string]int{}
	if m := cardInvariantRE.FindStringSubmatch(lead); m != nil {
		top = m[1]
		counts[top] = len(verdicts) + 1
	}
	for _, v := range verdicts {
		if m := cardInvariantRE.FindStringSubmatch(v); m != nil {
			counts[m[1]]++
		}
	}
	for _, v := range verdicts {
		if m := cardInvariantRE.FindStringSubmatch(v); m != nil && counts[m[1]] > counts[top] {
			top = m[1]
		}
	}
	if top == "" {
		return "", ""
	}
	broken = fmt.Sprintf("%s(%s)", replay.StatusInvariantViolated, clip(top, 40))
	if more := len(counts) - 1; more > 0 {
		broken += fmt.Sprintf(" +%d more", more)
	}
	return build, broken
}

// shortVerdict drops the invariant's name, which has its own line on the
// card: "invariant_violated(x)@7" becomes "invariant_violated@7".
func shortVerdict(v string) string {
	return cardInvariantRE.ReplaceAllString(v, string(replay.StatusInvariantViolated)+"$2")
}

// The card is laid out once as a list of shapes; renderDiffCard writes them
// as SVG and renderDiffCardPNG rasterises the same list, so the two formats
// cannot drift apart.
type cardShapeKind int

const (
	shapeRect cardShapeKind = iota // rounded rect, filled and/or stroked
	shapeRing                      // closed polyline, stroked
	shapeFade                      // the black-to-clear gradient over the rings
	shapeText
	shapeLogo
)

type cardSpan struct{ text, color string }

type cardShape struct {
	kind       cardShapeKind
	x, y, w, h float64 // rect, fade and logo box; text anchor point
	r          float64 // rect corner radius
	fill       string
	fillOp     float64 // 0 means opaque
	stroke     string
	strokeW    float64
	strokeOp   float64 // 0 means opaque
	pts        [][2]float64
	spans      []cardSpan // text runs, drawn one after another
	size       float64
	bold, mono bool
	center     bool
	spacing    float64 // letter-spacing in px
}

// cardLayout places everything the card shows. It uses the fixture's base
// name only, never host commands or full paths, so the card is safe to post.
func cardLayout(d *DiffJSON) (cardStory, []cardShape) {
	s := diffStory(d)
	text := func(x, y, size float64, color, t string) cardShape {
		return cardShape{kind: shapeText, x: x, y: y, size: size, spans: []cardSpan{{t, color}}}
	}
	out := []cardShape{{kind: shapeRect, w: cardW, h: cardH, fill: cardBG}}
	out = append(out, cardContours(s.tone)...)
	out = append(out, cardShape{kind: shapeFade, w: 820, h: cardH})

	// Header: the wordmark on the left, the raw verdict on the right.
	out = append(out, cardShape{kind: shapeLogo, x: cardPad, y: 56, w: 176, h: 44, fill: cardText})
	verdict := clip(shortVerdict(d.Verdict), 32)
	pillW := float64(int(float64(len([]rune(verdict)))*13.2) + 40)
	out = append(out, cardShape{kind: shapeRect, x: cardW - cardPad - pillW, y: 58, w: pillW, h: 40, r: 20,
		fill: "#000", fillOp: 0.7, stroke: s.tone, strokeW: 1.5})
	pill := text(cardW-cardPad-pillW/2, 85, 22, s.tone, verdict)
	pill.mono, pill.center = true, true
	out = append(out, pill)

	head := text(cardPad, 200, 76, s.tone, s.headline)
	head.bold, head.spacing = true, -2.5
	out = append(out, head, text(cardPad, 248, 27, cardText, clip(s.sub, 64)))

	// The broken invariant, if any, in red whatever the verdict; the numbers
	// move down to make room.
	shift, footY := 0, 514.0
	if build, broken := cardInvariant(d); broken != "" {
		shift, footY = 32, 534
		line := text(cardPad, 288, 22, cardDim, build+": ")
		line.spans = append(line.spans, cardSpan{broken, cardRed})
		line.mono = true
		out = append(out, line)
	}

	if s.all > 0 {
		stat := cardShape{kind: shapeText, x: cardPad, y: float64(360 + shift), size: 100, bold: true, spacing: -3,
			spans: []cardSpan{{fmt.Sprint(s.pass), s.tone}, {fmt.Sprintf(" / %d", s.all), cardDim}}}
		out = append(out, stat, text(cardPad, float64(400+shift), 24, cardMuted, s.statLabel))
		out = append(out, cardMeter(s.pass, s.all, 428+shift)...)
	} else {
		// No variants to count: show what each build did on the recorded journal.
		for i, row := range [][2]string{{"old build", d.Old}, {"new build", d.New}} {
			if row[1] == "" {
				continue
			}
			y := float64(340 + shift + i*52)
			label, val := text(cardPad, y, 30, cardDim, row[0]), text(cardPad+220, y, 30, cardText, clip(shortVerdict(row[1]), 28))
			label.mono, val.mono = true, true
			out = append(out, label, val)
		}
	}

	// Footer: what was checked, then the tagline and the site.
	var foot []string
	if d.Fixture != "" {
		foot = append(foot, clip(path.Base(strings.ReplaceAll(d.Fixture, `\`, "/")), 32))
	}
	if d.Regressions.Counted > 0 && replay.Status(d.Status) != replay.StatusRegressed {
		foot = append(foot, fmt.Sprintf("%d/%d earlier inputs unchanged", d.Regressions.Passing, d.Regressions.Counted))
	}
	if d.WallMS > 0 {
		foot = append(foot, fmt.Sprintf("%.1f ms", d.WallMS))
	}
	footer := text(cardPad, footY, 20, cardDim, strings.Join(foot, "  ·  "))
	footer.mono = true
	out = append(out, footer, text(cardPad, 584, 26, cardMuted, "Replay the crash. Prove the fix."))
	const siteW = 264
	out = append(out, cardShape{kind: shapeRect, x: cardW - cardPad - siteW, y: 548, w: siteW, h: 56, r: 28, fill: cardBrand})
	site := text(cardW-cardPad-siteW/2, 584, 24, "#ffffff", "thekavachlabs.com")
	site.bold, site.center = true, true
	return s, append(out, site)
}

// renderDiffCard writes the card as SVG.
func renderDiffCard(d *DiffJSON) string {
	s, shapes := cardLayout(d)
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" role="img" aria-label="%s">`+"\n",
		cardW, cardH, cardW, cardH, xmlEsc("Kavach fix verification: "+s.headline+". "+s.sub))
	b.WriteString(`<defs><linearGradient id="fade" x1="0" y1="0" x2="1" y2="0">` +
		`<stop offset="0" stop-color="#000"/><stop offset="0.55" stop-color="#000"/>` +
		`<stop offset="1" stop-color="#000" stop-opacity="0"/></linearGradient></defs>` + "\n")
	for _, sh := range shapes {
		writeSVGShape(&b, sh)
	}
	b.WriteString("</svg>\n")
	return b.String()
}

func writeSVGShape(b *strings.Builder, sh cardShape) {
	switch sh.kind {
	case shapeRect:
		b.WriteString("<rect")
		if sh.x != 0 || sh.y != 0 {
			fmt.Fprintf(b, ` x="%g" y="%g"`, sh.x, sh.y)
		}
		fmt.Fprintf(b, ` width="%g" height="%g"`, sh.w, sh.h)
		if sh.r > 0 {
			fmt.Fprintf(b, ` rx="%g"`, sh.r)
		}
		fmt.Fprintf(b, ` fill="%s"`, sh.fill)
		if sh.fillOp > 0 {
			fmt.Fprintf(b, ` fill-opacity="%g"`, sh.fillOp)
		}
		if sh.stroke != "" {
			fmt.Fprintf(b, ` stroke="%s" stroke-width="%g"`, sh.stroke, sh.strokeW)
		}
		b.WriteString("/>\n")
	case shapeRing:
		b.WriteString(`<path d="`)
		for i, p := range sh.pts {
			cmd := "L"
			if i == 0 {
				cmd = "M"
			}
			fmt.Fprintf(b, "%s%.1f %.1f ", cmd, p[0], p[1])
		}
		fmt.Fprintf(b, `Z" fill="none" stroke="%s" stroke-width="%.1f" stroke-opacity="%.2f"/>`+"\n", sh.stroke, sh.strokeW, sh.strokeOp)
	case shapeFade:
		fmt.Fprintf(b, `<rect width="%g" height="%g" fill="url(#fade)"/>`+"\n", sh.w, sh.h)
	case shapeLogo:
		logo := strings.Replace(cardLogoSVG, `width="481" height="120"`,
			fmt.Sprintf(`x="%g" y="%g" width="%g" height="%g"`, sh.x, sh.y, sh.w, sh.h), 1)
		logo = strings.ReplaceAll(logo, "#000000", sh.fill)
		b.WriteString(strings.TrimSpace(logo) + "\n")
	case shapeText:
		family := cardSans
		if sh.mono {
			family = cardMono
		}
		fmt.Fprintf(b, `<text x="%g" y="%g"`, sh.x, sh.y)
		if sh.center {
			b.WriteString(` text-anchor="middle"`)
		}
		fmt.Fprintf(b, ` font-family="%s" font-size="%g"`, family, sh.size)
		if sh.bold {
			b.WriteString(` font-weight="600"`)
		}
		if sh.spacing != 0 {
			fmt.Fprintf(b, ` letter-spacing="%g"`, sh.spacing)
		}
		fmt.Fprintf(b, ` fill="%s">%s`, sh.spans[0].color, xmlEsc(sh.spans[0].text))
		for _, sp := range sh.spans[1:] {
			fmt.Fprintf(b, `<tspan fill="%s">%s</tspan>`, sp.color, xmlEsc(sp.text))
		}
		b.WriteString("</text>\n")
	}
}

// cardContours draws closed, wobbly rings around a peak on the right: the
// same topography as the site's share image, tinted with the verdict's
// colour so the result reads before the words do.
func cardContours(tone string) []cardShape {
	const cx, cy = 930.0, 360.0
	var out []cardShape
	for k := 1; k <= 18; k++ {
		base := 26 * float64(k)
		kf := float64(k)
		pts := make([][2]float64, 0, 97)
		for i := 0; i <= 96; i++ {
			a := float64(i) / 96 * 2 * math.Pi
			wobble := 1 + 0.11*math.Sin(3*a+kf*0.35) + 0.06*math.Sin(5*a-kf*0.6) + 0.04*math.Cos(2*a+kf)
			r := base * wobble
			// Round as the SVG prints, so both formats trace the same ring.
			pts = append(pts, [2]float64{math.Round((cx+math.Cos(a)*r*1.55)*10) / 10, math.Round((cy+math.Sin(a)*r*0.82)*10) / 10})
		}
		width := 1.3
		if (k-1)%5 == 4 {
			width = 2.2
		}
		out = append(out, cardShape{kind: shapeRing, pts: pts, stroke: tone, strokeW: width,
			strokeOp: math.Round(math.Max(0.12, 0.85-float64(k-1)*0.04)*100) / 100})
	}
	return out
}

// cardMeter draws one cell per check (passes first, then failures) in rows
// of up to cardRowCells, or a split bar when there are too many checks for
// cells to stay readable.
func cardMeter(pass, all int, y int) []cardShape {
	var out []cardShape
	rect := func(x, y, w, h, r int, fill string) {
		out = append(out, cardShape{kind: shapeRect, x: float64(x), y: float64(y), w: float64(w), h: float64(h), r: float64(r), fill: fill})
	}
	fail := all - pass
	if all <= cardMaxCells {
		const gap, maxCell = 5, 24
		perRow := min(all, cardRowCells)
		cell := min((cardMeterW-gap*(perRow-1))/perRow, maxCell)
		for i := 0; i < all; i++ {
			fill := cardGreen
			if i >= pass {
				fill = cardRed
			}
			row, col := i/cardRowCells, i%cardRowCells
			rect(cardPad+col*(cell+gap), y+row*(cell+gap), cell, cell, 3, fill)
		}
		return out
	}
	rect(cardPad, y, cardMeterW, 18, 9, cardEmpty)
	pw := cardMeterW * pass / all
	if pass > 0 {
		rect(cardPad, y, pw, 18, 9, cardGreen)
	}
	if fail > 0 {
		rect(cardPad+pw, y, cardMeterW-pw, 18, 9, cardRed)
	}
	return out
}

// mergeDiffs folds a multi-fixture report into one card: counts are summed
// and the first failing fixture decides the verdict.
func mergeDiffs(m *DiffMultiJSON) *DiffJSON {
	out := &DiffJSON{Verdict: string(replay.StatusFixed), Status: string(replay.StatusFixed),
		Fixture: fmt.Sprintf("%d fixtures", len(m.Fixtures))}
	failed := false
	for _, d := range m.Fixtures {
		out.Variants.Required += d.Variants.Required
		out.Variants.Reproducing += d.Variants.Reproducing
		out.Variants.Passing += d.Variants.Passing
		out.Regressions.Counted += d.Regressions.Counted
		out.Regressions.Passing += d.Regressions.Passing
		out.WallMS += d.WallMS
		ok := d.Verdict == string(replay.StatusFixed) || d.Verdict == string(replay.StatusOK)
		if d.Passed != nil {
			ok = *d.Passed
		}
		if !ok && !failed {
			failed = true
			out.Verdict, out.Status, out.Detail = d.Verdict, d.Status, d.Detail
			out.Old, out.New = d.Old, d.New
			out.Variants.Checks = d.Variants.Checks
			// Not summed: it explains this fixture's verdict (see diffStory).
			out.Variants.Candidates = d.Variants.Candidates
		} else if !failed {
			out.Variants.Checks = append(out.Variants.Checks, d.Variants.Checks...)
		}
	}
	if !m.Passed && !failed {
		out.Verdict, out.Status = "failed", "failed"
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func clip(s string, n int) string {
	r := []rune(strings.TrimSpace(strings.ReplaceAll(s, "\n", " ")))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n-1]) + "…"
}

func xmlEsc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;").Replace(s)
}
