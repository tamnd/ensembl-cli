package ensembl

import (
	"context"
	"strings"

	"github.com/tamnd/any-cli/kit"
	"github.com/tamnd/any-cli/kit/errs"
)

// domain.go exposes ensembl as a kit Domain: a driver that a multi-domain
// host (ant) enables with a single blank import,
//
//	import _ "github.com/tamnd/ensembl-cli/ensembl"
//
// The same Domain also builds the standalone ensembl binary (see cli.NewApp),
// so the binary and a host share one source of truth.
func init() { kit.Register(Domain{}) }

// Domain is the ensembl driver. It carries no state; the per-run client is
// built by the factory Register hands kit.
type Domain struct{}

// Info describes the scheme, the hostnames a pasted link is matched against, and
// the identity reused for the binary's help and version.
func (Domain) Info() kit.DomainInfo {
	return kit.DomainInfo{
		Scheme: "ensembl",
		Hosts:  []string{Host},
		Identity: kit.Identity{
			Binary: "ensembl",
			Short:  "A command line for the Ensembl genomics REST API.",
			Long: `A command line for the Ensembl genomics REST API.

ensembl reads public genomic data over plain HTTPS: look up genes by symbol or
Ensembl ID, list features in a chromosomal region, recode variants from rs IDs
to HGVS/VCF/SPDI notation, and browse the 356+ supported species. No API key
needed.`,
			Site: Host,
			Repo: "https://github.com/tamnd/ensembl-cli",
		},
	}
}

// Register installs the client factory and every operation onto app.
func (Domain) Register(app *kit.App) {
	app.SetClient(newClient)

	kit.Handle(app, kit.OpMeta{Name: "gene", Group: "read", Single: true,
		Summary: "Look up a gene by symbol or Ensembl ID", URIType: "gene", Resolver: true,
		Args: []kit.Arg{{Name: "symbol", Help: "gene symbol (BRCA1) or Ensembl ID (ENSG...)"}}}, getGene)

	kit.Handle(app, kit.OpMeta{Name: "region", Group: "read", List: true,
		Summary: "List features in a chromosomal region (chr:start-end)", URIType: "gene",
		Args: []kit.Arg{{Name: "region", Help: "region e.g. 17:43044292-43125482"}}}, listRegion)

	kit.Handle(app, kit.OpMeta{Name: "species", Group: "read", List: true,
		Summary: "List all species supported by the Ensembl REST API", URIType: "species"}, listSpecies)

	kit.Handle(app, kit.OpMeta{Name: "variant", Group: "read", Single: true,
		Summary: "Recode a variant (rs ID to HGVS/VCF/SPDI)", URIType: "variant",
		Args: []kit.Arg{{Name: "id", Help: "variant rs ID e.g. rs699"}}}, getVariant)
}

// newClient builds the client from the host-resolved config.
func newClient(_ context.Context, cfg kit.Config) (any, error) {
	c := NewClient()
	if cfg.UserAgent != "" {
		c.UserAgent = cfg.UserAgent
	}
	if cfg.Rate > 0 {
		c.Rate = cfg.Rate
	}
	if cfg.Retries > 0 {
		c.Retries = cfg.Retries
	}
	if cfg.Timeout > 0 {
		c.HTTP.Timeout = cfg.Timeout
	}
	return c, nil
}

// --- inputs ---

type geneInput struct {
	Symbol  string  `kit:"arg" help:"gene symbol (BRCA1, TP53) or Ensembl ID (ENSG...)"`
	Species string  `kit:"flag" help:"species name (default: human)"`
	Client  *Client `kit:"inject"`
}

type regionInput struct {
	Region  string  `kit:"arg" help:"chromosomal region e.g. 17:43044292-43125482"`
	Species string  `kit:"flag" help:"species name (default: human)"`
	Feature string  `kit:"flag" help:"feature type (default: gene)"`
	Limit   int     `kit:"flag,inherit" help:"max results"`
	Client  *Client `kit:"inject"`
}

type speciesInput struct {
	Limit  int     `kit:"flag,inherit" help:"max results"`
	Client *Client `kit:"inject"`
}

type variantInput struct {
	ID      string  `kit:"arg" help:"variant rs ID e.g. rs699"`
	Species string  `kit:"flag" help:"species name (default: human)"`
	Client  *Client `kit:"inject"`
}

// --- handlers ---

func getGene(ctx context.Context, in geneInput, emit func(*Gene) error) error {
	var g *Gene
	var err error
	if strings.HasPrefix(in.Symbol, "ENS") {
		g, err = in.Client.GeneByID(ctx, in.Symbol)
	} else {
		g, err = in.Client.Gene(ctx, in.Species, in.Symbol)
	}
	if err != nil {
		return mapErr(err)
	}
	return emit(g)
}

func listRegion(ctx context.Context, in regionInput, emit func(*Gene) error) error {
	genes, err := in.Client.Region(ctx, in.Species, in.Region, in.Feature)
	if err != nil {
		return mapErr(err)
	}
	for i, g := range genes {
		if in.Limit > 0 && i >= in.Limit {
			break
		}
		if err := emit(g); err != nil {
			return err
		}
	}
	return nil
}

func listSpecies(ctx context.Context, in speciesInput, emit func(*Species) error) error {
	species, err := in.Client.SpeciesList(ctx)
	if err != nil {
		return mapErr(err)
	}
	for i, sp := range species {
		if in.Limit > 0 && i >= in.Limit {
			break
		}
		if err := emit(sp); err != nil {
			return err
		}
	}
	return nil
}

func getVariant(ctx context.Context, in variantInput, emit func(*VariantRecode) error) error {
	vr, err := in.Client.Variant(ctx, in.Species, in.ID)
	if err != nil {
		return mapErr(err)
	}
	return emit(vr)
}

// --- Resolver: pure, network-free string functions ---

// Classify turns any accepted input into the canonical (type, id).
// Gene symbols (BRCA1, TP53) map to type "gene".
// Ensembl IDs (ENSG...) map to type "gene".
// rs IDs map to type "variant".
func (Domain) Classify(input string) (uriType, id string, err error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", "", errs.Usage("empty ensembl reference")
	}
	if strings.HasPrefix(input, "rs") && len(input) > 2 {
		return "variant", input, nil
	}
	if strings.HasPrefix(input, "ENS") {
		return "gene", input, nil
	}
	if isGeneSymbol(input) {
		return "gene", input, nil
	}
	return "", "", errs.Usage("unrecognized ensembl reference: %q", input)
}

// Locate is the inverse: the live https URL for a (type, id).
func (Domain) Locate(uriType, id string) (string, error) {
	switch uriType {
	case "gene":
		if strings.HasPrefix(id, "ENS") {
			return BaseURL + "/lookup/id/" + id, nil
		}
		return BaseURL + "/lookup/symbol/homo_sapiens/" + id, nil
	case "variant":
		return BaseURL + "/variant_recoder/human/" + id, nil
	case "species":
		return BaseURL + "/info/species", nil
	default:
		return "", errs.Usage("ensembl has no resource type %q", uriType)
	}
}

// isGeneSymbol returns true for typical gene symbols (e.g. BRCA1, TP53, ACE2).
func isGeneSymbol(s string) bool {
	if len(s) < 2 || len(s) > 20 {
		return false
	}
	for _, r := range s {
		if !((r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// mapErr converts a library error into the kit error kind that carries the right exit code.
func mapErr(err error) error {
	return err
}
