package controller

import (
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func LaunchPaseo(c *gin.Context) {
	identity, ok := middleware.GetSessionAuthIdentity(c)
	if !ok {
		common.ApiErrorStatus(c, http.StatusUnauthorized, common.NewMessage("a dashboard login session is required"))
		return
	}
	config, enabled := service.PaseoConfiguration()
	if !enabled {
		common.ApiErrorStatus(c, http.StatusNotFound, common.NewMessage("Chat preset not found"))
		return
	}
	var input struct {
		Language string `json:"language"`
	}
	if c.Request.ContentLength != 0 {
		if err := common.DecodeJsonBody(http.MaxBytesReader(c.Writer, c.Request.Body, 4096), &input); err != nil {
			common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Unable to open chat"))
			return
		}
	}
	// Bind the optional ready entry to the authenticated browser session only.
	// Older callers and session identifiers continue through the launcher.
	var portalSessionID string
	if sid, err := uuid.Parse(identity.SessionID); err == nil && sid.String() == identity.SessionID {
		portalSessionID = identity.SessionID
	}
	payload, err := common.Marshal(struct {
		UserID          string `json:"user_id"`
		Language        string `json:"language"`
		PortalSessionID string `json:"portal_session_id,omitempty"`
	}{
		UserID:          strconv.Itoa(identity.UserID),
		Language:        paseoLanguage(input.Language),
		PortalSessionID: portalSessionID,
	})
	if err != nil {
		common.ApiErrorStatus(c, http.StatusInternalServerError, common.NewMessage("Unable to open chat"))
		return
	}
	resp, err := config.Request(c.Request.Context(), http.MethodPost, "/internal/launch", nil, payload)
	if err != nil {
		common.ApiErrorStatus(c, http.StatusBadGateway, common.NewMessage("Unable to open chat"))
		return
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusConflict:
		common.ApiErrorStatus(c, http.StatusConflict, common.NewMessage("Paseo is stopping. Please try again shortly."))
	case http.StatusOK:
		var launch struct {
			URL            string `json:"url"`
			StartupHandoff bool   `json:"startup_handoff,omitempty"`
			ReadyEntry     bool   `json:"ready_entry,omitempty"`
		}
		err = common.DecodeJsonBody(io.LimitReader(resp.Body, 4097), &launch)
		if err != nil || len(launch.URL) > 2048 || !config.AcceptsLaunchURL(launch.URL) {
			common.ApiErrorStatus(c, http.StatusBadGateway, common.NewMessage("Unable to open chat"))
			return
		}
		launch.ReadyEntry = launch.ReadyEntry && portalSessionID != ""
		common.ApiSuccess(c, launch)
	default:
		common.ApiErrorStatus(c, http.StatusBadGateway, common.NewMessage("Unable to open chat"))
	}
}

func paseoLanguage(language string) string {
	normalized := strings.ToLower(strings.TrimSpace(language))
	switch normalized {
	case "zh", "zhcn", "zh-cn", "zh-hans", "zh-sg":
		return "zh-CN"
	case "zhtw", "zh-tw", "zh-hant", "zh-hk", "zh-mo":
		return "zh-TW"
	case "fr", "ru", "ja", "vi":
		return normalized
	default:
		return "en"
	}
}

type paseoContainer struct {
	Name                  string   `json:"name"`
	State                 string   `json:"state"`
	Ready                 *bool    `json:"ready"`
	RestartCount          *int64   `json:"restart_count"`
	Reason                *string  `json:"reason"`
	LastExitReason        *string  `json:"last_exit_reason"`
	StartedAt             *int64   `json:"started_at"`
	CPULimit              *string  `json:"cpu_limit"`
	MemoryLimit           *string  `json:"memory_limit"`
	EphemeralStorageLimit *string  `json:"ephemeral_storage_limit"`
	CPUUsageMillicores    *float64 `json:"cpu_usage_millicores"`
	MemoryUsedBytes       *int64   `json:"memory_used_bytes"`
}

type paseoWorkspace struct {
	ID               string           `json:"id"`
	UserID           string           `json:"user_id"`
	State            string           `json:"state"`
	NodeName         *string          `json:"node_name,omitempty"`
	PodIP            *string          `json:"pod_ip,omitempty"`
	StartedAt        *int64           `json:"started_at"`
	LastActiveAt     *int64           `json:"last_active_at"`
	Containers       []paseoContainer `json:"containers"`
	StorageLimit     *string          `json:"storage_limit"`
	StorageUsedBytes *int64           `json:"storage_used_bytes"`
	StorageSampledAt *int64           `json:"storage_sampled_at,omitempty"`
}

type paseoWorkspaceListing struct {
	Workspaces []paseoWorkspace `json:"workspaces"`
}

func paseoSessionConfiguration(c *gin.Context) (service.PaseoConfig, service.AuthIdentity, bool) {
	identity, ok := middleware.GetSessionAuthIdentity(c)
	if !ok {
		common.ApiErrorStatus(c, http.StatusUnauthorized, common.NewMessage("a dashboard login session is required"))
		return service.PaseoConfig{}, service.AuthIdentity{}, false
	}
	config, enabled := service.PaseoConfiguration()
	if !enabled {
		common.ApiErrorStatus(c, http.StatusNotFound, common.NewMessage("Paseo is unavailable."))
	}
	return config, identity, enabled
}

func ListPaseoWorkspaces(c *gin.Context) {
	config, identity, ok := paseoSessionConfiguration(c)
	if !ok {
		return
	}
	var owner string
	var query url.Values
	if c.GetInt("role") < common.RoleAdminUser {
		owner = strconv.Itoa(identity.UserID)
		query = url.Values{"user_id": {owner}}
	}
	resp, err := config.Request(c.Request.Context(), http.MethodGet, "/internal/admin/workspaces", query, nil)
	if err != nil {
		common.ApiErrorStatus(c, http.StatusBadGateway, common.NewMessage("Paseo is unavailable."))
		return
	}
	defer resp.Body.Close()
	var workspaces paseoWorkspaceListing
	if resp.StatusCode != http.StatusOK || common.DecodeJsonBody(io.LimitReader(resp.Body, 1024*1024), &workspaces) != nil {
		common.ApiErrorStatus(c, http.StatusBadGateway, common.NewMessage("Paseo is unavailable."))
		return
	}
	// Enforce the session's scope even when the bridge runs an older version.
	if owner != "" {
		workspaces.Workspaces = slices.DeleteFunc(workspaces.Workspaces, func(workspace paseoWorkspace) bool {
			return workspace.UserID != owner
		})
	}
	if workspaces.Workspaces == nil {
		workspaces.Workspaces = []paseoWorkspace{}
	}
	common.ApiSuccess(c, workspaces)
}

type paseoInstance struct {
	Name                  string   `json:"name"`
	Status                string   `json:"status"`
	Role                  string   `json:"role"`
	Sync                  string   `json:"sync"`
	CPUUsageMillicores    *float64 `json:"cpu_usage_millicores"`
	CPUCapacityMillicores *float64 `json:"cpu_capacity_millicores"`
	MemoryUsedBytes       *int64   `json:"memory_used_bytes"`
	MemoryCapacityBytes   *int64   `json:"memory_capacity_bytes"`
	StorageUsedBytes      *int64   `json:"storage_used_bytes"`
	StorageCapacityBytes  *int64   `json:"storage_capacity_bytes"`
	Version               *string  `json:"version"`
	Runtime               *string  `json:"runtime"`
	StartedAt             *int64   `json:"started_at"`
	ReportedAt            *int64   `json:"reported_at"`
	SampledAt             *int64   `json:"sampled_at"`
}

func ListPaseoInstances(c *gin.Context) {
	config, _, ok := paseoSessionConfiguration(c)
	if !ok {
		return
	}
	resp, err := config.Request(c.Request.Context(), http.MethodGet, "/internal/admin/instances", nil, nil)
	if err != nil {
		common.ApiErrorStatus(c, http.StatusBadGateway, common.NewMessage("Unable to load instances."))
		return
	}
	defer resp.Body.Close()
	var listing struct {
		Instances []paseoInstance `json:"instances"`
	}
	if resp.StatusCode != http.StatusOK || common.DecodeJsonBody(io.LimitReader(resp.Body, 1024*1024), &listing) != nil || listing.Instances == nil {
		common.ApiErrorStatus(c, http.StatusBadGateway, common.NewMessage("Unable to load instances."))
		return
	}
	common.ApiSuccess(c, listing)
}

func StopPaseoWorkspace(c *gin.Context) {
	config, _, ok := paseoSessionConfiguration(c)
	if !ok {
		return
	}
	id := c.Param("id")
	if !service.PaseoWorkspaceLabel.MatchString(id) {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid workspace ID."))
		return
	}
	resp, err := config.Request(c.Request.Context(), http.MethodPost, "/internal/admin/workspaces/"+id+"/stop", nil, nil)
	if err != nil {
		common.ApiErrorStatus(c, http.StatusBadGateway, common.NewMessage("Unable to stop workspace."))
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		common.ApiErrorStatus(c, http.StatusNotFound, common.NewMessage("Workspace not found."))
		return
	}
	var result struct {
		OK bool `json:"ok"`
	}
	if resp.StatusCode != http.StatusOK || common.DecodeJsonBody(io.LimitReader(resp.Body, 4096), &result) != nil || !result.OK {
		common.ApiErrorStatus(c, http.StatusBadGateway, common.NewMessage("Unable to stop workspace."))
		return
	}
	recordManageAudit(c, "paseo.workspace.stop", map[string]any{"workspace_id": id})
	common.ApiSuccess(c, nil)
}
