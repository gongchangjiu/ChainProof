package handler

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
)

func (s *Server) health(c *gin.Context) {
	dbStatus := "ok"
	if sqlDB, err := s.db.DB(); err != nil || sqlDB.Ping() != nil {
		dbStatus = "error"
	}
	if dbStatus == "ok" && s.readDB != nil && s.readDB != s.db {
		if sqlReadDB, err := s.readDB.DB(); err != nil || sqlReadDB.Ping() != nil {
			dbStatus = "error"
		}
	}

	chainStatus := "disabled"
	var latestBlock uint64
	if s.chain != nil {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if block, err := s.chainCache.LatestBlock(ctx, s.chain); err == nil {
			chainStatus = "ok"
			latestBlock = block
		} else {
			chainStatus = "error"
		}
	}

	status := "ok"
	if dbStatus != "ok" || chainStatus == "error" {
		status = "degraded"
	}

	respondOK(c, gin.H{
		"status":          status,
		"database":        dbStatus,
		"chain":           chainStatus,
		"latestBlock":     latestBlock,
		"contractAddress": s.cfg.ContractAddress,
		"chainId":         s.cfg.ChainID,
		"time":            time.Now().Format(time.RFC3339),
	})
}
