package handler

import (
	"encoding/json"
	"net/http"
	"os"

	"github.com/gin-gonic/gin"

	"chainproof/backend/internal/model"
	"chainproof/backend/internal/similarity"
)

func (s *Server) compareSimilarity(c *gin.Context) {
	user, _ := currentUser(c)

	var request struct {
		FileIDa uint `json:"fileIdA" binding:"required"`
		FileIDb uint `json:"fileIdB" binding:"required"`
	}
	if !bindJSON(c, &request) {
		return
	}

	var fileA, fileB model.FileAsset
	if err := s.readDB.First(&fileA, request.FileIDa).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "文件 A 不存在")
		return
	}
	if err := s.readDB.First(&fileB, request.FileIDb).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "文件 B 不存在")
		return
	}
	if user.Role == "student" && (fileA.OwnerID != user.ID || fileB.OwnerID != user.ID) {
		fail(c, http.StatusForbidden, 40301, "只能比较自己上传的文件")
		return
	}
	if !similarity.IsTextFile(fileA.FileName, fileA.MimeType) || !similarity.IsTextFile(fileB.FileName, fileB.MimeType) {
		fail(c, http.StatusBadRequest, 40001, "演示版仅支持文本类文件（txt、md、csv、代码等）")
		return
	}

	var result similarity.Result
	if rp, ok := similarity.DefaultProvider.(similarity.ReaderProvider); ok {
		fA, err := os.Open(fileA.StoragePath)
		if err != nil {
			fail(c, http.StatusInternalServerError, 50001, "读取文件 A 失败")
			return
		}
		defer fA.Close()

		fB, err := os.Open(fileB.StoragePath)
		if err != nil {
			fail(c, http.StatusInternalServerError, 50001, "读取文件 B 失败")
			return
		}
		defer fB.Close()

		result, err = rp.CompareReaders(fA, fB)
		if err != nil {
			fail(c, http.StatusInternalServerError, 50001, "读取文件内容失败")
			return
		}
	} else {
		contentA, err := os.ReadFile(fileA.StoragePath)
		if err != nil {
			fail(c, http.StatusInternalServerError, 50001, "读取文件 A 失败")
			return
		}
		contentB, err := os.ReadFile(fileB.StoragePath)
		if err != nil {
			fail(c, http.StatusInternalServerError, 50001, "读取文件 B 失败")
			return
		}
		result = similarity.DefaultProvider.Compare(string(contentA), string(contentB))
	}

	recordA := s.firstSubmissionByHash(fileA.SHA256)
	recordB := s.firstSubmissionByHash(fileB.SHA256)

	raw, _ := json.Marshal(result)
	report := model.SimilarityReport{
		FileAID:     fileA.ID,
		FileBID:     fileB.ID,
		Jaccard:     result.Jaccard,
		Containment: result.Containment,
		Identical:   result.Identical,
		Provider:    similarity.DefaultProvider.Name(),
		RawJSON:     string(raw),
	}
	if recordA != nil {
		report.SubmissionAID = &recordA.ID
	}
	if recordB != nil {
		report.SubmissionBID = &recordB.ID
	}
	if err := s.db.Create(&report).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "保存查重报告失败")
		return
	}

	s.audit(c, "similarity.compare", "report", uintToString(report.ID), gin.H{
		"fileAId": fileA.ID,
		"fileBId": fileB.ID,
		"jaccard": result.Jaccard,
	})

	respondOK(c, gin.H{
		"reportId":      report.ID,
		"jaccard":       result.Jaccard,
		"containment":   result.Containment,
		"identical":     result.Identical,
		"charCountA":    result.CharCountA,
		"charCountB":    result.CharCountB,
		"shingleCountA": result.ShingleCountA,
		"shingleCountB": result.ShingleCountB,
		"fileA":         fileA,
		"fileB":         fileB,
		"recordA":       recordA,
		"recordB":       recordB,
		"disclaimer":    "结果仅作人工核查线索，不构成抄袭认定",
	})
}

func (s *Server) getSimilarityReport(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		fail(c, http.StatusBadRequest, 40001, "报告 ID 不正确")
		return
	}

	var report model.SimilarityReport
	if err := s.readDB.First(&report, id).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "报告不存在")
		return
	}

	user, _ := currentUser(c)
	if user.Role == "student" {
		var fileA model.FileAsset
		if err := s.readDB.First(&fileA, report.FileAID).Error; err != nil || fileA.OwnerID != user.ID {
			fail(c, http.StatusForbidden, 40301, "无权查看该报告")
			return
		}
	}

	respondOK(c, report)
}

func (s *Server) firstSubmissionByHash(hash string) *model.Submission {
	var submission model.Submission
	err := s.readDB.
		Where("file_hash = ?", hash).
		Order("chain_submission_id ASC").
		First(&submission).Error
	if err != nil {
		return nil
	}
	return &submission
}
