package controller

import (
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
)

var (
	paseoWorkspaceLabel = regexp.MustCompile(`^p-[0-9a-f]{24}$`)
	paseoLaunchTicket   = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	paseoHTTPClient     = &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
)

type paseoConfig struct {
	bridge    *url.URL
	token     string
	workspace *url.URL
}

func paseoConfiguration() (paseoConfig, bool) {
	bridge := paseoOrigin(os.Getenv("MT_PASEO_BRIDGE_URL"))
	workspace := paseoOrigin(os.Getenv("MT_PASEO_WORKSPACE_ORIGIN"))
	token := os.Getenv("MT_PASEO_BRIDGE_TOKEN")
	if bridge == nil || workspace == nil || len(token) < 32 || strings.ContainsAny(token, " \t\r\n") {
		return paseoConfig{}, false
	}
	// The workspace must be a DNS name because each user gets one child host.
	if net.ParseIP(workspace.Hostname()) != nil {
		return paseoConfig{}, false
	}
	bridge.Path = ""
	return paseoConfig{bridge: bridge, token: token, workspace: workspace}, true
}

func paseoOrigin(raw string) *url.URL {
	origin, err := url.Parse(raw)
	if err != nil || origin.Hostname() == "" || origin.User != nil ||
		origin.RawQuery != "" || origin.ForceQuery || origin.Fragment != "" || origin.RawPath != "" ||
		(origin.Path != "" && origin.Path != "/") {
		return nil
	}
	if origin.Scheme == "https" {
		return origin
	}
	host := strings.ToLower(origin.Hostname())
	if origin.Scheme == "http" && (host == "localhost" || strings.HasSuffix(host, ".localhost") || net.ParseIP(host).IsLoopback()) {
		return origin
	}
	return nil
}

func (config paseoConfig) acceptsLaunchURL(raw string) bool {
	launch, err := url.Parse(raw)
	if err != nil || launch.Scheme != config.workspace.Scheme || launch.Port() != config.workspace.Port() ||
		launch.User != nil || launch.RawQuery != "" || launch.ForceQuery ||
		launch.Path != "/__paseo/launch" || launch.RawPath != "" || launch.RawFragment != "" ||
		!paseoLaunchTicket.MatchString(launch.Fragment) {
		return false
	}
	suffix := "." + config.workspace.Hostname()
	label, found := strings.CutSuffix(launch.Hostname(), suffix)
	return found && paseoWorkspaceLabel.MatchString(label)
}

func LaunchPaseo(c *gin.Context) {
	identity, ok := middleware.GetSessionAuthIdentity(c)
	if !ok {
		common.ApiErrorStatus(c, http.StatusUnauthorized, common.NewMessage("a dashboard login session is required"))
		return
	}
	config, enabled := paseoConfiguration()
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
	group := strings.TrimSpace(os.Getenv("MT_PASEO_TOKEN_GROUP"))
	if group != "" {
		ownerGroup, err := model.GetUserGroup(identity.UserID, true)
		if err != nil {
			common.ApiErrorStatus(c, http.StatusInternalServerError, common.NewMessage("Unable to open chat"))
			return
		}
		if !service.GroupInUserUsableGroups(ownerGroup, group) || (group != "auto" && !ratio_setting.ContainsGroupRatio(group)) {
			common.ApiErrorStatus(c, http.StatusForbidden, common.NewMessage("The configured Paseo model group is unavailable."))
			return
		}
	}
	userKey, err := model.GetOrCreatePaseoToken(identity.UserID, group)
	if errors.Is(err, model.ErrPaseoTokenUnavailable) {
		common.ApiErrorStatus(c, http.StatusForbidden, common.NewMessage("Your Paseo API key is unavailable."))
		return
	}
	if err != nil {
		common.ApiErrorStatus(c, http.StatusInternalServerError, common.NewMessage("Unable to open chat"))
		return
	}
	payload, err := common.Marshal(struct {
		UserID   string `json:"user_id"`
		Language string `json:"language"`
		APIKey   string `json:"api_key"`
	}{
		UserID: strconv.Itoa(identity.UserID), Language: paseoLanguage(input.Language),
		APIKey: "sk-" + userKey.GetFullKey(),
	})
	if err != nil {
		common.ApiErrorStatus(c, http.StatusInternalServerError, common.NewMessage("Unable to open chat"))
		return
	}
	resp, err := config.request(c, http.MethodPost, "/internal/launch", nil, payload)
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
		}
		err = common.DecodeJsonBody(io.LimitReader(resp.Body, 4097), &launch)
		if err != nil || len(launch.URL) > 2048 || !config.acceptsLaunchURL(launch.URL) {
			common.ApiErrorStatus(c, http.StatusBadGateway, common.NewMessage("Unable to open chat"))
			return
		}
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

func (config paseoConfig) request(c *gin.Context, method, path string, query url.Values, body []byte) (*http.Response, error) {
	target := *config.bridge
	target.Path = path
	target.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(c.Request.Context(), method, target.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+config.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return paseoHTTPClient.Do(req)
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

func paseoSessionConfiguration(c *gin.Context) (paseoConfig, service.AuthIdentity, bool) {
	identity, ok := middleware.GetSessionAuthIdentity(c)
	if !ok {
		common.ApiErrorStatus(c, http.StatusUnauthorized, common.NewMessage("a dashboard login session is required"))
		return paseoConfig{}, service.AuthIdentity{}, false
	}
	config, enabled := paseoConfiguration()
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
	resp, err := config.request(c, http.MethodGet, "/internal/admin/workspaces", query, nil)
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

func StopPaseoWorkspace(c *gin.Context) {
	config, _, ok := paseoSessionConfiguration(c)
	if !ok {
		return
	}
	id := c.Param("id")
	if !paseoWorkspaceLabel.MatchString(id) {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid workspace ID."))
		return
	}
	resp, err := config.request(c, http.MethodPost, "/internal/admin/workspaces/"+id+"/stop", nil, nil)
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
