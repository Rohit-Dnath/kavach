package main

import (
	"fmt"
	"io"
	"os"

	"github.com/kavachlabs/kavach/internal/kreport"
)

func cmdReport(u ui, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFlags("report", stderr)
	format := fs.String("format", kreport.FormatMarkdown, "output format: md|pr|issue|json|card|png (card: shareable SVG of a diff verdict, png: the same card as PNG; card with -o FILE.png writes PNG)")
	kind := fs.String("kind", kreport.KindAuto, "input JSON kind: auto|explore|diff|compose|rules_check")
	bin := fs.String("bin", "", "override host command in generated replay commands")
	var outPath string
	outFlag(fs, &outPath, "write rendered report to FILE instead of stdout")

	pos, err := parse(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "kavach report: expected exactly one JSON file argument (or '-' for stdin)")
		return exitUsage
	}

	var raw []byte
	if pos[0] == "-" {
		raw, err = io.ReadAll(stdin)
	} else {
		raw, err = os.ReadFile(pos[0])
	}
	if err != nil {
		fmt.Fprintf(stderr, "kavach report: %v\n", err)
		return exitError
	}

	f := *format
	if outPath != "" && (f == kreport.FormatCard || f == "svg") {
		f = kreport.CardFormatFor(outPath)
	}
	rendered, err := kreport.Render(raw, kreport.RenderOptions{
		Format: f,
		Kind:   *kind,
		Bin:    *bin,
	})
	if err != nil {
		fmt.Fprintf(stderr, "kavach report: %v\n", err)
		return exitError
	}

	if outPath != "" {
		if err := writeFileEnsuringDir(outPath, []byte(rendered), 0o644); err != nil {
			fmt.Fprintf(stderr, "kavach report: %v\n", err)
			return exitError
		}
		return exitPass
	}
	_, _ = io.WriteString(stdout, rendered)
	return exitPass
}
