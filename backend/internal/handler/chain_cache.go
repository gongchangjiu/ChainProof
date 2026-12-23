package handler

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"chainproof/backend/internal/chain"
)

const (
	chainShortCacheTTL      = 3 * time.Second
	chainSingleflightLimit  = 5 * time.Second
	confirmedEntryTTL       = 30 * time.Second
	confirmedFinalityBlocks = uint64(12)
	maxFirstSubCacheSize    = 4096
	maxConfirmedRootCached  = 2048
)

type cachedFirstSub struct {
	sub       chain.Submission
	expiresAt time.Time
}

type cachedBatchRoot struct {
	root      string
	expiresAt time.Time
}

type chainReadCache struct {
	mu              sync.RWMutex
	generation      uint64
	checkpointBlock uint64
	checkpointHash  string

	anchorVerifiedExp time.Time
	anchorGroup       singleflight.Group

	latestBlock    uint64
	latestBlockExp time.Time
	latestGroup    singleflight.Group

	stats    chain.Stats
	statsExp time.Time
	statsGrp singleflight.Group

	// 仅缓存经 Indexer 检查点覆盖且达确认深度的链上首次提交；未命中、未确认与错误绝不缓存。
	firstSubByHash map[string]cachedFirstSub

	// 仅缓存经链上与本地双向核对且达确认深度的批次根；链重置时由 Reset 全部清空。
	confirmedBatchRoots map[uint64]cachedBatchRoot
}

func newChainReadCache() *chainReadCache {
	return &chainReadCache{
		firstSubByHash:      make(map[string]cachedFirstSub),
		confirmedBatchRoots: make(map[uint64]cachedBatchRoot),
	}
}

func (c *chainReadCache) Generation() uint64 {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	gen := c.generation
	c.mu.RUnlock()
	return gen
}

func (c *chainReadCache) SetCheckpointBlock(block uint64) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.checkpointBlock = block
	c.mu.Unlock()
}

func (c *chainReadCache) SetCheckpointState(block uint64, hash string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.checkpointBlock = block
	c.checkpointHash = strings.TrimSpace(hash)
	if block > 0 && c.checkpointHash != "" {
		c.anchorVerifiedExp = time.Now().Add(chainShortCacheTTL)
	} else {
		c.anchorVerifiedExp = time.Time{}
	}
	c.mu.Unlock()
}

func (c *chainReadCache) CheckpointBlock() uint64 {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	block := c.checkpointBlock
	c.mu.RUnlock()
	return block
}

func (c *chainReadCache) resetLocked() {
	c.generation++
	c.checkpointBlock = 0
	c.checkpointHash = ""
	c.anchorVerifiedExp = time.Time{}
	c.latestBlock = 0
	c.latestBlockExp = time.Time{}
	c.stats = chain.Stats{}
	c.statsExp = time.Time{}
	c.firstSubByHash = make(map[string]cachedFirstSub)
	c.confirmedBatchRoots = make(map[uint64]cachedBatchRoot)
}

func (c *chainReadCache) Reset() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.resetLocked()
	c.mu.Unlock()
}

// EnsureChainAnchorFresh 在读缓存命中路径执行最多每 3 秒 1 次的检查点块哈希自检（singleflight 合并）：
// 一旦检测到链重启或深重组导致检查点哈希漂移，不等待 Indexer 轮询即当场清空缓存并穿透查新链。
func (c *chainReadCache) EnsureChainAnchorFresh(ctx context.Context, reader chain.Reader) bool {
	if c == nil || reader == nil {
		return true
	}
	now := time.Now()
	c.mu.RLock()
	cpBlock := c.checkpointBlock
	cpHash := c.checkpointHash
	gen := c.generation
	if cpBlock == 0 || cpHash == "" || now.Before(c.anchorVerifiedExp) {
		c.mu.RUnlock()
		return true
	}
	c.mu.RUnlock()

	key := "anchor:" + strconv.FormatUint(gen, 10) + ":" + strconv.FormatUint(cpBlock, 10)
	ch := c.anchorGroup.DoChan(key, func() (interface{}, error) {
		callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), chainSingleflightLimit)
		defer cancel()
		actualHash, err := reader.BlockHash(callCtx, cpBlock)
		if err != nil {
			return false, err
		}
		if !strings.EqualFold(strings.TrimSpace(actualHash), cpHash) {
			c.mu.Lock()
			if c.generation == gen {
				c.resetLocked()
			}
			c.mu.Unlock()
			return false, nil
		}
		c.mu.Lock()
		if c.generation == gen && c.checkpointBlock == cpBlock && strings.EqualFold(c.checkpointHash, cpHash) {
			c.anchorVerifiedExp = time.Now().Add(chainShortCacheTTL)
		}
		c.mu.Unlock()
		return true, nil
	})
	select {
	case <-ctx.Done():
		return false
	case res := <-ch:
		if res.Err != nil {
			return false
		}
		ok, _ := res.Val.(bool)
		return ok
	}
}

func (c *chainReadCache) LatestBlock(ctx context.Context, reader chain.Reader) (uint64, error) {
	now := time.Now()
	c.mu.RLock()
	if now.Before(c.latestBlockExp) {
		val := c.latestBlock
		c.mu.RUnlock()
		return val, nil
	}
	gen := c.generation
	c.mu.RUnlock()

	key := "latest:" + strconv.FormatUint(gen, 10)
	ch := c.latestGroup.DoChan(key, func() (interface{}, error) {
		callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), chainSingleflightLimit)
		defer cancel()
		block, callErr := reader.LatestBlock(callCtx)
		if callErr != nil {
			return uint64(0), callErr
		}
		c.mu.Lock()
		if c.generation == gen {
			if c.checkpointBlock > 0 && block < c.checkpointBlock {
				// 链高度回退至检查点之前，表明链已重启，立即失效全部旧链缓存。
				c.resetLocked()
			}
			c.latestBlock = block
			c.latestBlockExp = time.Now().Add(chainShortCacheTTL)
		}
		c.mu.Unlock()
		return block, nil
	})
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return 0, res.Err
		}
		return res.Val.(uint64), nil
	}
}

func (c *chainReadCache) Stats(ctx context.Context, reader chain.Reader) (chain.Stats, error) {
	now := time.Now()
	c.mu.RLock()
	if now.Before(c.statsExp) {
		val := c.stats
		c.mu.RUnlock()
		return val, nil
	}
	gen := c.generation
	c.mu.RUnlock()

	key := "stats:" + strconv.FormatUint(gen, 10)
	ch := c.statsGrp.DoChan(key, func() (interface{}, error) {
		callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), chainSingleflightLimit)
		defer cancel()
		stats, callErr := reader.Stats(callCtx)
		if callErr != nil {
			return chain.Stats{}, callErr
		}
		c.mu.Lock()
		if c.generation == gen {
			c.stats = stats
			c.statsExp = time.Now().Add(chainShortCacheTTL)
		}
		c.mu.Unlock()
		return stats, nil
	})
	select {
	case <-ctx.Done():
		return chain.Stats{}, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return chain.Stats{}, res.Err
		}
		return res.Val.(chain.Stats), nil
	}
}

func (c *chainReadCache) GetFirstSubmissionByHash(hash string) (*chain.Submission, bool) {
	key := strings.ToLower(hash)
	now := time.Now()
	c.mu.RLock()
	entry, ok := c.firstSubByHash[key]
	c.mu.RUnlock()
	if !ok || !now.Before(entry.expiresAt) {
		return nil, false
	}
	cp := entry.sub
	return &cp, true
}

func (c *chainReadCache) SetFirstSubmissionByHash(gen uint64, hash string, sub chain.Submission) {
	key := strings.ToLower(hash)
	c.mu.Lock()
	if c.generation != gen {
		c.mu.Unlock()
		return
	}
	if len(c.firstSubByHash) >= maxFirstSubCacheSize {
		c.firstSubByHash = make(map[string]cachedFirstSub, 256)
	}
	c.firstSubByHash[key] = cachedFirstSub{
		sub:       sub,
		expiresAt: time.Now().Add(confirmedEntryTTL),
	}
	c.mu.Unlock()
}

func (c *chainReadCache) IsConfirmedBatchRoot(chainBatchID uint64, root string) bool {
	now := time.Now()
	c.mu.RLock()
	entry, ok := c.confirmedBatchRoots[chainBatchID]
	c.mu.RUnlock()
	return ok && now.Before(entry.expiresAt) && strings.EqualFold(entry.root, root)
}

func (c *chainReadCache) RememberConfirmedBatchRoot(gen uint64, chainBatchID uint64, root string) {
	if chainBatchID == 0 || root == "" {
		return
	}
	c.mu.Lock()
	if c.generation != gen {
		c.mu.Unlock()
		return
	}
	if len(c.confirmedBatchRoots) >= maxConfirmedRootCached {
		c.confirmedBatchRoots = make(map[uint64]cachedBatchRoot, 128)
	}
	c.confirmedBatchRoots[chainBatchID] = cachedBatchRoot{
		root:      strings.ToLower(root),
		expiresAt: time.Now().Add(confirmedEntryTTL),
	}
	c.mu.Unlock()
}

// expectedMerkleProofLen 返回包含 count 个叶子的补齐二叉树所需的准确证明路径长度（KI-23）。
func expectedMerkleProofLen(count int) int {
	if count <= 1 {
		return 0
	}
	depth := 0
	n := count
	for n > 1 {
		n = (n + 1) / 2
		depth++
	}
	return depth
}
