package handler

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/crypto"
	"gorm.io/gorm"

	"chainproof/backend/internal/auth"
	"chainproof/backend/internal/chain"
	"chainproof/backend/internal/config"
	"chainproof/backend/internal/database"
	"chainproof/backend/internal/merkle"
	"chainproof/backend/internal/model"
)

type testEnvelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func newTestServer(t *testing.T, teacherAddress string) (*Server, *gorm.DB, config.Config) {
	t.Helper()

	// Windows 上 SQLite 的 WAL 文件句柄释放略有延迟，直接使用 t.TempDir 会偶发清理失败。
	dir, err := os.MkdirTemp("", "chainproof-test-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for attempt := 0; attempt < 10; attempt++ {
			if removeErr := os.RemoveAll(dir); removeErr == nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	})

	cfg := config.Config{
		HTTPPort:         "0",
		DatabaseDSN:      filepath.Join(dir, "test.db"),
		JWTSecret:        "test-secret",
		JWTExpiry:        time.Hour,
		UploadDir:        filepath.Join(dir, "uploads"),
		MaxUploadBytes:   1 << 20,
		CORSOrigins:      []string{"http://localhost:5173"},
		BootstrapTeacher: teacherAddress,
		IndexerEnabled:   false,
		IndexerInterval:  time.Second,
	}
	handles, err := database.OpenPair(cfg.DatabaseDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = handles.Close()
	})

	server := NewWithReadDB(cfg, handles.Write, handles.Read, auth.NewManager(cfg.JWTSecret, cfg.JWTExpiry), nil)
	t.Cleanup(server.Close)
	return server, handles.Write, cfg
}

func performJSON(t *testing.T, router http.Handler, method, path string, body interface{}, token string) *httptest.ResponseRecorder {
	t.Helper()

	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
	}

	request := httptest.NewRequest(method, path, reader)
	request.Header.Set("Content-Type", "application/json")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func decodeEnvelope(t *testing.T, recorder *httptest.ResponseRecorder) testEnvelope {
	t.Helper()
	var envelope testEnvelope
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response %q: %v", recorder.Body.String(), err)
	}
	return envelope
}

func TestHealthAndAuthFlow(t *testing.T) {
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	address := crypto.PubkeyToAddress(key.PublicKey).Hex()

	server, _, _ := newTestServer(t, address)
	router := server.Router()

	health := performJSON(t, router, http.MethodGet, "/api/v1/health", nil, "")
	if health.Code != http.StatusOK {
		t.Fatalf("health status = %d", health.Code)
	}

	nonceResponse := performJSON(t, router, http.MethodPost, "/api/v1/auth/nonce", map[string]string{
		"address": address,
	}, "")
	if nonceResponse.Code != http.StatusOK {
		t.Fatalf("nonce status = %d body=%s", nonceResponse.Code, nonceResponse.Body.String())
	}
	var nonceData struct {
		Message string `json:"message"`
	}
	nonceEnvelope := decodeEnvelope(t, nonceResponse)
	if err := json.Unmarshal(nonceEnvelope.Data, &nonceData); err != nil {
		t.Fatal(err)
	}

	signature, err := crypto.Sign(accounts.TextHash([]byte(nonceData.Message)), key)
	if err != nil {
		t.Fatal(err)
	}

	loginResponse := performJSON(t, router, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"address":   address,
		"signature": "0x" + hex.EncodeToString(signature),
	}, "")
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("login status = %d body=%s", loginResponse.Code, loginResponse.Body.String())
	}

	var loginData struct {
		Token string `json:"token"`
		User  struct {
			ID   uint   `json:"id"`
			Role string `json:"role"`
		} `json:"user"`
	}
	loginEnvelope := decodeEnvelope(t, loginResponse)
	if err := json.Unmarshal(loginEnvelope.Data, &loginData); err != nil {
		t.Fatal(err)
	}
	if loginData.Token == "" || loginData.User.Role != "teacher" {
		t.Fatalf("unexpected login data: %+v", loginData)
	}

	refreshResponse := performJSON(t, router, http.MethodPost, "/api/v1/auth/refresh", nil, loginData.Token)
	if refreshResponse.Code != http.StatusOK {
		t.Fatalf("refresh status = %d body=%s", refreshResponse.Code, refreshResponse.Body.String())
	}
	var refreshData struct {
		Token string `json:"token"`
	}
	refreshEnvelope := decodeEnvelope(t, refreshResponse)
	if err := json.Unmarshal(refreshEnvelope.Data, &refreshData); err != nil {
		t.Fatal(err)
	}
	if refreshData.Token == "" {
		t.Fatal("expected a refreshed token")
	}

	courseResponse := performJSON(t, router, http.MethodPost, "/api/v1/courses", map[string]string{
		"code": "TEST101",
		"name": "测试课程",
	}, loginData.Token)
	if courseResponse.Code != http.StatusCreated {
		t.Fatalf("create course status = %d body=%s", courseResponse.Code, courseResponse.Body.String())
	}

	createResponse := performJSON(t, router, http.MethodPost, "/api/v1/assignments", map[string]interface{}{
		"chainAssignmentId": 1,
		"title":             "测试作业",
		"courseId":          1,
	}, loginData.Token)
	if createResponse.Code != http.StatusCreated {
		t.Fatalf("create assignment status = %d body=%s", createResponse.Code, createResponse.Body.String())
	}

	var assignment model.Assignment
	createEnvelope := decodeEnvelope(t, createResponse)
	if err := json.Unmarshal(createEnvelope.Data, &assignment); err != nil {
		t.Fatal(err)
	}
	if assignment.ChainAssignmentID != 1 {
		t.Fatalf("unexpected assignment: %+v", assignment)
	}

	listResponse := performJSON(t, router, http.MethodGet, "/api/v1/assignments", nil, loginData.Token)
	if listResponse.Code != http.StatusOK {
		t.Fatalf("list assignments status = %d", listResponse.Code)
	}
}

func TestStudentCannotCreateAssignment(t *testing.T) {
	teacherKey, _ := crypto.GenerateKey()
	teacherAddress := crypto.PubkeyToAddress(teacherKey.PublicKey).Hex()
	server, _, _ := newTestServer(t, teacherAddress)
	router := server.Router()

	studentKey, _ := crypto.GenerateKey()
	studentAddress := crypto.PubkeyToAddress(studentKey.PublicKey).Hex()

	nonceResponse := performJSON(t, router, http.MethodPost, "/api/v1/auth/nonce", map[string]string{"address": studentAddress}, "")
	var nonceData struct {
		Message string `json:"message"`
	}
	nonceEnvelope := decodeEnvelope(t, nonceResponse)
	_ = json.Unmarshal(nonceEnvelope.Data, &nonceData)

	signature, _ := crypto.Sign(accounts.TextHash([]byte(nonceData.Message)), studentKey)
	loginResponse := performJSON(t, router, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"address":   studentAddress,
		"signature": "0x" + hex.EncodeToString(signature),
	}, "")
	var loginData struct {
		Token string `json:"token"`
	}
	loginEnvelope := decodeEnvelope(t, loginResponse)
	_ = json.Unmarshal(loginEnvelope.Data, &loginData)

	response := performJSON(t, router, http.MethodPost, "/api/v1/assignments", map[string]interface{}{
		"chainAssignmentId": 2,
		"title":             "越权作业",
	}, loginData.Token)
	if response.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d body=%s", response.Code, response.Body.String())
	}
}

func TestFileUploadAndVerifyFallback(t *testing.T) {
	teacherKey, _ := crypto.GenerateKey()
	teacherAddress := crypto.PubkeyToAddress(teacherKey.PublicKey).Hex()
	server, db, _ := newTestServer(t, teacherAddress)
	router := server.Router()

	nonceResponse := performJSON(t, router, http.MethodPost, "/api/v1/auth/nonce", map[string]string{"address": teacherAddress}, "")
	var nonceData struct {
		Message string `json:"message"`
	}
	nonceEnvelope := decodeEnvelope(t, nonceResponse)
	_ = json.Unmarshal(nonceEnvelope.Data, &nonceData)

	signature, _ := crypto.Sign(accounts.TextHash([]byte(nonceData.Message)), teacherKey)
	loginResponse := performJSON(t, router, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"address":   teacherAddress,
		"signature": "0x" + hex.EncodeToString(signature),
	}, "")
	var loginData struct {
		Token string `json:"token"`
		User  struct {
			ID uint `json:"id"`
		} `json:"user"`
	}
	loginEnvelope := decodeEnvelope(t, loginResponse)
	_ = json.Unmarshal(loginEnvelope.Data, &loginData)

	content := []byte("区块链存证测试文件")
	digest := sha256.Sum256(content)
	hash := "0x" + hex.EncodeToString(digest[:])

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("sha256", hash)
	part, err := writer.CreateFormFile("file", "测试.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(content)
	_ = writer.Close()

	request := httptest.NewRequest(http.MethodPost, "/api/v1/files", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("Authorization", "Bearer "+loginData.Token)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("upload status = %d body=%s", recorder.Code, recorder.Body.String())
	}

	var uploadData struct {
		FileID uint `json:"fileId"`
	}
	uploadEnvelope := decodeEnvelope(t, recorder)
	if err := json.Unmarshal(uploadEnvelope.Data, &uploadData); err != nil {
		t.Fatal(err)
	}

	submission := model.Submission{
		ChainSubmissionID: 1,
		ChainAssignmentID: 1,
		UserID:            loginData.User.ID,
		Submitter:         teacherAddress,
		FileID:            &uploadData.FileID,
		FileHash:          hash,
		FileName:          "测试.txt",
		BlockTime:         time.Now(),
	}
	if err := db.Create(&submission).Error; err != nil {
		t.Fatal(err)
	}

	verifyResponse := performJSON(t, router, http.MethodGet, "/api/v1/verify/hash/"+hash, nil, "")
	if verifyResponse.Code != http.StatusOK {
		t.Fatalf("verify status = %d body=%s", verifyResponse.Code, verifyResponse.Body.String())
	}
	var verifyData struct {
		Found  bool   `json:"found"`
		Source string `json:"source"`
	}
	verifyEnvelope := decodeEnvelope(t, verifyResponse)
	if err := json.Unmarshal(verifyEnvelope.Data, &verifyData); err != nil {
		t.Fatal(err)
	}
	if !verifyData.Found {
		t.Fatal("expected verify to find the inserted submission")
	}
	if verifyData.Source != "database" {
		t.Fatalf("expected database source, got %q", verifyData.Source)
	}

	missingHash := "0x" + hex.EncodeToString(bytes.Repeat([]byte{0xab}, 32))
	missingResponse := performJSON(t, router, http.MethodGet, "/api/v1/verify/hash/"+missingHash, nil, "")
	if missingResponse.Code != http.StatusOK {
		t.Fatalf("missing verify status = %d body=%s", missingResponse.Code, missingResponse.Body.String())
	}
	var missingData struct {
		Found  bool   `json:"found"`
		Source string `json:"source"`
	}
	missingEnvelope := decodeEnvelope(t, missingResponse)
	if err := json.Unmarshal(missingEnvelope.Data, &missingData); err != nil {
		t.Fatal(err)
	}
	if missingData.Found {
		t.Fatal("expected missing hash to be not found")
	}
	if missingData.Source != "none" {
		t.Fatalf("expected none source, got %q", missingData.Source)
	}

	fileList := performJSON(t, router, http.MethodGet, "/api/v1/files", nil, loginData.Token)
	if fileList.Code != http.StatusOK {
		t.Fatalf("list files status = %d body=%s", fileList.Code, fileList.Body.String())
	}
	var files struct {
		Items []model.FileAsset `json:"items"`
		Total int64             `json:"total"`
	}
	fileEnvelope := decodeEnvelope(t, fileList)
	if err := json.Unmarshal(fileEnvelope.Data, &files); err != nil {
		t.Fatal(err)
	}
	if files.Total != 1 || len(files.Items) != 1 {
		t.Fatalf("unexpected file list: %+v", files)
	}

	deleteFile := performJSON(t, router, http.MethodDelete, fmt.Sprintf("/api/v1/files/%d", uploadData.FileID), nil, loginData.Token)
	if deleteFile.Code != http.StatusOK {
		t.Fatalf("delete file status = %d body=%s", deleteFile.Code, deleteFile.Body.String())
	}

	var stored model.Submission
	if err := db.First(&stored, submission.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.FileID != nil {
		t.Fatalf("expected submission file_id to be cleared, got %v", *stored.FileID)
	}
}

func loginForTest(t *testing.T, router http.Handler, key *ecdsa.PrivateKey) string {
	t.Helper()

	address := crypto.PubkeyToAddress(key.PublicKey).Hex()
	nonceResponse := performJSON(t, router, http.MethodPost, "/api/v1/auth/nonce", map[string]string{
		"address": address,
	}, "")
	if nonceResponse.Code != http.StatusOK {
		t.Fatalf("nonce status = %d body=%s", nonceResponse.Code, nonceResponse.Body.String())
	}

	var nonceData struct {
		Message string `json:"message"`
	}
	nonceEnvelope := decodeEnvelope(t, nonceResponse)
	if err := json.Unmarshal(nonceEnvelope.Data, &nonceData); err != nil {
		t.Fatal(err)
	}

	signature, err := crypto.Sign(accounts.TextHash([]byte(nonceData.Message)), key)
	if err != nil {
		t.Fatal(err)
	}
	loginResponse := performJSON(t, router, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"address":   address,
		"signature": "0x" + hex.EncodeToString(signature),
	}, "")
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("login status = %d body=%s", loginResponse.Code, loginResponse.Body.String())
	}

	var loginData struct {
		Token string `json:"token"`
	}
	loginEnvelope := decodeEnvelope(t, loginResponse)
	if err := json.Unmarshal(loginEnvelope.Data, &loginData); err != nil {
		t.Fatal(err)
	}
	return loginData.Token
}

func TestCourseEndpoints(t *testing.T) {
	teacherKey, _ := crypto.GenerateKey()
	teacherAddress := crypto.PubkeyToAddress(teacherKey.PublicKey).Hex()
	server, db, _ := newTestServer(t, teacherAddress)
	router := server.Router()
	token := loginForTest(t, router, teacherKey)

	create := performJSON(t, router, http.MethodPost, "/api/v1/courses", map[string]string{
		"code": "BC2026",
		"name": "区块链技术与应用",
		"term": "2026 秋",
	}, token)
	if create.Code != http.StatusCreated {
		t.Fatalf("create course status = %d body=%s", create.Code, create.Body.String())
	}

	duplicate := performJSON(t, router, http.MethodPost, "/api/v1/courses", map[string]string{
		"code": "BC2026",
		"name": "重复课程",
	}, token)
	if duplicate.Code != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate course, got %d", duplicate.Code)
	}

	list := performJSON(t, router, http.MethodGet, "/api/v1/courses", nil, token)
	if list.Code != http.StatusOK {
		t.Fatalf("list courses status = %d", list.Code)
	}
	var courses []model.Course
	listEnvelope := decodeEnvelope(t, list)
	if err := json.Unmarshal(listEnvelope.Data, &courses); err != nil {
		t.Fatal(err)
	}
	if len(courses) != 1 || courses[0].Code != "BC2026" {
		t.Fatalf("unexpected courses: %+v", courses)
	}

	update := performJSON(t, router, http.MethodPatch, "/api/v1/courses/1", map[string]string{
		"name": "区块链技术与应用（更新）",
		"term": "2026 冬",
	}, token)
	if update.Code != http.StatusOK {
		t.Fatalf("update course status = %d body=%s", update.Code, update.Body.String())
	}

	studentKey, _ := crypto.GenerateKey()
	studentToken := loginForTest(t, router, studentKey)
	forbidden := performJSON(t, router, http.MethodPost, "/api/v1/courses", map[string]string{
		"code": "BC2027",
		"name": "学生越权课程",
	}, studentToken)
	if forbidden.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for student course creation, got %d", forbidden.Code)
	}

	assignment := model.Assignment{
		CourseID:          1,
		ChainAssignmentID: 77,
		Title:             "课程关联作业",
		Course:            "区块链技术与应用（更新）",
		Status:            "active",
	}
	if err := db.Create(&assignment).Error; err != nil {
		t.Fatal(err)
	}
	blocked := performJSON(t, router, http.MethodDelete, "/api/v1/courses/1", nil, token)
	if blocked.Code != http.StatusConflict {
		t.Fatalf("expected 409 when course has assignments, got %d body=%s", blocked.Code, blocked.Body.String())
	}
	if err := db.Delete(&assignment).Error; err != nil {
		t.Fatal(err)
	}

	deleted := performJSON(t, router, http.MethodDelete, "/api/v1/courses/1", nil, token)
	if deleted.Code != http.StatusOK {
		t.Fatalf("delete course status = %d body=%s", deleted.Code, deleted.Body.String())
	}

	listAfterDelete := performJSON(t, router, http.MethodGet, "/api/v1/courses", nil, token)
	var remaining []model.Course
	afterEnvelope := decodeEnvelope(t, listAfterDelete)
	if err := json.Unmarshal(afterEnvelope.Data, &remaining); err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 0 {
		t.Fatalf("expected no courses after delete, got %+v", remaining)
	}
}

func TestUploadRejectsUnsupportedExtension(t *testing.T) {
	teacherKey, _ := crypto.GenerateKey()
	teacherAddress := crypto.PubkeyToAddress(teacherKey.PublicKey).Hex()
	server, _, _ := newTestServer(t, teacherAddress)
	router := server.Router()
	token := loginForTest(t, router, teacherKey)

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "恶意程序.exe")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("not-a-real-executable"))
	_ = writer.Close()

	request := httptest.NewRequest(http.MethodPost, "/api/v1/files", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("Authorization", "Bearer "+token)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415, got %d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestExportReportEscapesCSVAndFiltersChainAssignment(t *testing.T) {
	teacherKey, _ := crypto.GenerateKey()
	teacherAddress := crypto.PubkeyToAddress(teacherKey.PublicKey).Hex()
	server, db, _ := newTestServer(t, teacherAddress)
	router := server.Router()
	token := loginForTest(t, router, teacherKey)

	hash := "0x" + strings.Repeat("ab", 32)
	rows := []model.Submission{
		{
			ChainSubmissionID: 1,
			ChainAssignmentID: 1,
			AssignmentID:      1,
			UserID:            1,
			Submitter:         teacherAddress,
			FileHash:          hash,
			FileName:          `=HYPERLINK("http://evil")`,
			BlockTime:         time.Now(),
		},
		{
			ChainSubmissionID: 2,
			ChainAssignmentID: 2,
			AssignmentID:      2,
			UserID:            1,
			Submitter:         teacherAddress,
			FileHash:          hash,
			FileName:          "other.txt",
			BlockTime:         time.Now(),
		},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}

	response := performJSON(t, router, http.MethodGet, "/api/v1/reports/export?chainAssignmentId=1", nil, token)
	if response.Code != http.StatusOK {
		t.Fatalf("export status = %d body=%s", response.Code, response.Body.String())
	}
	body := response.Body.String()
	if !strings.Contains(body, "'=HYPERLINK") {
		t.Fatalf("CSV formula was not escaped: %s", body)
	}
	if strings.Contains(body, "other.txt") {
		t.Fatalf("chainAssignmentId filter did not apply: %s", body)
	}
}

// 前端按本地日期生成 UTC 边界；SQLite 里存的是带 +08:00 偏移的文本，
// 导出与批次范围都必须先归一化到 UTC 再比较。
func TestDateRangeFiltersHandleLocalTimezoneOffsets(t *testing.T) {
	teacherKey, _ := crypto.GenerateKey()
	teacherAddress := crypto.PubkeyToAddress(teacherKey.PublicKey).Hex()
	server, db, _ := newTestServer(t, teacherAddress)
	router := server.Router()
	token := loginForTest(t, router, teacherKey)

	cst := time.FixedZone("UTC+8", 8*60*60)
	hash := "0x" + strings.Repeat("ab", 32)
	rows := []model.Submission{
		{
			ChainSubmissionID: 101,
			ChainAssignmentID: 1,
			UserID:            1,
			Submitter:         teacherAddress,
			FileHash:          hash,
			FileName:          "day-start.txt",
			BlockTime:         time.Date(2026, 12, 6, 0, 0, 0, 0, cst),
		},
		{
			ChainSubmissionID: 102,
			ChainAssignmentID: 1,
			UserID:            1,
			Submitter:         teacherAddress,
			FileHash:          hash,
			FileName:          "day-1830.txt",
			BlockTime:         time.Date(2026, 12, 6, 18, 30, 0, 0, cst),
		},
		{
			ChainSubmissionID: 103,
			ChainAssignmentID: 1,
			UserID:            1,
			Submitter:         teacherAddress,
			FileHash:          hash,
			FileName:          "day-end.txt",
			BlockTime:         time.Date(2026, 12, 6, 23, 59, 59, 0, cst),
		},
		{
			ChainSubmissionID: 104,
			ChainAssignmentID: 1,
			UserID:            1,
			Submitter:         teacherAddress,
			FileHash:          hash,
			FileName:          "next-day.txt",
			BlockTime:         time.Date(2026, 12, 7, 0, 0, 0, 0, cst),
		},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}

	// 2026-12-06（Asia/Shanghai）对应的 UTC 边界。
	rangeQuery := "from=2026-12-05T16:00:00Z&to=2026-12-06T15:59:59.999Z"

	exported := performJSON(t, router, http.MethodGet, "/api/v1/reports/export?"+rangeQuery, nil, token)
	if exported.Code != http.StatusOK {
		t.Fatalf("export status = %d body=%s", exported.Code, exported.Body.String())
	}
	body := exported.Body.String()
	for _, name := range []string{"day-start.txt", "day-1830.txt", "day-end.txt"} {
		if !strings.Contains(body, name) {
			t.Fatalf("export missing %s: %s", name, body)
		}
	}
	if strings.Contains(body, "next-day.txt") {
		t.Fatalf("export leaked next day record: %s", body)
	}

	prepared := performJSON(t, router, http.MethodPost, "/api/v1/batches/prepare", map[string]string{
		"from": "2026-12-05T16:00:00Z",
		"to":   "2026-12-06T15:59:59.999Z",
	}, token)
	if prepared.Code != http.StatusOK {
		t.Fatalf("prepare status = %d body=%s", prepared.Code, prepared.Body.String())
	}
	var data struct {
		Count int `json:"count"`
	}
	envelope := decodeEnvelope(t, prepared)
	if err := json.Unmarshal(envelope.Data, &data); err != nil {
		t.Fatal(err)
	}
	if data.Count != 3 {
		t.Fatalf("prepare count = %d, want 3 body=%s", data.Count, prepared.Body.String())
	}
}

func TestStudentProfilePersistence(t *testing.T) {
	teacherKey, _ := crypto.GenerateKey()
	teacherAddress := crypto.PubkeyToAddress(teacherKey.PublicKey).Hex()
	server, db, _ := newTestServer(t, teacherAddress)
	router := server.Router()
	teacherToken := loginForTest(t, router, teacherKey)

	studentKey, _ := crypto.GenerateKey()
	studentAddress := crypto.PubkeyToAddress(studentKey.PublicKey).Hex()
	studentToken := loginForTest(t, router, studentKey)

	forbidden := performJSON(t, router, http.MethodPost, "/api/v1/students/profile", map[string]string{
		"walletAddress": studentAddress,
		"name":          "越权改名",
	}, studentToken)
	if forbidden.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for student profile update, got %d body=%s", forbidden.Code, forbidden.Body.String())
	}

	saved := performJSON(t, router, http.MethodPost, "/api/v1/students/profile", map[string]string{
		"walletAddress": studentAddress,
		"name":          "张三",
		"studentNo":     "2026001",
		"note":          "班长",
	}, teacherToken)
	if saved.Code != http.StatusOK {
		t.Fatalf("save profile status = %d body=%s", saved.Code, saved.Body.String())
	}
	var savedUser model.User
	savedEnvelope := decodeEnvelope(t, saved)
	if err := json.Unmarshal(savedEnvelope.Data, &savedUser); err != nil {
		t.Fatal(err)
	}
	if savedUser.Name != "张三" || savedUser.StudentNo != "2026001" || savedUser.Note != "班长" {
		t.Fatalf("unexpected saved user: %+v", savedUser)
	}

	updated := performJSON(t, router, http.MethodPost, "/api/v1/students/profile", map[string]string{
		"walletAddress": strings.ToLower(studentAddress),
		"name":          "张三",
		"studentNo":     "2026001",
		"note":          "学习委员",
	}, teacherToken)
	if updated.Code != http.StatusOK {
		t.Fatalf("update profile status = %d body=%s", updated.Code, updated.Body.String())
	}

	list := performJSON(t, router, http.MethodGet, "/api/v1/users?role=student&pageSize=100", nil, teacherToken)
	if list.Code != http.StatusOK {
		t.Fatalf("list users status = %d body=%s", list.Code, list.Body.String())
	}
	var listData struct {
		Items []model.User `json:"items"`
		Total int64        `json:"total"`
	}
	listEnvelope := decodeEnvelope(t, list)
	if err := json.Unmarshal(listEnvelope.Data, &listData); err != nil {
		t.Fatal(err)
	}
	if listData.Total != 1 || len(listData.Items) != 1 {
		t.Fatalf("expected exactly one student, got total=%d items=%+v", listData.Total, listData.Items)
	}
	if listData.Items[0].Name != "张三" || listData.Items[0].Note != "学习委员" {
		t.Fatalf("student list lost profile fields: %+v", listData.Items[0])
	}

	var stored model.User
	if err := db.Where("wallet_address = ?", savedUser.WalletAddress).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Note != "学习委员" {
		t.Fatalf("expected note persisted in database, got %q", stored.Note)
	}
}

func TestOpenAPISpecServed(t *testing.T) {
	key, _ := crypto.GenerateKey()
	address := crypto.PubkeyToAddress(key.PublicKey).Hex()
	server, _, _ := newTestServer(t, address)
	router := server.Router()

	response := performJSON(t, router, http.MethodGet, "/api/v1/openapi.yaml", nil, "")
	if response.Code != http.StatusOK {
		t.Fatalf("openapi status = %d body=%s", response.Code, response.Body.String())
	}
	if contentType := response.Header().Get("Content-Type"); !strings.Contains(contentType, "yaml") {
		t.Fatalf("unexpected content type: %q", contentType)
	}
	body := response.Body.String()
	for _, expected := range []string{
		"openapi: 3.0.3",
		"/students/profile:",
		"/batches/confirm:",
		"/appeals:",
		"/chain-submissions/{chainId}/receipt:",
		"bearerAuth",
	} {
		if !strings.Contains(body, expected) {
			t.Fatalf("openapi spec missing %q", expected)
		}
	}
}

func TestAssignmentMetadataUpdate(t *testing.T) {
	teacherKey, _ := crypto.GenerateKey()
	teacherAddress := crypto.PubkeyToAddress(teacherKey.PublicKey).Hex()
	server, _, _ := newTestServer(t, teacherAddress)
	router := server.Router()
	token := loginForTest(t, router, teacherKey)

	course := performJSON(t, router, http.MethodPost, "/api/v1/courses", map[string]string{
		"code": "META101",
		"name": "作业元数据课程",
	}, token)
	if course.Code != http.StatusCreated {
		t.Fatalf("create course status = %d body=%s", course.Code, course.Body.String())
	}

	created := performJSON(t, router, http.MethodPost, "/api/v1/assignments", map[string]interface{}{
		"chainAssignmentId": 88,
		"title":             "元数据作业",
		"courseId":          1,
	}, token)
	if created.Code != http.StatusCreated {
		t.Fatalf("create assignment status = %d body=%s", created.Code, created.Body.String())
	}

	updated := performJSON(t, router, http.MethodPatch, "/api/v1/assignments/1", map[string]interface{}{
		"description": "实现哈希存证与批次证明",
		"metadataUri": "https://example.com/assignment/88",
		"courseId":    1,
	}, token)
	if updated.Code != http.StatusOK {
		t.Fatalf("update assignment status = %d body=%s", updated.Code, updated.Body.String())
	}
	var assignment model.Assignment
	updatedEnvelope := decodeEnvelope(t, updated)
	if err := json.Unmarshal(updatedEnvelope.Data, &assignment); err != nil {
		t.Fatal(err)
	}
	if assignment.Description != "实现哈希存证与批次证明" ||
		assignment.MetadataURI != "https://example.com/assignment/88" ||
		assignment.CourseID != 1 {
		t.Fatalf("metadata not persisted: %+v", assignment)
	}

	invalid := performJSON(t, router, http.MethodPatch, "/api/v1/assignments/1", map[string]interface{}{
		"courseId": 99,
	}, token)
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing course, got %d body=%s", invalid.Code, invalid.Body.String())
	}
}

func TestAppealNotificationFlow(t *testing.T) {
	teacherKey, _ := crypto.GenerateKey()
	teacherAddress := crypto.PubkeyToAddress(teacherKey.PublicKey).Hex()
	server, db, _ := newTestServer(t, teacherAddress)
	router := server.Router()
	teacherToken := loginForTest(t, router, teacherKey)

	studentKey, _ := crypto.GenerateKey()
	studentAddress := crypto.PubkeyToAddress(studentKey.PublicKey).Hex()
	studentToken := loginForTest(t, router, studentKey)

	var student model.User
	if err := db.Where("wallet_address = ?", studentAddress).First(&student).Error; err != nil {
		t.Fatal(err)
	}

	submission := model.Submission{
		ChainSubmissionID: 42,
		ChainAssignmentID: 1,
		UserID:            student.ID,
		Submitter:         studentAddress,
		FileHash:          "0x" + strings.Repeat("cd", 32),
		FileName:          "appeal.txt",
		BlockTime:         time.Now(),
	}
	if err := db.Create(&submission).Error; err != nil {
		t.Fatal(err)
	}

	forbidden := performJSON(t, router, http.MethodPost, "/api/v1/appeals", map[string]interface{}{
		"chainSubmissionId": 42,
		"reason":            "误判为重复提交，请核查",
	}, teacherToken)
	if forbidden.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-owner appeal, got %d body=%s", forbidden.Code, forbidden.Body.String())
	}

	created := performJSON(t, router, http.MethodPost, "/api/v1/appeals", map[string]interface{}{
		"chainSubmissionId": 42,
		"reason":            "误判为重复提交，请核查",
	}, studentToken)
	if created.Code != http.StatusCreated {
		t.Fatalf("create appeal status = %d body=%s", created.Code, created.Body.String())
	}

	list := performJSON(t, router, http.MethodGet, "/api/v1/appeals?page=1&pageSize=20", nil, teacherToken)
	if list.Code != http.StatusOK {
		t.Fatalf("list appeals status = %d body=%s", list.Code, list.Body.String())
	}
	var appealPage struct {
		Items []appealView `json:"items"`
		Total int64        `json:"total"`
	}
	listEnvelope := decodeEnvelope(t, list)
	if err := json.Unmarshal(listEnvelope.Data, &appealPage); err != nil {
		t.Fatal(err)
	}
	if appealPage.Total != 1 || len(appealPage.Items) != 1 {
		t.Fatalf("unexpected appeals: %+v", appealPage)
	}
	if appealPage.Items[0].ChainSubmissionID != 42 || appealPage.Items[0].Status != "pending" {
		t.Fatalf("unexpected appeal item: %+v", appealPage.Items[0])
	}

	resolved := performJSON(t, router, http.MethodPost, "/api/v1/appeals/1/resolve", map[string]interface{}{
		"status":     "accepted",
		"resolution": "已核对，撤销重复标记",
	}, teacherToken)
	if resolved.Code != http.StatusOK {
		t.Fatalf("resolve appeal status = %d body=%s", resolved.Code, resolved.Body.String())
	}

	notifications := performJSON(t, router, http.MethodGet, "/api/v1/notifications?page=1&pageSize=20", nil, studentToken)
	if notifications.Code != http.StatusOK {
		t.Fatalf("list notifications status = %d body=%s", notifications.Code, notifications.Body.String())
	}
	var notificationPage struct {
		Items  []model.Notification `json:"items"`
		Unread int64                `json:"unread"`
	}
	notificationEnvelope := decodeEnvelope(t, notifications)
	if err := json.Unmarshal(notificationEnvelope.Data, &notificationPage); err != nil {
		t.Fatal(err)
	}
	if notificationPage.Unread != 1 || len(notificationPage.Items) != 1 {
		t.Fatalf("unexpected notifications: %+v", notificationPage)
	}
	if notificationPage.Items[0].Title != "申诉已受理" {
		t.Fatalf("unexpected notification title: %q", notificationPage.Items[0].Title)
	}

	read := performJSON(t, router, http.MethodPost, "/api/v1/notification/1/read", nil, studentToken)
	if read.Code != http.StatusOK {
		t.Fatalf("mark notification read status = %d body=%s", read.Code, read.Body.String())
	}
	afterRead := performJSON(t, router, http.MethodGet, "/api/v1/notifications", nil, studentToken)
	afterEnvelope := decodeEnvelope(t, afterRead)
	var afterPage struct {
		Unread int64 `json:"unread"`
	}
	if err := json.Unmarshal(afterEnvelope.Data, &afterPage); err != nil {
		t.Fatal(err)
	}
	if afterPage.Unread != 0 {
		t.Fatalf("expected no unread notifications, got %d", afterPage.Unread)
	}
}

func TestReceiptByChainSubmissionID(t *testing.T) {
	teacherKey, _ := crypto.GenerateKey()
	teacherAddress := crypto.PubkeyToAddress(teacherKey.PublicKey).Hex()
	server, db, _ := newTestServer(t, teacherAddress)
	router := server.Router()
	teacherToken := loginForTest(t, router, teacherKey)

	studentKey, _ := crypto.GenerateKey()
	studentAddress := crypto.PubkeyToAddress(studentKey.PublicKey).Hex()
	studentToken := loginForTest(t, router, studentKey)

	otherKey, _ := crypto.GenerateKey()
	otherToken := loginForTest(t, router, otherKey)

	var student model.User
	if err := db.Where("wallet_address = ?", studentAddress).First(&student).Error; err != nil {
		t.Fatal(err)
	}
	submission := model.Submission{
		ChainSubmissionID: 7,
		ChainAssignmentID: 2,
		UserID:            student.ID,
		Submitter:         studentAddress,
		FileHash:          "0x" + strings.Repeat("ef", 32),
		FileName:          "receipt.txt",
		BlockTime:         time.Now(),
	}
	if err := db.Create(&submission).Error; err != nil {
		t.Fatal(err)
	}

	response := performJSON(t, router, http.MethodGet, "/api/v1/chain-submissions/7/receipt", nil, studentToken)
	if response.Code != http.StatusOK {
		t.Fatalf("student receipt status = %d body=%s", response.Code, response.Body.String())
	}
	var receipt struct {
		Submission model.Submission `json:"submission"`
		HasMerkle  bool             `json:"hasMerkle"`
	}
	envelope := decodeEnvelope(t, response)
	if err := json.Unmarshal(envelope.Data, &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Submission.ChainSubmissionID != 7 || receipt.HasMerkle {
		t.Fatalf("unexpected receipt: %+v", receipt)
	}

	blocked := performJSON(t, router, http.MethodGet, "/api/v1/chain-submissions/7/receipt", nil, otherToken)
	if blocked.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for other student, got %d body=%s", blocked.Code, blocked.Body.String())
	}

	teacherView := performJSON(t, router, http.MethodGet, "/api/v1/chain-submissions/7/receipt", nil, teacherToken)
	if teacherView.Code != http.StatusOK {
		t.Fatalf("teacher receipt status = %d body=%s", teacherView.Code, teacherView.Body.String())
	}
}

// stubChainReader 实现收据回读所需的 SubmissionByID 与鉴权角色对账所需的 HasRole。
type stubChainReader struct {
	chain.Reader
	submission     *chain.Submission
	teacherAddress string
}

func (s stubChainReader) SubmissionByID(_ context.Context, _ uint64) (*chain.Submission, error) {
	return s.submission, nil
}

func (s stubChainReader) HasRole(_ context.Context, _ string, account string) (bool, error) {
	return s.teacherAddress != "" && strings.EqualFold(account, s.teacherAddress), nil
}

func TestReceiptByChainSubmissionIDFallsBackToChain(t *testing.T) {
	teacherKey, _ := crypto.GenerateKey()
	teacherAddress := crypto.PubkeyToAddress(teacherKey.PublicKey).Hex()
	server, _, _ := newTestServer(t, teacherAddress)
	router := server.Router()
	teacherToken := loginForTest(t, router, teacherKey)

	studentKey, _ := crypto.GenerateKey()
	studentAddress := crypto.PubkeyToAddress(studentKey.PublicKey).Hex()
	studentToken := loginForTest(t, router, studentKey)

	otherKey, _ := crypto.GenerateKey()
	otherToken := loginForTest(t, router, otherKey)

	onChain := &chain.Submission{
		ID:           42,
		AssignmentID: 1,
		Submitter:    studentAddress,
		FileHash:     "0x" + strings.Repeat("cd", 32),
		FileName:     "pending.txt",
		Timestamp:    uint64(time.Now().Unix()),
	}
	server.chain = stubChainReader{submission: onChain, teacherAddress: teacherAddress}

	response := performJSON(t, router, http.MethodGet, "/api/v1/chain-submissions/42/receipt", nil, studentToken)
	if response.Code != http.StatusOK {
		t.Fatalf("student receipt status = %d body=%s", response.Code, response.Body.String())
	}
	var receipt struct {
		Submission model.Submission `json:"submission"`
		HasMerkle  bool             `json:"hasMerkle"`
	}
	envelope := decodeEnvelope(t, response)
	if err := json.Unmarshal(envelope.Data, &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Submission.ChainSubmissionID != 42 ||
		receipt.Submission.FileHash != onChain.FileHash ||
		receipt.HasMerkle {
		t.Fatalf("unexpected receipt: %+v", receipt)
	}

	// 兜底不能吞掉 403：别人仍未索引的链上记录依旧无权导出。
	blocked := performJSON(t, router, http.MethodGet, "/api/v1/chain-submissions/42/receipt", nil, otherToken)
	if blocked.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for other student, got %d body=%s", blocked.Code, blocked.Body.String())
	}

	teacherView := performJSON(t, router, http.MethodGet, "/api/v1/chain-submissions/42/receipt", nil, teacherToken)
	if teacherView.Code != http.StatusOK {
		t.Fatalf("teacher receipt status = %d body=%s", teacherView.Code, teacherView.Body.String())
	}

	server.chain = stubChainReader{}
	missing := performJSON(t, router, http.MethodGet, "/api/v1/chain-submissions/99/receipt", nil, studentToken)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing chain submission, got %d body=%s", missing.Code, missing.Body.String())
	}
}

func TestPrepareBatchWithTimeRange(t *testing.T) {
	teacherKey, _ := crypto.GenerateKey()
	teacherAddress := crypto.PubkeyToAddress(teacherKey.PublicKey).Hex()
	server, db, _ := newTestServer(t, teacherAddress)
	router := server.Router()
	token := loginForTest(t, router, teacherKey)

	now := time.Now()
	rows := []model.Submission{
		{
			ChainSubmissionID: 1,
			ChainAssignmentID: 1,
			Submitter:         teacherAddress,
			FileHash:          "0x" + strings.Repeat("11", 32),
			FileName:          "old.txt",
			BlockTime:         now.Add(-72 * time.Hour),
		},
		{
			ChainSubmissionID: 2,
			ChainAssignmentID: 1,
			Submitter:         teacherAddress,
			FileHash:          "0x" + strings.Repeat("22", 32),
			FileName:          "new.txt",
			BlockTime:         now,
		},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}

	response := performJSON(t, router, http.MethodPost, "/api/v1/batches/prepare", map[string]interface{}{
		"range": map[string]string{
			"from": now.Add(-24 * time.Hour).Format(time.RFC3339),
			"to":   now.Add(time.Hour).Format(time.RFC3339),
		},
	}, token)
	if response.Code != http.StatusOK {
		t.Fatalf("prepare batch status = %d body=%s", response.Code, response.Body.String())
	}
	var prepared struct {
		Count int `json:"count"`
	}
	envelope := decodeEnvelope(t, response)
	if err := json.Unmarshal(envelope.Data, &prepared); err != nil {
		t.Fatal(err)
	}
	if prepared.Count != 1 {
		t.Fatalf("expected one submission in range, got %d", prepared.Count)
	}
}

func TestTeacherCannotChangeRoleOrWallet(t *testing.T) {
	teacherKey, _ := crypto.GenerateKey()
	teacherAddress := crypto.PubkeyToAddress(teacherKey.PublicKey).Hex()
	server, db, _ := newTestServer(t, teacherAddress)
	router := server.Router()
	teacherToken := loginForTest(t, router, teacherKey)

	studentKey, _ := crypto.GenerateKey()
	studentAddress := crypto.PubkeyToAddress(studentKey.PublicKey).Hex()
	loginForTest(t, router, studentKey)

	var student model.User
	if err := db.Where("wallet_address = ?", studentAddress).First(&student).Error; err != nil {
		t.Fatal(err)
	}

	roleResponse := performJSON(t, router, http.MethodPost, fmt.Sprintf("/api/v1/users/%d/role", student.ID), map[string]string{
		"role": "teacher",
	}, teacherToken)
	if roleResponse.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for teacher changing role, got %d body=%s", roleResponse.Code, roleResponse.Body.String())
	}

	walletResponse := performJSON(t, router, http.MethodPost, fmt.Sprintf("/api/v1/users/%d/wallet", student.ID), map[string]string{
		"walletAddress": teacherAddress,
	}, teacherToken)
	if walletResponse.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for teacher changing wallet, got %d body=%s", walletResponse.Code, walletResponse.Body.String())
	}

	var stored model.User
	if err := db.First(&stored, student.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Role != "student" || !strings.EqualFold(stored.WalletAddress, studentAddress) {
		t.Fatalf("student was modified by teacher: %+v", stored)
	}
}

func TestLoginNonceCannotBeReplayed(t *testing.T) {
	key, _ := crypto.GenerateKey()
	address := crypto.PubkeyToAddress(key.PublicKey).Hex()
	server, _, _ := newTestServer(t, address)
	router := server.Router()

	nonceResponse := performJSON(t, router, http.MethodPost, "/api/v1/auth/nonce", map[string]string{
		"address": address,
	}, "")
	var nonceData struct {
		Message string `json:"message"`
	}
	nonceEnvelope := decodeEnvelope(t, nonceResponse)
	if err := json.Unmarshal(nonceEnvelope.Data, &nonceData); err != nil {
		t.Fatal(err)
	}
	signature, err := crypto.Sign(accounts.TextHash([]byte(nonceData.Message)), key)
	if err != nil {
		t.Fatal(err)
	}
	body := map[string]string{
		"address":   address,
		"signature": "0x" + hex.EncodeToString(signature),
	}

	first := performJSON(t, router, http.MethodPost, "/api/v1/auth/login", body, "")
	if first.Code != http.StatusOK {
		t.Fatalf("first login status = %d body=%s", first.Code, first.Body.String())
	}
	replay := performJSON(t, router, http.MethodPost, "/api/v1/auth/login", body, "")
	if replay.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for replayed login, got %d body=%s", replay.Code, replay.Body.String())
	}
}

type fakeSubmissionReader struct {
	items map[uint64]*chain.Submission
}

func (f fakeSubmissionReader) SubmissionByID(_ context.Context, id uint64) (*chain.Submission, error) {
	return f.items[id], nil
}

func TestValidateManifestEntriesRejectsForgedEntries(t *testing.T) {
	hash := "0x" + strings.Repeat("ab", 32)
	submitter := "0x70997970C51812dc3A010C7d01b50e0d17dc79C8"
	reader := fakeSubmissionReader{items: map[uint64]*chain.Submission{
		1: {
			ID:           1,
			AssignmentID: 2,
			FileHash:     hash,
			FileName:     "real.txt",
			Submitter:    submitter,
			Timestamp:    1000,
		},
	}}
	valid := merkle.ManifestEntry{
		SubmissionID: 1,
		AssignmentID: 2,
		FileName:     "real.txt",
		FileHash:     hash,
		Submitter:    submitter,
		Timestamp:    1000,
	}
	if err := validateManifestEntries(context.Background(), reader, []merkle.ManifestEntry{valid}); err != nil {
		t.Fatalf("valid entry rejected: %v", err)
	}

	forged := valid
	forged.SubmissionID = 999
	if err := validateManifestEntries(context.Background(), reader, []merkle.ManifestEntry{forged}); err == nil {
		t.Fatal("expected forged submissionId to be rejected")
	}

	tampered := valid
	tampered.FileHash = "0x" + strings.Repeat("cd", 32)
	if err := validateManifestEntries(context.Background(), reader, []merkle.ManifestEntry{tampered}); err == nil {
		t.Fatal("expected tampered fileHash to be rejected")
	}

	duplicated := []merkle.ManifestEntry{valid, valid}
	if err := validateManifestEntries(context.Background(), reader, duplicated); err == nil {
		t.Fatal("expected duplicate submissionId to be rejected")
	}
}

func TestAdminCanChangeRoleAndWallet(t *testing.T) {
	server, db, _ := newTestServer(t, "")
	router := server.Router()

	adminKey, _ := crypto.GenerateKey()
	adminAddress := crypto.PubkeyToAddress(adminKey.PublicKey).Hex()
	if err := db.Create(&model.User{WalletAddress: adminAddress, Role: "admin", Status: "active"}).Error; err != nil {
		t.Fatal(err)
	}
	adminToken := loginForTest(t, router, adminKey)

	studentKey, _ := crypto.GenerateKey()
	studentAddress := crypto.PubkeyToAddress(studentKey.PublicKey).Hex()
	loginForTest(t, router, studentKey)
	var student model.User
	if err := db.Where("wallet_address = ?", studentAddress).First(&student).Error; err != nil {
		t.Fatal(err)
	}

	roleResponse := performJSON(t, router, http.MethodPost, fmt.Sprintf("/api/v1/users/%d/role", student.ID), map[string]string{
		"role": "teacher",
	}, adminToken)
	if roleResponse.Code != http.StatusOK {
		t.Fatalf("admin role update status = %d body=%s", roleResponse.Code, roleResponse.Body.String())
	}

	newWalletKey, _ := crypto.GenerateKey()
	newWallet := crypto.PubkeyToAddress(newWalletKey.PublicKey).Hex()
	walletResponse := performJSON(t, router, http.MethodPost, fmt.Sprintf("/api/v1/users/%d/wallet", student.ID), map[string]string{
		"walletAddress": newWallet,
	}, adminToken)
	if walletResponse.Code != http.StatusOK {
		t.Fatalf("admin wallet update status = %d body=%s", walletResponse.Code, walletResponse.Body.String())
	}
}

func TestStudentNoPreservedWhenTeacherSyncsRoster(t *testing.T) {
	teacherKey, _ := crypto.GenerateKey()
	teacherAddress := crypto.PubkeyToAddress(teacherKey.PublicKey).Hex()
	server, db, _ := newTestServer(t, teacherAddress)
	router := server.Router()
	teacherToken := loginForTest(t, router, teacherKey)

	studentKey, _ := crypto.GenerateKey()
	studentAddress := crypto.PubkeyToAddress(studentKey.PublicKey).Hex()
	studentToken := loginForTest(t, router, studentKey)

	profile := performJSON(t, router, http.MethodPost, "/api/v1/students/profile", map[string]string{
		"walletAddress": studentAddress,
		"name":          "张三",
		"studentNo":     "2026001",
		"note":          "班长",
	}, teacherToken)
	if profile.Code != http.StatusOK {
		t.Fatalf("profile status = %d body=%s", profile.Code, profile.Body.String())
	}

	// 教师同步名单时只传姓名和备注，不应清空学生自己维护的学号。
	sync := performJSON(t, router, http.MethodPost, "/api/v1/students/profile", map[string]string{
		"walletAddress": studentAddress,
		"name":          "张三",
		"note":          "学习委员",
	}, teacherToken)
	if sync.Code != http.StatusOK {
		t.Fatalf("sync status = %d body=%s", sync.Code, sync.Body.String())
	}

	var stored model.User
	if err := db.Where("wallet_address = ?", studentAddress).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.StudentNo != "2026001" || stored.Note != "学习委员" {
		t.Fatalf("unexpected profile after sync: %+v", stored)
	}

	// 学生不能自行修改姓名/学号。
	forbidden := performJSON(t, router, http.MethodPatch, "/api/v1/users/me", map[string]string{
		"name": "冒名",
	}, studentToken)
	if forbidden.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for student name change, got %d body=%s", forbidden.Code, forbidden.Body.String())
	}

	// PATCH 语义：只传 email/department 不应清空 studentNo/name。
	update := performJSON(t, router, http.MethodPatch, "/api/v1/users/me", map[string]string{
		"email":      "student@example.com",
		"department": "计算机学院",
	}, studentToken)
	if update.Code != http.StatusOK {
		t.Fatalf("update me status = %d body=%s", update.Code, update.Body.String())
	}
	if err := db.First(&stored, stored.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Email != "student@example.com" || stored.Department != "计算机学院" ||
		stored.StudentNo != "2026001" || stored.Name != "张三" {
		t.Fatalf("patch semantics broken: %+v", stored)
	}
}

func TestRateLimiterWindowResets(t *testing.T) {
	limiter := newRateLimiter(2, 50*time.Millisecond)
	if !limiter.allow("ip") || !limiter.allow("ip") {
		t.Fatal("first two requests should be allowed")
	}
	if limiter.allow("ip") {
		t.Fatal("third request should be limited")
	}
	time.Sleep(60 * time.Millisecond)
	if !limiter.allow("ip") {
		t.Fatal("request after window should be allowed")
	}
}

func TestSanitizeFileNameAndCSVCell(t *testing.T) {
	if got := sanitizeFileName(`..\..\论文 v1.pdf`); got != "论文 v1.pdf" {
		t.Fatalf("unexpected sanitized name: %q", got)
	}
	if got := sanitizeFileName(""); got != "file" {
		t.Fatalf("unexpected empty name: %q", got)
	}
	if got := csvCell("=HYPERLINK(\"http://evil\")"); !strings.HasPrefix(got, "'=") {
		t.Fatalf("formula was not escaped: %q", got)
	}
	if got := csvCell("normal.txt"); got != "normal.txt" {
		t.Fatalf("normal cell changed: %q", got)
	}
}

func TestTeacherRoleCacheInvalidation(t *testing.T) {
	server, _, _ := newTestServer(t, "")
	address := "0xAbC0000000000000000000000000000000000001"

	server.storeTeacherRole(address, true, server.roleGen.Load())
	if teacher, ok, failed := server.cachedTeacherRole(strings.ToLower(address)); !ok || failed || !teacher {
		t.Fatal("expected cached teacher role to be readable case-insensitively")
	}

	server.invalidateTeacherRole(strings.ToUpper(address))
	if _, ok, _ := server.cachedTeacherRole(address); ok {
		t.Fatal("expected invalidate to remove cached role")
	}
}

func TestManifestEntryProofIndex(t *testing.T) {
	server, db, _ := newTestServer(t, "")

	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	submitter := crypto.PubkeyToAddress(key.PublicKey)
	entries := []merkle.Entry{
		{SubmissionID: 11, AssignmentID: 3, FileHash: [32]byte{0x01}, Submitter: submitter, Timestamp: 1000},
		{SubmissionID: 12, AssignmentID: 3, FileHash: [32]byte{0x02}, Submitter: submitter, Timestamp: 1001},
	}
	root, layers, err := merkle.Build(entries)
	if err != nil {
		t.Fatal(err)
	}

	manifest := merkle.Manifest{Version: 1, BatchID: 9, Root: root.Hex(), Count: len(entries)}
	for index, entry := range entries {
		proof := merkle.Proof(layers, index)
		proofStrings := make([]string, len(proof))
		for i, node := range proof {
			proofStrings[i] = node.Hex()
		}
		manifest.Entries = append(manifest.Entries, merkle.ManifestEntry{
			SubmissionID: entry.SubmissionID,
			AssignmentID: entry.AssignmentID,
			FileName:     fmt.Sprintf("file-%d.txt", entry.SubmissionID),
			FileHash:     fmt.Sprintf("0x%x", entry.FileHash[:]),
			Submitter:    entry.Submitter.Hex(),
			Timestamp:    entry.Timestamp,
			Leaf:         merkle.Leaf(entry).Hex(),
			Proof:        proofStrings,
		})
	}

	batch := model.Batch{ChainBatchID: 9, Root: root.Hex(), Count: len(entries), BlockTime: time.Now()}
	if err := db.Create(&batch).Error; err != nil {
		t.Fatal(err)
	}
	if err := server.saveManifestEntries(batch.ID, manifest); err != nil {
		t.Fatal(err)
	}

	var indexed int64
	if err := db.Model(&model.BatchManifestEntry{}).Where("batch_id = ?", batch.ID).Count(&indexed).Error; err != nil {
		t.Fatal(err)
	}
	if indexed != int64(len(entries)) {
		t.Fatalf("expected %d indexed entries, got %d", len(entries), indexed)
	}

	// 即使没有 batch_manifests 旧表记录，索引也能直接返回校验通过的 proof。
	result, ok := server.findProofForSubmission(12)
	if !ok {
		t.Fatal("expected proof from manifest entry index")
	}
	if result["batchId"] != uint64(9) {
		t.Fatalf("unexpected chain batch id: %v", result["batchId"])
	}

	// 重复保存应替换旧条目，而不是累积重复行。
	if err := server.saveManifestEntries(batch.ID, manifest); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.BatchManifestEntry{}).Where("batch_id = ?", batch.ID).Count(&indexed).Error; err != nil {
		t.Fatal(err)
	}
	if indexed != int64(len(entries)) {
		t.Fatalf("manifest entries duplicated after re-save: %d", indexed)
	}
}
