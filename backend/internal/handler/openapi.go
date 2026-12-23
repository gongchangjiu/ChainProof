package handler

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"net/http"

	"github.com/gin-gonic/gin"
)

// openAPISpec 与代码同目录维护，避免文档与实现漂移。
//
//go:embed openapi.yaml
var openAPISpec []byte

var openAPIEtag string

func init() {
	sum := sha256.Sum256(openAPISpec)
	openAPIEtag = formatETag(hex.EncodeToString(sum[:]))
}

// openAPIDocument 以 YAML 形式对外提供接口文档，便于 Postman/Insomnia 直接导入。
func (s *Server) openAPIDocument(c *gin.Context) {
	c.Header("ETag", openAPIEtag)
	c.Header("Cache-Control", "public, max-age=300")
	if matchIfNoneMatch(c.GetHeader("If-None-Match"), openAPIEtag) {
		c.Status(http.StatusNotModified)
		return
	}
	c.Data(http.StatusOK, "application/yaml; charset=utf-8", openAPISpec)
}
