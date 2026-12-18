package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ilham/presensi-online/backend/internal/domain"
)

// Mock repos for SessionUseCase tests
type mockScheduleRepo struct {
	schedule *domain.ClassSchedule
	err      error
}

func (m *mockScheduleRepo) Upsert(ctx context.Context, cs *domain.ClassSchedule) error { return nil }
func (m *mockScheduleRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.ClassSchedule, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.schedule, nil
}
func (m *mockScheduleRepo) FindByExternalID(ctx context.Context, externalID string) (*domain.ClassSchedule, error) {
	return nil, nil
}
func (m *mockScheduleRepo) FindTodayByLecturer(ctx context.Context, lecturerID uuid.UUID, dayOfWeek int) ([]*domain.ClassSchedule, error) {
	return nil, nil
}
func (m *mockScheduleRepo) FindTodayByStudent(ctx context.Context, studentID uuid.UUID, dayOfWeek int) ([]*domain.ClassSchedule, error) {
	return nil, nil
}
func (m *mockScheduleRepo) FindByLecturerWithDetails(ctx context.Context, lecturerID uuid.UUID) ([]*domain.ClassScheduleDetail, error) {
	return nil, nil
}
func (m *mockScheduleRepo) FindByStudentWithDetails(ctx context.Context, studentID uuid.UUID) ([]*domain.ClassScheduleDetail, error) {
	return nil, nil
}

type mockStudyPlanRepo struct {
	enrolled bool
	err      error
}

func (m *mockStudyPlanRepo) Upsert(ctx context.Context, sp *domain.StudyPlan) error { return nil }
func (m *mockStudyPlanRepo) IsEnrolled(ctx context.Context, studentID, scheduleID uuid.UUID) (bool, error) {
	return m.enrolled, m.err
}
func (m *mockStudyPlanRepo) FindByStudentID(ctx context.Context, studentID uuid.UUID) ([]*domain.StudyPlan, error) {
	return nil, nil
}
func (m *mockStudyPlanRepo) FindEnrolledStudentsByScheduleID(ctx context.Context, scheduleID uuid.UUID) ([]*domain.EnrolledStudent, error) {
	return nil, nil
}

type mockSessionRepo struct {
	sessionByID     *domain.ClassSession
	expiredSessions []*domain.ClassSession
	closedSessions  []uuid.UUID
}

func (m *mockSessionRepo) Create(ctx context.Context, cs *domain.ClassSession) error { return nil }
func (m *mockSessionRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.ClassSession, error) {
	if m.sessionByID != nil && m.sessionByID.ID == id {
		return m.sessionByID, nil
	}
	return nil, nil
}
func (m *mockSessionRepo) FindByScheduleID(ctx context.Context, scheduleID uuid.UUID) ([]*domain.ClassSession, error) {
	return nil, nil
}
func (m *mockSessionRepo) FindActiveByScheduleID(ctx context.Context, scheduleID uuid.UUID) (*domain.ClassSession, error) {
	return nil, nil
}
func (m *mockSessionRepo) FindExpiredOpenSessions(ctx context.Context) ([]*domain.ClassSession, error) {
	return m.expiredSessions, nil
}
func (m *mockSessionRepo) Close(ctx context.Context, sessionID uuid.UUID, bapTopic *string) error {
	m.closedSessions = append(m.closedSessions, sessionID)
	return nil
}

type mockAttendanceRepo struct {
	autoMarkedAlpaSessions []uuid.UUID
}

func (m *mockAttendanceRepo) Create(ctx context.Context, a *domain.Attendance) error { return nil }
func (m *mockAttendanceRepo) FindBySessionAndStudent(ctx context.Context, sessionID, studentID uuid.UUID) (*domain.Attendance, error) {
	return nil, nil
}
func (m *mockAttendanceRepo) FindBySessionID(ctx context.Context, sessionID uuid.UUID) ([]*domain.Attendance, error) {
	return nil, nil
}
func (m *mockAttendanceRepo) GetAttendeesBySessionID(ctx context.Context, sessionID uuid.UUID) ([]*domain.AttendeeDetail, error) {
	return nil, nil
}
func (m *mockAttendanceRepo) Update(ctx context.Context, a *domain.Attendance) error { return nil }
func (m *mockAttendanceRepo) GetSummaryByStudentAndSchedule(ctx context.Context, studentID, scheduleID uuid.UUID) (map[domain.AttendanceStatus]int, error) {
	return nil, nil
}
func (m *mockAttendanceRepo) GetClassRecap(ctx context.Context, scheduleID uuid.UUID) (*domain.ClassAttendanceRecap, error) {
	return nil, nil
}
func (m *mockAttendanceRepo) MarkPermission(ctx context.Context, sessionID, studentID, lecturerID uuid.UUID, status domain.AttendanceStatus, notes string) error {
	return nil
}
func (m *mockAttendanceRepo) GetPermissionsByLecturer(ctx context.Context, lecturerID uuid.UUID, pendingOnly bool) ([]*domain.PermissionApprovalItem, error) {
	return nil, nil
}
func (m *mockAttendanceRepo) ApprovePermission(ctx context.Context, attendanceID, lecturerID uuid.UUID, approved bool, notes string) error {
	return nil
}
func (m *mockAttendanceRepo) SubmitPermissionRequest(ctx context.Context, sessionID, studentID uuid.UUID, status domain.AttendanceStatus, notes string, attachmentURL *string) (*domain.Attendance, error) {
	return nil, nil
}
func (m *mockAttendanceRepo) AutoMarkAlpa(ctx context.Context, sessionID, scheduleID uuid.UUID) error {
	m.autoMarkedAlpaSessions = append(m.autoMarkedAlpaSessions, sessionID)
	return nil
}
func (m *mockAttendanceRepo) FindHistoryByStudentID(ctx context.Context, studentID uuid.UUID) ([]*domain.StudentAttendanceHistoryItem, error) {
	return nil, nil
}

type mockQRCache struct{}

func (m *mockQRCache) SetSeed(ctx context.Context, sessionID uuid.UUID, seed string) error {
	return nil
}
func (m *mockQRCache) GetSeed(ctx context.Context, sessionID uuid.UUID) (string, error) {
	return "test-seed", nil
}
func (m *mockQRCache) ValidateToken(ctx context.Context, sessionID uuid.UUID, token string) (bool, error) {
	return true, nil
}
func (m *mockQRCache) GenerateCurrentToken(ctx context.Context, sessionID uuid.UUID) (string, int64, error) {
	return "test-token", 5, nil
}
func (m *mockQRCache) DeleteSeed(ctx context.Context, sessionID uuid.UUID) error { return nil }

type mockSessionCache struct{}

func (m *mockSessionCache) SetActiveSession(ctx context.Context, scheduleID, sessionID uuid.UUID) error {
	return nil
}
func (m *mockSessionCache) GetActiveSession(ctx context.Context, scheduleID uuid.UUID) (uuid.UUID, error) {
	return uuid.Nil, nil
}
func (m *mockSessionCache) DeleteActiveSession(ctx context.Context, scheduleID uuid.UUID) error {
	return nil
}

func TestAuthorizeScheduleAccess(t *testing.T) {
	scheduleID := uuid.New()
	lecturerID := uuid.New()
	otherLecturerID := uuid.New()
	studentID := uuid.New()

	sched := &domain.ClassSchedule{
		ID:         scheduleID,
		LecturerID: lecturerID,
	}

	tests := []struct {
		name                 string
		userID               uuid.UUID
		role                 domain.UserRole
		allowEnrolledStudent bool
		enrolled             bool
		wantErr              error
	}{
		{
			name:                 "Superadmin has full access",
			userID:               uuid.New(),
			role:                 domain.RoleSuperadmin,
			allowEnrolledStudent: false,
			wantErr:              nil,
		},
		{
			name:                 "Admin prodi has full access",
			userID:               uuid.New(),
			role:                 domain.RoleAdminProdi,
			allowEnrolledStudent: false,
			wantErr:              nil,
		},
		{
			name:                 "Lecturer assigned to schedule is allowed",
			userID:               lecturerID,
			role:                 domain.RoleDosen,
			allowEnrolledStudent: false,
			wantErr:              nil,
		},
		{
			name:                 "Lecturer not assigned to schedule is forbidden (anti-IDOR)",
			userID:               otherLecturerID,
			role:                 domain.RoleDosen,
			allowEnrolledStudent: false,
			wantErr:              domain.ErrForbidden,
		},
		{
			name:                 "Student not allowed when allowEnrolledStudent is false (e.g. roster)",
			userID:               studentID,
			role:                 domain.RoleMahasiswa,
			allowEnrolledStudent: false,
			enrolled:             true,
			wantErr:              domain.ErrForbidden,
		},
		{
			name:                 "Enrolled student allowed when allowEnrolledStudent is true (e.g. recap/sessions)",
			userID:               studentID,
			role:                 domain.RoleMahasiswa,
			allowEnrolledStudent: true,
			enrolled:             true,
			wantErr:              nil,
		},
		{
			name:                 "Unenrolled student is forbidden",
			userID:               studentID,
			role:                 domain.RoleMahasiswa,
			allowEnrolledStudent: true,
			enrolled:             false,
			wantErr:              domain.ErrForbidden,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			schedRepo := &mockScheduleRepo{schedule: sched}
			spRepo := &mockStudyPlanRepo{enrolled: tc.enrolled}
			sessRepo := &mockSessionRepo{}
			attRepo := &mockAttendanceRepo{}

			uc := NewSessionUseCase(sessRepo, schedRepo, spRepo, attRepo, &mockQRCache{}, &mockSessionCache{}, nil, 5)
			err := uc.AuthorizeScheduleAccess(context.Background(), scheduleID, tc.userID, tc.role, tc.allowEnrolledStudent)

			if tc.wantErr == nil && err != nil {
				t.Fatalf("expected nil error, got %v", err)
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("expected error %v, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestAutoCloseExpiredSessions(t *testing.T) {
	expiredSessionID := uuid.New()
	scheduleID := uuid.New()
	pastTime := time.Now().Add(-10 * time.Minute)

	sessRepo := &mockSessionRepo{
		expiredSessions: []*domain.ClassSession{
			{
				ID:         expiredSessionID,
				ScheduleID: scheduleID,
				MeetingNo:  1,
				IsOpen:     true,
				ExpiresAt:  &pastTime,
			},
		},
	}
	attRepo := &mockAttendanceRepo{}

	uc := NewSessionUseCase(sessRepo, &mockScheduleRepo{}, &mockStudyPlanRepo{}, attRepo, &mockQRCache{}, &mockSessionCache{}, nil, 5)

	closedCount, err := uc.AutoCloseExpiredSessions(context.Background())
	if err != nil {
		t.Fatalf("AutoCloseExpiredSessions failed: %v", err)
	}

	if closedCount != 1 {
		t.Errorf("expected 1 session closed, got %d", closedCount)
	}
	if len(sessRepo.closedSessions) != 1 || sessRepo.closedSessions[0] != expiredSessionID {
		t.Errorf("expected session %s to be closed, got %v", expiredSessionID, sessRepo.closedSessions)
	}
	if len(attRepo.autoMarkedAlpaSessions) != 1 || attRepo.autoMarkedAlpaSessions[0] != expiredSessionID {
		t.Errorf("expected session %s to have auto-marked alpa, got %v", expiredSessionID, attRepo.autoMarkedAlpaSessions)
	}
}

func TestMarkPermissionAllowsClosedSessionAndEnforcesOwnership(t *testing.T) {
	sessionID := uuid.New()
	scheduleID := uuid.New()
	lecturerID := uuid.New()
	otherLecturerID := uuid.New()
	studentID := uuid.New()

	sessRepo := &mockSessionRepo{
		sessionByID: &domain.ClassSession{
			ID:         sessionID,
			ScheduleID: scheduleID,
			MeetingNo:  2,
			IsOpen:     false,
		},
	}
	schedRepo := &mockScheduleRepo{
		schedule: &domain.ClassSchedule{
			ID:         scheduleID,
			LecturerID: lecturerID,
			CourseName: "Pemrograman Web",
		},
	}
	attRepo := &mockAttendanceRepo{}
	uc := NewSessionUseCase(sessRepo, schedRepo, &mockStudyPlanRepo{}, attRepo, &mockQRCache{}, &mockSessionCache{}, nil, 5)

	// Owner lecturer can correct attendance on a closed session
	if err := uc.MarkPermission(context.Background(), sessionID, studentID, lecturerID, domain.StatusIzin, "Izin via WA"); err != nil {
		t.Fatalf("expected MarkPermission on closed session to succeed for owner, got %v", err)
	}

	// Non-owner lecturer is forbidden
	if err := uc.MarkPermission(context.Background(), sessionID, studentID, otherLecturerID, domain.StatusIzin, ""); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for non-owner lecturer, got %v", err)
	}
}
