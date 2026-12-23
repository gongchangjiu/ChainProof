package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestAuthRequiredReconcilesChainTeacherRoleWithoutAuthMe(t *testing.T) {
	server, db, _ := newTestServer(t, "0x0000000000000000000000000000000000000001")
	mock := &cacheTestChainReader{}
	server.chain = mock

	user := model.User{
		WalletAddress: "0x70997970c51812dc3a010c7d01b50e0d17dc79c8",
		Role:          "student",
		Status:        "active",
	}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	token, err := server.jwt.Issue(user)
	if err != nil {
		t.Fatal(err)
	}

	// 1. 链上升为负责人后，无需调用 /auth/me，直接请求 /api/v1/users 应返回 200
	mock.isTeacher.Store(true)
	req1 := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
	req1.Header.Set("Authorization", "Bearer "+token)
	rec1 := httptest.NewRecorder()
	server.Router().ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200 after on-chain teacher grant without /auth/me, got %d body=%s", rec1.Code, rec1.Body.String())
	}

	// 2. 链上撤权且角色缓存到期后，直接请求 /api/v1/users 应返回 403
	mock.isTeacher.Store(false)
	server.ResetChainCaches()
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
	req2.Header.Set("Authorization", "Bearer "+token)
	rec2 := httptest.NewRecorder()
	server.Router().ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 after on-chain teacher revoke without /auth/me, got %d body=%s", rec2.Code, rec2.Body.String())
	}
}

type roleTestChainReader struct {
	cacheTestChainReader
	hasRoleFn func(context.Context, string, string) (bool, error)
}

func (r *roleTestChainReader) HasRole(ctx context.Context, role, addr string) (bool, error) {
	return r.hasRoleFn(ctx, role, addr)
}

func TestReconcileTeacherRoleSingleflightBackoffAndGenerationGuard(t *testing.T) {
	server, db, _ := newTestServer(t, "0x0000000000000000000000000000000000000001")
	user := model.User{
		WalletAddress: "0x70997970c51812dc3a010c7d01b50e0d17dc79c8",
		Role:          "student",
		Status:        "active",
	}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}

	// 1. 并发 8 次角色对账，通过 singleflight 合并为 1 次 HasRole
	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	var startOnce sync.Once
	server.chain = &roleTestChainReader{
		hasRoleFn: func(ctx context.Context, _, _ string) (bool, error) {
			calls.Add(1)
			startOnce.Do(func() { close(started) })
			<-release
			return true, nil
		},
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			u := user
			server.reconcileChainTeacherRoleWithContext(context.Background(), &u)
		}()
	}
	<-started
	time.Sleep(15 * time.Millisecond)
	close(release)
	wg.Wait()
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected concurrent role checks coalesced to 1 HasRole call, got %d", got)
	}

	// 2. HasRole 失败后写入短期退避缓存，后续请求不会反复阻塞打链 RPC
	server.ResetChainCaches()
	calls.Store(0)
	server.chain = &roleTestChainReader{
		hasRoleFn: func(context.Context, string, string) (bool, error) {
			calls.Add(1)
			return false, errors.New("rpc down")
		},
	}
	for i := 0; i < 4; i++ {
		u := user
		server.reconcileChainTeacherRoleWithContext(context.Background(), &u)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected failed HasRole to back off instead of retrying every request, got %d calls", got)
	}

	// 3. 在途 HasRole 返回前若发生 ResetChainCaches，旧代际结果不得写回缓存
	server.ResetChainCaches()
	oldStarted := make(chan struct{})
	oldRelease := make(chan struct{})
	var oldOnce sync.Once
	server.chain = &roleTestChainReader{
		hasRoleFn: func(context.Context, string, string) (bool, error) {
			oldOnce.Do(func() { close(oldStarted) })
			<-oldRelease
			return true, nil
		},
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		u := user
		server.reconcileChainTeacherRoleWithContext(context.Background(), &u)
	}()
	<-oldStarted
	server.ResetChainCaches()
	close(oldRelease)
	<-done
	if _, cached, _ := server.cachedTeacherRole(user.WalletAddress); cached {
		t.Fatal("stale in-flight HasRole result must not populate roleCache after ResetChainCaches")
	}
}

func TestUploadStreamTruncatedReturns413AndPlainFileFieldIgnored(t *testing.T) {
	server, db, _ := newTestServer(t, "0x0000000000000000000000000000000000000001")
	user := model.User{
		WalletAddress: "0x70997970c51812dc3a010c7d01b50e0d17dc79c8",
		Role:          "student",
		Status:        "active",
	}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	token, err := server.jwt.Issue(user)
	if err != nil {
		t.Fatal(err)
	}

	// 1. 截断的 multipart 文件流必须返回 413（与基线 ParseMultipartForm 一致），而不是 500
	truncated := "--bound123\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.txt\"\r\nContent-Type: text/plain\r\n\r\nhello truncated"
	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/files", strings.NewReader(truncated))
	req1.Header.Set("Authorization", "Bearer "+token)
	req1.Header.Set("Content-Type", "multipart/form-data; boundary=bound123")
	rec1 := httptest.NewRecorder()
	server.Router().ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for truncated multipart upload, got %d body=%s", rec1.Code, rec1.Body.String())
	}

	// 2. 普通无 filename 的 file 表单字段在前、真实文件在后：应忽略普通字段并正常上传
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if err := mw.WriteField("file", "plain-text-field"); err != nil {
		t.Fatal(err)
	}
	part, err := mw.CreateFormFile("file", "real.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("real file content"))
	_ = mw.Close()

	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/files", &body)
	req2.Header.Set("Authorization", "Bearer "+token)
	req2.Header.Set("Content-Type", mw.FormDataContentType())
	rec2 := httptest.NewRecorder()
	server.Router().ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusCreated {
		t.Fatalf("expected 201 when plain file field precedes real file, got %d body=%s", rec2.Code, rec2.Body.String())
	}
}

func TestGzip304AndHeadPreserveVaryAndWeakETag(t *testing.T) {
	server, _, _ := newTestServer(t, "")

	// 1. 首次 GET /api/v1/openapi.yaml (Accept-Encoding: gzip) 获取弱 ETag
	req1 := httptest.NewRequest(http.MethodGet, "/api/v1/openapi.yaml", nil)
	req1.Header.Set("Accept-Encoding", "gzip")
	rec1 := httptest.NewRecorder()
	server.Router().ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200 for openapi, got %d", rec1.Code)
	}
	etag := rec1.Header().Get("ETag")
	if !strings.HasPrefix(etag, "W/") {
		t.Fatalf("expected weak ETag on gzipped 200, got %q", etag)
	}

	// 2. 条件请求命中 304 时，同样必须携带 Vary: Accept-Encoding 且返回弱 ETag
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/openapi.yaml", nil)
	req2.Header.Set("Accept-Encoding", "gzip")
	req2.Header.Set("If-None-Match", etag)
	rec2 := httptest.NewRecorder()
	server.Router().ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusNotModified {
		t.Fatalf("expected 304 for matching If-None-Match, got %d", rec2.Code)
	}
	if !strings.HasPrefix(rec2.Header().Get("ETag"), "W/") {
		t.Fatalf("expected weak ETag on gzipped 304, got %q", rec2.Header().Get("ETag"))
	}
	if !strings.Contains(strings.ToLower(rec2.Header().Get("Vary")), "accept-encoding") {
		t.Fatalf("expected Vary: Accept-Encoding on gzipped 304, got %q", rec2.Header().Get("Vary"))
	}
}

func TestCorruptedLegacyManifestBackfillFallsBackInsteadOf404(t *testing.T) {
	server, db, _ := newTestServer(t, "")
	batch := model.Batch{
		ChainBatchID: 7,
		Root:         "0x" + strings.Repeat("aa", 32),
		Count:        1,
		BlockNumber:  10,
	}
	if err := db.Create(&batch).Error; err != nil {
		t.Fatal(err)
	}
	// 写入一份旧版损坏清单（leaf 与 batch.Root 不匹配）
	corruptManifest := `{"version":1,"batchId":7,"root":"0x` + strings.Repeat("aa", 32) + `","count":1,"entries":[{"submissionId":42,"assignmentId":1,"fileName":"a.txt","fileHash":"0x` + strings.Repeat("11", 32) + `","submitter":"0x70997970c51812dc3a010c7d01b50e0d17dc79c8","timestamp":1700000000,"leaf":"0x` + strings.Repeat("bb", 32) + `","proof":[]}]}`
	if err := db.Create(&model.BatchManifest{
		BatchID:      batch.ID,
		ManifestJSON: corruptManifest,
	}).Error; err != nil {
		t.Fatal(err)
	}

	// 清空 backfilled 标记并重跑回填：遇到损坏条目不得把全库标记为已完整回填
	db.Where("key = ?", manifestEntriesBackfilledKey).Delete(&model.SyncState{})
	server.manifestEntriesBackfilled.Store(false)
	server.backfillManifestEntries()
	if server.manifestEntriesBackfilled.Load() {
		t.Fatal("expected backfill with corrupted legacy entry not to set manifestEntriesBackfilled=true")
	}

	// 调用 /batches/:id/verify（:id 为数据库 batch.ID）传 submissionId=42：必须回退读取原清单返回 200 valid:false，而不是伪装成 404
	req := httptest.NewRequest(http.MethodPost, "/api/v1/batches/"+uintToString(batch.ID)+"/verify", strings.NewReader(`{"submissionId":42}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	server.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 valid:false fallback for corrupted manifest entry, got %d body=%s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Data struct {
			Valid bool `json:"valid"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Data.Valid {
		t.Fatal("expected corrupted legacy manifest entry to verify as valid=false")
	}
}

type anchorHashReader struct {
	cacheTestChainReader
	blockHashFn func(context.Context, uint64) (string, error)
}

func (r *anchorHashReader) BlockHash(ctx context.Context, block uint64) (string, error) {
	return r.blockHashFn(ctx, block)
}

func TestChainReadCacheAnchorCheckDetectsChainResetWithoutWaitingForIndexer(t *testing.T) {
	cache := newChainReadCache()
	cache.SetCheckpointState(20, "0xoldhash")
	gen := cache.Generation()
	cache.SetFirstSubmissionByHash(gen, "0x"+strings.Repeat("ab", 32), chain.Submission{ID: 1})

	// 强制令 3s 锚点探测到期，模拟链已重启但 Indexer 尚未轮询
	cache.mu.Lock()
	cache.anchorVerifiedExp = time.Now().Add(-time.Second)
	cache.mu.Unlock()

	reader := &anchorHashReader{
		blockHashFn: func(context.Context, uint64) (string, error) {
			return "0xnewhash", nil
		},
	}
	if cache.EnsureChainAnchorFresh(context.Background(), reader) {
		t.Fatal("expected EnsureChainAnchorFresh to detect drifted checkpoint hash and return false")
	}
	if _, ok := cache.GetFirstSubmissionByHash("0x" + strings.Repeat("ab", 32)); ok {
		t.Fatal("expected stale cached submission to be evicted immediately on anchor mismatch")
	}
}

func TestExportReportCursorPaginationComplete(t *testing.T) {
	server, db, _ := newTestServer(t, "")
	teacher := model.User{
		WalletAddress: "0x0000000000000000000000000000000000000001",
		Role:          "teacher",
		Status:        "active",
	}
	if err := db.Create(&teacher).Error; err != nil {
		t.Fatal(err)
	}
	token, err := server.jwt.Issue(teacher)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 5; i++ {
		if err := db.Create(&model.Submission{
			ChainSubmissionID: uint64(i),
			AssignmentID:      1,
			Submitter:         teacher.WalletAddress,
			FileName:          "f.txt",
			FileHash:          "0x" + strings.Repeat("1", 63) + string(rune('0'+i)),
			BlockTime:         time.Now(),
			TxHash:            "0x" + strings.Repeat("2", 63) + string(rune('0'+i)),
		}).Error; err != nil {
			t.Fatal(err)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/reports/export", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	server.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for CSV export, got %d body=%s", rec.Code, rec.Body.String())
	}
	lines := strings.Split(strings.TrimSpace(rec.Body.String()), "\n")
	if len(lines) != 6 {
		t.Fatalf("expected header + 5 rows = 6 CSV lines, got %d", len(lines))
	}
}
