package router

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/plugins"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestListModelsSupportsOpenAIAndGeminiAuthentication(t *testing.T) {
	setupRelayRouterTestDB(t)

	user := model.User{
		Username: "models-user",
		Status:   common.UserStatusEnabled,
		Group:    "default",
		Quota:    100,
	}
	require.NoError(t, model.DB.Create(&user).Error)
	require.NoError(t, model.DB.Create(&model.Token{
		UserId:         user.Id,
		Key:            "modelstestkey",
		Status:         common.TokenStatusEnabled,
		ExpiredTime:    -1,
		UnlimitedQuota: true,
	}).Error)

	engine := gin.New()
	SetRelayRouter(engine)

	tests := []struct {
		name           string
		path           string
		headerName     string
		expectedObject string
		expectedField  string
	}{
		{
			name:           "OpenAI bearer token",
			path:           "/v1/models",
			headerName:     "Authorization",
			expectedObject: "list",
			expectedField:  "data",
		},
		{
			name:          "Gemini API key header",
			path:          "/v1/models",
			headerName:    "x-goog-api-key",
			expectedField: "models",
		},
		{
			name:          "Gemini API key query",
			path:          "/v1/models?key=modelstestkey",
			expectedField: "models",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, test.path, nil)
			if test.headerName != "" {
				value := "modelstestkey"
				if test.headerName == "Authorization" {
					value = "Bearer " + value
				}
				request.Header.Set(test.headerName, value)
			}

			engine.ServeHTTP(recorder, request)

			require.Equal(t, http.StatusOK, recorder.Code)
			var payload map[string]any
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
			assert.Contains(t, payload, test.expectedField)
			assert.NotContains(t, payload, "error")
			if test.expectedObject != "" {
				assert.Equal(t, test.expectedObject, payload["object"])
			}
		})
	}
}

func TestWorkspaceAnthropicCatalogUsesPermittedAutoGroups(t *testing.T) {
	setupRelayRouterTestDB(t)
	require.NoError(t, i18n.Init())
	require.NoError(t, model.DB.AutoMigrate(&model.Channel{}))
	autoGroups := setting.AutoGroups2JsonString()
	usableGroups := setting.UserUsableGroups2JSONString()
	groupRatios := ratio_setting.GroupRatio2JSONString()
	defaultAuto := setting.DefaultUseAutoGroup
	selfUse := operation_setting.SelfUseModeEnabled
	t.Cleanup(func() {
		require.NoError(t, setting.UpdateAutoGroupsByJsonString(autoGroups))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(usableGroups))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(groupRatios))
		setting.DefaultUseAutoGroup = defaultAuto
		operation_setting.SelfUseModeEnabled = selfUse
	})
	require.NoError(t, setting.UpdateAutoGroupsByJsonString(`["gpt","claude-cyber","restricted"]`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"gpt":"GPT","claude-cyber":"Claude"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"gpt":1,"claude-cyber":1,"restricted":1}`))
	setting.DefaultUseAutoGroup = false
	operation_setting.SelfUseModeEnabled = true
	t.Setenv("MT_PASEO_TOKEN_GROUP", "default")

	const claudeModel = "claude-opus-5-6"
	const haikuModel = "claude-haiku-test"
	const openAIModel = "gpt-sol-test"
	const imageModel = "gpt-image-test"
	const restrictedModel = "claude-restricted-test"
	user := model.User{Username: "paseo-catalog-user", Status: common.UserStatusEnabled, Group: "default", Quota: 100}
	require.NoError(t, model.DB.Create(&user).Error)
	require.NoError(t, model.DB.Create(&model.Token{
		UserId: user.Id, Key: "ordinarycatalogkey", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true,
	}).Error)
	require.NoError(t, model.DB.Create(&[]model.Ability{
		{Group: "default", Model: openAIModel, ChannelId: 1, Enabled: true},
		{Group: "gpt", Model: openAIModel, ChannelId: 1, Enabled: true},
		{Group: "gpt", Model: imageModel, ChannelId: 1, Enabled: true},
		{Group: "claude-cyber", Model: claudeModel, ChannelId: 1, Enabled: true},
		{Group: "claude-cyber", Model: haikuModel, ChannelId: 1, Enabled: true},
		{Group: "restricted", Model: restrictedModel, ChannelId: 1, Enabled: true},
	}).Error)
	bridgeToken := strings.Repeat("b", 32)
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/internal/model/identity", r.URL.Path)
		assert.Equal(t, "Bearer "+bridgeToken, r.Header.Get("Authorization"))
		fmt.Fprintf(w, `{"workspace_id":"p-0123456789abcdef01234567","pod_uid":"synthetic-pod-uid","user_id":"%d"}`, user.Id)
	}))
	t.Cleanup(bridge.Close)
	t.Setenv("MT_PASEO_BRIDGE_URL", bridge.URL)
	t.Setenv("MT_PASEO_BRIDGE_TOKEN", bridgeToken)
	t.Setenv("MT_PASEO_WORKSPACE_ORIGIN", "https://workspaces.example.test")
	engine := gin.New()
	SetRelayRouter(engine)

	get := func(path string, workspace, anthropic bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if workspace {
			req.Header.Set("Authorization", "Paseo-Workspace synthetic-workload-token")
		} else {
			req.Header.Set("X-Api-Key", "ordinarycatalogkey")
		}
		if anthropic {
			req.Header.Set("Anthropic-Version", "2023-06-01")
		}
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, req)
		return response
	}
	response := get("/v1/models", true, true)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var catalog struct {
		Data    []dto.AnthropicModel `json:"data"`
		FirstID string               `json:"first_id"`
		LastID  string               `json:"last_id"`
		HasMore *bool                `json:"has_more"`
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &catalog))
	require.NotNil(t, catalog.HasMore)
	assert.False(t, *catalog.HasMore)
	require.Len(t, catalog.Data, 2)
	assert.Equal(t, catalog.Data[0].ID, catalog.FirstID)
	assert.Equal(t, catalog.Data[1].ID, catalog.LastID)
	assert.ElementsMatch(t, []string{claudeModel, haikuModel}, []string{catalog.FirstID, catalog.LastID})
	for _, listed := range catalog.Data {
		assert.Equal(t, "model", listed.Type)
		assert.Equal(t, listed.ID, listed.DisplayName)
		assert.NotEmpty(t, listed.CreatedAt)
	}

	response = get("/v1/models/"+claudeModel, true, true)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var single dto.AnthropicModel
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &single))
	assert.Equal(t, claudeModel, single.ID)
	for _, unavailable := range []string{openAIModel, restrictedModel} {
		response = get("/v1/models/"+unavailable, true, true)
		assert.Equal(t, http.StatusNotFound, response.Code, response.Body.String())
		assert.Contains(t, response.Body.String(), `"type":"not_found_error"`)
	}

	response = get("/v1/models", true, false)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), imageModel)
	assert.Contains(t, response.Body.String(), openAIModel)
	assert.Contains(t, response.Body.String(), claudeModel)
	assert.NotContains(t, response.Body.String(), restrictedModel)
	response = get("/v1/models", false, true)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), openAIModel)
	assert.NotContains(t, response.Body.String(), claudeModel)
}

func TestGeminiRelayHandsLongRunningPredictionToPluginRoute(t *testing.T) {
	setupRelayRouterTestDB(t)
	require.NoError(t, i18n.Init())
	user := model.User{Username: "veo-user", Status: common.UserStatusEnabled, Group: "default", Quota: 100}
	require.NoError(t, model.DB.Create(&user).Error)
	require.NoError(t, model.DB.Create(&model.Token{UserId: user.Id, Key: "veotestkey", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true}).Error)

	engine := gin.New()
	SetRelayRouter(engine)
	source, err := plugins.Source("google")
	require.NoError(t, err)
	registry := jsplugin.NewRegistry()
	_, err = registry.RegisterFactory(source, jsplugin.Options{Key: "google"})
	require.NoError(t, err)
	// The plugin route authenticates as in production, then names itself.
	handlers := func(generation *jsplugin.RoutingGeneration, group jsplugin.RouteGroup) []gin.HandlerFunc {
		production := productionPluginRouteHandlers(generation, group)
		return []gin.HandlerFunc{production[0], production[1], production[2], func(c *gin.Context) {
			c.String(http.StatusOK, "plugin %s for user %d", group.Bindings[0].Plugin.Meta.Key, c.GetInt("id"))
		}}
	}
	require.NoError(t, registry.SetGenerationPreparer(newPluginGenerationBuilder(engine.Routes(), nil, handlers).prepare))
	require.Empty(t, registry.RoutingErrors())
	previousRegistry := defaultPluginDispatcher.registry
	defaultPluginDispatcher.registry = registry
	t.Cleanup(func() { defaultPluginDispatcher.registry = previousRegistry })
	engine.NoRoute(defaultPluginDispatcher.dispatch)

	for _, testCase := range []struct {
		method   string
		path     string
		toPlugin bool
	}{
		{method: http.MethodPost, path: "/v1beta/models/veo-3.1-generate-preview:predictLongRunning", toPlugin: true},
		{method: http.MethodGet, path: "/v1beta/models/veo-3.1-generate-preview/operations/task_sample", toPlugin: true},
		{method: http.MethodPost, path: "/v1beta/models/gemini-2.5-flash:generateContent"},
	} {
		t.Run(testCase.path, func(t *testing.T) {
			request := httptest.NewRequest(testCase.method, testCase.path, strings.NewReader(`{}`))
			request.Header.Set("x-goog-api-key", "veotestkey")
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)

			if testCase.toPlugin {
				assert.Equal(t, fmt.Sprintf("plugin google for user %d", user.Id), recorder.Body.String())
				return
			}
			// The relay looks for a Gemini channel serving the model; there is none.
			assert.Equal(t, http.StatusServiceUnavailable, recorder.Code)
			assert.Contains(t, recorder.Body.String(), `"code":"model_not_found"`)
		})
	}
}

func setupRelayRouterTestDB(t *testing.T) {
	t.Helper()

	gin.SetMode(gin.TestMode)
	originalIsMasterNode := common.IsMasterNode
	originalRedisEnabled := common.RedisEnabled
	originalSQLitePath := common.SQLitePath
	originalMainDatabaseType := common.MainDatabaseType()
	originalLogDatabaseType := common.LogDatabaseType()
	originalSQLDSN, hadSQLDSN := os.LookupEnv("SQL_DSN")

	common.IsMasterNode = false
	common.RedisEnabled = false
	common.SQLitePath = fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	require.NoError(t, os.Setenv("SQL_DSN", "local"))
	require.NoError(t, model.InitDB())
	model.LOG_DB = model.DB
	require.NoError(t, model.DB.AutoMigrate(&model.User{}, &model.Token{}, &model.Ability{}))

	t.Cleanup(func() {
		if sqlDB, err := model.DB.DB(); err == nil {
			_ = sqlDB.Close()
		}
		common.IsMasterNode = originalIsMasterNode
		common.RedisEnabled = originalRedisEnabled
		common.SQLitePath = originalSQLitePath
		common.SetDatabaseTypes(originalMainDatabaseType, originalLogDatabaseType)
		if hadSQLDSN {
			require.NoError(t, os.Setenv("SQL_DSN", originalSQLDSN))
		} else {
			require.NoError(t, os.Unsetenv("SQL_DSN"))
		}
	})
}
