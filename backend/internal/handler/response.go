package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
)

const (
	defaultMaxJSONBytes int64 = 1 << 20  // 1 MiB
	largeMaxJSONBytes   int64 = 16 << 20 // 16 MiB（批次大清单确认等）
)

func jsonMarshal(value interface{}) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func respondOK(c *gin.Context, data interface{}) {
	c.JSON(http.StatusOK, gin.H{
		"code":      0,
		"message":   "ok",
		"data":      data,
		"requestId": requestID(c),
	})
}

func respondCreated(c *gin.Context, data interface{}) {
	c.JSON(http.StatusCreated, gin.H{
		"code":      0,
		"message":   "ok",
		"data":      data,
		"requestId": requestID(c),
	})
}

func fail(c *gin.Context, status, code int, message string) {
	c.AbortWithStatusJSON(status, gin.H{
		"code":      code,
		"message":   message,
		"data":      nil,
		"requestId": requestID(c),
	})
}

func bindJSON(c *gin.Context, target interface{}) bool {
	return bindJSONWithLimit(c, target, defaultMaxJSONBytes)
}

func bindJSONWithLimit(c *gin.Context, target interface{}, maxBytes int64) bool {
	if maxBytes > 0 && c.Request != nil && c.Request.Body != nil {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
	}
	if err := c.ShouldBindJSON(target); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			fail(c, http.StatusRequestEntityTooLarge, 41301, "请求体过大")
			return false
		}
		fail(c, http.StatusBadRequest, 40001, "请求参数不正确: "+err.Error())
		return false
	}
	return true
}
