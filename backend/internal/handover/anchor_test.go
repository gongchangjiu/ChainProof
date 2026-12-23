package handover

import (
	"bytes"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/rpc"
)

func TestLoadDeployment(t *testing.T) {
	manifest := `{
		"schemaVersion":1,"chainId":"31337",
		"genesisHash":"0x0000000000000000000000000000000000000000000000000000000000000001",
		"address":"0x0000000000000000000000000000000000000002",
		"deploymentTxHash":"0x0000000000000000000000000000000000000000000000000000000000000003",
		"deploymentBlock":4,
		"deploymentBlockHash":"0x0000000000000000000000000000000000000000000000000000000000000005",
		"administrator":"0x0000000000000000000000000000000000000006",
		"anchor":"0x0000000000000000000000000000000000000007",
		"abi":[{"type":"function","name":"getBatch","inputs":[{"name":"batchId","type":"uint256"}],"outputs":[]}]
	}`
	for _, tt := range []struct{ name, old, replacement string }{
		{name: "valid manifest"},
		{name: "unsupported schema", old: `"schemaVersion":1`, replacement: `"schemaVersion":2`},
		{name: "numeric chain ID", old: `"31337"`, replacement: `31337`},
		{name: "noncanonical chain ID", old: `"31337"`, replacement: `"031337"`},
		{name: "short genesis hash", old: strings.Repeat("0", 63) + "1", replacement: "01"},
		{name: "missing deployment transaction", old: `"deploymentTxHash":"0x` + strings.Repeat("0", 63) + `3",`},
		{name: "zero contract", old: strings.Repeat("0", 39) + `2"`, replacement: strings.Repeat("0", 40) + `"`},
		{name: "same anchor and administrator", old: strings.Repeat("0", 39) + `7"`, replacement: strings.Repeat("0", 39) + `6"`},
		{name: "invalid ABI", old: `"type":"function"`, replacement: `"type":"unknown"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "deployment.json")
			if err := os.WriteFile(file, []byte(strings.Replace(manifest, tt.old, tt.replacement, 1)), 0600); err != nil {
				t.Fatal(err)
			}
			got, err := LoadDeployment(file)
			if tt.old != "" {
				if err == nil {
					t.Fatalf("invalid manifest accepted: %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.SchemaVersion != 1 || got.ChainID != "31337" || got.GenesisHash != common.HexToHash("0x01") ||
				got.Address != common.HexToAddress("0x02") || got.DeploymentTxHash != common.HexToHash("0x03") ||
				got.DeploymentBlock != 4 || got.DeploymentBlockHash != common.HexToHash("0x05") ||
				got.Administrator != common.HexToAddress("0x06") || got.Anchor != common.HexToAddress("0x07") || len(got.ABI) == 0 {
				t.Fatalf("wrong manifest fields: %+v", got)
			}
		})
	}
	if _, err := LoadDeployment(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("expected error reading missing manifest")
	}
}

type anchorRPCBlock struct {
	Hash   common.Hash    `json:"hash"`
	Number hexutil.Uint64 `json:"number"`
	Time   hexutil.Uint64 `json:"timestamp"`
}

type anchorRPCCall struct {
	To    common.Address `json:"to"`
	Data  hexutil.Bytes  `json:"data"`
	Input hexutil.Bytes  `json:"input"`
}

type anchorRPCFixture struct {
	t            *testing.T
	chainID      hexutil.Uint64
	chainIDCalls atomic.Int32
	blocks       map[hexutil.Uint64]*anchorRPCBlock
	receipts   map[common.Hash]*types.Receipt
	state      hexutil.Bytes
	checked    atomic.Bool
	reorg      bool
	deployment Deployment
	anchorTx   common.Hash
	batchID    uint64
	root       common.Hash
	count      uint32
}

func newAnchorRPCFixture(t *testing.T) *anchorRPCFixture {
	t.Helper()
	const deploymentHeight = 3
	const anchorHeight = 7
	genesisHash := common.HexToHash("0x01")
	deploymentBlockHash := common.HexToHash("0x02")
	anchorBlockHash := common.HexToHash("0x03")
	deploymentTx := common.HexToHash("0x04")
	anchorTx := common.HexToHash("0x05")
	contractAddress := common.HexToAddress("0x06")
	historicalAnchor := common.HexToAddress("0x07")
	root := common.HexToHash("0x08")
	const batchID = 734
	const count = 2
	countWord := common.BigToHash(big.NewInt(count))
	state := make(hexutil.Bytes, 96)
	copy(state[:32], root[:])
	copy(state[32:64], countWord[:])
	copy(state[76:96], historicalAnchor[:])
	return &anchorRPCFixture{
		t:       t,
		chainID: 31337,
		blocks: map[hexutil.Uint64]*anchorRPCBlock{
			0:                {Hash: genesisHash, Number: 0, Time: 1700000000},
			deploymentHeight: {Hash: deploymentBlockHash, Number: deploymentHeight, Time: 1700000003},
			anchorHeight:     {Hash: anchorBlockHash, Number: anchorHeight, Time: 1700000007},
		},
		receipts: map[common.Hash]*types.Receipt{
			deploymentTx: {
				Status: types.ReceiptStatusSuccessful, TxHash: deploymentTx, ContractAddress: contractAddress,
				BlockNumber: big.NewInt(deploymentHeight), BlockHash: deploymentBlockHash, Logs: []*types.Log{},
			},
			anchorTx: {
				Status: types.ReceiptStatusSuccessful, TxHash: anchorTx, TransactionIndex: 1,
				BlockNumber: big.NewInt(anchorHeight), BlockHash: anchorBlockHash,
				Logs: []*types.Log{{
					Address: contractAddress,
					Topics: []common.Hash{
						crypto.Keccak256Hash([]byte("BatchAnchored(uint256,bytes32,uint32,address)")),
						common.BigToHash(big.NewInt(batchID)), root, common.BytesToHash(historicalAnchor[:]),
					},
					Data: countWord[:], BlockNumber: anchorHeight, BlockHash: anchorBlockHash,
					TxHash: anchorTx, TxIndex: 1, Index: 4,
				}},
			},
		},
		state: state,
		deployment: Deployment{
			SchemaVersion: 1, ChainID: "31337", GenesisHash: genesisHash, Address: contractAddress,
			DeploymentTxHash: deploymentTx, DeploymentBlock: deploymentHeight, DeploymentBlockHash: deploymentBlockHash,
			Administrator: common.HexToAddress("0x09"), Anchor: common.HexToAddress("0x0a"), ABI: json.RawMessage(`[]`),
		},
		anchorTx: anchorTx, batchID: batchID, root: root, count: count,
	}
}

func (f *anchorRPCFixture) ChainId() hexutil.Uint64 {
	f.chainIDCalls.Add(1)
	return f.chainID
}

func (f *anchorRPCFixture) GetBlockByNumber(number hexutil.Uint64, full bool) *anchorRPCBlock {
	block := f.blocks[number]
	if f.reorg && f.checked.Load() && uint64(number) == f.deployment.DeploymentBlock {
		changed := *block
		changed.Hash[0]++
		return &changed
	}
	return block
}

func (f *anchorRPCFixture) GetTransactionReceipt(txHash common.Hash) *types.Receipt {
	return f.receipts[txHash]
}

func (f *anchorRPCFixture) Call(call anchorRPCCall, block rpc.BlockNumberOrHash) hexutil.Bytes {
	data := call.Data
	if len(data) == 0 {
		data = call.Input
	}
	selector := crypto.Keccak256([]byte("getBatch(uint256)"))[:4]
	if call.To != f.deployment.Address || len(data) != 36 || !bytes.Equal(data[:4], selector) ||
		common.BytesToHash(data[4:]) != common.BigToHash(new(big.Int).SetUint64(f.batchID)) {
		f.t.Errorf("unexpected getBatch call: to=%s data=%x", call.To, data)
	}
	if block.BlockHash == nil || *block.BlockHash != f.receipts[f.anchorTx].BlockHash || !block.RequireCanonical {
		f.t.Errorf("expected call at canonical anchor block hash, got %+v", block)
	}
	f.checked.Store(true)
	return f.state
}

func TestConfirmAnchor(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(*anchorRPCFixture)
	}{
		{name: "historical anchor and matching state"},
		{name: "wrong chain ID", change: func(f *anchorRPCFixture) { f.chainID++ }},
		{name: "wrong genesis", change: func(f *anchorRPCFixture) { f.blocks[0].Hash[0]++ }},
		{name: "wrong deployment block", change: func(f *anchorRPCFixture) { f.blocks[3].Hash[0]++ }},
		{name: "wrong deployment address", change: func(f *anchorRPCFixture) { f.receipts[f.deployment.DeploymentTxHash].ContractAddress[0]++ }},
		{name: "failed deployment receipt", change: func(f *anchorRPCFixture) { f.receipts[f.deployment.DeploymentTxHash].Status = 0 }},
		{name: "missing anchor receipt", change: func(f *anchorRPCFixture) { delete(f.receipts, f.anchorTx) }},
		{name: "failed anchor receipt", change: func(f *anchorRPCFixture) { f.receipts[f.anchorTx].Status = 0 }},
		{name: "wrong anchor receipt hash", change: func(f *anchorRPCFixture) { f.receipts[f.anchorTx].TxHash[0]++ }},
		{name: "anchor receipt on stale fork", change: func(f *anchorRPCFixture) { f.blocks[7].Hash[0]++ }},
		{name: "deployment changes during state check", change: func(f *anchorRPCFixture) { f.reorg = true }},
		{name: "log from another contract", change: func(f *anchorRPCFixture) { f.receipts[f.anchorTx].Logs[0].Address[0]++ }},
		{name: "wrong event signature", change: func(f *anchorRPCFixture) { f.receipts[f.anchorTx].Logs[0].Topics[0][0]++ }},
		{name: "wrong event batch ID", change: func(f *anchorRPCFixture) { f.receipts[f.anchorTx].Logs[0].Topics[1][0]++ }},
		{name: "wrong event root", change: func(f *anchorRPCFixture) { f.receipts[f.anchorTx].Logs[0].Topics[2][0]++ }},
		{name: "wrong event count", change: func(f *anchorRPCFixture) { f.receipts[f.anchorTx].Logs[0].Data[31]++ }},
		{name: "removed log", change: func(f *anchorRPCFixture) { f.receipts[f.anchorTx].Logs[0].Removed = true }},
		{name: "log from another transaction", change: func(f *anchorRPCFixture) { f.receipts[f.anchorTx].Logs[0].TxHash[0]++ }},
		{name: "noncanonical anchor topic", change: func(f *anchorRPCFixture) { f.receipts[f.anchorTx].Logs[0].Topics[3][0]++ }},
		{name: "duplicate matching logs", change: func(f *anchorRPCFixture) {
			receipt := f.receipts[f.anchorTx]
			duplicate := *receipt.Logs[0]
			duplicate.Index++
			receipt.Logs = append(receipt.Logs, &duplicate)
		}},
		{name: "wrong state root", change: func(f *anchorRPCFixture) { f.state[0]++ }},
		{name: "wrong state count", change: func(f *anchorRPCFixture) { f.state[63]++ }},
		{name: "wrong state anchor", change: func(f *anchorRPCFixture) { f.state[95]++ }},
		{name: "malformed state output", change: func(f *anchorRPCFixture) { f.state = f.state[:95] }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fixture := newAnchorRPCFixture(t)
			if tt.change != nil {
				tt.change(fixture)
			}
			server := rpc.NewServer()
			if err := server.RegisterName("eth", fixture); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(server.Stop)
			httpServer := httptest.NewServer(server)
			t.Cleanup(httpServer.Close)

			got, err := ConfirmAnchor(t.Context(), httpServer.URL, fixture.deployment, fixture.batchID, fixture.root, fixture.count, fixture.anchorTx)
			if tt.change != nil {
				if err == nil || got != (AnchorEvidence{}) {
					t.Fatalf("expected error and no evidence, got %+v, %v", got, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := AnchorEvidence{
				TxHash: fixture.anchorTx, BlockNumber: "7", BlockHash: fixture.blocks[7].Hash, LogIndex: 4,
				BlockTimestamp: 1700000007, Anchor: common.HexToAddress("0x07"),
			}
			if got != want {
				t.Fatalf("evidence = %+v, want %+v", got, want)
			}
		})
	}
}

func TestAnchorConfirmerReusesMetadataAndResetsOnError(t *testing.T) {
	fixture := newAnchorRPCFixture(t)
	server := rpc.NewServer()
	if err := server.RegisterName("eth", fixture); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Stop)
	httpServer := httptest.NewServer(server)
	t.Cleanup(httpServer.Close)

	confirmer := NewAnchorConfirmer(httpServer.URL, fixture.deployment)
	t.Cleanup(confirmer.Close)

	if _, err := confirmer.Confirm(t.Context(), fixture.batchID, fixture.root, fixture.count, fixture.anchorTx); err != nil {
		t.Fatalf("first Confirm failed: %v", err)
	}
	if _, err := confirmer.Confirm(t.Context(), fixture.batchID, fixture.root, fixture.count, fixture.anchorTx); err != nil {
		t.Fatalf("second Confirm failed: %v", err)
	}
	if calls := fixture.chainIDCalls.Load(); calls != 1 {
		t.Fatalf("expected cached deployment metadata to call eth_chainId once, got %d", calls)
	}

	// 1. 确定性业务错误（txHash 不存在 / ethereum.NotFound 或参数不匹配）不应销毁健康的共享连接
	if _, err := confirmer.Confirm(t.Context(), fixture.batchID, fixture.root, fixture.count, common.HexToHash("0xdead")); err == nil {
		t.Fatal("expected error for missing anchor receipt")
	}
	if _, err := confirmer.Confirm(t.Context(), fixture.batchID, common.HexToHash("0x99"), fixture.count, fixture.anchorTx); err == nil {
		t.Fatal("expected error for mismatched root")
	}
	if _, err := confirmer.Confirm(t.Context(), fixture.batchID, fixture.root, fixture.count, fixture.anchorTx); err != nil {
		t.Fatalf("Confirm after deterministic business errors failed: %v", err)
	}
	if calls := fixture.chainIDCalls.Load(); calls != 1 {
		t.Fatalf("deterministic business errors must not invalidate shared client; eth_chainId calls = %d, want 1", calls)
	}

	// 2. 链重组导致部署块校验失败时，必须失效共享连接并在恢复后重新校验部署元数据
	fixture.reorg = true
	if _, err := confirmer.Confirm(t.Context(), fixture.batchID, fixture.root, fixture.count, fixture.anchorTx); err == nil {
		t.Fatal("expected error when deployment block changes during check")
	}
	fixture.reorg = false
	fixture.checked.Store(false)
	if _, err := confirmer.Confirm(t.Context(), fixture.batchID, fixture.root, fixture.count, fixture.anchorTx); err != nil {
		t.Fatalf("recovery Confirm failed: %v", err)
	}
	if calls := fixture.chainIDCalls.Load(); calls != 2 {
		t.Fatalf("expected eth_chainId re-verified after canonical block error invalidation, got %d", calls)
	}
}

func TestAnchorConfirmerConcurrentErrorDoesNotAbortInFlight(t *testing.T) {
	fixture := newAnchorRPCFixture(t)
	server := rpc.NewServer()
	if err := server.RegisterName("eth", fixture); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Stop)

	inFlightStarted := make(chan struct{})
	releaseInFlight := make(chan struct{})
	var delayedOnce sync.Once
	var armDelay atomic.Bool
	var failNextReceipt atomic.Bool

	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(r.Body)
		r.Body.Close()
		payload := buf.Bytes()
		r.Body = http.NoBody
		if bytes.Contains(payload, []byte("eth_getTransactionReceipt")) && failNextReceipt.CompareAndSwap(true, false) {
			http.Error(w, "upstream rpc error", http.StatusBadGateway)
			return
		}
		if armDelay.Load() && bytes.Contains(payload, []byte("eth_call")) {
			delayedOnce.Do(func() {
				close(inFlightStarted)
				select {
				case <-releaseInFlight:
				case <-time.After(3 * time.Second):
				}
			})
		}
		r.Body = ioNopCloser(bytes.NewReader(payload))
		server.ServeHTTP(w, r)
	}))
	t.Cleanup(httpServer.Close)

	confirmer := NewAnchorConfirmer(httpServer.URL, fixture.deployment)
	t.Cleanup(confirmer.Close)

	// 预热共享连接
	if _, err := confirmer.Confirm(t.Context(), fixture.batchID, fixture.root, fixture.count, fixture.anchorTx); err != nil {
		t.Fatalf("warmup Confirm failed: %v", err)
	}

	// 启动慢请求 B（将停在 eth_call）
	armDelay.Store(true)
	slowErrCh := make(chan error, 1)
	go func() {
		_, err := confirmer.Confirm(t.Context(), fixture.batchID, fixture.root, fixture.count, fixture.anchorTx)
		slowErrCh <- err
	}()

	<-inFlightStarted

	// 并发请求 A 遇到上游 HTTP 502 传输故障触发 invalidate，不能关闭正在被请求 B 使用的 client
	failNextReceipt.Store(true)
	if _, err := confirmer.Confirm(t.Context(), fixture.batchID, fixture.root, fixture.count, fixture.anchorTx); err == nil {
		t.Fatal("expected error for upstream 502")
	}

	close(releaseInFlight)

	if err := <-slowErrCh; err != nil {
		t.Fatalf("in-flight Confirm was aborted by concurrent error invalidation: %v", err)
	}
	if _, err := confirmer.Confirm(t.Context(), fixture.batchID, fixture.root, fixture.count, fixture.anchorTx); err != nil {
		t.Fatalf("subsequent Confirm after reconnect failed: %v", err)
	}
	if calls := fixture.chainIDCalls.Load(); calls != 2 {
		t.Fatalf("expected reconnect after transport error invalidation (eth_chainId=2), got %d", calls)
	}
}

func ioNopCloser(r *bytes.Reader) *readCloserAdapter {
	return &readCloserAdapter{Reader: r}
}

type readCloserAdapter struct {
	*bytes.Reader
}

func (readCloserAdapter) Close() error { return nil }
