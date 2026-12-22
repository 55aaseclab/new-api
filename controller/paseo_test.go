package controller

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestLaunchPaseoUsesLiveDashboardSession(t *testing.T) {
	previousDB := model.DB
	previousRedis := common.RedisEnabled
	previousSecret := common.SessionSecret
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() {
		model.DB = previousDB
		common.RedisEnabled = previousRedis
		common.SessionSecret = previousSecret
		sqlDB.Close()
	})
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserSession{}))
	model.DB = db
	common.RedisEnabled = false
	common.SessionSecret = "paseo-synthetic-dashboard-session-secret"

	var access []string
	var userIDs []string
	for index, quota := range []int{100, 200, 0, 200} {
		label := "paseo-synthetic-" + strconv.Itoa(index)
		user := &model.User{
			Username: label, AffCode: label, Password: "unused", Role: common.RoleCommonUser,
			Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1, Quota: quota,
		}
		require.NoError(t, db.Create(user).Error)
		session, err := service.CreateLoginSession(user.Id, "password", "127.0.0.1", "paseo-test")
		require.NoError(t, err)
		userIDs = append(userIDs, strconv.Itoa(user.Id))
		access = append(access, session.AccessToken)
		if index == 3 {
			require.NoError(t, db.Model(user).Update("status", common.UserStatusDisabled).Error)
		}
	}

	const token = "paseo-synthetic-test-bridge-bearer-value"
	const path = "/api/paseo/launch"
	actions := make(chan string, 1)
	received := make(chan string, 1)
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/internal/launch", r.URL.Path)
		assert.Equal(t, "Bearer "+token, r.Header.Get("Authorization"))
		var payload struct {
			UserID string `json:"user_id"`
		}
		assert.NoError(t, common.DecodeJsonBody(r.Body, &payload))
		var action string
		select {
		case action = <-actions:
		default:
			t.Error("unexpected request to provisioner")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		received <- payload.UserID
		switch action {
		case "success":
			w.Write([]byte(`{"url":"https://p-0123456789abcdef01234567.workspaces.example.test/__paseo/launch#` + strings.Repeat("a", 43) + `"}`))
		case "foreign origin":
			w.Write([]byte(`{"url":"https://workspaces.example.test.evil.test/__paseo/launch#` + strings.Repeat("a", 43) + `"}`))
		case "limit":
			w.WriteHeader(http.StatusTooManyRequests)
		case "redirect":
			http.Redirect(w, r, "/should-not-redirect", http.StatusTemporaryRedirect)
		}
	}))
	defer bridge.Close()
	t.Setenv("MT_PASEO_BRIDGE_URL", bridge.URL)
	t.Setenv("MT_PASEO_BRIDGE_TOKEN", token)
	t.Setenv("MT_PASEO_WORKSPACE_ORIGIN", "https://workspaces.example.test")

	router := gin.New()
	router.POST(path, middleware.DisableCache(), middleware.UserAuth(), LaunchPaseo)
	for _, tc := range []struct {
		name     string
		access   string
		action   string
		expected int
		user     string
	}{
		{name: "anonymous", expected: http.StatusUnauthorized},
		{name: "inactive", access: access[3], expected: http.StatusUnauthorized},
		{name: "zero balance", access: access[2], expected: http.StatusForbidden},
		{name: "first owner", access: access[0], action: "success", expected: http.StatusOK, user: userIDs[0]},
		{name: "second owner", access: access[1], action: "success", expected: http.StatusOK, user: userIDs[1]},
		{name: "foreign origin", access: access[0], action: "foreign origin", expected: http.StatusBadGateway, user: userIDs[0]},
		{name: "redirect", access: access[0], action: "redirect", expected: http.StatusBadGateway, user: userIDs[0]},
		{name: "limit", access: access[0], action: "limit", expected: http.StatusTooManyRequests, user: userIDs[0]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.action != "" {
				select {
				case actions <- tc.action:
				default:
					t.Fatal("previous expected provisioner request did not arrive")
				}
			}
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"user_id":"99999"}`))
			if tc.access != "" {
				req.Header.Set("Authorization", "Bearer "+tc.access)
			}
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, req)
			require.Equal(t, tc.expected, recorder.Code, recorder.Body.String())
			assert.Contains(t, recorder.Header().Get("Cache-Control"), "no-store")
			assert.NotContains(t, recorder.Body.String(), token)
			if tc.user != "" {
				select {
				case id := <-received:
					assert.Equal(t, tc.user, id)
				default:
					t.Error("expected the bridge to receive the authenticated user ID")
				}
			}
			if tc.expected == http.StatusOK {
				assert.Contains(t, recorder.Body.String(), "/__paseo/launch#")
			} else {
				assert.NotContains(t, recorder.Body.String(), "/__paseo/launch#")
			}
		})
	}
}

func TestPaseoLaunchURLPolicy(t *testing.T) {
	ticket := strings.Repeat("a", 43)
	t.Setenv("MT_PASEO_BRIDGE_URL", "http://127.0.0.1:8765")
	t.Setenv("MT_PASEO_BRIDGE_TOKEN", strings.Repeat("t", 32))
	t.Setenv("MT_PASEO_WORKSPACE_ORIGIN", "http://localhost:8765")
	config, enabled := paseoConfiguration()
	require.True(t, enabled)
	const validHost = "http://p-0123456789abcdef01234567.localhost:8765"
	assert.True(t, config.acceptsLaunchURL(validHost+"/__paseo/launch#"+ticket))
	for _, invalid := range []string{
		"http://localhost:8765/__paseo/launch#" + ticket,
		"http://p-0123456789abcdef01234567.localhost:9999/__paseo/launch#" + ticket,
		"http://p-0123456789abcdef01234567.localhost.evil.test:8765/__paseo/launch#" + ticket,
		validHost + "/__paseo/launch?secret=1#" + ticket,
		validHost + "/__paseo/launch",
		validHost + "/__paseo/launch#invalid",
	} {
		assert.False(t, config.acceptsLaunchURL(invalid), invalid)
	}
	t.Setenv("MT_PASEO_BRIDGE_URL", "http://bridge.example.test")
	_, enabled = paseoConfiguration()
	assert.False(t, enabled)

	t.Setenv("MT_PASEO_BRIDGE_URL", "http://bridge.paseo.localhost:8765")
	t.Setenv("MT_PASEO_WORKSPACE_ORIGIN", "http://workspaces.paseo.localhost:8765")
	config, enabled = paseoConfiguration()
	require.True(t, enabled)
	const sameSiteHost = "http://p-0123456789abcdef01234567.workspaces.paseo.localhost:8765"
	assert.True(t, config.acceptsLaunchURL(sameSiteHost+"/__paseo/launch#"+ticket))
	assert.False(t, config.acceptsLaunchURL(validHost+"/__paseo/launch#"+ticket))

	t.Setenv("MT_PASEO_WORKSPACE_ORIGIN", "http://workspaces.paseo.localhost.example.test:8765")
	_, enabled = paseoConfiguration()
	assert.False(t, enabled)
}
