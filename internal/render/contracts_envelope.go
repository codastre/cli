package render

import "encoding/json"

type contractsEnvelope struct {
	Status    string                  `json:"status"`
	Scope     contractScope           `json:"scope"`
	Counts    map[string]int          `json:"counts"`
	Total     int                     `json:"total"`
	Contracts []contractEntry         `json:"contracts"`
	Repos     map[string]contractRepo `json:"repos"`
}

type contractScope struct {
	VisibleRepos       int      `json:"visible_repos"`
	ReposWithEndpoints int      `json:"repos_with_endpoints"`
	EndpointsRead      int      `json:"endpoints_read"`
	CrossRepoPossible  bool     `json:"cross_repo_possible"`
	Warnings           []string `json:"warnings"`
}

type contractEntry struct {
	ContractID string          `json:"contract_id"`
	Kind       string          `json:"kind"`
	Name       string          `json:"name"`
	Method     *string         `json:"method"`
	Status     string          `json:"status"`
	Exposers   []contractParty `json:"exposers"`
	Users      []contractParty `json:"users"`
}

type contractParty struct {
	RepoID      string  `json:"repo_id"`
	ChunkID     string  `json:"chunk_id"`
	PathToken   string  `json:"path_token"`
	Line        int     `json:"line"`
	Role        string  `json:"role"`
	Confidence  float64 `json:"confidence"`
	PathClass   *string `json:"path_class"`
	Host        *string `json:"host"`
	Quarantined bool    `json:"quarantined"`
}

type contractRepo struct {
	MaskingScheme string `json:"masking_scheme"`
	MaskKeyRev    int    `json:"mask_key_rev"`
}

func decodeContracts(payload json.RawMessage) (contractsEnvelope, bool) {
	var env contractsEnvelope
	if err := json.Unmarshal(payload, &env); err != nil {
		return contractsEnvelope{}, false
	}
	return env, true
}
