package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kavachlabs/kavach/journal"
)

func TestDiffCard(t *testing.T) {
	host, work := storeContract(t)
	setIn, _ := json.Marshal(map[string]any{"argv": []string{"SET", "greeting", "hello"}})
	incrIn, _ := json.Marshal(map[string]any{"argv": []string{"INCR", "greeting"}})
	recs := []journal.Record{
		{Seq: 0, Type: journal.TypeEnvironment, Flags: journal.FlagCritical, Facts: []journal.Fact{}},
		{Seq: 1, Type: journal.TypeInput, Source: "test", Data: setIn},
		{Seq: 2, Type: journal.TypeOutput, Sink: "reply", Data: []byte("OK")},
		{Seq: 3, Type: journal.TypeInput, Source: "test", Data: incrIn},
		{Seq: 4, Type: journal.TypeMarker, Kind: journal.MarkerInvariant, Message: "counter-holds-integer"},
	}
	incPath := filepath.Join(work, "incident.kavach")
	meta := journal.Meta{Service: "store", Compression: journal.CompressionNone, Start: journal.StartGenesis}
	if err := journal.WriteFile(incPath, meta, recs); err != nil {
		t.Fatal(err)
	}

	card := filepath.Join(work, "out", "card.svg")
	code, out, errs := runCLI(t, "diff", "--variants", "1", "--regressions", "0", "--card", card, incPath, "--old", host+" sloppy", "--new", host+" good")
	if code != exitPass {
		t.Fatalf("diff --card exit %d:\n%s%s", code, out, errs)
	}
	if !strings.Contains(out, "card      "+card) {
		t.Fatalf("card path not announced:\n%s", out)
	}
	svg, err := os.ReadFile(card)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<svg ", "Fix verified", "incident.kavach"} {
		if !strings.Contains(string(svg), want) {
			t.Fatalf("card missing %q:\n%s", want, svg)
		}
	}
	if strings.Contains(string(svg), host) {
		t.Fatalf("card leaks the host command:\n%s", svg)
	}

	// With --json, stdout must stay one JSON document.
	card2 := filepath.Join(work, "card2.svg")
	code, out, errs = runCLI(t, "diff", "--json", "--variants", "1", "--regressions", "0", "--card", card2, incPath, "--old", host+" sloppy", "--new", host+" good")
	if code != exitPass {
		t.Fatalf("diff --json --card exit %d:\n%s%s", code, out, errs)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("--json output broken by --card: %v\n%s", err, out)
	}
	if _, err := os.Stat(card2); err != nil {
		t.Fatal(err)
	}

	// The same card from a saved report.
	jsonPath := filepath.Join(work, "diff.json")
	if err := os.WriteFile(jsonPath, []byte(out), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errs = runCLI(t, "report", "--format", "card", jsonPath)
	if code != exitPass || !strings.Contains(out, "Fix verified") {
		t.Fatalf("report --format card exit %d:\n%s%s", code, out, errs)
	}

	// A .png path gets a PNG, from diff and from report.
	pngSig := "\x89PNG\r\n\x1a\n"
	pngCard := filepath.Join(work, "card.png")
	code, out, errs = runCLI(t, "diff", "--variants", "1", "--regressions", "0", "--card", pngCard, incPath, "--old", host+" sloppy", "--new", host+" good")
	if code != exitPass {
		t.Fatalf("diff --card x.png exit %d:\n%s%s", code, out, errs)
	}
	reportPNG := filepath.Join(work, "report.png")
	if code, out, errs = runCLI(t, "report", "--format", "card", "-o", reportPNG, jsonPath); code != exitPass {
		t.Fatalf("report -o x.png exit %d:\n%s%s", code, out, errs)
	}
	for _, p := range []string{pngCard, reportPNG} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(b), pngSig) {
			t.Fatalf("%s is not a PNG", p)
		}
	}
}
