package render

import "encoding/json"

type corpusSearchEnvelope struct {
	Status              string         `json:"status"`
	Freshness           string         `json:"freshness"`
	SearchedCorpusCount int            `json:"searched_corpus_count"`
	MaskKeyRevs         map[string]int `json:"mask_key_revs"`
	Corpora             []corpusHit    `json:"corpora"`
}

type corpusHit struct {
	CorpusID  string      `json:"corpus_id"`
	Kind      string      `json:"kind"`
	Name      string      `json:"name"`
	Score     float64     `json:"score"`
	CardScore float64     `json:"card_score"`
	Evidence  float64     `json:"evidence_score"`
	Diversity float64     `json:"diversity_score"`
	FileCount int         `json:"file_count"`
	HasCard   bool        `json:"has_card"`
	Why       []corpusWhy `json:"why"`
}

type corpusWhy struct {
	RepoID     string  `json:"repo_id"`
	PathToken  string  `json:"path_token"`
	LineStart  int     `json:"line_start"`
	LineEnd    int     `json:"line_end"`
	SymbolName *string `json:"symbol_name"`
}

func decodeCorpusSearch(payload json.RawMessage) (corpusSearchEnvelope, bool) {
	var env corpusSearchEnvelope
	if err := json.Unmarshal(payload, &env); err != nil {
		return corpusSearchEnvelope{}, false
	}
	return env, true
}
