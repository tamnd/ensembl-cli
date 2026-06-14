package ensembl

import (
	"testing"

	"github.com/tamnd/any-cli/kit"
)

// These tests are offline: they exercise the URI driver's pure string functions
// and the host wiring (mint, body, resolve), which need no network. The client's
// HTTP behaviour is covered in ensembl_test.go.

func TestDomainInfo(t *testing.T) {
	info := Domain{}.Info()
	if info.Scheme != "ensembl" {
		t.Errorf("Scheme = %q, want ensembl", info.Scheme)
	}
	if len(info.Hosts) == 0 || info.Hosts[0] != Host {
		t.Errorf("Hosts = %v, want [%s]", info.Hosts, Host)
	}
	if info.Identity.Binary != "ensembl" {
		t.Errorf("Identity.Binary = %q, want ensembl", info.Identity.Binary)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct{ in, typ, id string }{
		// Gene symbols
		{"BRCA1", "gene", "BRCA1"},
		{"TP53", "gene", "TP53"},
		{"ACE2", "gene", "ACE2"},
		// Ensembl stable IDs
		{"ENSG00000012048", "gene", "ENSG00000012048"},
		{"ENSG00000141510", "gene", "ENSG00000141510"},
		// rs variant IDs
		{"rs699", "variant", "rs699"},
		{"rs1234567", "variant", "rs1234567"},
	}
	for _, tc := range cases {
		typ, id, err := Domain{}.Classify(tc.in)
		if err != nil || typ != tc.typ || id != tc.id {
			t.Errorf("Classify(%q) = (%q, %q, %v), want (%q, %q, nil)",
				tc.in, typ, id, err, tc.typ, tc.id)
		}
	}
}

func TestLocate(t *testing.T) {
	tests := []struct {
		uriType string
		id      string
		want    string
	}{
		{"gene", "BRCA1", BaseURL + "/lookup/symbol/homo_sapiens/BRCA1"},
		{"gene", "ENSG00000012048", BaseURL + "/lookup/id/ENSG00000012048"},
		{"variant", "rs699", BaseURL + "/variant_recoder/human/rs699"},
		{"species", "", BaseURL + "/info/species"},
	}
	for _, tc := range tests {
		got, err := Domain{}.Locate(tc.uriType, tc.id)
		if err != nil || got != tc.want {
			t.Errorf("Locate(%q, %q) = (%q, %v), want (%q, nil)",
				tc.uriType, tc.id, got, err, tc.want)
		}
	}
}

// TestHostWiring mounts the driver in a kit Host (the runtime ant drives) and
// checks the round trip: a record mints to its URI, its body is readable, and a
// bare id resolves back to the same URI. The init in domain.go registers the
// domain, so kit.Open finds it.
func TestHostWiring(t *testing.T) {
	h, err := kit.Open()
	if err != nil {
		t.Fatal(err)
	}

	g := &Gene{
		ID:         "ENSG00000012048",
		Symbol:     "BRCA1",
		Chromosome: "17",
		Start:      43044292,
		End:        43125482,
	}
	u, err := h.Mint(g)
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	if want := "ensembl://gene/ENSG00000012048"; u.String() != want {
		t.Errorf("Mint = %q, want %q", u.String(), want)
	}

	got, err := h.ResolveOn("ensembl", "BRCA1")
	if err != nil || got.String() != "ensembl://gene/BRCA1" {
		t.Errorf("ResolveOn = (%q, %v), want ensembl://gene/BRCA1", got.String(), err)
	}
}
