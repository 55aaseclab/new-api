package controller

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"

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
	bridge.Path = "/internal/launch"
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
	quota, err := model.GetUserQuota(identity.UserID, true)
	if err != nil {
		common.ApiErrorStatus(c, http.StatusInternalServerError, common.NewMessage("Unable to open chat"))
		return
	}
	if quota <= 0 {
		common.ApiErrorStatus(c, http.StatusForbidden, common.NewMessage("A positive balance is required to open Paseo."))
		return
	}

	payload, err := common.Marshal(struct {
		UserID string `json:"user_id"`
	}{UserID: strconv.Itoa(identity.UserID)})
	if err != nil {
		common.ApiErrorStatus(c, http.StatusInternalServerError, common.NewMessage("Unable to open chat"))
		return
	}
	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, config.bridge.String(), bytes.NewReader(payload))
	if err != nil {
		common.ApiErrorStatus(c, http.StatusInternalServerError, common.NewMessage("Unable to open chat"))
		return
	}
	req.Header.Set("Authorization", "Bearer "+config.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := paseoHTTPClient.Do(req)
	if err != nil {
		common.ApiErrorStatus(c, http.StatusBadGateway, common.NewMessage("Unable to open chat"))
		return
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusConflict:
		common.ApiErrorStatus(c, http.StatusConflict, common.NewMessage("Paseo is stopping. Please try again shortly."))
	case http.StatusTooManyRequests:
		common.ApiErrorStatus(c, http.StatusTooManyRequests, common.NewMessage("You have reached a Paseo usage limit."))
	case http.StatusOK:
		var launch struct {
			URL string `json:"url"`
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
