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
	previousLogDB := model.LOG_DB
	previousRedis := common.RedisEnabled
	previousSecret := common.SessionSecret
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() {
		model.DB = previousDB
		model.LOG_DB = previousLogDB
		common.RedisEnabled = previousRedis
		common.SessionSecret = previousSecret
		sqlDB.Close()
	})
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserSession{}, &model.Token{}, &model.AuditLog{}))
	model.DB = db
	model.LOG_DB = db
	common.RedisEnabled = false
	common.SessionSecret = "paseo-synthetic-dashboard-session-secret"

	var access []string
	var userIDs, sessionIDs []string
	for index, quota := range []int{100, 200, 0, 200, 200} {
		label := "paseo-synthetic-" + strconv.Itoa(index)
		user := &model.User{
			Username: label, AffCode: label, Password: "unused", Role: common.RoleCommonUser,
			Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1, Quota: quota,
		}
		if index == 4 {
			user.Role = common.RoleAdminUser
		}
		require.NoError(t, db.Create(user).Error)
		session, err := service.CreateLoginSession(user.Id, "password", "127.0.0.1", "paseo-test")
		require.NoError(t, err)
		userIDs = append(userIDs, strconv.Itoa(user.Id))
		access = append(access, session.AccessToken)
		sessionIDs = append(sessionIDs, session.Session.SID)
		if index == 3 {
			require.NoError(t, db.Model(user).Update("status", common.UserStatusDisabled).Error)
		}
	}

	const token = "paseo-synthetic-test-bridge-bearer-value"
	const path = "/api/paseo/launch"
	const workspaceID = "p-0123456789abcdef01234567"
	const bridgeStopPath = "/internal/admin/workspaces/" + workspaceID + "/stop"
	actions := make(chan string, 1)
	stopRequests := make(chan struct{}, 1)
	inventoryRequests := make(chan string, 1)
	instanceRequests := make(chan struct{}, 1)
	type launchPayload struct {
		UserID          string `json:"user_id"`
		APIKey          string `json:"api_key"`
		Language        string `json:"language"`
		PortalSessionID string `json:"portal_session_id"`
	}
	received := make(chan launchPayload, 1)
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer "+token, r.Header.Get("Authorization"))
		if r.URL.Path == bridgeStopPath {
			assert.Equal(t, http.MethodPost, r.Method)
			stopRequests <- struct{}{}
			w.Write([]byte(`{"ok":true}`))
			return
		}
		if r.URL.Path == "/internal/admin/instances" {
			assert.Equal(t, http.MethodGet, r.Method)
			assert.Empty(t, r.URL.RawQuery)
			instanceRequests <- struct{}{}
			w.Write([]byte(`{"instances":[{"name":"office-test","status":"online","role":"worker","sync":"partial","cpu_usage_millicores":0.875,"storage_used_bytes":null,"storage_capacity_bytes":321,"reported_at":1797980400,"sampled_at":1797980390,"address":"internal-only"}]}`))
			return
		}
		if r.URL.Path == "/internal/admin/workspaces" {
			assert.Equal(t, http.MethodGet, r.Method)
			inventoryRequests <- r.URL.RawQuery
			w.Write([]byte(`{
				"workspaces": [
					{
						"id": "p-0123456789abcdef01234567", "user_id": "2", "state": "ready",
						"node_name": "worker-01", "pod_ip": "192.0.2.10",
						"started_at": 91, "last_active_at": 121,
						"containers": [
							{
								"name": "paseo", "state": "running", "cpu_limit": "500m",
								"cpu_usage_millicores": 23.375, "memory_used_bytes": 255,
								"password": "internal-only"
							},
							{
								"name": "provider-executor", "state": "waiting",
								"cpu_usage_millicores": 0.878, "last_exit_reason": "OOMKilled"
							}
						],
						"storage_limit": "5Gi", "storage_used_bytes": 42, "remainingSeconds": 60,
						"api_key": "unexpected-credential-from-upstream"
					},
					{
						"id": "p-fedcba9876543210fedcba98", "user_id": "10", "state": "stopped",
						"storage_used_bytes": 0, "storage_sampled_at": 1797980400
					}
				],
				"limits": {"maxRunning": 2, "maxWorkspaces": 8}
			}`))
			return
		}
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/internal/launch", r.URL.Path)
		var payload launchPayload
		assert.NoError(t, common.DecodeJsonBody(r.Body, &payload))
		var action string
		select {
		case action = <-actions:
		default:
			t.Error("unexpected request to provisioner")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		received <- payload
		switch action {
		case "success":
			w.Write([]byte(`{"url":"https://p-0123456789abcdef01234567.workspaces.example.test/__paseo/launch#` + strings.Repeat("a", 43) + `","startup_handoff":true}`))
		case "ready":
			w.Write([]byte(`{"url":"https://p-0123456789abcdef01234567.workspaces.example.test/__paseo/launch#` + strings.Repeat("a", 43) + `","startup_handoff":true,"ready_entry":true}`))
		case "foreign origin":
			w.Write([]byte(`{"url":"https://workspaces.example.test.evil.test/__paseo/launch#` + strings.Repeat("a", 43) + `"}`))
		case "stopping":
			w.WriteHeader(http.StatusConflict)
		case "redirect":
			http.Redirect(w, r, "/should-not-redirect", http.StatusTemporaryRedirect)
		}
	}))
	defer bridge.Close()
	t.Setenv("MT_PASEO_BRIDGE_URL", bridge.URL)
	t.Setenv("MT_PASEO_BRIDGE_TOKEN", token)
	t.Setenv("MT_PASEO_WORKSPACE_ORIGIN", "https://workspaces.example.test")
	t.Setenv("MT_PASEO_TOKEN_GROUP", "retired-fixed-group")

	router := gin.New()
	const adminPath = "/api/paseo/admin/workspaces"
	const inventoryPath = "/api/paseo/workspaces"
	const instancesPath = "/api/paseo/admin/instances"
	router.POST(path, middleware.DisableCache(), middleware.UserAuth(), LaunchPaseo)
	router.GET(inventoryPath, middleware.DisableCache(), middleware.UserAuth(), ListPaseoWorkspaces)
	router.GET(adminPath, middleware.DisableCache(), middleware.AdminAuth(), ListPaseoWorkspaces)
	router.GET(instancesPath, middleware.DisableCache(), middleware.AdminAuth(), ListPaseoInstances)
	router.POST(adminPath+"/:id/stop", middleware.DisableCache(), middleware.AdminAuth(), StopPaseoWorkspace)
	for _, tc := range []struct {
		name     string
		access   string
		action   string
		expected int
		user     string
		sid      string
	}{
		{name: "anonymous", expected: http.StatusUnauthorized},
		{name: "inactive", access: access[3], expected: http.StatusUnauthorized},
		{name: "zero balance", access: access[2], action: "success", expected: http.StatusOK, user: userIDs[2], sid: sessionIDs[2]},
		{name: "first owner", access: access[0], action: "ready", expected: http.StatusOK, user: userIDs[0], sid: sessionIDs[0]},
		{name: "second owner", access: access[1], action: "success", expected: http.StatusOK, user: userIDs[1], sid: sessionIDs[1]},
		{name: "foreign origin", access: access[0], action: "foreign origin", expected: http.StatusBadGateway, user: userIDs[0], sid: sessionIDs[0]},
		{name: "redirect", access: access[0], action: "redirect", expected: http.StatusBadGateway, user: userIDs[0], sid: sessionIDs[0]},
		{name: "stopping", access: access[0], action: "stopping", expected: http.StatusConflict, user: userIDs[0], sid: sessionIDs[0]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.action != "" {
				select {
				case actions <- tc.action:
				default:
					t.Fatal("previous expected provisioner request did not arrive")
				}
			}
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"user_id":"99999","language":"zhCN","portal_session_id":"client-supplied"}`))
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
				case payload := <-received:
					assert.Equal(t, tc.user, payload.UserID)
					assert.Equal(t, "zh-CN", payload.Language)
					assert.Equal(t, tc.sid, payload.PortalSessionID)
					assert.Empty(t, payload.APIKey)
				default:
					t.Error("expected the bridge to receive the authenticated user ID")
				}
			}
			if tc.expected == http.StatusOK {
				assert.Contains(t, recorder.Body.String(), "/__paseo/launch#")
				assert.Contains(t, recorder.Body.String(), `"startup_handoff":true`)
				assert.Equal(t, tc.action == "ready", strings.Contains(recorder.Body.String(), `"ready_entry":true`))
				assert.NotContains(t, recorder.Body.String(), tc.sid)
			} else {
				assert.NotContains(t, recorder.Body.String(), "/__paseo/launch#")
			}
		})
	}
	var count int64
	require.NoError(t, db.Model(&model.Token{}).Count(&count).Error)
	assert.Zero(t, count)

	for _, tc := range []struct {
		token string
		want  int
	}{
		{"", http.StatusUnauthorized},
		{access[0], http.StatusForbidden},
		{access[4], http.StatusOK},
	} {
		req := httptest.NewRequest(http.MethodGet, adminPath, nil)
		req.Header.Set("Authorization", "Bearer "+tc.token)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		assert.Equal(t, tc.want, recorder.Code, recorder.Body.String())
		if tc.want == http.StatusOK {
			assert.Empty(t, <-inventoryRequests)
			assert.Contains(t, recorder.Body.String(), "p-0123456789abcdef01234567")
			assert.NotContains(t, recorder.Body.String(), "unexpected-credential-from-upstream")
			assert.Contains(t, recorder.Body.String(), `"started_at":91`)
			assert.Contains(t, recorder.Body.String(), `"last_active_at":121`)
			assert.Contains(t, recorder.Body.String(), `"name":"provider-executor"`)
			assert.Contains(t, recorder.Body.String(), `"last_exit_reason":"OOMKilled"`)
			assert.Contains(t, recorder.Body.String(), `"cpu_limit":"500m"`)
			assert.Contains(t, recorder.Body.String(), `"cpu_usage_millicores":23.375`)
			assert.Contains(t, recorder.Body.String(), `"cpu_usage_millicores":0.878`)
			assert.Contains(t, recorder.Body.String(), `"memory_used_bytes":255`)
			assert.Contains(t, recorder.Body.String(), `"storage_used_bytes":42`)
			var inventory struct {
				Data struct {
					Workspaces []map[string]any `json:"workspaces"`
				} `json:"data"`
			}
			require.NoError(t, common.UnmarshalJsonStr(recorder.Body.String(), &inventory))
			require.Len(t, inventory.Data.Workspaces, 2)
			assert.Equal(t, "worker-01", inventory.Data.Workspaces[0]["node_name"])
			assert.Equal(t, "192.0.2.10", inventory.Data.Workspaces[0]["pod_ip"])
			assert.NotContains(t, inventory.Data.Workspaces[1], "node_name")
			assert.NotContains(t, inventory.Data.Workspaces[1], "pod_ip")
			assert.NotContains(t, inventory.Data.Workspaces[0], "storage_sampled_at")
			assert.EqualValues(t, 0, inventory.Data.Workspaces[1]["storage_used_bytes"])
			assert.EqualValues(t, 1797980400, inventory.Data.Workspaces[1]["storage_sampled_at"])
			assert.NotContains(t, recorder.Body.String(), "internal-only")
			assert.NotContains(t, recorder.Body.String(), "remainingSeconds")
			assert.NotContains(t, recorder.Body.String(), "limits")
		}
	}

	for _, tc := range []struct {
		name   string
		token  string
		want   int
		query  string
		owners []string
	}{
		{name: "anonymous", want: http.StatusUnauthorized},
		{name: "disabled", token: access[3], want: http.StatusUnauthorized},
		{name: "no workspace", token: access[0], want: http.StatusOK, query: "user_id=" + userIDs[0], owners: []string{}},
		{name: "ordinary account", token: access[1], want: http.StatusOK, query: "user_id=" + userIDs[1], owners: []string{userIDs[1]}},
		{name: "admin", token: access[4], want: http.StatusOK, owners: []string{userIDs[1], "10"}},
	} {
		t.Run("workspace inventory "+tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, inventoryPath+"?user_id=10", nil)
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, req)
			require.Equal(t, tc.want, recorder.Code, recorder.Body.String())
			assert.Contains(t, recorder.Header().Get("Cache-Control"), "no-store")
			select {
			case query := <-inventoryRequests:
				assert.Equal(t, http.StatusOK, tc.want)
				assert.Equal(t, tc.query, query)
			default:
				assert.NotEqual(t, http.StatusOK, tc.want)
			}
			if tc.want == http.StatusOK {
				var result struct {
					Data paseoWorkspaceListing `json:"data"`
				}
				require.NoError(t, common.UnmarshalJsonStr(recorder.Body.String(), &result))
				require.NotNil(t, result.Data.Workspaces)
				owners := make([]string, 0, len(result.Data.Workspaces))
				for _, workspace := range result.Data.Workspaces {
					owners = append(owners, workspace.UserID)
				}
				assert.Equal(t, tc.owners, owners)
				if tc.query == "user_id="+userIDs[1] {
					assert.Contains(t, recorder.Body.String(), `"node_name":"worker-01"`)
					assert.Contains(t, recorder.Body.String(), `"pod_ip":"192.0.2.10"`)
				}
				if len(tc.owners) == 0 {
					assert.NotContains(t, recorder.Body.String(), "worker-01")
					assert.NotContains(t, recorder.Body.String(), "192.0.2.10")
				}
			}
		})
	}

	for _, tc := range []struct {
		name  string
		token string
		want  int
	}{
		{name: "anonymous", want: http.StatusUnauthorized},
		{name: "non-admin", token: access[0], want: http.StatusForbidden},
		{name: "admin", token: access[4], want: http.StatusOK},
	} {
		t.Run("instance inventory "+tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, instancesPath+"?user_id=10", nil)
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, req)
			require.Equal(t, tc.want, recorder.Code, recorder.Body.String())
			assert.Contains(t, recorder.Header().Get("Cache-Control"), "no-store")
			select {
			case <-instanceRequests:
				assert.Equal(t, http.StatusOK, tc.want)
			default:
				assert.NotEqual(t, http.StatusOK, tc.want)
			}
			if tc.want == http.StatusOK {
				body := recorder.Body.String()
				assert.Contains(t, body, `"name":"office-test"`)
				assert.Contains(t, body, `"cpu_usage_millicores":0.875`)
				assert.Contains(t, body, `"storage_used_bytes":null`)
				assert.Contains(t, body, `"storage_capacity_bytes":321`)
				assert.Contains(t, body, `"sampled_at":1797980390`)
				assert.NotContains(t, body, "internal-only")
			}
		})
	}

	for _, tc := range []struct {
		name  string
		id    string
		token string
		want  int
	}{
		{name: "anonymous", id: workspaceID, want: http.StatusUnauthorized},
		{name: "non-admin", id: workspaceID, token: access[0], want: http.StatusForbidden},
		{name: "invalid ID", id: "other", token: access[4], want: http.StatusBadRequest},
		{name: "admin", id: workspaceID, token: access[4], want: http.StatusOK},
	} {
		t.Run("stop workspace "+tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, adminPath+"/"+tc.id+"/stop", nil)
			req.Header.Set("Authorization", "Bearer "+tc.token)
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, req)
			require.Equal(t, tc.want, recorder.Code, recorder.Body.String())
			select {
			case <-stopRequests:
				assert.Equal(t, http.StatusOK, tc.want)
			default:
				assert.NotEqual(t, http.StatusOK, tc.want)
			}
		})
	}
	var audit model.AuditLog
	require.NoError(t, db.Where("action = ?", "paseo.workspace.stop").First(&audit).Error)
	assert.Equal(t, userIDs[4], strconv.Itoa(audit.UserId))
	assert.Equal(t, common.RoleAdminUser, audit.ActorRole)
	assert.True(t, audit.Success)
	auditJSON, err := common.Marshal(audit)
	require.NoError(t, err)
	assert.Contains(t, string(auditJSON), workspaceID)
	assert.NotContains(t, string(auditJSON), token)
}

func TestPaseoLanguage(t *testing.T) {
	for input, expected := range map[string]string{
		"zhCN": "zh-CN", "zhTW": "zh-TW", "zh-CN": "zh-CN", "zh-TW": "zh-TW",
		"en": "en", "fr": "fr", "ru": "ru", "ja": "ja", "vi": "vi", "unknown": "en",
	} {
		assert.Equal(t, expected, paseoLanguage(input), "language %q", input)
	}
}

func TestPaseoLaunchURLPolicy(t *testing.T) {
	ticket := strings.Repeat("a", 43)
	t.Setenv("MT_PASEO_BRIDGE_URL", "http://127.0.0.1:8765")
	t.Setenv("MT_PASEO_BRIDGE_TOKEN", strings.Repeat("t", 32))
	t.Setenv("MT_PASEO_WORKSPACE_ORIGIN", "http://localhost:8765")
	config, enabled := service.PaseoConfiguration()
	require.True(t, enabled)
	const validHost = "http://p-0123456789abcdef01234567.localhost:8765"
	assert.True(t, config.AcceptsLaunchURL(validHost+"/__paseo/launch#"+ticket))
	for _, invalid := range []string{
		"http://localhost:8765/__paseo/launch#" + ticket,
		"http://p-0123456789abcdef01234567.localhost:9999/__paseo/launch#" + ticket,
		"http://p-0123456789abcdef01234567.localhost.evil.test:8765/__paseo/launch#" + ticket,
		validHost + "/__paseo/launch?secret=1#" + ticket,
		validHost + "/__paseo/launch",
		validHost + "/__paseo/launch#invalid",
	} {
		assert.False(t, config.AcceptsLaunchURL(invalid), invalid)
	}
	t.Setenv("MT_PASEO_BRIDGE_URL", "http://bridge.example.test")
	_, enabled = service.PaseoConfiguration()
	assert.False(t, enabled)

	t.Setenv("MT_PASEO_BRIDGE_URL", "http://bridge.paseo.localhost:8765")
	t.Setenv("MT_PASEO_WORKSPACE_ORIGIN", "http://workspaces.paseo.localhost:8765")
	config, enabled = service.PaseoConfiguration()
	require.True(t, enabled)
	const sameSiteHost = "http://p-0123456789abcdef01234567.workspaces.paseo.localhost:8765"
	assert.True(t, config.AcceptsLaunchURL(sameSiteHost+"/__paseo/launch#"+ticket))
	assert.False(t, config.AcceptsLaunchURL(validHost+"/__paseo/launch#"+ticket))

	t.Setenv("MT_PASEO_WORKSPACE_ORIGIN", "http://workspaces.paseo.localhost.example.test:8765")
	_, enabled = service.PaseoConfiguration()
	assert.False(t, enabled)
}
