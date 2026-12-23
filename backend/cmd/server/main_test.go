package main

import (
	"context"
	"math/big"
	"testing"
	"time"

	"chainproof/backend/internal/chain"
)

type stubIdentityReader struct {
	chainID          int64
	genesisHash      string
	deployBlock      uint64
	deployBlockHash  string
}

func (s *stubIdentityReader) ChainID(context.Context) (*big.Int, error) {
	return big.NewInt(s.chainID), nil
}
func (s *stubIdentityReader) BlockHash(_ context.Context, block uint64) (string, error) {
	if block == 0 {
		return s.genesisHash, nil
	}
	if s.deployBlock > 0 && block == s.deployBlock {
		return s.deployBlockHash, nil
	}
	return "0x2", nil
}
func (s *stubIdentityReader) Stats(context.Context) (chain.Stats, error) { return chain.Stats{}, nil }
func (s *stubIdentityReader) AllSubmissions(context.Context) ([]chain.Submission, error) {
	return nil, nil
}
func (s *stubIdentityReader) Assignments(context.Context) ([]chain.Assignment, error) {
	return nil, nil
}
func (s *stubIdentityReader) Batches(context.Context) ([]chain.Batch, error) { return nil, nil }
func (s *stubIdentityReader) FirstSubmissionByHash(context.Context, string) (*chain.Submission, error) {
	return nil, nil
}
func (s *stubIdentityReader) SubmissionByID(context.Context, uint64) (*chain.Submission, error) {
	return nil, nil
}
func (s *stubIdentityReader) VerifyTxSubmitted(context.Context, string, string, string) (*chain.Submission, error) {
	return nil, nil
}
func (s *stubIdentityReader) VerifyTxBatch(context.Context, string, string) (*chain.Batch, error) {
	return nil, nil
}
func (s *stubIdentityReader) VerifyBatchProof(context.Context, uint64, string, []string) (bool, error) {
	return false, nil
}
func (s *stubIdentityReader) HasRole(context.Context, string, string) (bool, error) {
	return false, nil
}
func (s *stubIdentityReader) LatestBlock(context.Context) (uint64, error) { return 10, nil }
func (s *stubIdentityReader) BlockTime(context.Context, uint64) (time.Time, error) {
	return time.Now(), nil
}
func (s *stubIdentityReader) SubmittedEvents(context.Context, uint64, uint64) ([]chain.SubmittedEvent, error) {
	return nil, nil
}
func (s *stubIdentityReader) AssignmentEvents(context.Context, uint64, uint64) ([]chain.Assignment, error) {
	return nil, nil
}
func (s *stubIdentityReader) AssignmentStatusEvents(context.Context, uint64, uint64) ([]chain.AssignmentStatusChange, error) {
	return nil, nil
}
func (s *stubIdentityReader) StudentAuthorizedEvents(context.Context, uint64, uint64) ([]chain.StudentAuthorization, error) {
	return nil, nil
}
func (s *stubIdentityReader) BatchEvents(context.Context, uint64, uint64) ([]chain.BatchEvent, error) {
	return nil, nil
}

func TestShouldUseDeploymentStartBlockVerifiesIdentity(t *testing.T) {
	dep := &chain.Deployment{
		Address:             "0x1111111111111111111111111111111111111111",
		ChainID:             31337,
		DeploymentBlock:     100,
		DeploymentBlockHash: "0xdddd",
		GenesisHash:         "0xaaaa",
	}
	reader := &stubIdentityReader{
		chainID:         31337,
		genesisHash:     "0xAAAA",
		deployBlock:     100,
		deployBlockHash: "0xDDDD",
	}

	// 完全匹配 -> 允许使用 DeploymentBlock
	if !shouldUseDeploymentStartBlock(context.Background(), dep.Address, dep, reader) {
		t.Fatal("expected matching deployment identity to use DeploymentBlock")
	}

	// CONTRACT_ADDRESS 覆盖为另一个合约 -> 禁止沿用旧清单起点
	if shouldUseDeploymentStartBlock(context.Background(), "0x2222222222222222222222222222222222222222", dep, reader) {
		t.Fatal("overridden contract address must not inherit deployment.DeploymentBlock")
	}

	// 链 ID 不匹配 -> 禁止
	if shouldUseDeploymentStartBlock(context.Background(), dep.Address, dep, &stubIdentityReader{chainID: 1, genesisHash: "0xaaaa", deployBlock: 100, deployBlockHash: "0xdddd"}) {
		t.Fatal("mismatched chainId must not inherit deployment.DeploymentBlock")
	}

	// 创世块哈希不匹配 -> 禁止
	if shouldUseDeploymentStartBlock(context.Background(), dep.Address, dep, &stubIdentityReader{chainID: 31337, genesisHash: "0xbbbb", deployBlock: 100, deployBlockHash: "0xdddd"}) {
		t.Fatal("mismatched genesisHash must not inherit deployment.DeploymentBlock")
	}

	// 部署块哈希不匹配（如清单过期/同创世不同部署块） -> 禁止
	if shouldUseDeploymentStartBlock(context.Background(), dep.Address, dep, &stubIdentityReader{chainID: 31337, genesisHash: "0xaaaa", deployBlock: 100, deployBlockHash: "0xeeee"}) {
		t.Fatal("mismatched deploymentBlockHash must not inherit deployment.DeploymentBlock")
	}

	// 缺失部署块哈希 -> 必须 fail-closed
	noDeployHashDep := *dep
	noDeployHashDep.DeploymentBlockHash = ""
	if shouldUseDeploymentStartBlock(context.Background(), noDeployHashDep.Address, &noDeployHashDep, reader) {
		t.Fatal("missing deploymentBlockHash must fail closed")
	}

	// 缺失创世块哈希 -> 必须 fail-closed 禁止沿用 DeploymentBlock
	noGenesisDep := *dep
	noGenesisDep.GenesisHash = ""
	if shouldUseDeploymentStartBlock(context.Background(), noGenesisDep.Address, &noGenesisDep, reader) {
		t.Fatal("missing genesisHash must fail closed and not inherit deployment.DeploymentBlock")
	}

	// 缺失 ChainID -> 必须 fail-closed 禁止沿用 DeploymentBlock
	noChainIDDep := *dep
	noChainIDDep.ChainID = 0
	if shouldUseDeploymentStartBlock(context.Background(), noChainIDDep.Address, &noChainIDDep, reader) {
		t.Fatal("missing chainId must fail closed and not inherit deployment.DeploymentBlock")
	}

	// Reader 未实现 ChainIDReader -> 必须 fail-closed 禁止沿用 DeploymentBlock
	type readerOnly struct{ chain.Reader }
	if shouldUseDeploymentStartBlock(context.Background(), dep.Address, dep, readerOnly{Reader: reader}) {
		t.Fatal("reader without ChainIDReader must fail closed")
	}
}
