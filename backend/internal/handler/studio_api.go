package handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/service"
)

// RegisterStudioAPI exposes domains with a verified Platform boundary.
func RegisterStudioAPI(api *gin.RouterGroup, svc *service.Service) error {
	if !svc.UsesPlatformIdentity() {
		return errors.New("Studio API requires Platform identity")
	}
	api.Use(func(c *gin.Context) {
		if err := svc.ValidateStudioRequest(c.Request); err != nil {
			failService(c, err)
			c.Abort()
			return
		}
		c.Next()
	})
	api.GET("/sites", func(c *gin.Context) { ok(c, svc.SiteURLs()) })
	RegisterWorkspaceProjectRoutes(api, svc)
	api.GET("/auth/login-url", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("Referrer-Policy", "no-referrer")
		target, err := svc.StudioLoginURL(c.Request.Context())
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"url": target})
	})
	api.GET("/auth/workspace-context", func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		workspaceID, canvasID, generation, err := studioWorkspaceIntent(c)
		if err != nil {
			failService(c, err)
			return
		}
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		entry, response, err := svc.StudioWorkspaceContext(c.Request.Context(), platformintegration.Session(c.Request), user, workspaceID, canvasID, generation)
		response.AppendCookies(c.Writer.Header())
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, entry)
	})
	api.GET("/auth/account-summary", func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		workspaceID, canvasID, generation, err := studioWorkspaceIntent(c)
		if err != nil {
			failService(c, err)
			return
		}
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		summary, response, err := svc.StudioAccountSummary(c.Request.Context(), platformintegration.Session(c.Request), user, workspaceID, canvasID, generation)
		if response != nil {
			response.AppendCookies(c.Writer.Header())
		}
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, summary)
	})
	registerStudioConsoleNavigation(api, svc)
	registerStudioTeamCanvases(api, svc)
	registerStudioAccountControls(api, svc)
	api.GET("/auth/profile", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"user": studioUserProfile(user), "provider": "platform", "consoleURL": svc.StudioConsoleURL()})
	})
	api.POST("/auth/logout", func(c *gin.Context) {
		if _, err := currentUser(c, svc); err != nil {
			failService(c, err)
			return
		}
		response, err := svc.StudioLogout(c.Request.Context(), platformintegration.Session(c.Request))
		if response != nil {
			response.AppendCookies(c.Writer.Header())
		}
		c.Header("Cache-Control", "no-store")
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"ok": true})
	})
	sessionHandler := func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			var appErr *service.AppError
			if errors.As(err, &appErr) && appErr.Status == http.StatusUnauthorized {
				ok(c, gin.H{"user": nil})
				return
			}
			failService(c, err)
			return
		}
		if c.Request.Method == http.MethodPost {
			response, err := svc.StudioAuthorizeMaterials(c.Request.Context(), user, platformintegration.Session(c.Request))
			if response != nil {
				response.AppendCookies(c.Writer.Header())
			}
			if err != nil {
				failService(c, err)
				return
			}
		}
		limits, err := svc.PublicRuntimeLimits()
		if err != nil {
			failService(c, err)
			return
		}
		drawing, err := svc.DrawingEngineSetting()
		if err != nil {
			failService(c, err)
			return
		}
		features, err := studioFeatures(svc)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"user": studioUserProfile(user), "provider": "platform", "runtimeLimits": limits, "drawingEngine": drawing, "features": features})
	}
	api.GET("/auth/session", sessionHandler)
	api.POST("/auth/session", sessionHandler)
	api.GET("/public/appearance", func(c *gin.Context) {
		appearance, err := svc.Appearance()
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"appearance": appearance})
	})
	api.GET("/public/welcome", func(c *gin.Context) { ok(c, gin.H{"welcomeEnabled": false}) })
	api.GET("/features", func(c *gin.Context) {
		if _, err := currentUser(c, svc); err != nil {
			failService(c, err)
			return
		}
		features, err := studioFeatures(svc)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"features": features})
	})
	api.GET("/model-catalog", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err = studioCatalogContext(c, svc, user.ID); err != nil {
			failService(c, err)
			return
		}
		catalog, response, err := svc.StudioModelCatalog(c.Request.Context(), platformintegration.Session(c.Request), user)
		if response != nil {
			response.AppendCookies(c.Writer.Header())
		}
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, catalog)
	})
	RegisterStudioMaterialRoutes(api, svc)
	registerSuiteRoutes(api, svc)
	registerStudioCatalogRoutes(api, svc)
	if svc.StudioNativeDraftsEnabled() {
		registerDramaSettingsPresetRoutes(api, svc)
		registerDramaEditRoutes(api, svc)
		registerDramaModeRoute(api, svc)
		if svc.StudioNativePaidEnabled() {
			registerDramaExecutionRoutes(api, svc)
			api.POST("/dramas/:id/regenerate-truncated-bible", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
				if c.GetHeader(dramaEditorContractHeader) == "1" {
					var req service.RegenerateTruncatedDramaBibleCommandRequest
					if err := bindDramaJSON(c, &req); err != nil {
						return nil, err
					}
					return svc.RegenerateTruncatedStudioBibleCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), req)
				}
				return svc.RegenerateTruncatedStudioBible(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"))
			}))
		} else {
			registerDramaReprocessRoute(api, svc)

		}
		registerDramaDataRoutes(api, svc)
		RegisterLibraryRoutes(api, svc)
		registerEcommerceModelSettingRead(api, svc)
		api.POST("/ecommerce/creative-directions/:id/select", dramaRoute(svc, 8<<10, func(c *gin.Context, userID string) (any, error) {
			var req service.EcommerceStyleChoice
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			return svc.SelectStudioEcommerceStyle(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), req)
		}))
		registerEcommerceProjectDataRoutes(api, svc)
		registerStudioEcommerceContentRoutes(api, svc)
	}
	RegisterAssetLibraryRoutes(api, svc)
	registerStudioPromptPreferences(api, svc)
	RegisterStudioTaskRoutes(api, svc)
	RegisterAgentRoutes(api, svc)
	registerAgentMemoryDocumentRoutes(api, svc)
	api.GET("/agent/memories/export", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) { return svc.ExportUserAgentMemories(userID) }))
	RegisterDiagnosticsRoutes(api, svc)
	RegisterSkillRoutes(api, svc)
	registerPoseLibraryCatalogRoutes(api, svc)
	RegisterCanvasDataRoutes(api, svc)
	registerStudioProjectReads(api, svc)
	RegisterCanvasRealtimeRoutes(api, svc)
	// Public material delivery needs a distinct Platform sharing authorization.
	// Do not expose the upstream share/token or local resource delivery paths.
	return nil
}

func studioFeatures(svc *service.Service) (*service.PublicFeatureAvailability, error) {
	features, err := svc.FeatureAvailability()
	if err != nil {
		return nil, err
	}
	features.CustomChannelsEnabled = false
	features.SuiteEnabled = svc.SuiteEnabled()
	features.FrontendModelsEnabled = false
	features.WelcomeEnabled = false
	features.ShortDramaEnabled = svc.StudioNativeDraftsEnabled()
	features.EcommerceEnabled = svc.StudioNativeDraftsEnabled()
	features.NativeWorkspaceDraftsOnly = svc.StudioNativeDraftsEnabled()
	features.NativeWorkspacePaidGeneration = svc.StudioNativePaidEnabled()
	features.DramaRunBudgetEnabled = svc.StudioDramaRunBudgetEnabled()
	if svc.StudioNativeDraftsEnabled() {
		features.DramaEditor = &service.DramaEditorAvailability{
			ContractVersion:       1,
			CommandOperations:     []string{"draft.create", "draft.save", "project.delete", "production.mode", "segment.video.reprocess", "shot.first", "shot.insert"},
			BudgetedPromptRewrite: svc.StudioDramaRunBudgetEnabled() && svc.StudioNativePaidEnabled(),
		}
		features.DramaEditor.CommandOperations = append(features.DramaEditor.CommandOperations, "cast.create", "chapter.edit", "episode.edit", "segment.edit", "shot.edit", "cast.edit", "settings.edit", "cast.look.create", "cast.look.edit", "cast.look.delete", "episode.create", "episode.delete", "chapters.produce", "shot.delete", "cast.import")
		features.DramaEditor.PreviewOperations = []string{"segment.edit", "shot.edit", "chapter.edit", "cast.edit", "settings.edit"}
		if svc.StudioNativePaidEnabled() {
			features.DramaEditor.CommandOperations = append(features.DramaEditor.CommandOperations, "cast.voice.set", "cast.voice.clear", "cast.image.set", "episode.final", "job.cancel", "segment.take.restore", "segment.video.adopt")
		}
		if features.DramaEditor.BudgetedPromptRewrite {
			features.DramaEditor.CommandOperations = append(features.DramaEditor.CommandOperations, "cast.regenerate_all")
			features.DramaEditor.CommandOperations = append(features.DramaEditor.CommandOperations, "production.start", "segment.prompt_candidate", "segment.generate", "cast.regenerate", "segment.prompts", "episode.rewrite", "media.release", "retry_failed", "bible.regenerate_truncated")
			features.DramaEditor.ScopedOperations = []string{"segment.generate", "segment.prompts", "cast.regenerate", "cast.regenerate_all", "media.release", "retry_failed"}
			features.DramaEditor.PreviewOperations = append(features.DramaEditor.PreviewOperations, "segment.generate", "cast.regenerate", "segment.prompts", "episode.rewrite", "segment.adopt", "media.release", "retry_failed", "cast.regenerate_all")
		}
	}
	features.EcommerceVideoEnabled = false
	features.ImageWorkbenchEnabled = false
	features.VideoWorkbenchEnabled = false
	features.PluginCenterEnabled = false
	features.SystemPluginsVisibleToUsers = false
	features.InspirationSourcesVisible = false
	features.TimelineTranscriptionEnabled = false
	return features, nil
}

func StudioUnavailableRoute(c *gin.Context) {
	failService(c, service.NewAppError(http.StatusNotImplemented, "此功能暂不可用"))
}

func studioUserProfile(user *model.User) gin.H {
	return gin.H{
		"id": user.ID, "username": user.Username, "displayName": user.DisplayName,
		"email": user.Email, "avatarUrl": user.PlatformAvatarURL, "status": user.Status,
		"studioPermissions": user.StudioPermissions,
	}
}
