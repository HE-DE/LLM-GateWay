package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/company/llm-gateway/internal/control/auth"
	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
)

const (
	defaultExportMaxRows      = 100000
	defaultExportMaxRangeDays = 366
)

type ExportHandlerConfig struct {
	Directory    string
	MaxRows      int
	MaxRangeDays int
}

type ExportHandler struct {
	repo *repo.Queries
	cfg  ExportHandlerConfig
}

type CreateExportRequest struct {
	Type        string     `json:"type" binding:"required,oneof=usage_summary usage_events budget_report"`
	Preset      string     `json:"preset" binding:"required"`
	StartAt     *time.Time `json:"start_at"`
	EndAt       *time.Time `json:"end_at"`
	UserID      string     `json:"user_id"`
	KeyID       string     `json:"key_id"`
	ProviderID  string     `json:"provider_id"`
	ModelID     string     `json:"model_id"`
	Status      string     `json:"status"`
	UsageSource string     `json:"usage_source"`
}

func NewExportHandler(q *repo.Queries, cfg ExportHandlerConfig) *ExportHandler {
	if cfg.Directory == "" {
		cfg.Directory = filepath.Join("data", "exports")
	}
	if cfg.MaxRows <= 0 {
		cfg.MaxRows = defaultExportMaxRows
	}
	if cfg.MaxRangeDays <= 0 {
		cfg.MaxRangeDays = defaultExportMaxRangeDays
	}
	return &ExportHandler{repo: q, cfg: cfg}
}

func (h *ExportHandler) Create(c *gin.Context) {
	var req CreateExportRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	maxRows, maxRangeDays, ok := h.exportLimits(c)
	if !ok {
		return
	}
	if err := validateExportRequest(req, maxRows, maxRangeDays); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	claims := auth.GetClaims(c)
	if claims == nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "no claims found"})
		return
	}
	params, err := json.Marshal(exportParams(req, maxRows))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	task, err := h.repo.CreateExportTask(c.Request.Context(), db.CreateExportTaskParams{
		CreatorID: repo.ToPgUUID(claims.UserID),
		Params:    params,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	auditFromRequest(c, h.repo, "export.create", "export_task", repo.ToUUID(task.ID))
	c.JSON(http.StatusCreated, exportTaskResponse(task))
}

func (h *ExportHandler) List(c *gin.Context) {
	claims := auth.GetClaims(c)
	if claims == nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "no claims found"})
		return
	}
	limit := int32(50)
	offset := int32(0)
	if raw := c.Query("limit"); raw != "" {
		value, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || value <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid limit"})
			return
		}
		if value < int64(limit) {
			limit = int32(value)
		}
	}
	if raw := c.Query("offset"); raw != "" {
		value, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || value < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid offset"})
			return
		}
		offset = int32(value)
	}
	creatorID := repo.ToPgUUID(claims.UserID)
	if hasRole(claims.Roles, "super_admin") {
		creatorID.Valid = false
	}
	tasks, err := h.repo.ListExportTasks(c.Request.Context(), db.ListExportTasksParams{
		Column1: creatorID,
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	items := make([]gin.H, 0, len(tasks))
	for _, task := range tasks {
		items = append(items, exportTaskResponse(task))
	}
	c.JSON(http.StatusOK, items)
}

func (h *ExportHandler) Get(c *gin.Context) {
	task, ok := h.authorizedTask(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, exportTaskResponse(task))
}

func (h *ExportHandler) Cancel(c *gin.Context) {
	task, ok := h.authorizedTask(c)
	if !ok {
		return
	}
	if task.Status != "pending" && task.Status != "running" {
		c.JSON(http.StatusConflict, gin.H{"error": "export_not_cancellable"})
		return
	}
	cancelled, err := h.repo.CancelExportTask(c.Request.Context(), task.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusConflict, gin.H{"error": "export_not_cancellable"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	auditFromRequest(c, h.repo, "export.cancel", "export_task", repo.ToUUID(cancelled.ID))
	c.JSON(http.StatusOK, exportTaskResponse(cancelled))
}

func (h *ExportHandler) Download(c *gin.Context) {
	task, ok := h.authorizedTask(c)
	if !ok {
		return
	}
	if task.Status != "success" {
		c.JSON(http.StatusConflict, gin.H{"error": "export_not_ready"})
		return
	}
	if task.FilePath == nil || *task.FilePath == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": "export_file_not_found"})
		return
	}
	path, ok := h.safeExportPath(c, *task.FilePath)
	if !ok {
		return
	}
	auditFromRequest(c, h.repo, "export.download", "export_task", repo.ToUUID(task.ID))
	c.Header("Content-Disposition", `attachment; filename="export-`+repo.ToUUID(task.ID).String()+`.csv"`)
	http.ServeFile(c.Writer, c.Request, path)
}

func (h *ExportHandler) authorizedTask(c *gin.Context) (db.ExportTask, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return db.ExportTask{}, false
	}
	task, err := h.repo.GetExportTask(c.Request.Context(), repo.ToPgUUID(id))
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "export_not_found"})
		return db.ExportTask{}, false
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return db.ExportTask{}, false
	}
	claims := auth.GetClaims(c)
	if claims == nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "no claims found"})
		return db.ExportTask{}, false
	}
	if repo.ToUUID(task.CreatorID) != claims.UserID && !hasRole(claims.Roles, "super_admin") {
		c.JSON(http.StatusNotFound, gin.H{"error": "export_not_found"})
		return db.ExportTask{}, false
	}
	return task, true
}

func (h *ExportHandler) safeExportPath(c *gin.Context, raw string) (string, bool) {
	path := filepath.Clean(raw)
	if h.cfg.Directory == "" {
		return path, true
	}
	base, err := filepath.Abs(h.cfg.Directory)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return "", false
	}
	base, err = filepath.EvalSymlinks(base)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return "", false
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "export_file_not_found"})
		return "", false
	}
	absPath, err = filepath.EvalSymlinks(absPath)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "export_file_not_found"})
		return "", false
	}
	rel, err := filepath.Rel(base, absPath)
	if err != nil || rel == "." || rel == ".." || len(rel) >= 3 && rel[:3] == "../" {
		c.JSON(http.StatusNotFound, gin.H{"error": "export_file_not_found"})
		return "", false
	}
	return absPath, true
}

func (h *ExportHandler) exportLimits(c *gin.Context) (int, int, bool) {
	maxRows := h.cfg.MaxRows
	maxRangeDays := h.cfg.MaxRangeDays
	if setting, err := h.repo.GetSystemSetting(c.Request.Context(), "export.max_rows"); err == nil {
		value, err := jsonInt(setting.ConfigValue)
		if err != nil || value <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid export.max_rows"})
			return 0, 0, false
		}
		maxRows = value
	} else if !errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return 0, 0, false
	}
	if setting, err := h.repo.GetSystemSetting(c.Request.Context(), "export.max_range_days"); err == nil {
		value, err := jsonInt(setting.ConfigValue)
		if err != nil || value <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid export.max_range_days"})
			return 0, 0, false
		}
		maxRangeDays = value
	} else if !errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return 0, 0, false
	}
	return maxRows, maxRangeDays, true
}

func validateExportRequest(req CreateExportRequest, maxRows, maxRangeDays int) error {
	if maxRows <= 0 {
		return errors.New("invalid max_rows")
	}
	switch req.Preset {
	case "today", "7d", "15d", "month", "year":
		if presetRangeDays(req.Preset) > maxRangeDays {
			return errors.New("range exceeds max_range_days")
		}
	case "custom":
		if req.StartAt == nil || req.EndAt == nil {
			return errors.New("custom range requires start_at and end_at")
		}
		if !req.StartAt.Before(*req.EndAt) {
			return errors.New("start_at must be before end_at")
		}
		if req.EndAt.Sub(*req.StartAt) > time.Duration(maxRangeDays)*24*time.Hour {
			return errors.New("range exceeds max_range_days")
		}
	default:
		return errors.New("invalid preset")
	}
	for name, value := range map[string]string{
		"user_id":     req.UserID,
		"key_id":      req.KeyID,
		"provider_id": req.ProviderID,
		"model_id":    req.ModelID,
	} {
		if value == "" {
			continue
		}
		if _, err := uuid.Parse(value); err != nil {
			return errors.New("invalid " + name)
		}
	}
	if !validExportStatus(req.Status) {
		return errors.New("invalid status")
	}
	if !validExportUsageSource(req.UsageSource) {
		return errors.New("invalid usage_source")
	}
	return nil
}

func presetRangeDays(preset string) int {
	switch preset {
	case "today":
		return 1
	case "7d":
		return 7
	case "15d":
		return 15
	case "month":
		return 31
	case "year":
		return 366
	default:
		return 0
	}
}

func exportParams(req CreateExportRequest, maxRows int) gin.H {
	params := gin.H{
		"type":     req.Type,
		"preset":   req.Preset,
		"max_rows": maxRows,
	}
	if req.StartAt != nil {
		params["start_at"] = req.StartAt.UTC()
	}
	if req.EndAt != nil {
		params["end_at"] = req.EndAt.UTC()
	}
	if req.UserID != "" {
		params["user_id"] = req.UserID
	}
	if req.KeyID != "" {
		params["key_id"] = req.KeyID
	}
	if req.ProviderID != "" {
		params["provider_id"] = req.ProviderID
	}
	if req.ModelID != "" {
		params["model_id"] = req.ModelID
	}
	if req.Status != "" {
		params["status"] = req.Status
	}
	if req.UsageSource != "" {
		params["usage_source"] = req.UsageSource
	}
	return params
}

func validExportStatus(value string) bool {
	switch value {
	case "", "success", "error", "interrupted", "timeout", "rejected":
		return true
	default:
		return false
	}
}

func validExportUsageSource(value string) bool {
	switch value {
	case "", "upstream", "estimated", "manual":
		return true
	default:
		return false
	}
}

func exportTaskResponse(task db.ExportTask) gin.H {
	body := gin.H{
		"id":              repo.ToUUID(task.ID).String(),
		"creator_id":      repo.ToUUID(task.CreatorID).String(),
		"status":          task.Status,
		"params":          json.RawMessage(task.Params),
		"created_at":      task.CreatedAt.Time,
		"updated_at":      task.UpdatedAt.Time,
		"heartbeat_at":    task.HeartbeatAt.Time,
		"file_size_bytes": task.FileSizeBytes,
		"record_count":    task.RecordCount,
		"error_message":   task.ErrorMessage,
	}
	return body
}

func jsonInt(raw []byte) (int, error) {
	var value int
	if err := json.Unmarshal(raw, &value); err != nil {
		return 0, err
	}
	return value, nil
}

func hasRole(roles []string, role string) bool {
	for _, r := range roles {
		if r == role {
			return true
		}
	}
	return false
}
