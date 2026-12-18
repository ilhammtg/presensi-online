package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/ilham/presensi-online/backend/internal/app"
	authmw "github.com/ilham/presensi-online/backend/internal/middleware/auth"
)

// NotificationHandler serves user notifications and push token registration.
type NotificationHandler struct {
	notifUC *app.NotificationUseCase
}

// NewNotificationHandler creates a new NotificationHandler.
func NewNotificationHandler(notifUC *app.NotificationUseCase) *NotificationHandler {
	return &NotificationHandler{notifUC: notifUC}
}

// ListNotifications handles GET /v1/notifications.
func (h *NotificationHandler) ListNotifications(c *gin.Context) {
	userID, ok := authmw.GetUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	unreadOnly := c.Query("unread_only") == "true"
	items, unreadCount, err := h.notifUC.List(c.Request.Context(), userID, unreadOnly, 50)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"notifications": items,
		"unread_count":  unreadCount,
	})
}

// MarkAsRead handles PATCH /v1/notifications/:id/read.
func (h *NotificationHandler) MarkAsRead(c *gin.Context) {
	userID, ok := authmw.GetUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	notifID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid notification id"})
		return
	}

	if err := h.notifUC.MarkRead(c.Request.Context(), notifID, userID); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "notifikasi tidak ditemukan"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "notifikasi ditandai telah dibaca"})
}

// MarkAllAsRead handles POST /v1/notifications/read-all.
func (h *NotificationHandler) MarkAllAsRead(c *gin.Context) {
	userID, ok := authmw.GetUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	if err := h.notifUC.MarkAllRead(c.Request.Context(), userID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "semua notifikasi ditandai telah dibaca"})
}

type registerPushTokenRequest struct {
	Token    string `json:"token" binding:"required"`
	Platform string `json:"platform"`
}

// RegisterPushToken handles POST /v1/notifications/device-token.
func (h *NotificationHandler) RegisterPushToken(c *gin.Context) {
	userID, ok := authmw.GetUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	var req registerPushTokenRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid token payload"})
		return
	}

	if err := h.notifUC.RegisterPushToken(c.Request.Context(), userID, req.Token, req.Platform); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "device push token registered"})
}
