package kreport

import (
	"fmt"
	"path"
	"strings"

	"github.com/kavachlabs/kavach/replay"
)

// FormatCard renders a `kavach diff` report as a 1200x630 SVG verdict card:
// one image that says whether the fix was accepted, and if not, why.
const FormatCard = "card"

const (
	cardW, cardH = 1200, 630
	cardPad      = 64
	cardMaxCells = 60

	cardBG     = "#131519"
	cardPanel  = "#1b1e24"
	cardBorder = "#2a2e35"
	cardText   = "#e6e8ec"
	cardMuted  = "#9aa1ab"
	cardGreen  = "#1baf7a"
	cardRed    = "#e5484d"
	cardAmber  = "#eda100"
	cardEmpty  = "#3d434c"

	cardSans = `Inter, ui-sans-serif, system-ui, -apple-system, 'Segoe UI', Roboto, Helvetica, Arial, sans-serif`
	cardMono = `'JetBrains Mono', ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`
)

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
		s.sub = fmt.Sprintf("Passes the incident, but only %d %s reproduce it (%d needed).", v.Reproducing, plural(v.Reproducing, "variant", "variants"), v.Required)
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
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="%s"/>`+"\n", cardW, cardH, cardBG)
	fmt.Fprintf(&b, `<rect x="24" y="24" width="%d" height="%d" rx="20" fill="%s" stroke="%s" stroke-width="2"/>`+"\n",
		cardW-48, cardH-48, cardPanel, cardBorder)
	fmt.Fprintf(&b, `<rect x="24" y="24" width="8" height="%d" rx="4" fill="%s"/>`+"\n", cardH-48, s.tone)

	// Header: wordmark on the left, the raw verdict on the right.
	fmt.Fprintf(&b, `<text x="%d" y="104" font-family="%s" font-size="30" font-weight="700" fill="%s">kavach<tspan font-weight="400" fill="%s"> · fix verification</tspan></text>`+"\n",
		cardPad, cardSans, cardText, cardMuted)
	fmt.Fprintf(&b, `<text x="%d" y="104" text-anchor="end" font-family="%s" font-size="24" fill="%s">%s</text>`+"\n",
		cardW-cardPad, cardMono, s.tone, xmlEsc(clip(d.Verdict, 36)))

	fmt.Fprintf(&b, `<text x="%d" y="204" font-family="%s" font-size="64" font-weight="800" fill="%s">%s</text>`+"\n",
		cardPad, cardSans, s.tone, xmlEsc(s.headline))
	fmt.Fprintf(&b, `<text x="%d" y="256" font-family="%s" font-size="28" fill="%s">%s</text>`+"\n",
		cardPad, cardSans, cardText, xmlEsc(clip(s.sub, 72)))

	if s.all > 0 {
		fmt.Fprintf(&b, `<text x="%d" y="384" font-family="%s" font-size="104" font-weight="800" fill="%s">%d<tspan fill="%s" font-weight="600"> / %d</tspan></text>`+"\n",
			cardPad, cardSans, s.tone, s.pass, cardMuted, s.all)
		fmt.Fprintf(&b, `<text x="%d" y="426" font-family="%s" font-size="24" fill="%s">%s</text>`+"\n",
			cardPad, cardSans, cardMuted, xmlEsc(s.statLabel))
		writeCardMeter(&b, s.pass, s.all, 456)
	} else {
		// No variants to count: show what each build did on the recorded journal.
		for i, row := range [][2]string{{"old build", d.Old}, {"new build", d.New}} {
			if row[1] == "" {
				continue
			}
			fmt.Fprintf(&b, `<text x="%d" y="%d" font-family="%s" font-size="30" fill="%s">%s<tspan x="%d" fill="%s">%s</tspan></text>`+"\n",
				cardPad, 352+i*52, cardMono, cardMuted, row[0], cardPad+220, cardText, xmlEsc(clip(row[1], 40)))
		}
	}

	// Footer: what was checked, then where it came from.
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
	fmt.Fprintf(&b, `<text x="%d" y="526" font-family="%s" font-size="20" fill="%s">%s</text>`+"\n",
		cardPad, cardMono, cardMuted, xmlEsc(strings.Join(foot, "  ·  ")))
	fmt.Fprintf(&b, `<line x1="%d" y1="546" x2="%d" y2="546" stroke="%s" stroke-width="2"/>`+"\n", cardPad, cardW-cardPad, cardBorder)
	fmt.Fprintf(&b, `<text x="%d" y="580" font-family="%s" font-size="20" fill="%s">thekavachlabs.com</text>`+"\n",
		cardPad, cardSans, cardMuted)
	fmt.Fprintf(&b, `<text x="%d" y="580" text-anchor="end" font-family="%s" font-size="20" font-weight="600" fill="%s">Replay the crash. Prove the fix.</text>`+"\n",
		cardW-cardPad, cardSans, cardText)
	b.WriteString("</svg>\n")
	return b.String()
}

// writeCardMeter draws one cell per check (passes first, then failures), or a
// split bar when there are too many checks for cells to stay readable.
func writeCardMeter(b *strings.Builder, pass, all int, y int) {
	width := cardW - 2*cardPad
	fail := all - pass
	if all <= cardMaxCells {
		const gap, maxCell = 6, 24
		cell := min((width-gap*(all-1))/all, maxCell)
		for i := 0; i < all; i++ {
			fill := cardGreen
			if i >= pass {
				fill = cardRed
			}
			fmt.Fprintf(b, `<rect x="%d" y="%d" width="%d" height="%d" rx="3" fill="%s"/>`+"\n",
				cardPad+i*(cell+gap), y, cell, cell, fill)
		}
		return
	}
	fmt.Fprintf(b, `<rect x="%d" y="%d" width="%d" height="18" rx="9" fill="%s"/>`+"\n", cardPad, y, width, cardEmpty)
	pw := width * pass / all
	if pass > 0 {
		fmt.Fprintf(b, `<rect x="%d" y="%d" width="%d" height="18" rx="9" fill="%s"/>`+"\n", cardPad, y, pw, cardGreen)
	}
	if fail > 0 {
		fmt.Fprintf(b, `<rect x="%d" y="%d" width="%d" height="18" rx="9" fill="%s"/>`+"\n", cardPad+pw, y, width-pw, cardRed)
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
