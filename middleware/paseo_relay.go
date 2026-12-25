package middleware

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type paseoModelIdentityKey struct{}

const (
	PaseoSpeechModel = "cosyvoice3"
	PaseoSpeechGroup = "audio"
)

var paseoSpeechTaskPath = regexp.MustCompile(`^/v1/tasks/task_[A-Za-z0-9]{32}$`)
var paseoSpeechAudioPath = regexp.MustCompile(`^/v1/tasks/task_[A-Za-z0-9]{32}/artifacts/audio/content$`)

func IsPaseoModelContext(ctx context.Context) bool {
	_, ok := ctx.Value(paseoModelIdentityKey{}).(service.PaseoModelIdentity)
	return ok
}

// BindPaseoModelContext copies a verified handshake identity to a synthetic
// request while preserving that request's cancellation and deadline.
func BindPaseoModelContext(ctx, handshake context.Context) context.Context {
	if identity, ok := handshake.Value(paseoModelIdentityKey{}).(service.PaseoModelIdentity); ok {
		return context.WithValue(ctx, paseoModelIdentityKey{}, identity)
	}
	return ctx
}

func paseoModelRoute(request *http.Request) bool {
	if request.URL.RawPath != "" {
		return false
	}
	if paseoSpeechRoute(request) {
		return true
	}
	switch request.Method {
	case http.MethodGet:
		switch request.URL.Path {
		case "/v1/responses", "/v1/models":
			return true
		}
		for _, prefix := range []string{"/v1/models/", "/v1/responses/"} {
			if segment, ok := strings.CutPrefix(request.URL.Path, prefix); ok {
				return segment != "" && segment != "." && segment != ".." && !strings.Contains(segment, "/")
			}
		}
	case http.MethodPost:
		switch request.URL.Path {
		case "/v1/responses", "/v1/responses/compact", "/v1/alpha/search",
			"/v1/chat/completions", "/v1/messages", "/v1/messages/count_tokens",
			"/v1/images/generations", "/v1/images/edits":
			return true
		}
	}
	return false
}

func paseoSpeechRoute(request *http.Request) bool {
	path := request.URL.Path
	switch request.Method {
	case http.MethodPost:
		return path == "/v1/tasks/"+PaseoSpeechModel
	case http.MethodGet:
		return path == "/v1/models/"+PaseoSpeechModel ||
			paseoSpeechTaskPath.MatchString(path) || paseoSpeechAudioPath.MatchString(path)
	case http.MethodHead:
		return paseoSpeechAudioPath.MatchString(path)
	default:
		return false
	}
}

func hasPaseoWorkspaceAuthorization(request *http.Request) bool {
	for _, value := range request.Header.Values("Authorization") {
		fields := strings.Fields(value)
		if len(fields) > 0 && strings.EqualFold(fields[0], "Paseo-Workspace") {
			return true
		}
	}
	return false
}

func authenticatePaseoRelay(c *gin.Context) bool {
	ctx := c.Request.Context()
	active, recheck := ctx.Value(paseoModelIdentityKey{}).(service.PaseoModelIdentity)
	authorization := c.Request.Header.Values("Authorization")
	var token string
	if !recheck {
		if !hasPaseoWorkspaceAuthorization(c.Request) {
			return false
		}
		hdr := strings.Fields(c.GetHeader("Authorization"))
		if len(authorization) != 1 || len(hdr) != 2 || len(hdr[1]) > 8192 || strings.Contains(hdr[1], ",") {
			abortPaseoRelay(c, http.StatusUnauthorized)
			return true
		}
		token = hdr[1]
	}
	if !paseoModelRoute(c.Request) {
		abortPaseoRelay(c, http.StatusForbidden)
		return true
	}
	var binding *service.PaseoModelIdentity
	if recheck {
		binding = &active
	}
	identity, err := service.VerifyPaseoModelIdentity(ctx, token, binding)
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, service.ErrPaseoIdentityRejected) {
			status = http.StatusUnauthorized
		}
		abortPaseoRelay(c, status)
		return true
	}

	userID, _ := strconv.Atoi(identity.UserID)
	owner := loadRelayUserContext(c, userID)
	if owner == nil {
		return true
	}
	group := "auto"
	if paseoSpeechRoute(c.Request) {
		if !service.IsUserSelectableGroup(owner.Group, PaseoSpeechGroup) {
			abortPaseoRelay(c, http.StatusForbidden)
			return true
		}
		group = PaseoSpeechGroup
	}
	accounting, err := model.PaseoAccountingToken(userID)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, model.ErrPaseoTokenUnavailable) || errors.Is(err, gorm.ErrRecordNotFound) {
			status = http.StatusForbidden
		}
		abortPaseoRelay(c, status)
		return true
	}
	// Ordinary workspace traffic inherits Auto. Speech uses the owner's audio group.
	accounting.Group = group
	accounting.AutoGroups = ""
	common.SetContextKey(c, constant.ContextKeyUsingGroup, accounting.Group)
	if err := SetupContextForToken(c, accounting); err != nil {
		return true
	}

	// Forward protocol metadata only. Workspace identity and accounting data
	// stay in trusted context and never enter provider headers.
	for _, header := range []string{"Authorization", "X-Api-Key", "X-Goog-Api-Key", "Mj-Api-Secret", "Cookie", "Proxy-Authorization"} {
		c.Request.Header.Del(header)
	}
	// Preserve a non-credential WebSocket subprotocol if the client offered one.
	protocols := strings.Split(strings.Join(c.Request.Header.Values("Sec-WebSocket-Protocol"), ","), ",")
	c.Request.Header.Del("Sec-WebSocket-Protocol")
	for _, protocol := range protocols {
		protocol = strings.TrimSpace(protocol)
		if protocol != "" && !strings.HasPrefix(protocol, "openai-insecure-api-key.") {
			c.Request.Header.Add("Sec-WebSocket-Protocol", protocol)
		}
	}
	query := c.Request.URL.Query()
	if query.Has("key") {
		query.Del("key")
		c.Request.URL.RawQuery = query.Encode()
	}
	c.Request = c.Request.WithContext(context.WithValue(ctx, paseoModelIdentityKey{}, identity))
	c.Next()
	return true
}

func abortPaseoRelay(c *gin.Context, status int) {
	message := "Paseo is unavailable."
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		message = "Paseo workspace authorization failed"
	}
	abortWithOpenAiMessage(c, status, common.TranslateMessage(c, message))
}
