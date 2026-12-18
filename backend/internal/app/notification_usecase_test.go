package app

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/ilham/presensi-online/backend/internal/domain"
)

type mockNotificationRepo struct {
	created []*domain.Notification
	tokens  map[uuid.UUID]string
}

func (m *mockNotificationRepo) Create(ctx context.Context, n *domain.Notification) error {
	m.created = append(m.created, n)
	return nil
}
func (m *mockNotificationRepo) CreateBulk(ctx context.Context, notifications []*domain.Notification) error {
	m.created = append(m.created, notifications...)
	return nil
}
func (m *mockNotificationRepo) FindByUserID(ctx context.Context, userID uuid.UUID, unreadOnly bool, limit int) ([]*domain.Notification, error) {
	var out []*domain.Notification
	for _, n := range m.created {
		if n.UserID == userID && (!unreadOnly || !n.IsRead) {
			out = append(out, n)
		}
	}
	return out, nil
}
func (m *mockNotificationRepo) CountUnread(ctx context.Context, userID uuid.UUID) (int, error) {
	c := 0
	for _, n := range m.created {
		if n.UserID == userID && !n.IsRead {
			c++
		}
	}
	return c, nil
}
func (m *mockNotificationRepo) MarkAsRead(ctx context.Context, id, userID uuid.UUID) error {
	for _, n := range m.created {
		if n.ID == id && n.UserID == userID {
			n.IsRead = true
			return nil
		}
	}
	return domain.ErrNotFound
}
func (m *mockNotificationRepo) MarkAllAsRead(ctx context.Context, userID uuid.UUID) error {
	for _, n := range m.created {
		if n.UserID == userID {
			n.IsRead = true
		}
	}
	return nil
}
func (m *mockNotificationRepo) UpsertPushToken(ctx context.Context, userID uuid.UUID, token, platform string) error {
	if m.tokens == nil {
		m.tokens = map[uuid.UUID]string{}
	}
	m.tokens[userID] = token
	return nil
}

type mockNotificationBroadcaster struct {
	pushed []*domain.Notification
}

func (m *mockNotificationBroadcaster) BroadcastNotification(userID uuid.UUID, notif *domain.Notification) {
	m.pushed = append(m.pushed, notif)
}

func TestNotificationUseCase(t *testing.T) {
	repo := &mockNotificationRepo{}
	bc := &mockNotificationBroadcaster{}
	uc := NewNotificationUseCase(repo, bc)

	u1 := uuid.New()
	u2 := uuid.New()

	uc.NotifyUsers(context.Background(), []uuid.UUID{u1, u2}, "Presensi Dibuka", "Pertemuan 1", "session_opened", map[string]interface{}{"meeting_no": 1})

	if len(repo.created) != 2 {
		t.Fatalf("expected 2 stored notifications, got %d", len(repo.created))
	}
	if len(bc.pushed) != 2 {
		t.Fatalf("expected 2 pushed WS notifications, got %d", len(bc.pushed))
	}

	list, unread, err := uc.List(context.Background(), u1, false, 10)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if unread != 1 || len(list) != 1 {
		t.Fatalf("expected 1 unread notification for u1, got unread=%d len=%d", unread, len(list))
	}

	if err := uc.MarkRead(context.Background(), list[0].ID, u1); err != nil {
		t.Fatalf("MarkRead failed: %v", err)
	}

	_, unreadAfter, _ := uc.List(context.Background(), u1, false, 10)
	if unreadAfter != 0 {
		t.Errorf("expected 0 unread after MarkRead, got %d", unreadAfter)
	}
}
