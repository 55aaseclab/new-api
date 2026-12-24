package service

import (
	"bytes"
	"context"
	"errors"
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
)

var (
	PaseoWorkspaceLabel = regexp.MustCompile(`^p-[0-9a-f]{24}$`)
	paseoLaunchTicket   = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	paseoHTTPClient     = &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
)

type PaseoConfig struct {
	bridge    *url.URL
	token     string
	workspace *url.URL
}

func PaseoConfiguration() (PaseoConfig, bool) {
	bridge := paseoOrigin(os.Getenv("MT_PASEO_BRIDGE_URL"))
	workspace := paseoOrigin(os.Getenv("MT_PASEO_WORKSPACE_ORIGIN"))
	token := os.Getenv("MT_PASEO_BRIDGE_TOKEN")
	if bridge == nil || workspace == nil || len(token) < 32 || strings.ContainsAny(token, " \t\r\n") {
		return PaseoConfig{}, false
	}
	// The workspace must be a DNS name because each user gets one child host.
	if net.ParseIP(workspace.Hostname()) != nil {
		return PaseoConfig{}, false
	}
	bridge.Path = ""
	return PaseoConfig{bridge: bridge, token: token, workspace: workspace}, true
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

func (config PaseoConfig) AcceptsLaunchURL(raw string) bool {
	launch, err := url.Parse(raw)
	if err != nil || launch.Scheme != config.workspace.Scheme || launch.Port() != config.workspace.Port() ||
		launch.User != nil || launch.RawQuery != "" || launch.ForceQuery ||
		launch.Path != "/__paseo/launch" || launch.RawPath != "" || launch.RawFragment != "" ||
		!paseoLaunchTicket.MatchString(launch.Fragment) {
		return false
	}
	suffix := "." + config.workspace.Hostname()
	label, found := strings.CutSuffix(launch.Hostname(), suffix)
	return found && PaseoWorkspaceLabel.MatchString(label)
}

func (config PaseoConfig) Request(ctx context.Context, method, path string, query url.Values, body []byte) (*http.Response, error) {
	target := *config.bridge
	target.Path = path
	target.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, method, target.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+config.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return paseoHTTPClient.Do(req)
}

type PaseoModelIdentity struct {
	WorkspaceID string `json:"workspace_id"`
	PodUID      string `json:"pod_uid"`
	UserID      string `json:"user_id"`
}

var ErrPaseoIdentityRejected = errors.New("Paseo model identity rejected")

// VerifyPaseoModelIdentity authenticates a projected credential on the first
// request and revalidates the server-bound workspace on later WebSocket turns.
func VerifyPaseoModelIdentity(ctx context.Context, token string, binding *PaseoModelIdentity) (PaseoModelIdentity, error) {
	config, ok := PaseoConfiguration()
	if !ok {
		return PaseoModelIdentity{}, ErrPaseoIdentityRejected
	}
	request := struct {
		Token       string `json:"token,omitempty"`
		WorkspaceID string `json:"workspace_id,omitempty"`
		PodUID      string `json:"pod_uid,omitempty"`
	}{Token: token}
	if binding != nil {
		request.WorkspaceID, request.PodUID = binding.WorkspaceID, binding.PodUID
	}
	body, err := common.Marshal(request)
	if err != nil {
		return PaseoModelIdentity{}, err
	}
	response, err := config.Request(ctx, http.MethodPost, "/internal/model/identity", nil, body)
	if err != nil {
		return PaseoModelIdentity{}, err
	}
	defer response.Body.Close()
	if response.StatusCode >= 500 || response.StatusCode == http.StatusTooManyRequests {
		return PaseoModelIdentity{}, errors.New("Paseo identity bridge unavailable")
	}
	if response.StatusCode != http.StatusOK {
		return PaseoModelIdentity{}, ErrPaseoIdentityRejected
	}
	const maxIdentityBytes = 4096
	data, err := io.ReadAll(io.LimitReader(response.Body, maxIdentityBytes+1))
	if err != nil || len(data) > maxIdentityBytes {
		return PaseoModelIdentity{}, errors.New("invalid Paseo identity response")
	}
	var identity PaseoModelIdentity
	if err := common.Unmarshal(data, &identity); err != nil {
		return PaseoModelIdentity{}, errors.New("invalid Paseo identity response")
	}
	userID, err := strconv.Atoi(identity.UserID)
	if err != nil || userID <= 0 || strconv.Itoa(userID) != identity.UserID ||
		!PaseoWorkspaceLabel.MatchString(identity.WorkspaceID) || len(identity.PodUID) == 0 ||
		len(identity.PodUID) > 128 || strings.ContainsAny(identity.PodUID, " \t\r\n") {
		return PaseoModelIdentity{}, errors.New("invalid Paseo identity response")
	}
	if binding != nil && identity != *binding {
		return PaseoModelIdentity{}, ErrPaseoIdentityRejected
	}
	return identity, nil
}
