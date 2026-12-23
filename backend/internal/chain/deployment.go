package chain

import (
	"encoding/json"
	"errors"
	"os"
)

type Deployment struct {
	Address         string          `json:"address"`
	ChainID         int64           `json:"chainId"`
	RPCURL          string          `json:"rpcUrl"`
	DeploymentBlock     uint64          `json:"deploymentBlock,omitempty"`
	DeploymentBlockHash string          `json:"deploymentBlockHash,omitempty"`
	GenesisHash         string          `json:"genesisHash,omitempty"`
	ABI             json.RawMessage `json:"abi"`
}

func LoadDeployment(path string) (*Deployment, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var deployment Deployment
	if err := json.Unmarshal(data, &deployment); err != nil {
		return nil, err
	}
	if deployment.Address == "" {
		return nil, errors.New("deployment address is empty")
	}
	if len(deployment.ABI) == 0 {
		return nil, errors.New("deployment abi is empty")
	}
	return &deployment, nil
}
