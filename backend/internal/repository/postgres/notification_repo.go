package postgres

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ilham/presensi-online/backend/internal/domain"
)

// NotificationRepo implements domain.NotificationRepository with PostgreSQL.
type NotificationRepo struct {
	db *pgxpool.Pool
}

// NewNotificationRepo creates a new NotificationRepo.
func NewNotificationRepo(db *pgxpool.Pool) *NotificationRepo {
	return &NotificationRepo{db: db}
}

func (r *NotificationRepo) Create(ctx context.Context, n *domain.Notification) error {
	if n.ID == uuid.Nil {
		n.ID = uuid.New()
	}
	if n.Type == "" {
		n.Type = "info"
	}
	dataBytes, err := json.Marshal(n.Data)
	if err != nil || n.Data == nil {
		dataBytes = []byte("{}")
	}

	err = r.db.QueryRow(ctx, `
		INSERT INTO notifications (id, user_id, title, body, type, data, is_read)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7)
		RETURNING created_at
	`, n.ID, n.UserID, n.Title, n.Body, n.Type, string(dataBytes), n.IsRead).Scan(&n.CreatedAt)
	if err != nil {
		return fmt.Errorf("NotificationRepo.Create: %w", err)
	}
	return nil
}

func (r *NotificationRepo) CreateBulk(ctx context.Context, notifications []*domain.Notification) error {
	if len(notifications) == 0 {
		return nil
	}
	for _, n := range notifications {
		if err := r.Create(ctx, n); err != nil {
			return err
		}
	}
	return nil
}

func (r *NotificationRepo) FindByUserID(ctx context.Context, userID uuid.UUID, unreadOnly bool, limit int) ([]*domain.Notification, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}

	query := `
		SELECT id, user_id, title, body, type, data, is_read, created_at
		FROM notifications
		WHERE user_id = $1
	`
	if unreadOnly {
		query += " AND is_read = FALSE"
	}
	query += " ORDER BY created_at DESC LIMIT $2"

	rows, err := r.db.Query(ctx, query, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("NotificationRepo.FindByUserID: %w", err)
	}
	defer rows.Close()

	var list []*domain.Notification
	for rows.Next() {
		n := &domain.Notification{}
		var rawData []byte
		if err := rows.Scan(&n.ID, &n.UserID, &n.Title, &n.Body, &n.Type, &rawData, &n.IsRead, &n.CreatedAt); err != nil {
			return nil, fmt.Errorf("NotificationRepo.FindByUserID scan: %w", err)
		}
		if len(rawData) > 0 {
			_ = json.Unmarshal(rawData, &n.Data)
		}
		list = append(list, n)
	}
	return list, rows.Err()
}

func (r *NotificationRepo) CountUnread(ctx context.Context, userID uuid.UUID) (int, error) {
	var count int
	err := r.db.QueryRow(ctx, `
		SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND is_read = FALSE
	`, userID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("NotificationRepo.CountUnread: %w", err)
	}
	return count, nil
}

func (r *NotificationRepo) MarkAsRead(ctx context.Context, id, userID uuid.UUID) error {
	tag, err := r.db.Exec(ctx, `
		UPDATE notifications SET is_read = TRUE
		WHERE id = $1 AND user_id = $2
	`, id, userID)
	if err != nil {
		return fmt.Errorf("NotificationRepo.MarkAsRead: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *NotificationRepo) MarkAllAsRead(ctx context.Context, userID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `
		UPDATE notifications SET is_read = TRUE
		WHERE user_id = $1 AND is_read = FALSE
	`, userID)
	if err != nil {
		return fmt.Errorf("NotificationRepo.MarkAllAsRead: %w", err)
	}
	return nil
}

func (r *NotificationRepo) UpsertPushToken(ctx context.Context, userID uuid.UUID, token, platform string) error {
	if platform == "" {
		platform = "android"
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO user_push_tokens (user_id, token, platform, updated_at)
		VALUES ($1, $2, $3, CURRENT_TIMESTAMP)
		ON CONFLICT (user_id, token) DO UPDATE SET
			platform = EXCLUDED.platform,
			updated_at = CURRENT_TIMESTAMP
	`, userID, token, platform)
	if err != nil {
		return fmt.Errorf("NotificationRepo.UpsertPushToken: %w", err)
	}
	return nil
}
