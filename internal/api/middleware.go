// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"strings"
	"time"

	"irr-prefixpilot/internal/model"
	"irr-prefixpilot/internal/repository"
	"irr-prefixpilot/pkg/crypto"
	"irr-prefixpilot/pkg/logger"

	"github.com/gin-gonic/gin"
)

const ctxClaimsKey = "ipp_claims"

// AuthMiddleware validates Bearer JWT tokens and attaches user claims to the Gin context.
func AuthMiddleware(jwtSecret string) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
		if !strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing or invalid Authorization bearer token"})
			return
		}
		tokenStr := strings.TrimSpace(authHeader[7:])
		claims, err := crypto.ParseJWT(jwtSecret, tokenStr)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired token"})
			return
		}
		c.Set(ctxClaimsKey, claims)
		c.Next()
	}
}

// RequireRoles restricts route access to specific RBAC roles (e.g., admin, operator).
func RequireRoles(allowed ...string) gin.HandlerFunc {
	roleSet := make(map[string]struct{}, len(allowed))
	for _, r := range allowed {
		roleSet[r] = struct{}{}
	}
	return func(c *gin.Context) {
		claims := GetClaims(c)
		if claims == nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "authentication required"})
			return
		}
		if _, ok := roleSet[claims.Role]; !ok {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "insufficient role permissions"})
			return
		}
		c.Next()
	}
}

// GetClaims extracts authenticated JWT claims from the Gin context.
func GetClaims(c *gin.Context) *crypto.Claims {
	v, ok := c.Get(ctxClaimsKey)
	if !ok {
		return nil
	}
	claims, _ := v.(*crypto.Claims)
	return claims
}

// AccessAndAuditMiddleware logs HTTP access to system.log and persists mutating requests to audit_logs.
func AccessAndAuditMiddleware(repo *repository.Repository, logs *logger.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()

		path := c.Request.URL.Path
		if !strings.HasPrefix(path, "/api/") {
			return
		}

		status := c.Writer.Status()
		durMs := time.Since(start).Milliseconds()
		claims := GetClaims(c)
		username := "anonymous"
		role := ""
		if claims != nil {
			username = claims.Username
			role = claims.Role
		}

		logs.System.Info("http_request",
			"method", c.Request.Method,
			"path", path,
			"status", status,
			"duration_ms", durMs,
			"user", username,
			"ip", c.ClientIP(),
		)

		// Record mutating operations (POST/PUT/DELETE excluding login/preview) in audit_logs.
		method := c.Request.Method
		if (method == http.MethodPost || method == http.MethodPut || method == http.MethodDelete) &&
			status < 400 &&
			!strings.HasSuffix(path, "/auth/login") &&
			!strings.HasSuffix(path, "/cron-preview") &&
			!strings.HasSuffix(path, "/preview-config") {
			_ = repo.CreateAuditLog(c.Request.Context(), &model.AuditLog{
				Username:   username,
				Role:       role,
				Action:     method + " " + path,
				TargetType: inferTargetType(path),
				TargetID:   c.Param("id"),
				ClientIP:   c.ClientIP(),
				Detail:     model.LongText("HTTP " + http.StatusText(status)),
			})
		}
	}
}

func inferTargetType(path string) string {
	parts := strings.Split(strings.TrimPrefix(path, "/api/v1/"), "/")
	if len(parts) > 0 {
		return parts[0]
	}
	return "system"
}
