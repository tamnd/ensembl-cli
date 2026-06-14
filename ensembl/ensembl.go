// Package ensembl is the library behind the ensembl command line:
// the HTTP client, request shaping, and the typed data models for the
// Ensembl REST API (genomics/genetics).
//
// The Client here is the spine every command shares. It sets a real
// User-Agent, paces requests so a busy session stays polite, and retries the
// transient failures (429 and 5xx) that any public API throws under load.
package ensembl

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// DefaultUserAgent identifies the client to the Ensembl REST API.
const DefaultUserAgent = "ensembl-cli/0.1.0 (github.com/tamnd/ensembl-cli)"

// Host is the Ensembl REST API hostname.
const Host = "rest.ensembl.org"

// BaseURL is the root every request is built from.
const BaseURL = "https://" + Host

// Config holds all tunable parameters for the client.
type Config struct {
	BaseURL   string
	UserAgent string
	Rate      time.Duration
	Timeout   time.Duration
	Retries   int
}

// DefaultConfig returns sensible defaults for the Ensembl REST API.
func DefaultConfig() Config {
	return Config{
		BaseURL:   BaseURL,
		UserAgent: DefaultUserAgent,
		Rate:      200 * time.Millisecond,
		Timeout:   30 * time.Second,
		Retries:   3,
	}
}

// Client talks to the Ensembl REST API over HTTP.
type Client struct {
	HTTP      *http.Client
	UserAgent string
	BaseURL   string
	// Rate is the minimum gap between requests. Zero means no pacing.
	Rate    time.Duration
	Retries int

	mu   sync.Mutex
	last time.Time
}

// NewClient returns a Client with sensible defaults.
func NewClient() *Client {
	cfg := DefaultConfig()
	return &Client{
		HTTP:      &http.Client{Timeout: cfg.Timeout},
		UserAgent: cfg.UserAgent,
		BaseURL:   cfg.BaseURL,
		Rate:      cfg.Rate,
		Retries:   cfg.Retries,
	}
}

// NewClientFromConfig returns a Client configured from a Config struct.
func NewClientFromConfig(cfg Config) *Client {
	baseURL := cfg.BaseURL
	if baseURL == "" {
		baseURL = BaseURL
	}
	timeout := cfg.Timeout
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	retries := cfg.Retries
	if retries == 0 {
		retries = 3
	}
	return &Client{
		HTTP:      &http.Client{Timeout: timeout},
		UserAgent: cfg.UserAgent,
		BaseURL:   baseURL,
		Rate:      cfg.Rate,
		Retries:   retries,
	}
}

// Gene represents a gene record from the Ensembl REST API.
type Gene struct {
	ID           string `json:"id" kit:"id"`
	Symbol       string `json:"display_name,omitempty"`
	Description  string `json:"description,omitempty"`
	Chromosome   string `json:"chromosome"`
	Start        int    `json:"start"`
	End          int    `json:"end"`
	Strand       int    `json:"strand"`
	Biotype      string `json:"biotype,omitempty"`
	Species      string `json:"species,omitempty"`
	AssemblyName string `json:"assembly_name,omitempty"`
}

// wireGene is the raw wire format from Ensembl (seq_region_name instead of chromosome).
type wireGene struct {
	ID             string `json:"id"`
	DisplayName    string `json:"display_name,omitempty"`
	Description    string `json:"description,omitempty"`
	SeqRegionName  string `json:"seq_region_name"`
	Start          int    `json:"start"`
	End            int    `json:"end"`
	Strand         int    `json:"strand"`
	Biotype        string `json:"biotype,omitempty"`
	Species        string `json:"species,omitempty"`
	AssemblyName   string `json:"assembly_name,omitempty"`
}

func (w *wireGene) toGene() *Gene {
	return &Gene{
		ID:           w.ID,
		Symbol:       w.DisplayName,
		Description:  w.Description,
		Chromosome:   w.SeqRegionName,
		Start:        w.Start,
		End:          w.End,
		Strand:       w.Strand,
		Biotype:      w.Biotype,
		Species:      w.Species,
		AssemblyName: w.AssemblyName,
	}
}

// Species represents a species supported by the Ensembl REST API.
type Species struct {
	Name        string `json:"name" kit:"id"`
	DisplayName string `json:"display_name"`
	Assembly    string `json:"assembly"`
	TaxonomyID  int    `json:"taxonomy_id"`
	Division    string `json:"division,omitempty"`
}

// VariantRecode holds the recoded forms of a variant (rs ID to HGVS/VCF/SPDI).
type VariantRecode struct {
	Input string   `json:"input" kit:"id"`
	HGVSG []string `json:"hgvsg,omitempty"`
	HGVSC []string `json:"hgvsc,omitempty"`
	HGVSP []string `json:"hgvsp,omitempty"`
	VCF   []string `json:"vcf,omitempty"`
	SPDI  []string `json:"spdi,omitempty"`
}

// Gene looks up a gene by symbol for the given species.
// species defaults to "human" if empty.
func (c *Client) Gene(ctx context.Context, species, symbol string) (*Gene, error) {
	if species == "" {
		species = "human"
	}
	url := fmt.Sprintf("%s/lookup/symbol/%s/%s?content-type=application/json", c.BaseURL, species, symbol)
	body, err := c.Get(ctx, url)
	if err != nil {
		return nil, err
	}
	var w wireGene
	if err := json.Unmarshal(body, &w); err != nil {
		return nil, fmt.Errorf("parse gene: %w", err)
	}
	g := w.toGene()
	if g.Species == "" {
		g.Species = species
	}
	return g, nil
}

// GeneByID looks up a gene by its Ensembl stable ID.
func (c *Client) GeneByID(ctx context.Context, id string) (*Gene, error) {
	url := fmt.Sprintf("%s/lookup/id/%s?content-type=application/json", c.BaseURL, id)
	body, err := c.Get(ctx, url)
	if err != nil {
		return nil, err
	}
	var w wireGene
	if err := json.Unmarshal(body, &w); err != nil {
		return nil, fmt.Errorf("parse gene: %w", err)
	}
	return w.toGene(), nil
}

// Region returns genes overlapping a chromosomal region for the given species.
// region format: "chr:start-end" e.g. "17:43044292-43125482"
// feature defaults to "gene" if empty.
func (c *Client) Region(ctx context.Context, species, region, feature string) ([]*Gene, error) {
	if species == "" {
		species = "human"
	}
	if feature == "" {
		feature = "gene"
	}
	url := fmt.Sprintf("%s/overlap/region/%s/%s?feature=%s;content-type=application/json",
		c.BaseURL, species, region, feature)
	body, err := c.Get(ctx, url)
	if err != nil {
		return nil, err
	}
	var ws []wireGene
	if err := json.Unmarshal(body, &ws); err != nil {
		return nil, fmt.Errorf("parse region: %w", err)
	}
	genes := make([]*Gene, len(ws))
	for i, w := range ws {
		w := w
		genes[i] = w.toGene()
		if genes[i].Species == "" {
			genes[i].Species = species
		}
	}
	return genes, nil
}

// SpeciesList returns all species supported by the Ensembl REST API.
func (c *Client) SpeciesList(ctx context.Context) ([]*Species, error) {
	url := fmt.Sprintf("%s/info/species?content-type=application/json", c.BaseURL)
	body, err := c.Get(ctx, url)
	if err != nil {
		return nil, err
	}
	var wrapper struct {
		Species []Species `json:"species"`
	}
	if err := json.Unmarshal(body, &wrapper); err != nil {
		return nil, fmt.Errorf("parse species: %w", err)
	}
	out := make([]*Species, len(wrapper.Species))
	for i := range wrapper.Species {
		sp := wrapper.Species[i]
		out[i] = &sp
	}
	return out, nil
}

// Variant recodes a variant (rs ID) to HGVS/VCF/SPDI for the given species.
func (c *Client) Variant(ctx context.Context, species, variantID string) (*VariantRecode, error) {
	if species == "" {
		species = "human"
	}
	url := fmt.Sprintf("%s/variant_recoder/%s/%s?content-type=application/json",
		c.BaseURL, species, variantID)
	body, err := c.Get(ctx, url)
	if err != nil {
		return nil, err
	}
	// Response is [{variantID: {hgvsg: [...], vcf: [...], ...}}]
	var raw []map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse variant: %w", err)
	}
	if len(raw) == 0 {
		return &VariantRecode{Input: variantID}, nil
	}
	// Extract the inner map value (keyed by the variant ID).
	for _, item := range raw {
		for key, val := range item {
			var vr VariantRecode
			if err := json.Unmarshal(val, &vr); err != nil {
				return nil, fmt.Errorf("parse variant inner: %w", err)
			}
			if vr.Input == "" {
				vr.Input = key
			}
			return &vr, nil
		}
	}
	return &VariantRecode{Input: variantID}, nil
}

// Get fetches url and returns the response body. It paces and retries according
// to the client's settings.
func (c *Client) Get(ctx context.Context, url string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.Retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff(attempt)):
			}
		}
		body, retry, err := c.do(ctx, url)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, fmt.Errorf("get %s: %w", url, lastErr)
}

func (c *Client) do(ctx context.Context, url string) (body []byte, retry bool, err error) {
	c.pace()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, true, err
	}
	return b, false, nil
}

// pace blocks until at least Rate has passed since the previous request.
func (c *Client) pace() {
	if c.Rate <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if wait := c.Rate - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
}

func backoff(attempt int) time.Duration {
	d := time.Duration(attempt) * 500 * time.Millisecond
	if d > 5*time.Second {
		d = 5 * time.Second
	}
	return d
}
