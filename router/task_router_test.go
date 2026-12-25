/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
package router

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Gin panics at registration time when routes sharing a path position use
// different wildcard names, which unit tests that build their own routers
// never catch. Registering against a real engine is the only guard.
func TestSetTaskRouterRegistersWithoutConflict(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	require.NotPanics(t, func() { SetTaskRouter(engine) })

	routes := engine.Routes()
	require.Len(t, routes, 5)
	actual := make(map[string]struct{}, len(routes))
	for _, route := range routes {
		actual[route.Method+" "+route.Path] = struct{}{}
	}
	assert.Contains(t, actual, http.MethodPost+" /v1/tasks/:key")
	assert.Contains(t, actual, http.MethodGet+" /v1/tasks/:key")
	assert.Contains(t, actual, http.MethodGet+" /v1/tasks/:key/artifacts")
	assert.Contains(t, actual, http.MethodGet+" /v1/tasks/:key/artifacts/:artifact_key/content")
	assert.Contains(t, actual, http.MethodHead+" /v1/tasks/:key/artifacts/:artifact_key/content")
	for route := range actual {
		assert.NotContains(t, route, "/native/")
	}
}

func TestPaseoSpeechTaskAuthorization(t *testing.T) {
	setupRelayRouterTestDB(t)
	require.NoError(t, i18n.Init())
	require.NoError(t, model.DB.AutoMigrate(&model.Task{}, &model.Channel{}))

	usableGroups := setting.UserUsableGroups2JSONString()
	groupRatios := ratio_setting.GroupRatio2JSONString()
	cryptoSecret := common.CryptoSecret
	common.CryptoSecret = "synthetic-task-artifact-capability-secret"
	t.Cleanup(func() {
		common.CryptoSecret = cryptoSecret
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(usableGroups))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(groupRatios))
	})
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"audio":"Audio"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"audio":1}`))

	owner := model.User{Username: "paseo-speech-owner", Status: common.UserStatusEnabled,
		Group: "default", Role: common.RoleAdminUser, AffCode: "speech-owner"}
	other := model.User{Username: "paseo-speech-other", Status: common.UserStatusEnabled,
		Group: "default", AffCode: "speech-other"}
	require.NoError(t, model.DB.Create(&owner).Error)
	require.NoError(t, model.DB.Create(&other).Error)
	require.NoError(t, model.DB.Create(&model.Token{
		UserId: owner.Id, Key: "speechtestordinary", Status: common.TokenStatusEnabled,
		ExpiredTime: -1, UnlimitedQuota: true, Group: "audio",
	}).Error)
	makeTask := func(user int, platform, plugin string) string {
		task := model.Task{TaskID: model.GenerateTaskID(), UserId: user, Platform: constant.TaskPlatform(platform),
			Status: model.TaskStatusQueued, PrivateData: model.TaskPrivateData{Execution: &model.TaskExecutionSnapshot{
				TaskPlugin: &model.TaskPluginSnapshot{Key: plugin},
			}},
		}
		require.NoError(t, model.DB.Create(&task).Error)
		return "/v1/tasks/" + task.TaskID
	}
	ownSpeech := makeTask(owner.Id, "cosyvoice3", "cosyvoice3")
	otherSpeech := makeTask(other.Id, "cosyvoice3", "cosyvoice3")
	ownOther := makeTask(owner.Id, "other", "other")
	wrongPlugin := makeTask(owner.Id, "cosyvoice3", "other")

	const bridgeKey = "synthetic-speech-bridge-key-32-characters"
	const workspaceToken = "synthetic-speech-workspace"
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/internal/model/identity", r.URL.Path)
		assert.Equal(t, "Bearer "+bridgeKey, r.Header.Get("Authorization"))
		var payload map[string]string
		assert.NoError(t, common.DecodeJson(r.Body, &payload))
		if payload["token"] != workspaceToken {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		fmt.Fprintf(w, `{"workspace_id":"p-0123456789abcdef01234567","pod_uid":"synthetic-speech-pod","user_id":"%d"}`, owner.Id)
	}))
	t.Cleanup(bridge.Close)
	t.Setenv("MT_PASEO_BRIDGE_URL", bridge.URL)
	t.Setenv("MT_PASEO_BRIDGE_TOKEN", bridgeKey)
	t.Setenv("MT_PASEO_WORKSPACE_ORIGIN", "https://workspaces.example.test")
	workspaceAuth := "Paseo-Workspace " + workspaceToken
	bearerAuth := "Bearer speechtestordinary"

	engine := gin.New()
	SetRelayRouter(engine)
	SetTaskRouter(engine)
	request := func(handler http.Handler, method, path, auth string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", auth)
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		return out
	}
	content := "/artifacts/audio/content"

	require.Equal(t, http.StatusOK, request(engine, http.MethodGet, ownSpeech, workspaceAuth).Code)
	require.Equal(t, http.StatusConflict, request(engine, http.MethodHead, ownSpeech+content, workspaceAuth).Code)
	require.Equal(t, http.StatusConflict, request(engine, http.MethodGet, ownSpeech+content, workspaceAuth).Code)
	for _, path := range []string{otherSpeech, ownOther, wrongPlugin} {
		require.Equal(t, http.StatusNotFound, request(engine, http.MethodGet, path, workspaceAuth).Code, path)
		require.Equal(t, http.StatusNotFound, request(engine, http.MethodGet, path+content, workspaceAuth).Code, path)
	}
	require.Equal(t, http.StatusForbidden, request(engine, http.MethodGet, ownSpeech+"/artifacts", workspaceAuth).Code)
	require.Equal(t, http.StatusForbidden, request(engine, http.MethodGet, ownSpeech+"/artifacts/video/content", workspaceAuth).Code)
	require.Equal(t, http.StatusForbidden, request(engine, http.MethodPost, "/v1/tasks/other", workspaceAuth).Code)
	require.Equal(t, http.StatusUnauthorized, request(engine, http.MethodGet, ownSpeech, "Paseo-Workspace revoked").Code)
	require.Equal(t, http.StatusOK, request(engine, http.MethodGet, ownOther+"/artifacts", bearerAuth).Code)
	foreignID := strings.TrimPrefix(otherSpeech, "/v1/tasks/")
	signed, err := service.IssueTaskArtifactAccess(foreignID, "audio")
	require.NoError(t, err)
	withCapability := otherSpeech + content + "?access=" + url.QueryEscape(signed)
	require.Equal(t, http.StatusNotFound, request(engine, http.MethodGet, withCapability, workspaceAuth).Code)

	authProbe := gin.New()
	authProbe.POST("/v1/tasks/cosyvoice3", middleware.TokenAuth(), func(c *gin.Context) {
		assert.Equal(t, owner.Id, c.GetInt("id"))
		assert.Positive(t, c.GetInt("token_id"))
		assert.Equal(t, "audio", common.GetContextKeyString(c, constant.ContextKeyUsingGroup))
		assert.Equal(t, "audio", common.GetContextKeyString(c, constant.ContextKeyTokenGroup))
		assert.Empty(t, c.GetHeader("Authorization"))
		c.Status(http.StatusNoContent)
	})
	require.Equal(t, http.StatusNoContent, request(authProbe, http.MethodPost, "/v1/tasks/cosyvoice3", workspaceAuth).Code)
	modelRoute := "/v1/models/cosyvoice3"
	require.Equal(t, http.StatusNotFound, request(engine, http.MethodGet, modelRoute, workspaceAuth).Code)
	_, err = jsplugin.DefaultRegistry.Register(`
export const meta = {
  key: "cosyvoice3", name: "Speech fixture", version: "1.0.0",
  apiVersion: 1, models: ["cosyvoice3"], fetchMode: "per_task",
  author: { name: "Synthetic fixture" }
};
export function buildSubmitRequest(ctx) { return {url: ctx.baseUrl + "/submit"} }
export function parseSubmitResponse() { return {taskId: "voice-1"} }
export function buildQueryRequest(ctx) { return {url: ctx.baseUrl + "/query"} }
export function parseTaskResult() { return {status: "IN_PROGRESS"} }
`, jsplugin.Options{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, jsplugin.DefaultRegistry.Unregister("cosyvoice3")) })
	channel := model.Channel{Type: constant.ChannelTypeTaskPlugin, Name: "speech-test", Key: "speechfixture",
		Models: "cosyvoice3", Group: "audio", Status: common.ChannelStatusEnabled}
	channel.SetSetting(dto.ChannelSettings{TaskPluginKey: "cosyvoice3"})
	require.NoError(t, model.DB.Create(&channel).Error)
	require.NoError(t, model.DB.Create(&model.Ability{
		Group: "audio", Model: "cosyvoice3", ChannelId: channel.Id, Enabled: true,
	}).Error)
	for _, auth := range []string{workspaceAuth, bearerAuth} {
		out := request(engine, http.MethodGet, modelRoute, auth)
		require.Equal(t, http.StatusOK, out.Code, out.Body.String())
		var payload struct {
			ID string `json:"id"`
		}
		require.NoError(t, common.Unmarshal(out.Body.Bytes(), &payload))
		assert.Equal(t, "cosyvoice3", payload.ID)
	}
	require.NoError(t, model.DB.Migrator().DropTable(&model.Ability{}))
	out := request(engine, http.MethodGet, modelRoute, workspaceAuth)
	require.Equal(t, http.StatusServiceUnavailable, out.Code)
	assert.JSONEq(t, `{"error":{"message":"Model availability could not be checked.","type":"server_error","param":"","code":"model_availability_unavailable"}}`, out.Body.String())
	assert.Equal(t, "private, no-store", out.Header().Get("Cache-Control"))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{}`))
	require.Equal(t, http.StatusForbidden, request(authProbe, http.MethodPost, "/v1/tasks/cosyvoice3", workspaceAuth).Code)
	require.Equal(t, http.StatusForbidden, request(engine, http.MethodGet, modelRoute, workspaceAuth).Code)
}
