package handler

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"

	"chainproof/backend/internal/auth"
	"chainproof/backend/internal/config"
	"chainproof/backend/internal/database"
	"chainproof/backend/internal/model"
)

func buildMultipartBody(t *testing.T, shaFirst bool, fileName string, content []byte, shaField string) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	writeSha := func() {
		if shaField != "" {
			if err := writer.WriteField("sha256", shaField); err != nil {
				t.Fatal(err)
			}
		}
	}
	writeFile := func() {
		part, err := writer.CreateFormFile("file", fileName)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(content); err != nil {
			t.Fatal(err)
		}
	}

	if shaFirst {
		writeSha()
		writeFile()
	} else {
		writeFile()
		writeSha()
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return &body, writer.FormDataContentType()
}

func TestStreamingUploadOrderLimitAndHashMismatchCleanup(t *testing.T) {
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	addr := crypto.PubkeyToAddress(key.PublicKey).Hex()
	server, db, cfg := newTestServer(t, addr)
	user := model.User{WalletAddress: addr, Role: "teacher", Status: "active"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	token, err := server.jwt.Issue(user)
	if err != nil {
		t.Fatal(err)
	}

	content := []byte("ChainProof streaming upload test content.")
	sum := sha256.Sum256(content)
	goodHash := "0x" + hex.EncodeToString(sum[:])

	// 1. sha256 在 file 之前 & 之后都应成功
	for _, shaFirst := range []bool{true, false} {
		body, ct := buildMultipartBody(t, shaFirst, "note.txt", content, goodHash)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/files", body)
		req.Header.Set("Content-Type", ct)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		server.Router().ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("shaFirst=%v: expected 201, got %d (%s)", shaFirst, rec.Code, rec.Body.String())
		}
	}

	// 2. sha256 不匹配应返回 400 且不留临时文件
	beforeEntries, _ := os.ReadDir(cfg.UploadDir)
	body, ct := buildMultipartBody(t, false, "bad.txt", content, "0x"+strings.Repeat("0", 64))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/files", body)
	req.Header.Set("Content-Type", ct)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	server.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on hash mismatch, got %d (%s)", rec.Code, rec.Body.String())
	}
	afterEntries, _ := os.ReadDir(cfg.UploadDir)
	if len(afterEntries) != len(beforeEntries) {
		t.Fatalf("expected mismatched upload file to be removed: before=%d after=%d", len(beforeEntries), len(afterEntries))
	}

	// 3. 超出 MaxUploadBytes 应返回 413 且不留临时文件
	oversized := bytes.Repeat([]byte("A"), int(cfg.MaxUploadBytes)+64)
	body, ct = buildMultipartBody(t, true, "big.txt", oversized, "")
	req = httptest.NewRequest(http.MethodPost, "/api/v1/files", body)
	req.Header.Set("Content-Type", ct)
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	server.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 on oversized upload, got %d (%s)", rec.Code, rec.Body.String())
	}
	afterOversize, _ := os.ReadDir(cfg.UploadDir)
	if len(afterOversize) != len(beforeEntries) {
		t.Fatalf("expected oversized upload file to be removed: before=%d after=%d", len(beforeEntries), len(afterOversize))
	}

	// 4. 下载文件验证隐私缓存头与 304 Not Modified
	var asset model.FileAsset
	if err := db.First(&asset).Error; err != nil {
		t.Fatal(err)
	}
	dlReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/files/%d", asset.ID), nil)
	dlReq.Header.Set("Authorization", "Bearer "+token)
	dlRec := httptest.NewRecorder()
	server.Router().ServeHTTP(dlRec, dlReq)
	if dlRec.Code != http.StatusOK {
		t.Fatalf("download failed: %d", dlRec.Code)
	}
	if cc := dlRec.Header().Get("Cache-Control"); cc != "private, no-cache" {
		t.Fatalf("unexpected Cache-Control: %q", cc)
	}
	if !strings.Contains(strings.Join(dlRec.Header().Values("Vary"), ","), "Authorization") {
		t.Fatalf("expected Vary: Authorization, got %v", dlRec.Header().Values("Vary"))
	}
	etag := dlRec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("expected ETag on download")
	}

	dl304Req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/files/%d", asset.ID), nil)
	dl304Req.Header.Set("Authorization", "Bearer "+token)
	dl304Req.Header.Set("If-None-Match", etag)
	dl304Rec := httptest.NewRecorder()
	server.Router().ServeHTTP(dl304Rec, dl304Req)
	if dl304Rec.Code != http.StatusNotModified {
		t.Fatalf("expected 304, got %d", dl304Rec.Code)
	}
}

func TestGzipPreservesVaryOriginAndStaticAssets404(t *testing.T) {
	dir, err := os.MkdirTemp("", "chainproof-web-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for i := 0; i < 10; i++ {
			if err := os.RemoveAll(dir); err == nil {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
	})
	webDir := filepath.Join(dir, "dist")
	if err := os.MkdirAll(filepath.Join(webDir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<html><body>ChainProof</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(webDir, "assets", "app.js"), []byte("console.log('ok');"), 0o644); err != nil {
		t.Fatal(err)
	}

	handles, err := database.OpenPair(filepath.Join(dir, "web.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = handles.Close() })

	cfg := config.Config{
		HTTPPort:       "0",
		DatabaseDSN:    filepath.Join(dir, "web.db"),
		JWTSecret:      "test-secret",
		JWTExpiry:      time.Hour,
		UploadDir:      filepath.Join(dir, "uploads"),
		MaxUploadBytes: 1 << 20,
		CORSOrigins:    []string{"http://localhost:5173"},
		WebEnabled:     true,
		WebDir:         webDir,
	}
	server := NewWithReadDB(cfg, handles.Write, handles.Read, auth.NewManager(cfg.JWTSecret, cfg.JWTExpiry), nil)
	t.Cleanup(server.Close)

	// Gzip + CORS Vary 保留测试
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	server.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("health expected 200, got %d", rec.Code)
	}
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzip Content-Encoding, got %q", rec.Header().Get("Content-Encoding"))
	}
	varyJoined := strings.Join(rec.Header().Values("Vary"), ", ")
	if !strings.Contains(varyJoined, "Origin") || !strings.Contains(varyJoined, "Accept-Encoding") {
		t.Fatalf("expected Vary to keep both Origin and Accept-Encoding, got %q", varyJoined)
	}
	gr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatalf("gzip decode failed: %v", err)
	}
	decoded, err := io.ReadAll(gr)
	_ = gr.Close()
	if err != nil {
		t.Fatalf("gzip read failed: %v", err)
	}
	var env testEnvelope
	if err := json.Unmarshal(decoded, &env); err != nil || env.Code != 0 {
		t.Fatalf("unexpected decoded health payload: %s (%v)", string(decoded), err)
	}

	// /assets 缺失文件必须返回 404 且绝不附带 immutable 长缓存
	missReq := httptest.NewRequest(http.MethodGet, "/assets/does-not-exist.js", nil)
	missRec := httptest.NewRecorder()
	server.Router().ServeHTTP(missRec, missReq)
	if missRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing asset, got %d", missRec.Code)
	}
	if strings.Contains(missRec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("missing asset 404 must not set immutable Cache-Control, got %q", missRec.Header().Get("Cache-Control"))
	}

	// /assets 存在文件附带 immutable 缓存头；带 Range 请求返回 206 且不得被 gzip 压缩
	hitReq := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	hitRec := httptest.NewRecorder()
	server.Router().ServeHTTP(hitRec, hitReq)
	if hitRec.Code != http.StatusOK || !strings.Contains(hitRec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("expected 200 + immutable for asset, got %d cc=%q", hitRec.Code, hitRec.Header().Get("Cache-Control"))
	}

	rangeReq := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	rangeReq.Header.Set("Accept-Encoding", "gzip")
	rangeReq.Header.Set("Range", "bytes=0-6")
	rangeRec := httptest.NewRecorder()
	server.Router().ServeHTTP(rangeRec, rangeReq)
	if rangeRec.Code != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content for Range request, got %d", rangeRec.Code)
	}
	if rangeRec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("206 Partial Content must not be gzip-compressed, got %q", rangeRec.Header().Get("Content-Encoding"))
	}
	if rangeRec.Body.String() != "console" {
		t.Fatalf("expected uncompressed range slice 'console', got %q", rangeRec.Body.String())
	}

	// index.html 开启 gzip 时将强 ETag 降级为弱 ETag 并可匹配 304
	idxGzReq := httptest.NewRequest(http.MethodGet, "/", nil)
	idxGzReq.Header.Set("Accept-Encoding", "gzip")
	idxGzRec := httptest.NewRecorder()
	server.Router().ServeHTTP(idxGzRec, idxGzReq)
	if idxGzRec.Header().Get("Content-Encoding") != "gzip" || !strings.HasPrefix(idxGzRec.Header().Get("ETag"), "W/") {
		t.Fatalf("expected gzipped response with weak ETag, got ce=%q etag=%q", idxGzRec.Header().Get("Content-Encoding"), idxGzRec.Header().Get("ETag"))
	}
	if idxGzRec.Header().Get("Accept-Ranges") != "" {
		t.Fatalf("expected Accept-Ranges stripped on gzipped response, got %q", idxGzRec.Header().Get("Accept-Ranges"))
	}

	// index.html ETag + 304（含弱 ETag 弱匹配）
	idxReq := httptest.NewRequest(http.MethodGet, "/", nil)
	idxRec := httptest.NewRecorder()
	server.Router().ServeHTTP(idxRec, idxReq)
	idxETag := idxRec.Header().Get("ETag")
	if idxRec.Code != http.StatusOK || idxETag == "" {
		t.Fatalf("expected 200 + ETag on /, got %d etag=%q", idxRec.Code, idxETag)
	}
	idx304Req := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
	idx304Req.Header.Set("If-None-Match", idxGzRec.Header().Get("ETag"))
	idx304Rec := httptest.NewRecorder()
	server.Router().ServeHTTP(idx304Rec, idx304Req)
	if idx304Rec.Code != http.StatusNotModified {
		t.Fatalf("expected 304 on SPA fallback with matching weak ETag, got %d", idx304Rec.Code)
	}

	// 运行期重建前端更新 index.html 后，无需重启后端即可返回新内容与新 ETag
	updatedHTML := []byte("<!doctype html><html><body>rebuilt-v2</body></html>")
	nextTime := time.Now().Add(2 * time.Second)
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), updatedHTML, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(webDir, "index.html"), nextTime, nextTime); err != nil {
		t.Fatal(err)
	}
	rebuiltReq := httptest.NewRequest(http.MethodGet, "/", nil)
	rebuiltReq.Header.Set("If-None-Match", idxETag)
	rebuiltRec := httptest.NewRecorder()
	server.Router().ServeHTTP(rebuiltRec, rebuiltReq)
	if rebuiltRec.Code != http.StatusOK || !strings.Contains(rebuiltRec.Body.String(), "rebuilt-v2") {
		t.Fatalf("expected rebuilt index.html served without restart, got %d body=%q", rebuiltRec.Code, rebuiltRec.Body.String())
	}
	if rebuiltRec.Header().Get("ETag") == idxETag {
		t.Fatalf("expected ETag to update after index.html rebuild, still %q", idxETag)
	}

	// /api/v1/verify/file 仅传普通文本字段 file（无 filename）必须返回 400
	var textOnlyBody bytes.Buffer
	mw := multipart.NewWriter(&textOnlyBody)
	if err := mw.WriteField("file", "plain-text-not-a-file"); err != nil {
		t.Fatal(err)
	}
	_ = mw.Close()
	textOnlyReq := httptest.NewRequest(http.MethodPost, "/api/v1/verify/file", &textOnlyBody)
	textOnlyReq.Header.Set("Content-Type", mw.FormDataContentType())
	textOnlyRec := httptest.NewRecorder()
	server.Router().ServeHTTP(textOnlyRec, textOnlyReq)
	if textOnlyRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when multipart 'file' is plain text field without filename, got %d body=%s", textOnlyRec.Code, textOnlyRec.Body.String())
	}

	// Panic 恢复后不得触发已关闭 gzipResponseWriter 产生损坏 gzip 流
	panicRouter := gin.New()
	panicRouter.Use(gin.Recovery(), gzipMiddleware())
	panicRouter.GET("/boom", func(c *gin.Context) {
		c.Header("Content-Type", "text/csv; charset=utf-8")
		panic("boom before write")
	})
	panicReq := httptest.NewRequest(http.MethodGet, "/boom", nil)
	panicReq.Header.Set("Accept-Encoding", "gzip")
	panicRec := httptest.NewRecorder()
	panicRouter.ServeHTTP(panicRec, panicReq)
	if panicRec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 after panic recovery, got %d", panicRec.Code)
	}
	if panicRec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("panic recovery 500 must not carry broken gzip header, got %q", panicRec.Header().Get("Content-Encoding"))
	}
}

func TestRateLimitRedisFallbackAndConcurrentClose(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/rl", rateLimit(2, time.Minute), func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})

	// 指向不可达地址测试 Redis 报错回退本地限流，同时并发关闭无数据竞态
	unreachable := redis.NewClient(&redis.Options{
		Addr:        "127.0.0.1:1",
		DialTimeout: 50 * time.Millisecond,
		MaxRetries:  0,
	})
	redisRateClient.Store(unreachable)
	t.Cleanup(CloseRedisRateLimit)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		time.Sleep(10 * time.Millisecond)
		CloseRedisRateLimit()
	}()

	codes := make([]int, 3)
	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodGet, "/rl", nil)
		req.RemoteAddr = "192.0.2.10:12345"
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		codes[i] = rec.Code
	}
	wg.Wait()

	if codes[0] != http.StatusOK || codes[1] != http.StatusOK || codes[2] != http.StatusTooManyRequests {
		t.Fatalf("expected fallback rate limit [200, 200, 429], got %v", codes)
	}
}
