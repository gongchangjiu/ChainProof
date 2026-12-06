package handler

import (
	"encoding/json"
	"net/http"

	"github.com/gin-gonic/gin"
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
	if err := c.ShouldBindJSON(target); err != nil {
		fail(c, http.StatusBadRequest, 40001, "请求参数不正确: "+err.Error())
		return false
	}
	return true
}
