package handler

import (
	_ "embed"
	"net/http"

	"github.com/gin-gonic/gin"
)

// openAPISpec 与代码同目录维护，避免文档与实现漂移。
//
//go:embed openapi.yaml
var openAPISpec []byte

// openAPIDocument 以 YAML 形式对外提供接口文档，便于 Postman/Insomnia 直接导入。
func (s *Server) openAPIDocument(c *gin.Context) {
	c.Data(http.StatusOK, "application/yaml; charset=utf-8", openAPISpec)
}
