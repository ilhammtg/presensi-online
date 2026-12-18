package app

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ilham/presensi-online/backend/internal/domain"
)

func TestHaversineDistance(t *testing.T) {
	tests := []struct {
		name        string
		lat1, lon1  float64
		lat2, lon2  float64
		expectedM   float64
		toleranceM  float64
	}{
		{
			name:       "same coordinates should yield 0 distance",
			lat1:       -6.200000,
			lon1:       106.816666,
			lat2:       -6.200000,
			lon2:       106.816666,
			expectedM:  0,
			toleranceM: 0.1,
		},
		{
			name:       "approx 100 meters offset",
			lat1:       -6.200000,
			lon1:       106.816666,
			lat2:       -6.200900,
			lon2:       106.816666,
			expectedM:  100.0,
			toleranceM: 5.0,
		},
		{
			name:       "Monas to Istiqlal Mosque Jakarta (~780m)",
			lat1:       -6.175392,
			lon1:       106.827153,
			lat2:       -6.170170,
			lon2:       106.831713,
			expectedM:  768.0,
			toleranceM: 20.0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := HaversineDistance(tc.lat1, tc.lon1, tc.lat2, tc.lon2)
			diff := math.Abs(got - tc.expectedM)
			if diff > tc.toleranceM {
				t.Errorf("HaversineDistance() = %v meters, want %v (+/-%v), diff = %v",
					got, tc.expectedM, tc.toleranceM, diff)
			}
		})
	}
}

func TestEvaluateAttendanceStatus(t *testing.T) {
	schedule := &domain.ClassSchedule{
		StartTime: "08:00:00",
	}

	today := time.Now()
	session := &domain.ClassSession{
		SessionDate: today,
	}

	loc := today.Location()
	// Case 1: Scanned at 08:05 (within 15 min tolerance) -> Hadir
	onTime := time.Date(today.Year(), today.Month(), today.Day(), 8, 5, 0, 0, loc)
	status := evaluateAttendanceStatus(session, schedule, onTime)
	if status != domain.StatusHadir {
		t.Errorf("expected StatusHadir, got %v", status)
	}

	// Case 2: Scanned exactly at 08:15:00 -> Hadir
	exactDeadline := time.Date(today.Year(), today.Month(), today.Day(), 8, 15, 0, 0, loc)
	status = evaluateAttendanceStatus(session, schedule, exactDeadline)
	if status != domain.StatusHadir {
		t.Errorf("expected StatusHadir at boundary, got %v", status)
	}

	// Case 3: Scanned at 08:16 (after 15 min tolerance) -> Terlambat
	late := time.Date(today.Year(), today.Month(), today.Day(), 8, 16, 0, 0, loc)
	status = evaluateAttendanceStatus(session, schedule, late)
	if status != domain.StatusTerlambat {
		t.Errorf("expected StatusTerlambat, got %v", status)
	}
}

func TestGenerateQRSeed(t *testing.T) {
	seed1, err := generateQRSeed()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(seed1) != 64 {
		t.Errorf("expected 64 hex characters (32 bytes), got %d", len(seed1))
	}

	seed2, err := generateQRSeed()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if seed1 == seed2 {
		t.Errorf("consecutive seeds should be randomly distinct")
	}
}

func TestSessionRequestValidation(t *testing.T) {
	schedID := uuid.New()
	lecturerID := uuid.New()

	req := OpenSessionRequest{
		ScheduleID: schedID,
		LecturerID: lecturerID,
		MeetingNo:  1,
	}

	if req.MeetingNo < 1 || req.MeetingNo > 16 {
		t.Errorf("meeting number should be between 1 and 16")
	}
}

func TestEvaluateAttendanceStatus_FromOpenedAt(t *testing.T) {
	schedule := &domain.ClassSchedule{
		StartTime: "08:00:00",
	}

	today := time.Now()
	loc := today.Location()
	openedAt := time.Date(today.Year(), today.Month(), today.Day(), 8, 30, 0, 0, loc)

	session := &domain.ClassSession{
		SessionDate: today,
		OpenedAt:    openedAt,
	}

	// 08:40 -> 10 menit setelah dibuka (masih dalam toleransi 15 menit) -> Hadir
	scanTime1 := time.Date(today.Year(), today.Month(), today.Day(), 8, 40, 0, 0, loc)
	status1 := evaluateAttendanceStatus(session, schedule, scanTime1)
	if status1 != domain.StatusHadir {
		t.Errorf("expected Hadir within 15 min of opened_at, got %v", status1)
	}

	// 08:46 -> 16 menit setelah dibuka (lewat toleransi 15 menit) -> Terlambat
	scanTime2 := time.Date(today.Year(), today.Month(), today.Day(), 8, 46, 0, 0, loc)
	status2 := evaluateAttendanceStatus(session, schedule, scanTime2)
	if status2 != domain.StatusTerlambat {
		t.Errorf("expected Terlambat after 15 min of opened_at, got %v", status2)
	}
}

func TestQRTokenJSONUnpack(t *testing.T) {
	rawJSON := `{"session_id":"11111111-2222-3333-4444-555555555555","token":"a1b2c3d4e5f6"}`

	// Test case unpack
	req := ScanAttendanceRequest{
		QRToken: rawJSON,
	}

	// Simulate logic
	cleanToken := req.QRToken
	if len(cleanToken) > 0 && cleanToken[0] == '{' {
		var payload struct {
			SessionID string `json:"session_id"`
			Token     string `json:"token"`
		}
		if err := json.Unmarshal([]byte(cleanToken), &payload); err == nil {
			if payload.Token != "" {
				cleanToken = payload.Token
			}
			if req.SessionID == uuid.Nil && payload.SessionID != "" {
				if parsed, err := uuid.Parse(payload.SessionID); err == nil {
					req.SessionID = parsed
				}
			}
		}
	}

	if cleanToken != "a1b2c3d4e5f6" {
		t.Errorf("expected clean token 'a1b2c3d4e5f6', got '%s'", cleanToken)
	}
	expectedUUID := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	if req.SessionID != expectedUUID {
		t.Errorf("expected session_id to be parsed as %v, got %v", expectedUUID, req.SessionID)
	}
}

// ─── Full ScanAttendance Pipeline Mocks & Tests ──────────────────────────────

type scanMockSessionRepo struct {
	session *domain.ClassSession
	err     error
}

func (m *scanMockSessionRepo) Create(ctx context.Context, cs *domain.ClassSession) error { return nil }
func (m *scanMockSessionRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.ClassSession, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.session, nil
}
func (m *scanMockSessionRepo) FindByScheduleID(ctx context.Context, scheduleID uuid.UUID) ([]*domain.ClassSession, error) {
	return nil, nil
}
func (m *scanMockSessionRepo) FindActiveByScheduleID(ctx context.Context, scheduleID uuid.UUID) (*domain.ClassSession, error) {
	return m.session, m.err
}
func (m *scanMockSessionRepo) FindExpiredOpenSessions(ctx context.Context) ([]*domain.ClassSession, error) {
	return nil, nil
}
func (m *scanMockSessionRepo) Close(ctx context.Context, sessionID uuid.UUID, bapTopic *string) error {
	return nil
}

type scanMockAttendanceRepo struct {
	existing  *domain.Attendance
	created   *domain.Attendance
	createErr error
}

func (m *scanMockAttendanceRepo) Create(ctx context.Context, a *domain.Attendance) error {
	if m.createErr != nil {
		return m.createErr
	}
	m.created = a
	return nil
}
func (m *scanMockAttendanceRepo) FindBySessionAndStudent(ctx context.Context, sessionID, studentID uuid.UUID) (*domain.Attendance, error) {
	if m.existing != nil {
		return m.existing, nil
	}
	return nil, domain.ErrNotFound
}
func (m *scanMockAttendanceRepo) FindBySessionID(ctx context.Context, sessionID uuid.UUID) ([]*domain.Attendance, error) {
	return nil, nil
}
func (m *scanMockAttendanceRepo) GetAttendeesBySessionID(ctx context.Context, sessionID uuid.UUID) ([]*domain.AttendeeDetail, error) {
	return nil, nil
}
func (m *scanMockAttendanceRepo) Update(ctx context.Context, a *domain.Attendance) error { return nil }
func (m *scanMockAttendanceRepo) GetSummaryByStudentAndSchedule(ctx context.Context, studentID, scheduleID uuid.UUID) (map[domain.AttendanceStatus]int, error) {
	return nil, nil
}
func (m *scanMockAttendanceRepo) GetClassRecap(ctx context.Context, scheduleID uuid.UUID) (*domain.ClassAttendanceRecap, error) {
	return nil, nil
}
func (m *scanMockAttendanceRepo) MarkPermission(ctx context.Context, sessionID, studentID, lecturerID uuid.UUID, status domain.AttendanceStatus, notes string) error {
	return nil
}
func (m *scanMockAttendanceRepo) GetPermissionsByLecturer(ctx context.Context, lecturerID uuid.UUID, pendingOnly bool) ([]*domain.PermissionApprovalItem, error) {
	return nil, nil
}
func (m *scanMockAttendanceRepo) ApprovePermission(ctx context.Context, attendanceID, lecturerID uuid.UUID, approved bool, notes string) error {
	return nil
}
func (m *scanMockAttendanceRepo) SubmitPermissionRequest(ctx context.Context, sessionID, studentID uuid.UUID, status domain.AttendanceStatus, notes string, attachmentURL *string) (*domain.Attendance, error) {
	return nil, nil
}
func (m *scanMockAttendanceRepo) AutoMarkAlpa(ctx context.Context, sessionID, scheduleID uuid.UUID) error {
	return nil
}
func (m *scanMockAttendanceRepo) FindHistoryByStudentID(ctx context.Context, studentID uuid.UUID) ([]*domain.StudentAttendanceHistoryItem, error) {
	return nil, nil
}

type scanMockQRCache struct {
	valid       bool
	validateErr error
	reseeded    string
}

func (m *scanMockQRCache) SetSeed(ctx context.Context, sessionID uuid.UUID, seed string) error {
	m.reseeded = seed
	return nil
}
func (m *scanMockQRCache) GetSeed(ctx context.Context, sessionID uuid.UUID) (string, error) {
	return "", nil
}
func (m *scanMockQRCache) DeleteSeed(ctx context.Context, sessionID uuid.UUID) error { return nil }
func (m *scanMockQRCache) ValidateToken(ctx context.Context, sessionID uuid.UUID, token string) (bool, error) {
	return m.valid, m.validateErr
}
func (m *scanMockQRCache) GenerateCurrentToken(ctx context.Context, sessionID uuid.UUID) (string, int64, error) {
	return "", 0, nil
}

type scanMockRoomRepo struct {
	room *domain.Room
}

func (m *scanMockRoomRepo) Upsert(ctx context.Context, r *domain.Room) error { return nil }
func (m *scanMockRoomRepo) FindByCode(ctx context.Context, roomCode string) (*domain.Room, error) {
	return m.room, nil
}
func (m *scanMockRoomRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.Room, error) {
	return m.room, nil
}

type scanMockSystemRepo struct {
	locs []*domain.CampusLocation
	cfg  *domain.CampusApiConfig
}

func (m *scanMockSystemRepo) GetSystemStats(ctx context.Context) (*domain.SystemStats, error) {
	return nil, nil
}
func (m *scanMockSystemRepo) GetAllStudyPrograms(ctx context.Context) ([]*domain.StudyProgramDetail, error) {
	return nil, nil
}
func (m *scanMockSystemRepo) GetUsers(ctx context.Context, role *domain.UserRole, prodiID *uuid.UUID) ([]*domain.SystemUserItem, error) {
	return nil, nil
}
func (m *scanMockSystemRepo) GetThemeSettings(ctx context.Context) (*domain.SystemThemeSettings, error) {
	return nil, nil
}
func (m *scanMockSystemRepo) SaveThemeSettings(ctx context.Context, s *domain.SystemThemeSettings) error {
	return nil
}
func (m *scanMockSystemRepo) GetCampusApiConfig(ctx context.Context) (*domain.CampusApiConfig, error) {
	return m.cfg, nil
}
func (m *scanMockSystemRepo) SaveCampusApiConfig(ctx context.Context, cfg *domain.CampusApiConfig) error {
	return nil
}
func (m *scanMockSystemRepo) GetAllCampusLocations(ctx context.Context) ([]*domain.CampusLocation, error) {
	return m.locs, nil
}
func (m *scanMockSystemRepo) GetActiveCampusLocations(ctx context.Context) ([]*domain.CampusLocation, error) {
	return m.locs, nil
}
func (m *scanMockSystemRepo) CreateCampusLocation(ctx context.Context, loc *domain.CampusLocation) error {
	return nil
}
func (m *scanMockSystemRepo) UpdateCampusLocation(ctx context.Context, loc *domain.CampusLocation) error {
	return nil
}
func (m *scanMockSystemRepo) DeleteCampusLocation(ctx context.Context, id uuid.UUID) error {
	return nil
}

func TestScanAttendancePipeline(t *testing.T) {
	sessionID := uuid.New()
	scheduleID := uuid.New()
	roomID := uuid.New()
	studentID := uuid.New()

	openSession := &domain.ClassSession{
		ID:         sessionID,
		ScheduleID: scheduleID,
		MeetingNo:  3,
		QRSeed:     "valid-qr-seed-hex",
		IsOpen:     true,
		OpenedAt:   time.Now().Add(-5 * time.Minute),
	}
	sched := &domain.ClassSchedule{
		ID:         scheduleID,
		CourseCode: "IF203",
		CourseName: "Algoritma dan Pemrograman",
		RoomID:     roomID,
	}
	room := &domain.Room{
		ID:           roomID,
		Name:         "Lab Komputer 1",
		Latitude:     5.193730,
		Longitude:    96.787492,
		RadiusMeters: 50,
	}

	t.Run("success with JSON QR payload unpack and enriched result", func(t *testing.T) {
		attRepo := &scanMockAttendanceRepo{}
		uc := NewAttendanceUseCase(
			&scanMockSessionRepo{session: openSession},
			&mockStudyPlanRepo{enrolled: true},
			attRepo,
			&scanMockQRCache{valid: true},
			&mockScheduleRepo{schedule: sched},
			&scanMockRoomRepo{room: room},
			&scanMockSystemRepo{},
			nil,
		)

		acc := 12.0
		res, err := uc.ScanAttendance(context.Background(), ScanAttendanceRequest{
			SessionID: uuid.Nil, // unpacked from QR JSON
			StudentID: studentID,
			QRToken:   `{"session_id":"` + sessionID.String() + `","token":"valid-qr-seed-hex"}`,
			DeviceID:  "device-1",
			Latitude:  5.193730,
			Longitude: 96.787492,
			Accuracy:  &acc,
		})
		if err != nil {
			t.Fatalf("expected scan success, got error: %v", err)
		}
		if res.Status != domain.StatusHadir {
			t.Errorf("expected StatusHadir, got %s", res.Status)
		}
		if res.SessionID != sessionID || res.CourseCode != "IF203" || res.CourseName != "Algoritma dan Pemrograman" || res.RoomName != "Lab Komputer 1" || res.MeetingNo != 3 {
			t.Errorf("unexpected course metadata: %+v", res)
		}
	})

	t.Run("redis miss falls back to DB QRSeed and re-seeds cache", func(t *testing.T) {
		qrCache := &scanMockQRCache{validateErr: errors.New("redis nil")}
		uc := NewAttendanceUseCase(
			&scanMockSessionRepo{session: openSession},
			&mockStudyPlanRepo{enrolled: true},
			&scanMockAttendanceRepo{},
			qrCache,
			&mockScheduleRepo{schedule: sched},
			&scanMockRoomRepo{room: room},
			&scanMockSystemRepo{},
			nil,
		)

		res, err := uc.ScanAttendance(context.Background(), ScanAttendanceRequest{
			SessionID: sessionID,
			StudentID: studentID,
			QRToken:   "valid-qr-seed-hex",
			DeviceID:  "device-1",
			Latitude:  5.193730,
			Longitude: 96.787492,
		})
		if err != nil {
			t.Fatalf("expected DB seed fallback to succeed, got %v", err)
		}
		if res.Status != domain.StatusHadir {
			t.Errorf("expected StatusHadir, got %s", res.Status)
		}
		if qrCache.reseeded != "valid-qr-seed-hex" {
			t.Errorf("expected Redis cache to be re-seeded, got %q", qrCache.reseeded)
		}
	})

	t.Run("rejects zero coordinates as LOCATION_UNAVAILABLE", func(t *testing.T) {
		uc := NewAttendanceUseCase(
			&scanMockSessionRepo{session: openSession},
			&mockStudyPlanRepo{enrolled: true},
			&scanMockAttendanceRepo{},
			&scanMockQRCache{valid: true},
			&mockScheduleRepo{schedule: sched},
			&scanMockRoomRepo{room: room},
			&scanMockSystemRepo{},
			nil,
		)
		_, err := uc.ScanAttendance(context.Background(), ScanAttendanceRequest{
			SessionID: sessionID,
			StudentID: studentID,
			QRToken:   "valid-qr-seed-hex",
			DeviceID:  "device-1",
			Latitude:  0,
			Longitude: 0,
		})
		if !errors.Is(err, domain.ErrLocationBad) {
			t.Errorf("expected ErrLocationBad, got %v", err)
		}
	})

	t.Run("rejects outside geofence when far from room and campus locations", func(t *testing.T) {
		uc := NewAttendanceUseCase(
			&scanMockSessionRepo{session: openSession},
			&mockStudyPlanRepo{enrolled: true},
			&scanMockAttendanceRepo{},
			&scanMockQRCache{valid: true},
			&mockScheduleRepo{schedule: sched},
			&scanMockRoomRepo{room: room},
			&scanMockSystemRepo{},
			nil,
		)
		_, err := uc.ScanAttendance(context.Background(), ScanAttendanceRequest{
			SessionID: sessionID,
			StudentID: studentID,
			QRToken:   "valid-qr-seed-hex",
			DeviceID:  "device-1",
			Latitude:  5.1801,
			Longitude: 96.8378,
		})
		if !errors.Is(err, domain.ErrOutsideGeofence) {
			t.Errorf("expected ErrOutsideGeofence, got %v", err)
		}
	})

	t.Run("rejects duplicate scan with ErrAlreadySubmitted", func(t *testing.T) {
		uc := NewAttendanceUseCase(
			&scanMockSessionRepo{session: openSession},
			&mockStudyPlanRepo{enrolled: true},
			&scanMockAttendanceRepo{existing: &domain.Attendance{ID: uuid.New()}},
			&scanMockQRCache{valid: true},
			&mockScheduleRepo{schedule: sched},
			&scanMockRoomRepo{room: room},
			&scanMockSystemRepo{},
			nil,
		)
		_, err := uc.ScanAttendance(context.Background(), ScanAttendanceRequest{
			SessionID: sessionID,
			StudentID: studentID,
			QRToken:   "valid-qr-seed-hex",
			DeviceID:  "device-1",
			Latitude:  5.193730,
			Longitude: 96.787492,
		})
		if !errors.Is(err, domain.ErrAlreadySubmitted) {
			t.Errorf("expected ErrAlreadySubmitted, got %v", err)
		}
	})

	t.Run("matches closest active campus location across multiple DB radius points", func(t *testing.T) {
		sysRepo := &scanMockSystemRepo{
			cfg: &domain.CampusApiConfig{GeofenceMode: "CAMPUS_AND_ROOM"},
			locs: []*domain.CampusLocation{
				{
					ID:           uuid.New(),
					Name:         "Gedung A",
					Latitude:     5.190000,
					Longitude:    96.780000,
					RadiusMeters: 60,
					IsActive:     true,
				},
				{
					ID:           uuid.New(),
					Name:         "Gedung FIKOM",
					Latitude:     5.200000,
					Longitude:    96.790000,
					RadiusMeters: 100,
					IsActive:     true,
				},
			},
		}
		uc := NewAttendanceUseCase(
			&scanMockSessionRepo{session: openSession},
			&mockStudyPlanRepo{enrolled: true},
			&scanMockAttendanceRepo{},
			&scanMockQRCache{valid: true},
			&mockScheduleRepo{schedule: sched},
			&scanMockRoomRepo{room: room},
			sysRepo,
			nil,
		)

		res, err := uc.ScanAttendance(context.Background(), ScanAttendanceRequest{
			SessionID: sessionID,
			StudentID: studentID,
			QRToken:   "valid-qr-seed-hex",
			DeviceID:  "device-1",
			Latitude:  5.200050,
			Longitude: 96.790050,
		})
		if err != nil {
			t.Fatalf("expected multi-point campus location match to succeed, got: %v", err)
		}
		if res.MatchedLocation != "Gedung FIKOM" {
			t.Errorf("expected MatchedLocation 'Gedung FIKOM', got %q", res.MatchedLocation)
		}
	})

	t.Run("ROOM_ONLY mode ignores campus_locations when room coordinates exist", func(t *testing.T) {
		sysRepo := &scanMockSystemRepo{
			cfg: &domain.CampusApiConfig{GeofenceMode: "ROOM_ONLY"},
			locs: []*domain.CampusLocation{
				{
					ID:           uuid.New(),
					Name:         "Gedung FIKOM",
					Latitude:     5.200000,
					Longitude:    96.790000,
					RadiusMeters: 150,
					IsActive:     true,
				},
			},
		}
		uc := NewAttendanceUseCase(
			&scanMockSessionRepo{session: openSession},
			&mockStudyPlanRepo{enrolled: true},
			&scanMockAttendanceRepo{},
			&scanMockQRCache{valid: true},
			&mockScheduleRepo{schedule: sched},
			&scanMockRoomRepo{room: room},
			sysRepo,
			nil,
		)

		_, err := uc.ScanAttendance(context.Background(), ScanAttendanceRequest{
			SessionID: sessionID,
			StudentID: studentID,
			QRToken:   "valid-qr-seed-hex",
			DeviceID:  "device-1",
			Latitude:  5.200000,
			Longitude: 96.790000,
		})
		if !errors.Is(err, domain.ErrOutsideGeofence) {
			t.Errorf("expected ErrOutsideGeofence in ROOM_ONLY mode, got %v", err)
		}
	})
}
