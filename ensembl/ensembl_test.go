package ensembl_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

import . "github.com/tamnd/ensembl-cli/ensembl"

func newTestClient(ts *httptest.Server) *Client {
	c := NewClient()
	c.BaseURL = ts.URL
	c.Rate = 0
	return c
}

func TestGeneBySymbol(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("missing Content-Type header")
		}
		if r.Header.Get("User-Agent") == "" {
			t.Errorf("missing User-Agent header")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"id":              "ENSG00000012048",
			"display_name":   "BRCA1",
			"description":    "BRCA1 DNA repair associated [Source:HGNC Symbol;Acc:HGNC:1100]",
			"seq_region_name": "17",
			"start":           43044292,
			"end":             43125482,
			"strand":          -1,
			"biotype":         "protein_coding",
			"species":         "homo_sapiens",
			"assembly_name":   "GRCh38",
		})
	}))
	defer srv.Close()

	c := newTestClient(srv)
	g, err := c.Gene(context.Background(), "homo_sapiens", "BRCA1")
	if err != nil {
		t.Fatalf("Gene: %v", err)
	}
	if g.ID != "ENSG00000012048" {
		t.Errorf("ID = %q, want ENSG00000012048", g.ID)
	}
	if g.Symbol != "BRCA1" {
		t.Errorf("Symbol = %q, want BRCA1", g.Symbol)
	}
	if g.Chromosome != "17" {
		t.Errorf("Chromosome = %q, want 17", g.Chromosome)
	}
	if g.Start != 43044292 {
		t.Errorf("Start = %d, want 43044292", g.Start)
	}
}

func TestRegionOverlap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]interface{}{
			{
				"id":              "ENSG00000012048",
				"display_name":   "BRCA1",
				"seq_region_name": "17",
				"start":           43044292,
				"end":             43125482,
				"strand":          -1,
				"biotype":         "protein_coding",
			},
			{
				"id":              "ENSG00000139618",
				"display_name":   "BRCA2",
				"seq_region_name": "13",
				"start":           32315474,
				"end":             32400266,
				"strand":          1,
				"biotype":         "protein_coding",
			},
		})
	}))
	defer srv.Close()

	c := newTestClient(srv)
	genes, err := c.Region(context.Background(), "human", "17:43044292-43125482", "gene")
	if err != nil {
		t.Fatalf("Region: %v", err)
	}
	if len(genes) != 2 {
		t.Fatalf("got %d genes, want 2", len(genes))
	}
	if genes[0].ID != "ENSG00000012048" {
		t.Errorf("genes[0].ID = %q, want ENSG00000012048", genes[0].ID)
	}
}

func TestSpeciesList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"species": []map[string]interface{}{
				{
					"name":        "homo_sapiens",
					"display_name": "Human",
					"assembly":     "GRCh38",
					"taxonomy_id":  9606,
					"division":     "EnsemblVertebrates",
				},
				{
					"name":        "mus_musculus",
					"display_name": "Mouse",
					"assembly":     "GRCm39",
					"taxonomy_id":  10090,
					"division":     "EnsemblVertebrates",
				},
			},
		})
	}))
	defer srv.Close()

	c := newTestClient(srv)
	species, err := c.SpeciesList(context.Background())
	if err != nil {
		t.Fatalf("SpeciesList: %v", err)
	}
	if len(species) != 2 {
		t.Fatalf("got %d species, want 2", len(species))
	}
	if species[0].Name != "homo_sapiens" {
		t.Errorf("species[0].Name = %q, want homo_sapiens", species[0].Name)
	}
	if species[0].TaxonomyID != 9606 {
		t.Errorf("species[0].TaxonomyID = %d, want 9606", species[0].TaxonomyID)
	}
}

func TestVariantRecode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]interface{}{
			{
				"rs699": map[string]interface{}{
					"hgvsg": []string{"NC_000001.11:g.230710048A>G"},
					"vcf":   []string{"1 230710048 . A G . . ."},
					"spdi":  []string{"NC_000001.11:230710047:A:G"},
				},
			},
		})
	}))
	defer srv.Close()

	c := newTestClient(srv)
	vr, err := c.Variant(context.Background(), "human", "rs699")
	if err != nil {
		t.Fatalf("Variant: %v", err)
	}
	if len(vr.HGVSG) == 0 {
		t.Error("HGVSG is empty")
	}
	if len(vr.VCF) == 0 {
		t.Error("VCF is empty")
	}
	if len(vr.SPDI) == 0 {
		t.Error("SPDI is empty")
	}
}

func TestRetryOn503(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"id":              "ENSG00000012048",
			"display_name":   "BRCA1",
			"seq_region_name": "17",
			"start":           43044292,
			"end":             43125482,
			"strand":          -1,
		})
	}))
	defer srv.Close()

	c := newTestClient(srv)
	c.Retries = 5

	start := time.Now()
	g, err := c.Gene(context.Background(), "human", "BRCA1")
	if err != nil {
		t.Fatalf("Gene after retries: %v", err)
	}
	if g.ID != "ENSG00000012048" {
		t.Errorf("ID = %q, want ENSG00000012048", g.ID)
	}
	if hits != 3 {
		t.Errorf("server saw %d hits, want 3", hits)
	}
	if time.Since(start) < 500*time.Millisecond {
		t.Error("retries did not back off")
	}
}
