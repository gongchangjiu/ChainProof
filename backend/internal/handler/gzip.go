package handler

import (
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

var gzipWriterPool = sync.Pool{
	New: func() interface{} {
		w, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		return w
	},
}

func appendVary(header http.Header, value string) {
	for _, existing := range header.Values("Vary") {
		for _, part := range strings.Split(existing, ",") {
			if strings.EqualFold(strings.TrimSpace(part), value) {
				return
			}
		}
	}
	header.Add("Vary", value)
}

func isCompressibleContentType(contentType string) bool {
	ct := strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0]))
	if strings.HasPrefix(ct, "text/") {
		return true
	}
	switch ct {
	case "application/json",
		"application/javascript",
		"application/x-javascript",
		"application/yaml",
		"application/x-yaml",
		"application/xml",
		"image/svg+xml":
		return true
	default:
		return false
	}
}

type gzipResponseWriter struct {
	gin.ResponseWriter
	gz          *gzip.Writer
	decided     bool
	compressing bool
	statusCode  int
}

func acceptsGzip(headerValue string) bool {
	for _, part := range strings.Split(headerValue, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		segments := strings.Split(part, ";")
		coding := strings.ToLower(strings.TrimSpace(segments[0]))
		if coding != "gzip" {
			continue
		}
		allowed := true
		for _, param := range segments[1:] {
			kv := strings.SplitN(strings.TrimSpace(param), "=", 2)
			if len(kv) == 2 && strings.EqualFold(strings.TrimSpace(kv[0]), "q") {
				q := strings.TrimSpace(kv[1])
				if q == "0" || q == "0.0" || q == "0.00" || q == "0.000" {
					allowed = false
				}
			}
		}
		if allowed {
			return true
		}
	}
	return false
}

func hasConnectionUpgrade(headerValue string) bool {
	for _, token := range strings.Split(headerValue, ",") {
		if strings.EqualFold(strings.TrimSpace(token), "upgrade") {
			return true
		}
	}
	return false
}

func (w *gzipResponseWriter) decide(statusCode int) {
	if w.decided {
		return
	}
	w.decided = true
	w.statusCode = statusCode

	if statusCode == http.StatusNotModified {
		header := w.ResponseWriter.Header()
		if etag := strings.TrimSpace(header.Get("ETag")); etag != "" {
			if !strings.HasPrefix(etag, "W/") {
				header.Set("ETag", "W/"+etag)
			}
			appendVary(header, "Accept-Encoding")
		}
		return
	}
	if statusCode < 200 ||
		statusCode == http.StatusNoContent ||
		statusCode == http.StatusPartialContent {
		return
	}
	header := w.ResponseWriter.Header()
	if header.Get("Content-Encoding") != "" || header.Get("Content-Range") != "" {
		return
	}
	if !isCompressibleContentType(header.Get("Content-Type")) {
		return
	}

	header.Del("Content-Length")
	header.Del("Accept-Ranges")
	if etag := strings.TrimSpace(header.Get("ETag")); etag != "" && !strings.HasPrefix(etag, "W/") {
		// RFC 9110 §8.8.3.3：表示层经 gzip 变换后不得沿用原始字节的强 ETag，降级为弱 ETag。
		header.Set("ETag", "W/"+etag)
	}
	header.Set("Content-Encoding", "gzip")
	appendVary(header, "Accept-Encoding")

	gz := gzipWriterPool.Get().(*gzip.Writer)
	gz.Reset(w.ResponseWriter)
	w.gz = gz
	w.compressing = true
}

func (w *gzipResponseWriter) WriteHeader(code int) {
	// Gin 的 c.JSON/c.Data 会先 WriteHeader(code) 再设 Content-Type，最后才 Write/WriteHeaderNow；
	// 因此常规响应把是否启用 gzip 的判断延迟到 Write / WriteHeaderNow；
	// 对 304 Not Modified（无 body，Gin 在 middleware 返回后才 flush），需立即补齐弱 ETag 与 Vary: Accept-Encoding。
	w.statusCode = code
	if code == http.StatusNotModified {
		w.decide(code)
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *gzipResponseWriter) WriteHeaderNow() {
	if !w.Written() {
		status := w.statusCode
		if status == 0 {
			status = w.Status()
		}
		if status == 0 {
			status = http.StatusOK
		}
		w.decide(status)
	}
	w.ResponseWriter.WriteHeaderNow()
}

func (w *gzipResponseWriter) Write(data []byte) (int, error) {
	if !w.decided {
		header := w.ResponseWriter.Header()
		if header.Get("Content-Type") == "" && len(data) > 0 {
			header.Set("Content-Type", http.DetectContentType(data))
		}
		status := w.statusCode
		if status == 0 {
			status = w.Status()
		}
		if status == 0 {
			status = http.StatusOK
		}
		w.decide(status)
	}
	if w.compressing && w.gz != nil {
		return w.gz.Write(data)
	}
	return w.ResponseWriter.Write(data)
}

func (w *gzipResponseWriter) WriteString(s string) (int, error) {
	return w.Write([]byte(s))
}

func (w *gzipResponseWriter) Flush() {
	if w.compressing && w.gz != nil {
		_ = w.gz.Flush()
	}
	w.ResponseWriter.Flush()
}

func (w *gzipResponseWriter) close() {
	if w.gz != nil {
		_ = w.gz.Close()
		w.gz.Reset(io.Discard)
		gzipWriterPool.Put(w.gz)
		w.gz = nil
	}
}

func gzipMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodHead {
			if acceptsGzip(c.GetHeader("Accept-Encoding")) && !hasConnectionUpgrade(c.GetHeader("Connection")) {
				appendVary(c.Writer.Header(), "Accept-Encoding")
			}
			c.Next()
			return
		}
		if !acceptsGzip(c.GetHeader("Accept-Encoding")) ||
			hasConnectionUpgrade(c.GetHeader("Connection")) {
			c.Next()
			return
		}

		origWriter := c.Writer
		gzw := &gzipResponseWriter{ResponseWriter: origWriter}
		c.Writer = gzw
		defer func() {
			gzw.close()
			// 还原 c.Writer，确保外层 gin.Recovery() 在 handler panic 后不会再写入已关闭的 gzipResponseWriter。
			c.Writer = origWriter
		}()

		c.Next()
	}
}
