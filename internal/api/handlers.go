// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"irr-prefixpilot/internal/config"
	"irr-prefixpilot/internal/irr"
	"irr-prefixpilot/internal/model"
	"irr-prefixpilot/internal/repository"
	"irr-prefixpilot/internal/scheduler"
	"irr-prefixpilot/internal/service"
	"irr-prefixpilot/pkg/crypto"
	"irr-prefixpilot/pkg/diff"

	"github.com/gin-gonic/gin"
)

// Server wires all RESTful `/api/v1` endpoints and serves the embedded Vue 3 SPA.
type Server struct {
	cfg    *config.Config
	svc    *service.Service
	cipher *crypto.Cipher
	engine *gin.Engine
}

// NewServer constructs the Gin HTTP router with RBAC middleware, audit logging, and embedded SPA fallback.
func NewServer(cfg *config.Config, svc *service.Service, cipher *crypto.Cipher, webDistFS fs.FS) *Server {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.RemoteIPHeaders = []string{"X-Forwarded-For", "X-Real-IP"}
	if len(cfg.Server.TrustedProxies) > 0 {
		_ = r.SetTrustedProxies(cfg.Server.TrustedProxies)
	} else {
		_ = r.SetTrustedProxies([]string{"127.0.0.1", "::1"})
	}
	r.Use(gin.Recovery())
	r.Use(AccessAndAuditMiddleware(svc.Repo(), svc.Logs()))

	s := &Server{
		cfg:    cfg,
		svc:    svc,
		cipher: cipher,
		engine: r,
	}

	r.GET("/api/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": "irr-prefixpilot"})
	})

	v1 := r.Group("/api/v1")
	v1.POST("/auth/login", s.handleLogin)

	authed := v1.Group("")
	authed.Use(AuthMiddleware(cfg.Security.JWTSecret))
	{
		// Auth & Profile
		authed.GET("/auth/me", s.handleMe)
		authed.PUT("/auth/password", s.handleChangePassword)

		// Dashboard Overview
		authed.GET("/dashboard", s.handleDashboard)

		// Read-only resources accessible to viewer, operator, and admin
		authed.GET("/settings", s.handleGetSettings)
		authed.POST("/settings/cron-preview", s.handleCronPreview)

		authed.GET("/routers", s.handleListRouters)
		authed.GET("/logical-systems", s.handleListLogicalSystems)
		authed.GET("/routing-instances", s.handleListRoutingInstances)
		authed.GET("/communities", s.handleListCommunities)
		authed.GET("/product-profiles", s.handleListProductProfiles)

		authed.GET("/customers", s.handleListCustomers)
		authed.GET("/customers/:id/irr-revisions", s.handleListIRRRevisions)
		authed.GET("/customers/:id/irr-diff", s.handleGetIRRDiff)

		authed.GET("/irr-policies", s.handleListIRRPolicies)
		authed.GET("/irr-policies/:id/revisions", s.handleListPolicyRevisions)
		authed.GET("/irr-policies/:id/diff", s.handleGetPolicyDiff)

		authed.GET("/peers", s.handleListPeers)
		authed.GET("/peers/:id", s.handleGetPeer)
		authed.GET("/peers/:id/bgp-config", s.handleGetPeerBGPConfig)
		authed.GET("/peers/:id/live-diff", s.handleGetPeerLiveDiff)
		authed.GET("/peers/:id/router-revisions", s.handleListRouterRevisions)
		authed.GET("/peers/:id/router-diff", s.handleGetRouterDiff)
		authed.GET("/peers/:id/logs", s.handleGetPeerLogs)

		authed.GET("/tasks/pending", s.handleListPendingTasks)
		authed.GET("/tasks", s.handleListTasks)
		authed.GET("/scheduler/runs", s.handleListPipelineRuns)
		authed.GET("/logs", s.handleQueryLogs)
		authed.GET("/audit-logs", s.handleListAuditLogs)

		// Operator + Admin write endpoints
		opWrite := authed.Group("")
		opWrite.Use(RequireRoles(model.RoleAdmin, model.RoleOperator))
		{
			opWrite.POST("/settings/test-irrd", s.handleTestIRRd)
			opWrite.POST("/routers/:id/test-netconf", s.handleTestRouterNetconf)
			opWrite.POST("/routers/:id/sync-metadata", s.handleSyncRouterMetadata)
			opWrite.POST("/routers/:id/collect", s.handleCollectRouter)

			opWrite.POST("/logical-systems", s.handleCreateLogicalSystem)
			opWrite.PUT("/logical-systems/:id", s.handleUpdateLogicalSystem)
			opWrite.DELETE("/logical-systems/:id", s.handleDeleteLogicalSystem)

			opWrite.POST("/routing-instances", s.handleCreateRoutingInstance)
			opWrite.PUT("/routing-instances/:id", s.handleUpdateRoutingInstance)
			opWrite.DELETE("/routing-instances/:id", s.handleDeleteRoutingInstance)

			opWrite.POST("/communities", s.handleCreateCommunity)
			opWrite.PUT("/communities/:id", s.handleUpdateCommunity)
			opWrite.DELETE("/communities/:id", s.handleDeleteCommunity)

			opWrite.POST("/product-profiles", s.handleCreateProductProfile)
			opWrite.PUT("/product-profiles/:id", s.handleUpdateProductProfile)
			opWrite.DELETE("/product-profiles/:id", s.handleDeleteProductProfile)

			opWrite.POST("/customers", s.handleCreateCustomer)
			opWrite.PUT("/customers/:id", s.handleUpdateCustomer)
			opWrite.DELETE("/customers/:id", s.handleDeleteCustomer)
			opWrite.POST("/customers/:id/refresh-irr", s.handleRefreshCustomerIRR)

			opWrite.POST("/irr-policies", s.handleCreateIRRPolicy)
			opWrite.PUT("/irr-policies/:id", s.handleUpdateIRRPolicy)
			opWrite.DELETE("/irr-policies/:id", s.handleDeleteIRRPolicy)
			opWrite.POST("/irr-policies/:id/refresh", s.handleRefreshIRRPolicy)

			opWrite.POST("/peers/preview-config", s.handlePreviewPeerConfig)
			opWrite.POST("/peers", s.handleCreatePeers)
			opWrite.PUT("/peers/:id", s.handleUpdatePeer)
			opWrite.DELETE("/peers/:id", s.handleDeletePeer)
			opWrite.POST("/peers/:id/push-now", s.handlePushPeerNow)
			opWrite.POST("/peers/:id/rollback/:version_no", s.handleRollbackPeer)

			opWrite.POST("/tasks/:id/approve", s.handleApproveTask)
			opWrite.POST("/tasks/:id/reject", s.handleRejectTask)
			opWrite.POST("/tasks/batch-approve", s.handleBatchApproveTasks)
			opWrite.POST("/scheduler/trigger-all", s.handleTriggerAll)
		}

		// Admin-only infrastructure & system settings endpoints
		adminOnly := authed.Group("")
		adminOnly.Use(RequireRoles(model.RoleAdmin))
		{
			adminOnly.PUT("/settings", s.handleUpdateSettings)
			adminOnly.POST("/routers", s.handleCreateRouter)
			adminOnly.PUT("/routers/:id", s.handleUpdateRouter)
			adminOnly.DELETE("/routers/:id", s.handleDeleteRouter)

			adminOnly.GET("/users", s.handleListUsers)
			adminOnly.POST("/users", s.handleCreateUser)
			adminOnly.PUT("/users/:id", s.handleUpdateUser)
			adminOnly.DELETE("/users/:id", s.handleDeleteUser)
		}
	}

	serveEmbedded := cfg.Server.ServeEmbeddedWeb == nil || *cfg.Server.ServeEmbeddedWeb
	if webDistFS != nil && serveEmbedded {
		s.mountEmbeddedSPA(webDistFS)
	}
	return s
}

// Engine returns the underlying Gin HTTP handler.
func (s *Server) Engine() http.Handler {
	return s.engine
}

func (s *Server) mountEmbeddedSPA(webDistFS fs.FS) {
	httpFS := http.FS(webDistFS)
	indexBytes, _ := fs.ReadFile(webDistFS, "index.html")

	s.engine.NoRoute(func(c *gin.Context) {
		p := c.Request.URL.Path
		if strings.HasPrefix(p, "/api/") {
			c.JSON(http.StatusNotFound, gin.H{"error": "API endpoint not found"})
			return
		}
		cleanPath := strings.TrimPrefix(p, "/")
		if cleanPath != "" {
			if f, err := webDistFS.Open(cleanPath); err == nil {
				_ = f.Close()
				c.FileFromFS(cleanPath, httpFS)
				return
			}
		}
		if len(indexBytes) > 0 {
			c.Data(http.StatusOK, "text/html; charset=utf-8", indexBytes)
			return
		}
		c.String(http.StatusOK, "IRR PrefixPilot API is running.")
	})
}

// --- Auth & Users ---

func (s *Server) handleLogin(c *gin.Context) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid login payload"})
		return
	}
	user, err := s.svc.Repo().GetUserByUsername(c.Request.Context(), strings.TrimSpace(req.Username))
	if err != nil || !user.Enabled || !crypto.CheckPassword(user.PasswordHash, req.Password) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid username or password"})
		return
	}

	now := time.Now()
	user.LastLoginAt = &now
	_ = s.svc.Repo().UpdateUser(c.Request.Context(), user)

	token, exp, err := crypto.GenerateJWT(s.cfg.Security.JWTSecret, s.cfg.Security.JWTExpireHours, user.ID, user.Username, user.Role)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to issue JWT"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"token":      token,
		"expires_at": exp,
		"user":       user,
	})
}

func (s *Server) handleMe(c *gin.Context) {
	claims := GetClaims(c)
	user, err := s.svc.Repo().GetUserByID(c.Request.Context(), claims.UserID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}
	c.JSON(http.StatusOK, user)
}

func (s *Server) handleChangePassword(c *gin.Context) {
	claims := GetClaims(c)
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.NewPassword) < 8 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "new_password must be at least 8 characters"})
		return
	}
	user, err := s.svc.Repo().GetUserByID(c.Request.Context(), claims.UserID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}
	if !crypto.CheckPassword(user.PasswordHash, req.CurrentPassword) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "current password is incorrect"})
		return
	}
	hash, err := crypto.HashPassword(req.NewPassword)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "hash password failed"})
		return
	}
	user.PasswordHash = hash
	if err := s.svc.Repo().UpdateUser(c.Request.Context(), user); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "password updated"})
}

func (s *Server) handleListUsers(c *gin.Context) {
	users, err := s.svc.Repo().ListUsers(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, users)
}

func (s *Server) handleCreateUser(c *gin.Context) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
		Enabled  *bool  `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Username) == "" || len(req.Password) < 8 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "username and password (min 8 chars) are required"})
		return
	}
	role := req.Role
	if role != model.RoleAdmin && role != model.RoleOperator && role != model.RoleViewer {
		role = model.RoleOperator
	}
	hash, err := crypto.HashPassword(req.Password)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	en := true
	if req.Enabled != nil {
		en = *req.Enabled
	}
	u := model.User{
		Username:     strings.TrimSpace(req.Username),
		PasswordHash: hash,
		Role:         role,
		Enabled:      en,
	}
	if err := s.svc.Repo().CreateUser(c.Request.Context(), &u); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, u)
}

func (s *Server) handleUpdateUser(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	u, err := s.svc.Repo().GetUserByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}
	var req struct {
		Password string `json:"password"`
		Role     string `json:"role"`
		Enabled  *bool  `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	claims := GetClaims(c)
	if req.Role == model.RoleAdmin || req.Role == model.RoleOperator || req.Role == model.RoleViewer {
		if u.ID == claims.UserID && req.Role != model.RoleAdmin {
			c.JSON(http.StatusBadRequest, gin.H{"error": "cannot downgrade your own administrator role"})
			return
		}
		u.Role = req.Role
	}
	if req.Enabled != nil {
		if u.ID == claims.UserID && !*req.Enabled {
			c.JSON(http.StatusBadRequest, gin.H{"error": "cannot disable your own currently signed-in account"})
			return
		}
		u.Enabled = *req.Enabled
	}
	if u.Role != model.RoleAdmin || !u.Enabled {
		if remainingAdmins, cErr := s.svc.Repo().CountEnabledAdmins(c.Request.Context(), u.ID); cErr == nil && remainingAdmins == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "at least one enabled administrator account must remain"})
			return
		}
	}
	if strings.TrimSpace(req.Password) != "" {
		if len(req.Password) < 8 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "password must be at least 8 characters"})
			return
		}
		hash, err := crypto.HashPassword(req.Password)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		u.PasswordHash = hash
	}
	if err := s.svc.Repo().UpdateUser(c.Request.Context(), u); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, u)
}

func (s *Server) handleDeleteUser(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	claims := GetClaims(c)
	if err := s.svc.Repo().DeleteUser(c.Request.Context(), id, claims.UserID); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "user deleted"})
}

// --- Dashboard ---

func (s *Server) handleDashboard(c *gin.Context) {
	ctx := c.Request.Context()
	routers, _ := s.svc.Repo().ListRouters(ctx)
	customers, _ := s.svc.Repo().ListCustomers(ctx)
	peers, _ := s.svc.Repo().ListPeers(ctx, repository.PeerFilter{})
	pendingTasks, _ := s.svc.Repo().ListSyncTasks(ctx, model.TaskStatusPendingApproval, 2000)
	recentTasks, _ := s.svc.Repo().ListSyncTasks(ctx, "", 200)
	settings, _ := s.svc.Repo().GetSettingsMap(ctx)

	onlineRouters := 0
	for _, r := range routers {
		if r.Enabled && r.LastError == "" && r.LastSeenAt != nil {
			onlineRouters++
		}
	}

	inSync, drifted, pending, errPeers := 0, 0, 0, 0
	for _, p := range peers {
		switch p.SyncStatus {
		case model.SyncStatusInSync:
			inSync++
		case model.SyncStatusDrifted:
			drifted++
		case model.SyncStatusPendingApproval:
			pending++
		case model.SyncStatusError:
			errPeers++
		}
	}
	syncRate := 100.0
	if len(peers) > 0 {
		syncRate = float64(inSync) * 100.0 / float64(len(peers))
	}

	c.JSON(http.StatusOK, gin.H{
		"routers_total":             len(routers),
		"routers_online":            onlineRouters,
		"customers_total":           len(customers),
		"peers_total":               len(peers),
		"peers_in_sync":             inSync,
		"peers_drifted":             drifted,
		"peers_pending_approval":    pending,
		"peers_error":               errPeers,
		"sync_rate_pct":             syncRate,
		"pending_tasks_count":       len(pendingTasks),
		"global_auto_apply_enabled": strings.EqualFold(settings["global_auto_apply_enabled"], "true"),
		"scheduler":                 s.svc.Scheduler().GetStatus(),
		"recent_tasks":              recentTasks,
	})
}

// --- Settings & Scheduler ---

func (s *Server) handleGetSettings(c *gin.Context) {
	items, err := s.svc.Repo().ListSettings(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"settings":  items,
		"scheduler": s.svc.Scheduler().GetStatus(),
	})
}

func (s *Server) handleUpdateSettings(c *gin.Context) {
	var rawUpdates map[string]any
	if err := c.ShouldBindJSON(&rawUpdates); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "expected JSON key-value object"})
		return
	}
	updates := make(map[string]string, len(rawUpdates))
	for k, v := range rawUpdates {
		if v == nil {
			updates[k] = ""
			continue
		}
		switch tv := v.(type) {
		case string:
			updates[k] = tv
		case float64:
			if tv == float64(int64(tv)) {
				updates[k] = strconv.FormatInt(int64(tv), 10)
			} else {
				updates[k] = strconv.FormatFloat(tv, 'f', -1, 64)
			}
		case bool:
			updates[k] = strconv.FormatBool(tv)
		default:
			updates[k] = fmt.Sprintf("%v", tv)
		}
	}

	ctx := c.Request.Context()
	current, _ := s.svc.Repo().GetSettingsMap(ctx)
	newCron := nonEmptyStrVal(updates["sync_cron_expr"], current["sync_cron_expr"])
	newTZ := nonEmptyStrVal(updates["sync_timezone"], current["sync_timezone"])

	if _, hasCron := updates["sync_cron_expr"]; hasCron || updates["sync_timezone"] != "" {
		if err := s.svc.Scheduler().UpdateSchedule(newCron, newTZ); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}

	if rawSrc, hasSrc := updates["router_default_source_ip"]; hasSrc {
		normSrc, srcErr := normalizeSourceIP(rawSrc)
		if srcErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": srcErr.Error()})
			return
		}
		updates["router_default_source_ip"] = normSrc
	}

	if rawIRRd, hasIRRd := updates["irr_server_host"]; hasIRRd {
		normIRRd, irrErr := irr.ValidateIRRServerHost(rawIRRd)
		if irrErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": irrErr.Error()})
			return
		}
		updates["irr_server_host"] = normIRRd
	}

	if rawM4, hasM4 := updates["irr_max_mask_v4"]; hasM4 {
		trimmed := strings.TrimSpace(rawM4)
		if trimmed == "" {
			updates["irr_max_mask_v4"] = "24"
		} else if n, pErr := strconv.Atoi(trimmed); pErr != nil || n < 1 || n > 32 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "irr_max_mask_v4 must be between 1 and 32"})
			return
		} else {
			updates["irr_max_mask_v4"] = strconv.Itoa(n)
		}
	}
	if rawM6, hasM6 := updates["irr_max_mask_v6"]; hasM6 {
		trimmed := strings.TrimSpace(rawM6)
		if trimmed == "" {
			updates["irr_max_mask_v6"] = "48"
		} else if n, pErr := strconv.Atoi(trimmed); pErr != nil || n < 1 || n > 128 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "irr_max_mask_v6 must be between 1 and 128"})
			return
		} else {
			updates["irr_max_mask_v6"] = strconv.Itoa(n)
		}
	}

	if rawPubW, hasPubW := updates["irr_worker_concurrency"]; hasPubW {
		trimmed := strings.TrimSpace(rawPubW)
		if trimmed == "" {
			updates["irr_worker_concurrency"] = "6"
		} else if n, pErr := strconv.Atoi(trimmed); pErr != nil || n < 1 || n > 64 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "irr_worker_concurrency must be between 1 and 64"})
			return
		} else {
			updates["irr_worker_concurrency"] = strconv.Itoa(n)
		}
	}
	if rawPrivW, hasPrivW := updates["irr_private_worker_concurrency"]; hasPrivW {
		trimmed := strings.TrimSpace(rawPrivW)
		if trimmed == "" {
			updates["irr_private_worker_concurrency"] = "24"
		} else if n, pErr := strconv.Atoi(trimmed); pErr != nil || n < 1 || n > 128 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "irr_private_worker_concurrency must be between 1 and 128"})
			return
		} else {
			updates["irr_private_worker_concurrency"] = strconv.Itoa(n)
		}
	}

	if err := s.svc.Repo().UpdateSettings(ctx, updates); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	retDays := s.svc.Repo().GetSettingInt(ctx, "log_retention_days", 30)
	compEnabled := s.svc.Repo().GetSettingBool(ctx, "log_compress_enabled", true)
	s.svc.Logs().UpdatePolicy(retDays, compEnabled)

	c.JSON(http.StatusOK, gin.H{
		"message":   "settings hot-reloaded",
		"scheduler": s.svc.Scheduler().GetStatus(),
	})
}

func (s *Server) handleListPipelineRuns(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "200"))
	runs, err := s.svc.Repo().ListPipelineRuns(c.Request.Context(), c.Query("q"), limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, runs)
}

func (s *Server) handleCronPreview(c *gin.Context) {
	var req struct {
		CronExpr string `json:"cron_expr"`
		Timezone string `json:"timezone"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	runs, err := scheduler.PreviewNextRuns(req.CronExpr, req.Timezone, 5)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	formatted := make([]string, len(runs))
	for i, t := range runs {
		formatted[i] = t.Format("2006-01-02 15:04:05 MST")
	}
	c.JSON(http.StatusOK, gin.H{"next_runs": formatted})
}

func (s *Server) handleTestIRRd(c *gin.Context) {
	var req struct {
		IRRServerHost string `json:"irr_server_host"`
	}
	_ = c.ShouldBindJSON(&req)
	summary, err := irr.ProbeIRRdServer(c.Request.Context(), req.IRRServerHost, 8*time.Second)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": summary})
}

func (s *Server) handleTriggerAll(c *gin.Context) {
	claims := GetClaims(c)
	started := s.svc.Scheduler().TriggerAsync("manual:" + claims.Username)
	if !started {
		c.JSON(http.StatusConflict, gin.H{"error": "a synchronization pipeline is already running"})
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"message": "full synchronization pipeline triggered"})
}

// --- Routers ---

type routerUpsertReq struct {
	Name             string   `json:"name"`
	SiteCode         string   `json:"site_code"`
	IPTSummary       string   `json:"ipt_summary"`
	Vendor           string   `json:"vendor"`
	Host             string   `json:"host"`
	NetconfPort      int      `json:"netconf_port"`
	SourceIP         *string  `json:"source_ip"`
	Username         string   `json:"username"`
	AuthType         string   `json:"auth_type"`
	Credential       string   `json:"credential"` // Write-only plaintext SSH private key or password
	AvailableLSYS    []string `json:"available_lsys"`
	AvailableVRs     []string `json:"available_vrs"`
	CommitSync       *bool    `json:"commit_sync"`
	CommitTimeoutSec int      `json:"commit_timeout_sec"`
	Enabled          *bool    `json:"enabled"`
}

func normalizeSourceIP(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if addr, err := netip.ParseAddr(s); err == nil {
		return addr.Unmap().String(), nil
	}
	if pfx, err := netip.ParsePrefix(s); err == nil {
		return pfx.Addr().Unmap().String(), nil
	}
	return "", errors.New("invalid source_ip: must be a valid local IPv4 or IPv6 address (e.g. 10.255.255.10)")
}

func (s *Server) handleListRouters(c *gin.Context) {
	list, err := s.svc.Repo().ListRouters(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, list)
}

func (s *Server) handleCreateRouter(c *gin.Context) {
	var req routerUpsertReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Host) == "" || strings.TrimSpace(req.Username) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name, host, and username are required"})
		return
	}
	if strings.TrimSpace(req.Credential) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "credential (SSH private key or password) is required"})
		return
	}
	enc, err := s.cipher.Encrypt(req.Credential)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	lsJSON, _ := json.Marshal(nonNilSlice(req.AvailableLSYS))
	vrJSON, _ := json.Marshal(nonNilSlice(req.AvailableVRs))
	port := req.NetconfPort
	if port <= 0 {
		port = 830
	}
	timeout := req.CommitTimeoutSec
	if timeout <= 0 {
		timeout = 150
	}
	commitSync := true
	if req.CommitSync != nil {
		commitSync = *req.CommitSync
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	var sourceIP string
	if req.SourceIP != nil {
		var srcErr error
		sourceIP, srcErr = normalizeSourceIP(*req.SourceIP)
		if srcErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": srcErr.Error()})
			return
		}
	}

	rtr := model.Router{
		Name:                strings.TrimSpace(req.Name),
		SiteCode:            strings.TrimSpace(req.SiteCode),
		IPTSummary:          strings.TrimSpace(req.IPTSummary),
		Vendor:              nonEmptyStrVal(req.Vendor, "junos"),
		Host:                strings.TrimSpace(req.Host),
		NetconfPort:         port,
		SourceIP:            sourceIP,
		Username:            strings.TrimSpace(req.Username),
		AuthType:            nonEmptyStrVal(req.AuthType, "ssh_key"),
		EncryptedCredential: model.LongText(enc),
		AvailableLSYSJSON:   model.LongText(lsJSON),
		AvailableVRsJSON:    model.LongText(vrJSON),
		CommitSync:          commitSync,
		CommitTimeoutSec:    timeout,
		Enabled:             enabled,
	}
	if err := s.svc.Repo().CreateRouter(c.Request.Context(), &rtr); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	rtr.HasCredential = true
	c.JSON(http.StatusCreated, rtr)
}

func (s *Server) handleUpdateRouter(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	rtr, err := s.svc.Repo().GetRouter(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "router not found"})
		return
	}
	var req routerUpsertReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		rtr.Name = strings.TrimSpace(req.Name)
	}
	rtr.SiteCode = strings.TrimSpace(req.SiteCode)
	rtr.IPTSummary = strings.TrimSpace(req.IPTSummary)
	if strings.TrimSpace(req.Vendor) != "" {
		rtr.Vendor = strings.TrimSpace(req.Vendor)
	}
	if strings.TrimSpace(req.Host) != "" {
		rtr.Host = strings.TrimSpace(req.Host)
	}
	if req.NetconfPort > 0 {
		rtr.NetconfPort = req.NetconfPort
	}
	if req.SourceIP != nil {
		normSrc, srcErr := normalizeSourceIP(*req.SourceIP)
		if srcErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": srcErr.Error()})
			return
		}
		rtr.SourceIP = normSrc
	}
	if strings.TrimSpace(req.Username) != "" {
		rtr.Username = strings.TrimSpace(req.Username)
	}
	if strings.TrimSpace(req.AuthType) != "" {
		rtr.AuthType = strings.TrimSpace(req.AuthType)
	}
	if strings.TrimSpace(req.Credential) != "" {
		enc, err := s.cipher.Encrypt(req.Credential)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		rtr.EncryptedCredential = model.LongText(enc)
	}
	if req.AvailableLSYS != nil {
		lsJSON, _ := json.Marshal(req.AvailableLSYS)
		rtr.AvailableLSYSJSON = model.LongText(lsJSON)
	}
	if req.AvailableVRs != nil {
		vrJSON, _ := json.Marshal(req.AvailableVRs)
		rtr.AvailableVRsJSON = model.LongText(vrJSON)
	}
	if req.CommitSync != nil {
		rtr.CommitSync = *req.CommitSync
	}
	if req.CommitTimeoutSec > 0 {
		rtr.CommitTimeoutSec = req.CommitTimeoutSec
	}
	if req.Enabled != nil {
		rtr.Enabled = *req.Enabled
	}

	if err := s.svc.Repo().UpdateRouter(c.Request.Context(), rtr); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	rtr.HasCredential = rtr.EncryptedCredential != ""
	c.JSON(http.StatusOK, rtr)
}

func (s *Server) handleDeleteRouter(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	if err := s.svc.Repo().DeleteRouter(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "router deleted"})
}

func (s *Server) handleTestRouterNetconf(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	summary, err := s.svc.TestRouterNetconf(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": summary})
}

func (s *Server) handleSyncRouterMetadata(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	res, err := s.svc.SyncRouterMetadata(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, res)
}

func (s *Server) handleCollectRouter(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	claims := GetClaims(c)
	count, err := s.svc.CollectRouterPrefixLists(c.Request.Context(), id, claims.Username, 0)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"collected_prefix_lists": count})
}

// --- Logical Systems, Routing Instances, BGP Communities & Product Profiles ---

type logicalSystemReq struct {
	Name        string   `json:"name"`
	RouterIDs   []uint64 `json:"router_ids"`
	Description string   `json:"description"`
	SortOrder   int      `json:"sort_order"`
	Enabled     *bool    `json:"enabled"`
}

func (s *Server) handleListLogicalSystems(c *gin.Context) {
	list, err := s.svc.Repo().ListLogicalSystems(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, list)
}

func (s *Server) handleCreateLogicalSystem(c *gin.Context) {
	var req logicalSystemReq
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "logical-system name is required"})
		return
	}
	rids := req.RouterIDs
	if rids == nil {
		rids = []uint64{}
	}
	ridsJSON, _ := json.Marshal(rids)
	order := req.SortOrder
	if order == 0 {
		order = 100
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	item := model.LogicalSystem{
		Name:          strings.TrimSpace(req.Name),
		RouterIDsJSON: model.LongText(ridsJSON),
		Description:   strings.TrimSpace(req.Description),
		SortOrder:     order,
		Enabled:       enabled,
	}
	if err := s.svc.Repo().CreateLogicalSystem(c.Request.Context(), &item); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, item)
}

func (s *Server) handleUpdateLogicalSystem(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	var req logicalSystemReq
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "logical-system name is required"})
		return
	}
	rids := req.RouterIDs
	if rids == nil {
		rids = []uint64{}
	}
	ridsJSON, _ := json.Marshal(rids)
	order := req.SortOrder
	if order == 0 {
		order = 100
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	item := model.LogicalSystem{
		ID:            id,
		Name:          strings.TrimSpace(req.Name),
		RouterIDsJSON: model.LongText(ridsJSON),
		Description:   strings.TrimSpace(req.Description),
		SortOrder:     order,
		Enabled:       enabled,
	}
	if err := s.svc.Repo().UpdateLogicalSystem(c.Request.Context(), &item); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, item)
}

func (s *Server) handleDeleteLogicalSystem(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	if err := s.svc.Repo().DeleteLogicalSystem(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "logical-system deleted"})
}

type routingInstanceReq struct {
	Name                string   `json:"name"`
	ParentLogicalSystem string   `json:"parent_logical_system"`
	InstanceType        string   `json:"instance_type"`
	RouterIDs           []uint64 `json:"router_ids"`
	Description         string   `json:"description"`
	SortOrder           int      `json:"sort_order"`
	Enabled             *bool    `json:"enabled"`
}

func (s *Server) handleListRoutingInstances(c *gin.Context) {
	list, err := s.svc.Repo().ListRoutingInstances(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, list)
}

func (s *Server) handleCreateRoutingInstance(c *gin.Context) {
	var req routingInstanceReq
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "routing-instance name is required"})
		return
	}
	rids := req.RouterIDs
	if rids == nil {
		rids = []uint64{}
	}
	ridsJSON, _ := json.Marshal(rids)
	order := req.SortOrder
	if order == 0 {
		order = 100
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	item := model.RoutingInstance{
		Name:                strings.TrimSpace(req.Name),
		ParentLogicalSystem: strings.TrimSpace(req.ParentLogicalSystem),
		InstanceType:        nonEmptyStrVal(req.InstanceType, "virtual-router"),
		RouterIDsJSON:       model.LongText(ridsJSON),
		Description:         strings.TrimSpace(req.Description),
		SortOrder:           order,
		Enabled:             enabled,
	}
	if err := s.svc.Repo().CreateRoutingInstance(c.Request.Context(), &item); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, item)
}

func (s *Server) handleUpdateRoutingInstance(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	var req routingInstanceReq
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "routing-instance name is required"})
		return
	}
	rids := req.RouterIDs
	if rids == nil {
		rids = []uint64{}
	}
	ridsJSON, _ := json.Marshal(rids)
	order := req.SortOrder
	if order == 0 {
		order = 100
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	item := model.RoutingInstance{
		ID:                  id,
		Name:                strings.TrimSpace(req.Name),
		ParentLogicalSystem: strings.TrimSpace(req.ParentLogicalSystem),
		InstanceType:        nonEmptyStrVal(req.InstanceType, "virtual-router"),
		RouterIDsJSON:       model.LongText(ridsJSON),
		Description:         strings.TrimSpace(req.Description),
		SortOrder:           order,
		Enabled:             enabled,
	}
	if err := s.svc.Repo().UpdateRoutingInstance(c.Request.Context(), &item); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, item)
}

func (s *Server) handleDeleteRoutingInstance(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	if err := s.svc.Repo().DeleteRoutingInstance(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "routing-instance deleted"})
}

func (s *Server) handleListCommunities(c *gin.Context) {
	list, err := s.svc.Repo().ListCommunities(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, list)
}

func (s *Server) handleCreateCommunity(c *gin.Context) {
	var item model.BGPCommunity
	if err := c.ShouldBindJSON(&item); err != nil || strings.TrimSpace(item.PolicyName) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "policy_name is required"})
		return
	}
	item.ID = 0
	item.PolicyName = strings.TrimSpace(item.PolicyName)
	if item.SortOrder == 0 {
		item.SortOrder = 100
	}
	if err := s.svc.Repo().CreateCommunity(c.Request.Context(), &item); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, item)
}

func (s *Server) handleUpdateCommunity(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	var item model.BGPCommunity
	if err := c.ShouldBindJSON(&item); err != nil || strings.TrimSpace(item.PolicyName) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "policy_name is required"})
		return
	}
	item.ID = id
	if err := s.svc.Repo().UpdateCommunity(c.Request.Context(), &item); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, item)
}

func (s *Server) handleDeleteCommunity(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	if err := s.svc.Repo().DeleteCommunity(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "community deleted"})
}

func (s *Server) handleListProductProfiles(c *gin.Context) {
	list, err := s.svc.Repo().ListProductProfiles(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, list)
}

func (s *Server) handleCreateProductProfile(c *gin.Context) {
	var item model.ProductProfile
	if err := c.ShouldBindJSON(&item); err != nil || strings.TrimSpace(item.Code) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "code and display_name are required"})
		return
	}
	item.ID = 0
	if err := s.svc.Repo().CreateProductProfile(c.Request.Context(), &item); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, item)
}

func (s *Server) handleUpdateProductProfile(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	var item model.ProductProfile
	if err := c.ShouldBindJSON(&item); err != nil || strings.TrimSpace(item.Code) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "code is required"})
		return
	}
	item.ID = id
	if err := s.svc.Repo().UpdateProductProfile(c.Request.Context(), &item); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, item)
}

func (s *Server) handleDeleteProductProfile(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	if err := s.svc.Repo().DeleteProductProfile(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "product profile deleted"})
}

// --- Customers, Multi-ASN & IRR Policy Pool ---

type customerView struct {
	model.Customer
	IRRPolicies []model.IRRPolicy   `json:"irr_policies"`
	Snapshots   []model.IRRSnapshot `json:"snapshots"`
}

func (s *Server) handleListCustomers(c *gin.Context) {
	ctx := c.Request.Context()
	list, err := s.svc.Repo().ListCustomers(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	allPolicies, _ := s.svc.Repo().ListIRRPolicies(ctx, 0)
	polByCust := make(map[uint64][]model.IRRPolicy, len(list))
	for _, pol := range allPolicies {
		polByCust[pol.CustomerID] = append(polByCust[pol.CustomerID], pol)
	}

	out := make([]customerView, len(list))
	for i, cust := range list {
		pols := polByCust[cust.ID]
		if pols == nil {
			pols = []model.IRRPolicy{}
		}
		var snaps []model.IRRSnapshot
		for _, pol := range pols {
			if pol.IsDefault {
				snaps = pol.Snapshots
				break
			}
		}
		if len(snaps) == 0 && len(pols) > 0 {
			snaps = pols[0].Snapshots
		}
		if snaps == nil {
			snaps = []model.IRRSnapshot{}
		}
		out[i] = customerView{Customer: cust, IRRPolicies: pols, Snapshots: snaps}
	}
	c.JSON(http.StatusOK, out)
}

type customerUpsertResp struct {
	model.Customer
	Outcomes []irr.FetchOutcome `json:"outcomes,omitempty"`
}

func normalizeCustomerPayload(item *model.Customer) error {
	if len(item.ASNs) > 0 {
		for _, entry := range item.ASNs {
			if entry.ASN == 0 {
				return errors.New("every customer ASN entry must have a positive ASN")
			}
		}
		if item.ASN == 0 {
			item.ASN = item.ASNs[0].ASN
			item.ASNV6 = item.ASNs[0].ASNV6
		}
	}
	if strings.TrimSpace(item.CustomerCode) == "" || item.ASN == 0 {
		return errors.New("customer_code and valid asn are required")
	}
	item.CustomerCode = strings.ToUpper(strings.TrimSpace(item.CustomerCode))
	normIRRd, irrErr := irr.ValidateIRRServerHost(item.IRRServer)
	if irrErr != nil {
		return irrErr
	}
	item.IRRServer = normIRRd
	if item.MaxMaskV4 < 0 || item.MaxMaskV4 > 32 {
		return errors.New("max_mask_v4 must be 0 (inherit global) or 1-32")
	}
	if item.MaxMaskV6 < 0 || item.MaxMaskV6 > 128 {
		return errors.New("max_mask_v6 must be 0 (inherit global) or 1-128")
	}
	return nil
}

func (s *Server) handleCreateCustomer(c *gin.Context) {
	var item model.Customer
	if err := c.ShouldBindJSON(&item); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	item.ID = 0
	if err := normalizeCustomerPayload(&item); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if item.MaxPrefixesV4 <= 0 {
		item.MaxPrefixesV4 = 100000
	}
	if item.MaxPrefixesV6 <= 0 {
		item.MaxPrefixesV6 = 100000
	}
	if item.DropGuardPct <= 0 {
		item.DropGuardPct = 80
	}
	if err := s.svc.Repo().CreateCustomer(c.Request.Context(), &item); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	resp := customerUpsertResp{Customer: item}
	if c.Query("auto_query") == "1" && item.Enabled {
		if outcomes, rErr := s.svc.RefreshCustomerIRR(c.Request.Context(), item.ID); rErr == nil {
			resp.Outcomes = outcomes
		}
	}
	c.JSON(http.StatusCreated, resp)
}

func (s *Server) handleUpdateCustomer(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	existing, err := s.svc.Repo().GetCustomer(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "customer not found"})
		return
	}
	var item model.Customer
	if err := c.ShouldBindJSON(&item); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	item.ID = existing.ID
	item.CreatedAt = existing.CreatedAt

	profileOnly := c.Query("profile_only") == "1"
	if profileOnly {
		item.AsSetV4 = existing.AsSetV4
		item.AsSetV6 = existing.AsSetV6
		item.IRRServer = existing.IRRServer
		item.AggregateEnabled = existing.AggregateEnabled
		item.MaxMaskV4 = existing.MaxMaskV4
		item.MaxMaskV6 = existing.MaxMaskV6
		item.MaxPrefixesV4 = existing.MaxPrefixesV4
		item.MaxPrefixesV6 = existing.MaxPrefixesV6
		item.DropGuardPct = existing.DropGuardPct
		item.ExtraPrefixesV4JSON = existing.ExtraPrefixesV4JSON
		item.ExtraPrefixesV6JSON = existing.ExtraPrefixesV6JSON
	}

	if err := normalizeCustomerPayload(&item); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := s.svc.Repo().UpdateCustomerWithPolicySync(c.Request.Context(), &item, !profileOnly); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	resp := customerUpsertResp{Customer: item}
	if c.Query("auto_query") == "1" && item.Enabled {
		if outcomes, rErr := s.svc.RefreshCustomerIRR(c.Request.Context(), item.ID); rErr == nil {
			resp.Outcomes = outcomes
		}
	}
	c.JSON(http.StatusOK, resp)
}

func (s *Server) handleDeleteCustomer(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	if err := s.svc.Repo().DeleteCustomer(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "customer deleted"})
}

func (s *Server) handleRefreshCustomerIRR(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	outcomes, err := s.svc.RefreshCustomerIRR(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"outcomes": outcomes})
}

type irrPolicyReq struct {
	CustomerID          uint64          `json:"customer_id"`
	PolicyCode          string          `json:"policy_code"`
	DisplayName         string          `json:"display_name"`
	BoundASNs           []uint32        `json:"bound_asns"`
	OriginASN           uint32          `json:"origin_asn"`
	OriginASNV6         uint32          `json:"origin_asn_v6"`
	AsSetV4             string          `json:"as_set_v4"`
	AsSetV6             string          `json:"as_set_v6"`
	IRRServer           string          `json:"irr_server"`
	AggregateEnabled    *bool           `json:"aggregate_enabled"`
	MaxMaskV4           *int            `json:"max_mask_v4"`
	MaxMaskV6           *int            `json:"max_mask_v6"`
	MaxPrefixesV4       *int            `json:"max_prefixes_v4"`
	MaxPrefixesV6       *int            `json:"max_prefixes_v6"`
	DropGuardPct        *int            `json:"drop_guard_pct"`
	ExtraPrefixesV4JSON *model.LongText `json:"extra_prefixes_v4_json"`
	ExtraPrefixesV6JSON *model.LongText `json:"extra_prefixes_v6_json"`
	SharedPrefixList    *bool           `json:"shared_prefix_list"`
	IsDefault           *bool           `json:"is_default"`
	Enabled             *bool           `json:"enabled"`
	Remark              string          `json:"remark"`
}

type irrPolicyUpsertResp struct {
	model.IRRPolicy
	Outcomes []irr.FetchOutcome `json:"outcomes,omitempty"`
}

func (s *Server) handleListIRRPolicies(c *gin.Context) {
	var custID uint64
	if v, err := strconv.ParseUint(c.Query("customer_id"), 10, 64); err == nil && v > 0 {
		custID = v
	}
	list, err := s.svc.Repo().ListIRRPolicies(c.Request.Context(), custID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, list)
}

func (s *Server) handleCreateIRRPolicy(c *gin.Context) {
	var req irrPolicyReq
	if err := c.ShouldBindJSON(&req); err != nil || req.CustomerID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "customer_id is required"})
		return
	}
	ctx := c.Request.Context()
	cust, err := s.svc.Repo().GetCustomer(ctx, req.CustomerID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "customer not found"})
		return
	}
	for _, b := range req.BoundASNs {
		if b > 0 && !cust.HasASN(b) {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("ASN %d is not registered under customer %s", b, cust.CustomerCode)})
			return
		}
	}
	normIRRd, irrErr := irr.ValidateIRRServerHost(req.IRRServer)
	if irrErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": irrErr.Error()})
		return
	}

	agg := true
	if req.AggregateEnabled != nil {
		agg = *req.AggregateEnabled
	}
	maskV4, maskV6 := 0, 0
	if req.MaxMaskV4 != nil {
		maskV4 = *req.MaxMaskV4
	}
	if req.MaxMaskV6 != nil {
		maskV6 = *req.MaxMaskV6
	}
	if maskV4 < 0 || maskV4 > 32 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "max_mask_v4 must be 0 (inherit global) or 1-32"})
		return
	}
	if maskV6 < 0 || maskV6 > 128 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "max_mask_v6 must be 0 (inherit global) or 1-128"})
		return
	}
	maxPfxV4, maxPfxV6 := 100000, 100000
	if req.MaxPrefixesV4 != nil && *req.MaxPrefixesV4 >= 0 {
		maxPfxV4 = *req.MaxPrefixesV4
	}
	if req.MaxPrefixesV6 != nil && *req.MaxPrefixesV6 >= 0 {
		maxPfxV6 = *req.MaxPrefixesV6
	}
	dropPct := 80
	if req.DropGuardPct != nil && *req.DropGuardPct > 0 {
		dropPct = *req.DropGuardPct
	}
	sharedPL := false
	if req.SharedPrefixList != nil {
		sharedPL = *req.SharedPrefixList
	}
	isDefault := false
	if req.IsDefault != nil {
		isDefault = *req.IsDefault
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	extraV4 := model.LongText("[]")
	if req.ExtraPrefixesV4JSON != nil && strings.TrimSpace(string(*req.ExtraPrefixesV4JSON)) != "" {
		extraV4 = *req.ExtraPrefixesV4JSON
	}
	extraV6 := model.LongText("[]")
	if req.ExtraPrefixesV6JSON != nil && strings.TrimSpace(string(*req.ExtraPrefixesV6JSON)) != "" {
		extraV6 = *req.ExtraPrefixesV6JSON
	}

	originASN := req.OriginASN
	if originASN == 0 {
		if len(req.BoundASNs) > 0 {
			originASN = req.BoundASNs[0]
		} else {
			originASN = cust.ASN
		}
	}
	originASNV6 := req.OriginASNV6
	if originASNV6 == 0 {
		originASNV6 = cust.EffectiveASNForBase(originASN, 6)
		if originASNV6 == originASN {
			originASNV6 = 0
		}
	}

	pol := model.IRRPolicy{
		CustomerID:          cust.ID,
		PolicyCode:          strings.ToUpper(strings.TrimSpace(req.PolicyCode)),
		DisplayName:         strings.TrimSpace(req.DisplayName),
		BoundASNs:           req.BoundASNs,
		OriginASN:           originASN,
		OriginASNV6:         originASNV6,
		AsSetV4:             strings.TrimSpace(req.AsSetV4),
		AsSetV6:             strings.TrimSpace(req.AsSetV6),
		IRRServer:           normIRRd,
		AggregateEnabled:    agg,
		MaxMaskV4:           maskV4,
		MaxMaskV6:           maskV6,
		MaxPrefixesV4:       maxPfxV4,
		MaxPrefixesV6:       maxPfxV6,
		DropGuardPct:        dropPct,
		ExtraPrefixesV4JSON: extraV4,
		ExtraPrefixesV6JSON: extraV6,
		SharedPrefixList:    sharedPL,
		IsDefault:           isDefault,
		Enabled:             enabled,
		Remark:              strings.TrimSpace(req.Remark),
	}
	if err := s.svc.Repo().CreateIRRPolicy(ctx, &pol); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var outcomes []irr.FetchOutcome
	if c.Query("auto_query") == "1" && pol.Enabled {
		if oc, rErr := s.svc.RefreshIRRPolicy(ctx, pol.ID); rErr == nil {
			outcomes = oc
		}
	}
	if enriched, gErr := s.svc.Repo().GetIRRPolicy(ctx, pol.ID); gErr == nil && enriched != nil {
		pol = *enriched
	}
	c.JSON(http.StatusCreated, irrPolicyUpsertResp{IRRPolicy: pol, Outcomes: outcomes})
}

func (s *Server) handleUpdateIRRPolicy(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	ctx := c.Request.Context()
	existing, err := s.svc.Repo().GetIRRPolicy(ctx, id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "IRR policy not found"})
		return
	}
	cust, err := s.svc.Repo().GetCustomer(ctx, existing.CustomerID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "customer not found"})
		return
	}

	var req irrPolicyReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	normIRRd, irrErr := irr.ValidateIRRServerHost(req.IRRServer)
	if irrErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": irrErr.Error()})
		return
	}
	if req.BoundASNs != nil {
		for _, b := range req.BoundASNs {
			if b > 0 && !cust.HasASN(b) {
				c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("ASN %d is not registered under customer %s", b, cust.CustomerCode)})
				return
			}
		}
		existing.BoundASNs = req.BoundASNs
	}
	if strings.TrimSpace(req.PolicyCode) != "" {
		existing.PolicyCode = strings.ToUpper(strings.TrimSpace(req.PolicyCode))
	}
	existing.DisplayName = strings.TrimSpace(req.DisplayName)
	existing.AsSetV4 = strings.TrimSpace(req.AsSetV4)
	existing.AsSetV6 = strings.TrimSpace(req.AsSetV6)
	existing.IRRServer = normIRRd
	existing.Remark = strings.TrimSpace(req.Remark)

	if req.OriginASN > 0 {
		existing.OriginASN = req.OriginASN
	} else if len(existing.BoundASNs) > 0 {
		existing.OriginASN = existing.BoundASNs[0]
	}
	if req.OriginASNV6 > 0 {
		existing.OriginASNV6 = req.OriginASNV6
	}
	if req.AggregateEnabled != nil {
		existing.AggregateEnabled = *req.AggregateEnabled
	}
	if req.MaxMaskV4 != nil {
		if *req.MaxMaskV4 < 0 || *req.MaxMaskV4 > 32 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "max_mask_v4 must be 0 (inherit global) or 1-32"})
			return
		}
		existing.MaxMaskV4 = *req.MaxMaskV4
	}
	if req.MaxMaskV6 != nil {
		if *req.MaxMaskV6 < 0 || *req.MaxMaskV6 > 128 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "max_mask_v6 must be 0 (inherit global) or 1-128"})
			return
		}
		existing.MaxMaskV6 = *req.MaxMaskV6
	}
	if req.MaxPrefixesV4 != nil && *req.MaxPrefixesV4 >= 0 {
		existing.MaxPrefixesV4 = *req.MaxPrefixesV4
	}
	if req.MaxPrefixesV6 != nil && *req.MaxPrefixesV6 >= 0 {
		existing.MaxPrefixesV6 = *req.MaxPrefixesV6
	}
	if req.DropGuardPct != nil && *req.DropGuardPct > 0 {
		existing.DropGuardPct = *req.DropGuardPct
	}
	if req.ExtraPrefixesV4JSON != nil {
		existing.ExtraPrefixesV4JSON = *req.ExtraPrefixesV4JSON
	}
	if req.ExtraPrefixesV6JSON != nil {
		existing.ExtraPrefixesV6JSON = *req.ExtraPrefixesV6JSON
	}
	if req.SharedPrefixList != nil {
		existing.SharedPrefixList = *req.SharedPrefixList
	}
	if req.IsDefault != nil {
		existing.IsDefault = *req.IsDefault
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}

	if err := s.svc.Repo().UpdateIRRPolicy(ctx, existing); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var outcomes []irr.FetchOutcome
	if c.Query("auto_query") == "1" && existing.Enabled {
		if oc, rErr := s.svc.RefreshIRRPolicy(ctx, existing.ID); rErr == nil {
			outcomes = oc
		}
	}
	if enriched, gErr := s.svc.Repo().GetIRRPolicy(ctx, existing.ID); gErr == nil && enriched != nil {
		existing = enriched
	}
	c.JSON(http.StatusOK, irrPolicyUpsertResp{IRRPolicy: *existing, Outcomes: outcomes})
}

func (s *Server) handleDeleteIRRPolicy(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	if err := s.svc.Repo().DeleteIRRPolicy(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "IRR policy deleted"})
}

func (s *Server) handleRefreshIRRPolicy(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	outcomes, err := s.svc.RefreshIRRPolicy(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"outcomes": outcomes})
}

func (s *Server) handleListPolicyRevisions(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	pol, err := s.svc.Repo().GetIRRPolicy(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "IRR policy not found"})
		return
	}
	af, _ := strconv.Atoi(c.DefaultQuery("af", "4"))
	revs, err := s.svc.Repo().ListPolicyIRRRevisions(c.Request.Context(), pol.CustomerID, pol.ID, af)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if c.Query("include_text") != "1" {
		for i := range revs {
			revs[i].CanonicalPrefixesText = ""
			revs[i].DiffFromPrev = ""
		}
	}
	c.JSON(http.StatusOK, revs)
}

func (s *Server) handleGetPolicyDiff(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	pol, err := s.svc.Repo().GetIRRPolicy(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "IRR policy not found"})
		return
	}
	af, _ := strconv.Atoi(c.DefaultQuery("af", "4"))
	fromVer := parseVersionQuery(c.Query("from"))
	toVer := parseVersionQuery(c.Query("to"))
	if fromVer <= 0 || toVer <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "valid from and to version numbers are required (e.g. ?from=v1&to=v2)"})
		return
	}
	revFrom, err := s.svc.Repo().GetPolicyIRRRevisionByVersion(c.Request.Context(), pol.CustomerID, pol.ID, af, fromVer)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "source IRR revision not found"})
		return
	}
	revTo, err := s.svc.Repo().GetPolicyIRRRevisionByVersion(c.Request.Context(), pol.CustomerID, pol.ID, af, toVer)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "target IRR revision not found"})
		return
	}
	d := diff.ComputeUnified(
		"irr/v"+strconv.Itoa(fromVer),
		"irr/v"+strconv.Itoa(toVer),
		string(revFrom.CanonicalPrefixesText),
		string(revTo.CanonicalPrefixesText),
	)
	c.JSON(http.StatusOK, gin.H{
		"from_version":  fromVer,
		"to_version":    toVer,
		"left_text":     revFrom.CanonicalPrefixesText,
		"right_text":    revTo.CanonicalPrefixesText,
		"added_count":   d.AddedCount,
		"removed_count": d.RemovedCount,
		"unified_diff":  d.Unified,
	})
}

func (s *Server) handleListIRRRevisions(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	af, _ := strconv.Atoi(c.DefaultQuery("af", "4"))
	revs, err := s.svc.Repo().ListIRRRevisions(c.Request.Context(), id, af)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if c.Query("include_text") != "1" {
		for i := range revs {
			revs[i].CanonicalPrefixesText = ""
			revs[i].DiffFromPrev = ""
		}
	}
	c.JSON(http.StatusOK, revs)
}

func (s *Server) handleGetIRRDiff(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	af, _ := strconv.Atoi(c.DefaultQuery("af", "4"))
	fromVer := parseVersionQuery(c.Query("from"))
	toVer := parseVersionQuery(c.Query("to"))
	if fromVer <= 0 || toVer <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "valid from and to version numbers are required (e.g. ?from=v1&to=v2)"})
		return
	}
	revFrom, err := s.svc.Repo().GetIRRRevisionByVersion(c.Request.Context(), id, af, fromVer)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "source IRR revision not found"})
		return
	}
	revTo, err := s.svc.Repo().GetIRRRevisionByVersion(c.Request.Context(), id, af, toVer)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "target IRR revision not found"})
		return
	}
	d := diff.ComputeUnified(
		"irr/v"+strconv.Itoa(fromVer),
		"irr/v"+strconv.Itoa(toVer),
		string(revFrom.CanonicalPrefixesText),
		string(revTo.CanonicalPrefixesText),
	)
	c.JSON(http.StatusOK, gin.H{
		"from_version":  fromVer,
		"to_version":    toVer,
		"left_text":     revFrom.CanonicalPrefixesText,
		"right_text":    revTo.CanonicalPrefixesText,
		"added_count":   d.AddedCount,
		"removed_count": d.RemovedCount,
		"unified_diff":  d.Unified,
	})
}

// --- Peers, Turn-Up Config Vault & Router History ---

func (s *Server) handleListPeers(c *gin.Context) {
	var filter repository.PeerFilter
	if v, err := strconv.ParseUint(c.Query("router_id"), 10, 64); err == nil && v > 0 {
		filter.RouterID = v
	}
	if v, err := strconv.ParseUint(c.Query("customer_id"), 10, 64); err == nil && v > 0 {
		filter.CustomerID = v
	}
	if v, err := strconv.ParseUint(c.Query("irr_policy_id"), 10, 64); err == nil && v > 0 {
		filter.IRRPolicyID = v
	}
	if q, exists := c.GetQuery("logical_system"); exists {
		filter.LogicalSystem = &q
	}
	if q, exists := c.GetQuery("routing_instance"); exists {
		filter.RoutingInstance = &q
	}
	filter.SyncMode = c.Query("sync_mode")
	filter.SyncStatus = c.Query("sync_status")

	list, err := s.svc.Repo().ListPeers(c.Request.Context(), filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if c.Query("include_config") != "1" {
		for i := range list {
			list[i].SavedBGPConfigText = ""
		}
	}
	c.JSON(http.StatusOK, list)
}

func (s *Server) handleGetPeer(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	peer, err := s.svc.Repo().GetPeer(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "peer not found"})
		return
	}
	c.JSON(http.StatusOK, peer)
}

func (s *Server) handlePreviewPeerConfig(c *gin.Context) {
	var req service.PeerSpecRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	rtrName := "TARGET-ROUTER"
	rtrID := req.RouterID
	if rtrID == 0 && len(req.RouterIDs) > 0 {
		rtrID = req.RouterIDs[0]
	}
	if rtrID > 0 {
		if rtr, err := s.svc.Repo().GetRouter(c.Request.Context(), rtrID); err == nil {
			rtrName = rtr.Name
		}
	}
	preview, err := s.svc.BuildPeerConfig(c.Request.Context(), req, rtrName, "")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, preview)
}

func (s *Server) handleCreatePeers(c *gin.Context) {
	var req service.PeerSpecRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	created, err := s.svc.CreatePeers(c.Request.Context(), req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"peers": created})
}

func (s *Server) handleUpdatePeer(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	var req service.PeerSpecRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	updated, err := s.svc.UpdatePeer(c.Request.Context(), id, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, updated)
}

func (s *Server) handleDeletePeer(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	if err := s.svc.Repo().DeletePeer(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "peer deleted"})
}

func (s *Server) handleGetPeerBGPConfig(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	peer, err := s.svc.Repo().GetPeer(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "peer not found"})
		return
	}
	if c.Query("download") == "1" {
		c.Header("Content-Disposition", "attachment; filename="+peer.BGPGroupName+".junos.conf")
		c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(peer.SavedBGPConfigText))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"peer_id":          peer.ID,
		"bgp_group_name":   peer.BGPGroupName,
		"prefix_list_name": peer.PrefixListName,
		"router_name":      peer.RouterName,
		"config_text":      peer.SavedBGPConfigText,
		"updated_at":       peer.UpdatedAt,
	})
}

func (s *Server) handleGetPeerLiveDiff(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	payload, err := s.svc.GetPeerLiveDiff(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, payload)
}

func (s *Server) handleListRouterRevisions(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	peer, err := s.svc.Repo().GetPeer(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "peer not found"})
		return
	}
	revs, err := s.svc.Repo().ListRouterPLRevisions(c.Request.Context(), peer.RouterID, peer.LogicalSystem, peer.PrefixListName)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if c.Query("include_text") != "1" {
		for i := range revs {
			revs[i].CanonicalPrefixesText = ""
			revs[i].RawJunosStanza = ""
			revs[i].DiffFromPrev = ""
		}
	}
	c.JSON(http.StatusOK, revs)
}

func (s *Server) handleGetRouterDiff(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	peer, err := s.svc.Repo().GetPeer(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "peer not found"})
		return
	}
	fromVer := parseVersionQuery(c.Query("from"))
	toVer := parseVersionQuery(c.Query("to"))
	if fromVer <= 0 || toVer <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "valid from and to version numbers are required"})
		return
	}
	revFrom, err := s.svc.Repo().GetRouterPLRevisionByVersion(c.Request.Context(), peer.RouterID, peer.LogicalSystem, peer.PrefixListName, fromVer)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "source router revision not found"})
		return
	}
	revTo, err := s.svc.Repo().GetRouterPLRevisionByVersion(c.Request.Context(), peer.RouterID, peer.LogicalSystem, peer.PrefixListName, toVer)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "target router revision not found"})
		return
	}
	d := diff.ComputeUnified(
		"router/v"+strconv.Itoa(fromVer),
		"router/v"+strconv.Itoa(toVer),
		string(revFrom.CanonicalPrefixesText),
		string(revTo.CanonicalPrefixesText),
	)
	c.JSON(http.StatusOK, gin.H{
		"from_version":  fromVer,
		"to_version":    toVer,
		"left_text":     revFrom.CanonicalPrefixesText,
		"right_text":    revTo.CanonicalPrefixesText,
		"left_stanza":   revFrom.RawJunosStanza,
		"right_stanza":  revTo.RawJunosStanza,
		"added_count":   d.AddedCount,
		"removed_count": d.RemovedCount,
		"unified_diff":  d.Unified,
	})
}

func (s *Server) handlePushPeerNow(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	claims := GetClaims(c)
	receipt, err := s.svc.PushPeerNow(c.Request.Context(), id, claims.Username)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, receipt)
}

func (s *Server) handleRollbackPeer(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	verNo := parseVersionQuery(c.Param("version_no"))
	if verNo <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid version_no"})
		return
	}
	claims := GetClaims(c)
	receipt, err := s.svc.RollbackPeerToVersion(c.Request.Context(), id, verNo, claims.Username)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, receipt)
}

func (s *Server) handleGetPeerLogs(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "500"))
	entries, err := s.svc.Logs().QueryLogs("peer-sync", id, c.Query("q"), limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, entries)
}

// --- Approval Tasks & System Logs ---

func (s *Server) handleListPendingTasks(c *gin.Context) {
	list, err := s.svc.Repo().ListSyncTasks(c.Request.Context(), model.TaskStatusPendingApproval, 2000)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, list)
}

func (s *Server) handleListTasks(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "1000"))
	list, err := s.svc.Repo().ListSyncTasks(c.Request.Context(), c.Query("status"), limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, list)
}

func (s *Server) handleApproveTask(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	claims := GetClaims(c)
	succeeded, err := s.svc.ApproveAndPushTasks(c.Request.Context(), []uint64{id}, claims.Username)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error(), "succeeded": succeeded})
		return
	}
	c.JSON(http.StatusOK, gin.H{"succeeded": succeeded})
}

func (s *Server) handleRejectTask(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	task, err := s.svc.Repo().GetSyncTask(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "task not found"})
		return
	}
	claims := GetClaims(c)
	now := time.Now()
	task.Status = model.TaskStatusRejected
	task.ApprovedBy = claims.Username
	task.ApprovedAt = &now
	_ = s.svc.Repo().UpdateSyncTask(c.Request.Context(), task)
	_ = s.svc.Repo().UpdatePeerSyncStatus(c.Request.Context(), task.PeerID, model.SyncStatusDrifted)
	c.JSON(http.StatusOK, gin.H{"message": "task rejected"})
}

func (s *Server) handleBatchApproveTasks(c *gin.Context) {
	var req struct {
		TaskIDs []uint64 `json:"task_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.TaskIDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "task_ids array is required"})
		return
	}
	claims := GetClaims(c)
	succeeded, err := s.svc.ApproveAndPushTasks(c.Request.Context(), req.TaskIDs, claims.Username)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error(), "succeeded": succeeded})
		return
	}
	c.JSON(http.StatusOK, gin.H{"succeeded": succeeded})
}

func (s *Server) handleQueryLogs(c *gin.Context) {
	logType := c.DefaultQuery("type", "peer-sync")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "1000"))
	peerID, _ := strconv.ParseUint(c.Query("peer_id"), 10, 64)
	entries, err := s.svc.Logs().QueryLogs(logType, peerID, c.Query("q"), limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, entries)
}

func (s *Server) handleListAuditLogs(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "1000"))
	list, err := s.svc.Repo().ListAuditLogs(c.Request.Context(), c.Query("q"), limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, list)
}

// --- Helpers ---

func parseIDParam(c *gin.Context, name string) (uint64, bool) {
	id, err := strconv.ParseUint(c.Param(name), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid numeric ID"})
		return 0, false
	}
	return id, true
}

func parseVersionQuery(s string) int {
	s = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "v")
	n, _ := strconv.Atoi(s)
	return n
}

func nonEmptyStrVal(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return strings.TrimSpace(s)
}

func nonNilSlice(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}
