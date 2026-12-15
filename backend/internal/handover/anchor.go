package handover

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
)

// Deployment describes a trusted PublicationRegistry deployment.
type Deployment struct {
	SchemaVersion       int             `json:"schemaVersion"`
	ChainID             string          `json:"chainId"`
	GenesisHash         common.Hash     `json:"genesisHash"`
	Address             common.Address  `json:"address"`
	DeploymentTxHash    common.Hash     `json:"deploymentTxHash"`
	DeploymentBlock     uint64          `json:"deploymentBlock"`
	DeploymentBlockHash common.Hash     `json:"deploymentBlockHash"`
	Administrator       common.Address  `json:"administrator"`
	Anchor              common.Address  `json:"anchor"`
	ABI                 json.RawMessage `json:"abi"`
}

// AnchorEvidence identifies the canonical receipt log for a batch.
type AnchorEvidence struct {
	TxHash         common.Hash    `json:"txHash"`
	BlockNumber    string         `json:"blockNumber"`
	BlockHash      common.Hash    `json:"blockHash"`
	LogIndex       uint           `json:"logIndex"`
	BlockTimestamp uint64         `json:"blockTimestamp"`
	Anchor         common.Address `json:"anchor"`
}

// These signatures and the static getBatch result layout come from PublicationRegistry.sol.
var (
	batchAnchoredTopic = hashText("BatchAnchored(uint256,bytes32,uint32,address)")
	getBatchSignature  = hashText("getBatch(uint256)")
	getBatchResultABI  = arguments("bytes32", "uint32", "address")
)

// LoadDeployment reads the version 1 manifest produced by deploy-handover.js.
func LoadDeployment(file string) (Deployment, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return Deployment{}, fmt.Errorf("read handover deployment: %w", err)
	}
	var deployment Deployment
	if err := json.Unmarshal(data, &deployment); err != nil {
		return Deployment{}, fmt.Errorf("decode handover deployment: %w", err)
	}
	if _, err := validateAnchorDeployment(deployment); err != nil {
		return Deployment{}, err
	}
	if deployment.Administrator == (common.Address{}) || deployment.Anchor == (common.Address{}) || deployment.Administrator == deployment.Anchor {
		return Deployment{}, errors.New("handover deployment requires distinct nonzero administrator and anchor addresses")
	}
	if len(deployment.ABI) == 0 || deployment.ABI[0] != '[' {
		return Deployment{}, errors.New("handover deployment ABI must be a JSON array")
	}
	if _, err := abi.JSON(bytes.NewReader(deployment.ABI)); err != nil {
		return Deployment{}, fmt.Errorf("decode handover deployment ABI: %w", err)
	}
	return deployment, nil
}

func validateAnchorDeployment(deployment Deployment) (*big.Int, error) {
	if deployment.SchemaVersion != 1 {
		return nil, fmt.Errorf("unsupported handover deployment schema version %d", deployment.SchemaVersion)
	}
	chainID, ok := positiveUint256(deployment.ChainID)
	if !ok {
		return nil, errors.New("invalid handover deployment chain ID")
	}
	if deployment.Address == (common.Address{}) || deployment.GenesisHash == (common.Hash{}) ||
		deployment.DeploymentTxHash == (common.Hash{}) || deployment.DeploymentBlockHash == (common.Hash{}) ||
		deployment.DeploymentBlock == 0 {
		return nil, errors.New("handover deployment is missing its contract address or chain references")
	}
	return chainID, nil
}

// ConfirmAnchor checks a batch against the configured deployment and its RPC.
// The RPC is trusted to serve canonical chain data and historical state.
func ConfirmAnchor(ctx context.Context, rpcURL string, deployment Deployment, batchID uint64, root common.Hash, count uint32, txHash common.Hash) (AnchorEvidence, error) {
	if batchID == 0 || root == (common.Hash{}) || count == 0 || txHash == (common.Hash{}) {
		return AnchorEvidence{}, errors.New("invalid handover batch or anchor transaction hash")
	}
	wantChainID, err := validateAnchorDeployment(deployment)
	if err != nil {
		return AnchorEvidence{}, err
	}
	client, err := ethclient.DialContext(ctx, rpcURL)
	if err != nil {
		return AnchorEvidence{}, fmt.Errorf("connect to handover RPC: %w", err)
	}
	defer client.Close()
	chainID, err := client.ChainID(ctx)
	if err != nil {
		return AnchorEvidence{}, fmt.Errorf("read handover chain ID: %w", err)
	}
	if chainID.Cmp(wantChainID) != 0 {
		return AnchorEvidence{}, fmt.Errorf("handover chain ID is %s, expected %s", chainID, wantChainID)
	}
	if _, err := checkCanonicalAnchorBlock(ctx, client.Client(), 0, deployment.GenesisHash); err != nil {
		return AnchorEvidence{}, fmt.Errorf("check handover genesis block: %w", err)
	}
	deploymentReceipt, err := client.TransactionReceipt(ctx, deployment.DeploymentTxHash)
	if err != nil {
		return AnchorEvidence{}, fmt.Errorf("read handover deployment receipt: %w", err)
	}
	if deploymentReceipt.Status != types.ReceiptStatusSuccessful || deploymentReceipt.TxHash != deployment.DeploymentTxHash ||
		deploymentReceipt.BlockHash != deployment.DeploymentBlockHash || deploymentReceipt.ContractAddress != deployment.Address ||
		deploymentReceipt.BlockNumber == nil || !deploymentReceipt.BlockNumber.IsUint64() || deploymentReceipt.BlockNumber.Uint64() != deployment.DeploymentBlock {
		return AnchorEvidence{}, errors.New("receipt does not match the trusted handover deployment")
	}

	receipt, err := client.TransactionReceipt(ctx, txHash)
	if err != nil {
		return AnchorEvidence{}, fmt.Errorf("read handover anchor receipt: %w", err)
	}
	if receipt.Status != types.ReceiptStatusSuccessful || receipt.TxHash != txHash || receipt.BlockHash == (common.Hash{}) ||
		receipt.BlockNumber == nil || !receipt.BlockNumber.IsUint64() || receipt.BlockNumber.Uint64() < deployment.DeploymentBlock {
		return AnchorEvidence{}, errors.New("invalid or unsuccessful handover anchor receipt")
	}
	batchWord := common.BigToHash(new(big.Int).SetUint64(batchID))
	countWord := common.BigToHash(new(big.Int).SetUint64(uint64(count)))
	log, anchor, err := findBatchAnchorLog(receipt, deployment.Address, batchWord, root, countWord)
	if err != nil {
		return AnchorEvidence{}, err
	}
	if err := checkAnchoredBatch(ctx, client.Client(), deployment.Address, receipt.BlockHash, batchWord, root, count, anchor); err != nil {
		return AnchorEvidence{}, err
	}
	if _, err := checkCanonicalAnchorBlock(ctx, client.Client(), deployment.DeploymentBlock, deployment.DeploymentBlockHash); err != nil {
		return AnchorEvidence{}, fmt.Errorf("check handover deployment block: %w", err)
	}
	timestamp, err := checkCanonicalAnchorBlock(ctx, client.Client(), receipt.BlockNumber.Uint64(), receipt.BlockHash)
	if err != nil {
		return AnchorEvidence{}, fmt.Errorf("check handover anchor block: %w", err)
	}
	return AnchorEvidence{
		TxHash: txHash, BlockNumber: receipt.BlockNumber.String(), BlockHash: receipt.BlockHash,
		LogIndex: log.Index, BlockTimestamp: timestamp, Anchor: anchor,
	}, nil
}

func checkCanonicalAnchorBlock(ctx context.Context, client *rpc.Client, number uint64, wantHash common.Hash) (uint64, error) {
	var block *struct {
		Hash      common.Hash     `json:"hash"`
		Number    *hexutil.Uint64 `json:"number"`
		Timestamp *hexutil.Uint64 `json:"timestamp"`
	}
	if err := client.CallContext(ctx, &block, "eth_getBlockByNumber", hexutil.Uint64(number), false); err != nil {
		return 0, err
	}
	if block == nil || block.Number == nil || uint64(*block.Number) != number || block.Hash != wantHash || block.Timestamp == nil {
		return 0, fmt.Errorf("block %d does not match expected hash %s or has incomplete metadata", number, wantHash)
	}
	return uint64(*block.Timestamp), nil
}

func findBatchAnchorLog(receipt *types.Receipt, address common.Address, batchWord, root, countWord common.Hash) (*types.Log, common.Address, error) {
	var matching *types.Log
	var anchor common.Address
	for _, log := range receipt.Logs {
		if log == nil || log.Address != address || len(log.Topics) != 4 || log.Topics[0] != batchAnchoredTopic ||
			log.Topics[1] != batchWord || log.Topics[2] != root || !bytes.Equal(log.Data, countWord[:]) {
			continue
		}
		if matching != nil {
			return nil, common.Address{}, errors.New("anchor receipt contains multiple matching BatchAnchored logs")
		}
		if log.Removed || log.BlockHash != receipt.BlockHash || log.BlockNumber != receipt.BlockNumber.Uint64() ||
			log.TxHash != receipt.TxHash || log.TxIndex != receipt.TransactionIndex {
			return nil, common.Address{}, errors.New("BatchAnchored log does not match its receipt")
		}
		anchor = common.BytesToAddress(log.Topics[3][:])
		if anchor == (common.Address{}) || common.BytesToHash(anchor[:]) != log.Topics[3] {
			return nil, common.Address{}, errors.New("invalid anchor address in BatchAnchored log")
		}
		matching = log
	}
	if matching == nil {
		return nil, common.Address{}, errors.New("anchor receipt has no matching BatchAnchored log")
	}
	return matching, anchor, nil
}

func checkAnchoredBatch(ctx context.Context, client *rpc.Client, address common.Address, blockHash, batchWord, root common.Hash, count uint32, anchor common.Address) error {
	callData := make(hexutil.Bytes, 4+common.HashLength)
	copy(callData, getBatchSignature[:4])
	copy(callData[4:], batchWord[:])
	call := struct {
		To   common.Address `json:"to"`
		Data hexutil.Bytes  `json:"data"`
	}{To: address, Data: callData}
	var result hexutil.Bytes
	if err := client.CallContext(ctx, &result, "eth_call", call, rpc.BlockNumberOrHashWithHash(blockHash, true)); err != nil {
		return fmt.Errorf("read anchored batch with getBatch: %w", err)
	}
	want, err := getBatchResultABI.Pack([32]byte(root), count, anchor)
	if err != nil {
		return fmt.Errorf("encode expected getBatch result: %w", err)
	}
	if !bytes.Equal(result, want) {
		return errors.New("getBatch state does not match the BatchAnchored log")
	}
	return nil
}
