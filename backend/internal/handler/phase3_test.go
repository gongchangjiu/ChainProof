package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"chainproof/backend/internal/chain"
	"chainproof/backend/internal/model"
)

type cacheTestChainReader struct {
	failLatest    atomic.Bool
	latestBlock   atomic.Uint64
	latestCnt     atomic.Int32
	firstCnt      atomic.Int32
	verifyCnt     atomic.Int32
	isTeacher     atomic.Bool
	firstSub      *chain.Submission
	latestStarted chan struct{}
	latestRelease chan struct{}
	latestOnce    sync.Once
}

func (c *cacheTestChainReader) Stats(context.Context) (chain.Stats, error) { return chain.Stats{}, nil }
func (c *cacheTestChainReader) AllSubmissions(context.Context) ([]chain.Submission, error) {
	return nil, nil
}
func (c *cacheTestChainReader) Assignments(context.Context) ([]chain.Assignment, error) {
	return nil, nil
}
func (c *cacheTestChainReader) Batches(context.Context) ([]chain.Batch, error) { return nil, nil }
func (c *cacheTestChainReader) FirstSubmissionByHash(context.Context, string) (*chain.Submission, error) {
	c.firstCnt.Add(1)
	if c.firstSub == nil {
		return nil, nil
	}
	cp := *c.firstSub
	return &cp, nil
}
func (c *cacheTestChainReader) SubmissionByID(context.Context, uint64) (*chain.Submission, error) {
	return nil, nil
}
func (c *cacheTestChainReader) VerifyTxSubmitted(context.Context, string, string, string) (*chain.Submission, error) {
	return nil, nil
}
func (c *cacheTestChainReader) VerifyTxBatch(context.Context, string, string) (*chain.Batch, error) {
	return nil, nil
}
func (c *cacheTestChainReader) VerifyBatchProof(context.Context, uint64, string, []string) (bool, error) {
	c.verifyCnt.Add(1)
	return true, nil
}
func (c *cacheTestChainReader) HasRole(context.Context, string, string) (bool, error) {
	return c.isTeacher.Load(), nil
}
func (c *cacheTestChainReader) LatestBlock(ctx context.Context) (uint64, error) {
	c.latestCnt.Add(1)
	if c.latestStarted != nil {
		c.latestOnce.Do(func() { close(c.latestStarted) })
	}
	if c.latestRelease != nil {
		select {
		case <-c.latestRelease:
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	if c.failLatest.Load() {
		return 0, errors.New("rpc down")
	}
	if v := c.latestBlock.Load(); v > 0 {
		return v, nil
	}
	return 42, nil
}
func (c *cacheTestChainReader) BlockTime(context.Context, uint64) (time.Time, error) {
	return time.Now(), nil
}
func (c *cacheTestChainReader) BlockHash(context.Context, uint64) (string, error) { return "0x1", nil }
func (c *cacheTestChainReader) SubmittedEvents(context.Context, uint64, uint64) ([]chain.SubmittedEvent, error) {
	return nil, nil
}
func (c *cacheTestChainReader) AssignmentEvents(context.Context, uint64, uint64) ([]chain.Assignment, error) {
	return nil, nil
}
func (c *cacheTestChainReader) AssignmentStatusEvents(context.Context, uint64, uint64) ([]chain.AssignmentStatusChange, error) {
	return nil, nil
}
func (c *cacheTestChainReader) StudentAuthorizedEvents(context.Context, uint64, uint64) ([]chain.StudentAuthorization, error) {
	return nil, nil
}
func (c *cacheTestChainReader) BatchEvents(context.Context, uint64, uint64) ([]chain.BatchEvent, error) {
	return nil, nil
}

func TestHealthNeverCachesErrorsAndVerifyHashResetsOnChainReset(t *testing.T) {
	server, _, _ := newTestServer(t, "0x70997970C51812dc3A010C7d01b50e0d17dc79C8")
	mock := &cacheTestChainReader{
		firstSub: &chain.Submission{
			ID:           1,
			AssignmentID: 1,
			Submitter:    "0x70997970C51812dc3A010C7d01b50e0d17dc79C8",
			FileHash:     "0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			FileName:     "doc.pdf",
			Timestamp:    1700000000,
		},
	}
	server.chain = mock

	// 1. /health 报错时不缓存，恢复后立刻变为 ok
	mock.failLatest.Store(true)
	rec1 := httptest.NewRecorder()
	server.Router().ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/health", nil))
	var d1 map[string]interface{}
	_ = json.Unmarshal(decodeEnvelope(t, rec1).Data, &d1)
	if d1["status"] != "degraded" || d1["chain"] != "error" {
		t.Fatalf("expected degraded health on rpc error, got %+v", d1)
	}

	mock.failLatest.Store(false)
	rec2 := httptest.NewRecorder()
	server.Router().ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/health", nil))
	var d2 map[string]interface{}
	_ = json.Unmarshal(decodeEnvelope(t, rec2).Data, &d2)
	if d2["status"] != "ok" || d2["chain"] != "ok" {
		t.Fatalf("expected immediate recovery when rpc recovers, got %+v", d2)
	}

	// TTL 内再次访问命中缓存，不增加 LatestBlock RPC
	before := mock.latestCnt.Load()
	rec3 := httptest.NewRecorder()
	server.Router().ServeHTTP(rec3, httptest.NewRequest(http.MethodGet, "/health", nil))
	if mock.latestCnt.Load() != before {
		t.Fatalf("expected cached LatestBlock inside TTL, calls %d -> %d", before, mock.latestCnt.Load())
	}

	// 2. /verify/hash：未达确认深度或未被检查点覆盖的记录绝不缓存，防止检查点后回滚误判
	server.cfg.IndexerEnabled = true
	hash := "0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if err := server.db.Create(&model.Submission{
		ChainSubmissionID: 1,
		ChainAssignmentID: 1,
		Submitter:         "0x70997970C51812dc3A010C7d01b50e0d17dc79C8",
		FileHash:          hash,
		FileName:          "doc.pdf",
		BlockNumber:       40, // 距离 latestBlock=42 仅 2 个块（<12），且 checkpoint 尚未覆盖
	}).Error; err != nil {
		t.Fatal(err)
	}
	server.Router().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/verify/hash/"+hash, nil))
	server.Router().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/verify/hash/"+hash, nil))
	if mock.firstCnt.Load() != 2 {
		t.Fatalf("unconfirmed record must not be cached; expected 2 chain calls, got %d", mock.firstCnt.Load())
	}

	// 当记录所在块已被检查点覆盖且确认深度 >= 12 后才命中缓存，并在 ResetChainCaches 后失效
	if err := server.db.Model(&model.Submission{}).Where("chain_submission_id = ?", 1).Update("block_number", 10).Error; err != nil {
		t.Fatal(err)
	}
	server.UpdateChainCheckpoint(25)
	server.Router().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/verify/hash/"+hash, nil))
	server.Router().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/verify/hash/"+hash, nil))
	if mock.firstCnt.Load() != 3 {
		t.Fatalf("confirmed record should hit cache on second query; expected 3 calls total, got %d", mock.firstCnt.Load())
	}

	server.ResetChainCaches()
	server.Router().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/verify/hash/"+hash, nil))
	if mock.firstCnt.Load() != 4 {
		t.Fatalf("expected FirstSubmissionByHash re-queried after ResetChainCaches, got %d calls", mock.firstCnt.Load())
	}
}

func TestVerifyBatchDoesNotPoisonRootCacheWhenDBRootMismatches(t *testing.T) {
	server, _, _ := newTestServer(t, "0x70997970C51812dc3A010C7d01b50e0d17dc79C8")
	mock := &cacheTestChainReader{}
	server.chain = mock

	// 本地库 batch.Root 与证明折叠结果不一致（模拟链重置窗口或库内根损坏），
	// 即便链上 VerifyBatchProof 针对链上根返回 true，也不得把错误 batch.Root 写入缓存。
	batch := model.Batch{
		ChainBatchID: 7,
		Root:         "0x1111111111111111111111111111111111111111111111111111111111111111",
		Count:        1,
		TxHash:       "0x2222222222222222222222222222222222222222222222222222222222222222",
	}
	if err := server.db.Create(&batch).Error; err != nil {
		t.Fatalf("create batch failed: %v", err)
	}

	payload := []byte(`{"leaf":"0x9999999999999999999999999999999999999999999999999999999999999999","proof":[]}`)
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/batches/1/verify", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		server.Router().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("attempt %d: expected 200, got %d body=%s", i+1, rec.Code, rec.Body.String())
		}
	}
	if mock.verifyCnt.Load() != 2 {
		t.Fatalf("mismatched DB root must not be cached; expected 2 chain VerifyBatchProof calls, got %d", mock.verifyCnt.Load())
	}
}

func TestChainCacheGenerationGuardAndIsolatedSingleflightCancel(t *testing.T) {
	cache := newChainReadCache()

	// 1. 重置前快照的 generation 在 Reset 后写入必须被丢弃
	oldGen := cache.Generation()
	cache.Reset()
	cache.SetFirstSubmissionByHash(oldGen, "0xaaaa", chain.Submission{ID: 1})
	cache.RememberConfirmedBatchRoot(oldGen, 1, "0xbbbb")
	if _, ok := cache.GetFirstSubmissionByHash("0xaaaa"); ok {
		t.Fatal("stale generation write must not repopulate firstSubByHash after Reset")
	}
	if cache.IsConfirmedBatchRoot(1, "0xbbbb") {
		t.Fatal("stale generation write must not repopulate confirmedBatchRoots after Reset")
	}

	// 2. singleflight 首个调用方取消不得中断同窗口其他正常调用方
	mock := &cacheTestChainReader{
		latestStarted: make(chan struct{}),
		latestRelease: make(chan struct{}),
	}
	ctxA, cancelA := context.WithCancel(context.Background())
	defer cancelA()

	errA := make(chan error, 1)
	go func() {
		_, err := cache.LatestBlock(ctxA, mock)
		errA <- err
	}()
	<-mock.latestStarted

	resB := make(chan uint64, 1)
	errB := make(chan error, 1)
	go func() {
		block, err := cache.LatestBlock(context.Background(), mock)
		if err != nil {
			errB <- err
			return
		}
		resB <- block
	}()

	time.Sleep(20 * time.Millisecond)
	cancelA()
	if err := <-errA; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected caller A canceled, got %v", err)
	}
	close(mock.latestRelease)

	select {
	case err := <-errB:
		t.Fatalf("caller B should succeed despite caller A canceling, got %v", err)
	case block := <-resB:
		if block != 42 {
			t.Fatalf("expected block 42, got %d", block)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for caller B")
	}
}

func TestSingleflightKeyIsolatesAcrossCacheReset(t *testing.T) {
	cache := newChainReadCache()
	oldStarted := make(chan struct{})
	oldRelease := make(chan struct{})
	var callNum atomic.Int32

	reader := &dynamicLatestReader{
		fn: func(ctx context.Context) (uint64, error) {
			if callNum.Add(1) == 1 {
				close(oldStarted)
				<-oldRelease
				return 100, nil
			}
			return 2, nil
		},
	}

	oldRes := make(chan uint64, 1)
	go func() {
		v, _ := cache.LatestBlock(context.Background(), reader)
		oldRes <- v
	}()
	<-oldStarted

	// 重置缓存推进 generation，随后进来的新请求绝不能合并到旧代 singleflight 拿到 100
	cache.Reset()
	gotNew, err := cache.LatestBlock(context.Background(), reader)
	if err != nil {
		t.Fatalf("new generation LatestBlock failed: %v", err)
	}
	if gotNew != 2 {
		t.Fatalf("expected new generation block 2 after Reset, got stale %d", gotNew)
	}

	close(oldRelease)
	<-oldRes
}

type dynamicLatestReader struct {
	cacheTestChainReader
	fn func(context.Context) (uint64, error)
}

func (d *dynamicLatestReader) LatestBlock(ctx context.Context) (uint64, error) {
	return d.fn(ctx)
}
