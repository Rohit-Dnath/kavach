package kreport

import (
	_ "embed"
	"fmt"
	"math"
	"path"
	"strings"

	"github.com/kavachlabs/kavach/replay"
)

// FormatCard renders a `kavach diff` report as a 1200x630 SVG verdict card:
// one image that says whether the fix was accepted, and if not, why.
const FormatCard = "card"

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
	cardMono = `'JetBrains Mono', ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`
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

// renderDiffCard draws the verdict card. It shows the fixture's base name
// only, never host commands or full paths, so it is safe to post.
func renderDiffCard(d *DiffJSON) string {
	s := diffStory(d)
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" role="img" aria-label="%s">`+"\n",
		cardW, cardH, cardW, cardH, xmlEsc("Kavach fix verification: "+s.headline+". "+s.sub))
	b.WriteString(`<defs><linearGradient id="fade" x1="0" y1="0" x2="1" y2="0">` +
		`<stop offset="0" stop-color="#000"/><stop offset="0.55" stop-color="#000"/>` +
		`<stop offset="1" stop-color="#000" stop-opacity="0"/></linearGradient></defs>` + "\n")
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="%s"/>`+"\n", cardW, cardH, cardBG)
	writeCardContours(&b, s.tone)
	fmt.Fprintf(&b, `<rect width="820" height="%d" fill="url(#fade)"/>`+"\n", cardH)

	// Header: the wordmark on the left, the raw verdict on the right.
	writeCardLogo(&b, cardPad, 56, 176, 44)
	verdict := clip(d.Verdict, 32)
	pillW := int(float64(len([]rune(verdict)))*13.2) + 40
	fmt.Fprintf(&b, `<rect x="%d" y="58" width="%d" height="40" rx="20" fill="#000" fill-opacity="0.7" stroke="%s" stroke-width="1.5"/>`+"\n",
		cardW-cardPad-pillW, pillW, s.tone)
	fmt.Fprintf(&b, `<text x="%d" y="85" text-anchor="middle" font-family="%s" font-size="22" fill="%s">%s</text>`+"\n",
		cardW-cardPad-pillW/2, cardMono, s.tone, xmlEsc(verdict))

	fmt.Fprintf(&b, `<text x="%d" y="200" font-family="%s" font-size="76" font-weight="600" letter-spacing="-2.5" fill="%s">%s</text>`+"\n",
		cardPad, cardSans, s.tone, xmlEsc(s.headline))
	fmt.Fprintf(&b, `<text x="%d" y="248" font-family="%s" font-size="27" fill="%s">%s</text>`+"\n",
		cardPad, cardSans, cardText, xmlEsc(clip(s.sub, 64)))

	if s.all > 0 {
		fmt.Fprintf(&b, `<text x="%d" y="360" font-family="%s" font-size="100" font-weight="600" letter-spacing="-3" fill="%s">%d<tspan fill="%s"> / %d</tspan></text>`+"\n",
			cardPad, cardSans, s.tone, s.pass, cardDim, s.all)
		fmt.Fprintf(&b, `<text x="%d" y="400" font-family="%s" font-size="24" fill="%s">%s</text>`+"\n",
			cardPad, cardSans, cardMuted, xmlEsc(s.statLabel))
		writeCardMeter(&b, s.pass, s.all, 428)
	} else {
		// No variants to count: show what each build did on the recorded journal.
		for i, row := range [][2]string{{"old build", d.Old}, {"new build", d.New}} {
			if row[1] == "" {
				continue
			}
			fmt.Fprintf(&b, `<text x="%d" y="%d" font-family="%s" font-size="30" fill="%s">%s<tspan x="%d" fill="%s">%s</tspan></text>`+"\n",
				cardPad, 340+i*52, cardMono, cardDim, row[0], cardPad+220, cardText, xmlEsc(clip(row[1], 28)))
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
	fmt.Fprintf(&b, `<text x="%d" y="514" font-family="%s" font-size="20" fill="%s">%s</text>`+"\n",
		cardPad, cardMono, cardDim, xmlEsc(strings.Join(foot, "  ·  ")))
	fmt.Fprintf(&b, `<text x="%d" y="584" font-family="%s" font-size="26" fill="%s">Replay the crash. Prove the fix.</text>`+"\n",
		cardPad, cardSans, cardMuted)
	const siteW = 264
	fmt.Fprintf(&b, `<rect x="%d" y="548" width="%d" height="56" rx="28" fill="%s"/>`+"\n", cardW-cardPad-siteW, siteW, cardBrand)
	fmt.Fprintf(&b, `<text x="%d" y="584" text-anchor="middle" font-family="%s" font-size="24" font-weight="600" fill="#ffffff">thekavachlabs.com</text>`+"\n",
		cardW-cardPad-siteW/2, cardSans)
	b.WriteString("</svg>\n")
	return b.String()
}

// writeCardContours draws closed, wobbly rings around a peak on the right:
// the same topography as the site's share image, tinted with the verdict's
// colour so the result reads before the words do.
func writeCardContours(b *strings.Builder, tone string) {
	const cx, cy = 930.0, 360.0
	for k := 1; k <= 18; k++ {
		base := 26 * float64(k)
		kf := float64(k)
		b.WriteString(`<path d="`)
		for i := 0; i <= 96; i++ {
			a := float64(i) / 96 * 2 * math.Pi
			wobble := 1 + 0.11*math.Sin(3*a+kf*0.35) + 0.06*math.Sin(5*a-kf*0.6) + 0.04*math.Cos(2*a+kf)
			r := base * wobble
			cmd := "L"
			if i == 0 {
				cmd = "M"
			}
			fmt.Fprintf(b, "%s%.1f %.1f ", cmd, cx+math.Cos(a)*r*1.55, cy+math.Sin(a)*r*0.82)
		}
		width := 1.3
		if (k-1)%5 == 4 {
			width = 2.2
		}
		fmt.Fprintf(b, `Z" fill="none" stroke="%s" stroke-width="%.1f" stroke-opacity="%.2f"/>`+"\n",
			tone, width, math.Max(0.12, 0.85-float64(k-1)*0.04))
	}
}

// writeCardLogo places the kavachlabs wordmark, recoloured for the dark card.
func writeCardLogo(b *strings.Builder, x, y, w, h int) {
	logo := strings.Replace(cardLogoSVG, `width="481" height="120"`,
		fmt.Sprintf(`x="%d" y="%d" width="%d" height="%d"`, x, y, w, h), 1)
	logo = strings.ReplaceAll(logo, "#000000", cardText)
	b.WriteString(strings.TrimSpace(logo) + "\n")
}

// writeCardMeter draws one cell per check (passes first, then failures) in
// rows of up to cardRowCells, or a split bar when there are too many checks
// for cells to stay readable.
func writeCardMeter(b *strings.Builder, pass, all int, y int) {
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
			fmt.Fprintf(b, `<rect x="%d" y="%d" width="%d" height="%d" rx="3" fill="%s"/>`+"\n",
				cardPad+col*(cell+gap), y+row*(cell+gap), cell, cell, fill)
		}
		return
	}
	fmt.Fprintf(b, `<rect x="%d" y="%d" width="%d" height="18" rx="9" fill="%s"/>`+"\n", cardPad, y, cardMeterW, cardEmpty)
	pw := cardMeterW * pass / all
	if pass > 0 {
		fmt.Fprintf(b, `<rect x="%d" y="%d" width="%d" height="18" rx="9" fill="%s"/>`+"\n", cardPad, y, pw, cardGreen)
	}
	if fail > 0 {
		fmt.Fprintf(b, `<rect x="%d" y="%d" width="%d" height="18" rx="9" fill="%s"/>`+"\n", cardPad+pw, y, cardMeterW-pw, cardRed)
	}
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
