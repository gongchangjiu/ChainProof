package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// adminConfig 返回只读运行配置，不暴露 JWT、数据库 DSN 或任何私钥。
func (s *Server) adminConfig(c *gin.Context) {
	respondOK(c, gin.H{
		"chainId":         s.cfg.ChainID,
		"rpcUrl":          s.cfg.ChainRPCURL,
		"contractAddress": s.cfg.ContractAddress,
		"maxUploadMB":     s.cfg.MaxUploadBytes / (1024 * 1024),
		"indexerEnabled":  s.cfg.IndexerEnabled,
		"indexerInterval": s.cfg.IndexerInterval.String(),
		"redisEnabled":    s.cfg.RedisAddr != "",
		"webEnabled":      s.cfg.WebEnabled,
	})
}

func (s *Server) adminUnsupported(c *gin.Context) {
	fail(c, http.StatusNotImplemented, 50101, "运行配置修改需要重启后端，当前仅支持只读查看")
}
