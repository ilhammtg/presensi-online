package app

import (
	"context"

	"github.com/google/uuid"

	"github.com/ilham/presensi-online/backend/internal/domain"
)

// NotificationBroadcaster pushes real-time notification events to connected WebSocket clients.
type NotificationBroadcaster interface {
	BroadcastNotification(userID uuid.UUID, notif *domain.Notification)
}

// NotificationUseCase handles persisting and pushing notifications to users.
type NotificationUseCase struct {
	repo        domain.NotificationRepository
	broadcaster NotificationBroadcaster
}

// NewNotificationUseCase creates a new NotificationUseCase.
func NewNotificationUseCase(repo domain.NotificationRepository, broadcaster NotificationBroadcaster) *NotificationUseCase {
	return &NotificationUseCase{
		repo:        repo,
		broadcaster: broadcaster,
	}
}

// NotifyUser persists a notification and broadcasts it via WebSocket.
func (uc *NotificationUseCase) NotifyUser(ctx context.Context, userID uuid.UUID, title, body, notifType string, data map[string]interface{}) {
	if uc == nil || uc.repo == nil || userID == uuid.Nil {
		return
	}
	notif := &domain.Notification{
		ID:     uuid.New(),
		UserID: userID,
		Title:  title,
		Body:   body,
		Type:   notifType,
		Data:   data,
	}
	if err := uc.repo.Create(ctx, notif); err != nil {
		return
	}
	if uc.broadcaster != nil {
		uc.broadcaster.BroadcastNotification(userID, notif)
	}
}

// NotifyUsers persists notifications for multiple users and broadcasts each via WebSocket.
func (uc *NotificationUseCase) NotifyUsers(ctx context.Context, userIDs []uuid.UUID, title, body, notifType string, data map[string]interface{}) {
	if uc == nil || uc.repo == nil || len(userIDs) == 0 {
		return
	}
	notifs := make([]*domain.Notification, 0, len(userIDs))
	for _, uid := range userIDs {
		if uid == uuid.Nil {
			continue
		}
		notifs = append(notifs, &domain.Notification{
			ID:     uuid.New(),
			UserID: uid,
			Title:  title,
			Body:   body,
			Type:   notifType,
			Data:   data,
		})
	}
	if len(notifs) == 0 {
		return
	}
	if err := uc.repo.CreateBulk(ctx, notifs); err != nil {
		return
	}
	if uc.broadcaster != nil {
		for _, n := range notifs {
			uc.broadcaster.BroadcastNotification(n.UserID, n)
		}
	}
}

func (uc *NotificationUseCase) List(ctx context.Context, userID uuid.UUID, unreadOnly bool, limit int) ([]*domain.Notification, int, error) {
	items, err := uc.repo.FindByUserID(ctx, userID, unreadOnly, limit)
	if err != nil {
		return nil, 0, err
	}
	unread, err := uc.repo.CountUnread(ctx, userID)
	if err != nil {
		unread = 0
	}
	if items == nil {
		items = []*domain.Notification{}
	}
	return items, unread, nil
}

func (uc *NotificationUseCase) MarkRead(ctx context.Context, notifID, userID uuid.UUID) error {
	return uc.repo.MarkAsRead(ctx, notifID, userID)
}

func (uc *NotificationUseCase) MarkAllRead(ctx context.Context, userID uuid.UUID) error {
	return uc.repo.MarkAllAsRead(ctx, userID)
}

func (uc *NotificationUseCase) RegisterPushToken(ctx context.Context, userID uuid.UUID, token, platform string) error {
	return uc.repo.UpsertPushToken(ctx, userID, token, platform)
}
