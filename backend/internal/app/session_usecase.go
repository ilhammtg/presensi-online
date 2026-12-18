package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/ilham/presensi-online/backend/internal/domain"
)

// SessionBroadcaster defines WebSocket broadcasting capabilities needed by SessionUseCase.
type SessionBroadcaster interface {
	WSPublisher
	BroadcastQRToken(roomID, sessionID uuid.UUID, token string, expiresIn int64)
	BroadcastSessionOpened(roomID, sessionID uuid.UUID, meetingNo int)
	BroadcastSessionClosed(roomID, sessionID uuid.UUID)
}

// SessionUseCase handles class session management (open/close by lecturer).
type SessionUseCase struct {
	sessionRepo    domain.ClassSessionRepository
	scheduleRepo   domain.ClassScheduleRepository
	studyPlanRepo  domain.StudyPlanRepository
	attendanceRepo domain.AttendanceRepository
	qrCache        domain.QRTokenCache
	sessionCache   domain.SessionCache
	broadcaster    SessionBroadcaster
	notifUC        *NotificationUseCase
	periodSeconds  int

	mu        sync.Mutex
	stopChans map[uuid.UUID]chan struct{}
}

// NewSessionUseCase creates a new SessionUseCase.
func NewSessionUseCase(
	sessionRepo domain.ClassSessionRepository,
	scheduleRepo domain.ClassScheduleRepository,
	studyPlanRepo domain.StudyPlanRepository,
	attendanceRepo domain.AttendanceRepository,
	qrCache domain.QRTokenCache,
	sessionCache domain.SessionCache,
	broadcaster SessionBroadcaster,
	periodSeconds int,
) *SessionUseCase {
	if periodSeconds <= 0 {
		periodSeconds = 15
	}
	return &SessionUseCase{
		sessionRepo:    sessionRepo,
		scheduleRepo:   scheduleRepo,
		studyPlanRepo:  studyPlanRepo,
		attendanceRepo: attendanceRepo,
		qrCache:        qrCache,
		sessionCache:   sessionCache,
		broadcaster:    broadcaster,
		periodSeconds:  periodSeconds,
		stopChans:      make(map[uuid.UUID]chan struct{}),
	}
}

// SetNotificationUseCase attaches the notification dispatcher to SessionUseCase.
func (uc *SessionUseCase) SetNotificationUseCase(notifUC *NotificationUseCase) {
	uc.notifUC = notifUC
}

// OpenSessionRequest contains the data needed to open a new attendance session.
type OpenSessionRequest struct {
	ScheduleID      uuid.UUID
	LecturerID      uuid.UUID
	MeetingNo       int
	DurationMinutes int
}

// OpenSession opens a new attendance session for a class, generates a TOTP seed,
// caches it in Redis, and begins broadcasting rolling QR tokens via WebSocket.
func (uc *SessionUseCase) OpenSession(ctx context.Context, req OpenSessionRequest) (*domain.ClassSession, error) {
	// Verify schedule exists and belongs to this lecturer
	schedule, err := uc.scheduleRepo.FindByID(ctx, req.ScheduleID)
	if err != nil {
		return nil, err
	}
	if schedule.LecturerID != req.LecturerID {
		return nil, domain.ErrForbidden
	}

	// Verify schedule is scheduled for today (WIB timezone)
	now := domain.NowWIB()
	todayDayOfWeek := domain.CurrentDayOfWeek()
	if schedule.DayOfWeek != todayDayOfWeek {
		return nil, domain.ErrScheduleNotToday
	}

	// Rule: Valid meeting range 1-16
	if req.MeetingNo < 1 || req.MeetingNo > 16 {
		return nil, &domain.DomainError{
			Code:    400,
			Message: "nomor pertemuan harus berada di antara pertemuan 1 sampai 16",
		}
	}

	// Check existing sessions for this schedule
	allSessions, err := uc.sessionRepo.FindByScheduleID(ctx, req.ScheduleID)
	if err == nil {
		for _, s := range allSessions {
			// Rule 1: No duplicate meeting number
			if s.MeetingNo == req.MeetingNo {
				return nil, &domain.DomainError{
					Code:    409,
					Message: fmt.Sprintf("pertemuan ke-%d sudah pernah dibuat untuk mata kuliah ini", req.MeetingNo),
				}
			}
			// Rule 2: Academic calendar constraint - only 1 meeting per schedule per day (cannot open future meetings on same day)
			if s.SessionDate.Year() == now.Year() && s.SessionDate.YearDay() == now.YearDay() {
				return nil, &domain.DomainError{
					Code:    400,
					Message: fmt.Sprintf("pertemuan perkuliahan untuk hari ini (Pertemuan %d) sudah pernah diselenggarakan. Sesuai kalender akademik, pertemuan selanjutnya hanya dapat dibuka pada jadwal minggu depan.", s.MeetingNo),
				}
			}
		}
	}

	// Ensure no active session already exists for this schedule
	existing, err := uc.sessionRepo.FindActiveByScheduleID(ctx, req.ScheduleID)
	if err == nil && existing != nil {
		return nil, &domain.DomainError{Code: 409, Message: "sesi presensi sudah aktif untuk jadwal ini"}
	}

	// Generate cryptographically secure TOTP seed (64 hex chars = 32 random bytes)
	seed, err := generateQRSeed()
	if err != nil {
		return nil, fmt.Errorf("failed to generate QR seed: %w", err)
	}

	dur := req.DurationMinutes
	if dur <= 0 {
		dur = 30
	}
	expiresAt := now.Add(time.Duration(dur) * time.Minute)

	session := &domain.ClassSession{
		ID:              uuid.New(),
		ScheduleID:      req.ScheduleID,
		MeetingNo:       req.MeetingNo,
		SessionDate:     now,
		QRSeed:          seed,
		IsOpen:          true,
		OpenedAt:        now,
		DurationMinutes: dur,
		ExpiresAt:       &expiresAt,
		CreatedAt:       now,
	}

	// Persist session to database
	if err := uc.sessionRepo.Create(ctx, session); err != nil {
		return nil, fmt.Errorf("failed to create session: %w", err)
	}

	// Cache seed in Redis for fast TOTP validation
	if err := uc.qrCache.SetSeed(ctx, session.ID, seed); err != nil {
		return nil, fmt.Errorf("failed to cache QR seed: %w", err)
	}

	// Cache active session mapping: scheduleID → sessionID
	if err := uc.sessionCache.SetActiveSession(ctx, req.ScheduleID, session.ID); err != nil {
		fmt.Printf("warning: failed to cache active session: %v\n", err)
	}

	// Broadcast initial session opened & initial QR token
	if uc.broadcaster != nil {
		uc.broadcaster.BroadcastSessionOpened(req.ScheduleID, session.ID, req.MeetingNo)
		token, rem, err := uc.qrCache.GenerateCurrentToken(ctx, session.ID)
		if err == nil {
			uc.broadcaster.BroadcastQRToken(session.ID, session.ID, token, rem)
			uc.broadcaster.BroadcastQRToken(req.ScheduleID, session.ID, token, rem)
		}
	}

	// BR-SEC-02: Dynamic Rolling QR Code via WebSocket (every 10-15 seconds)
	uc.startRollingQR(session.ID, req.ScheduleID)

	// Push notification to all enrolled students
	if uc.notifUC != nil {
		if enrolled, err := uc.studyPlanRepo.FindEnrolledStudentsByScheduleID(ctx, req.ScheduleID); err == nil && len(enrolled) > 0 {
			studentIDs := make([]uuid.UUID, 0, len(enrolled))
			for _, st := range enrolled {
				studentIDs = append(studentIDs, st.StudentID)
			}
			uc.notifUC.NotifyUsers(
				ctx,
				studentIDs,
				fmt.Sprintf("Presensi Dibuka: %s", schedule.CourseName),
				fmt.Sprintf("Pertemuan ke-%d (%s) telah dibuka selama %d menit. Segera scan QR di kelas.", req.MeetingNo, schedule.CourseCode, dur),
				"session_opened",
				map[string]interface{}{
					"schedule_id": schedule.ID.String(),
					"session_id":  session.ID.String(),
					"course_code": schedule.CourseCode,
					"course_name": schedule.CourseName,
					"meeting_no":  req.MeetingNo,
				},
			)
		}
	}

	return session, nil
}

func (uc *SessionUseCase) startRollingQR(sessionID, scheduleID uuid.UUID) {
	uc.mu.Lock()
	defer uc.mu.Unlock()

	// Stop any existing goroutine for this session
	if ch, ok := uc.stopChans[sessionID]; ok {
		close(ch)
	}

	stopChan := make(chan struct{})
	uc.stopChans[sessionID] = stopChan

	go func(sessID, schedID uuid.UUID, stop <-chan struct{}) {
		ticker := time.NewTicker(time.Duration(uc.periodSeconds) * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				if uc.broadcaster == nil {
					continue
				}
				token, rem, err := uc.qrCache.GenerateCurrentToken(context.Background(), sessID)
				if err != nil {
					return
				}
				uc.broadcaster.BroadcastQRToken(sessID, sessID, token, rem)
				uc.broadcaster.BroadcastQRToken(schedID, sessID, token, rem)
			}
		}
	}(sessionID, scheduleID, stopChan)
}

// CloseSessionRequest contains the data needed to close an attendance session.
type CloseSessionRequest struct {
	SessionID  uuid.UUID
	LecturerID uuid.UUID
	BAPTopic   *string
}

// CloseSession closes an open session, saves the BAP topic, and cleans up Redis cache.
func (uc *SessionUseCase) CloseSession(ctx context.Context, req CloseSessionRequest) error {
	session, err := uc.sessionRepo.FindByID(ctx, req.SessionID)
	if err != nil {
		return err
	}

	// Verify ownership via schedule
	schedule, err := uc.scheduleRepo.FindByID(ctx, session.ScheduleID)
	if err != nil {
		return err
	}
	if schedule.LecturerID != req.LecturerID {
		return domain.ErrForbidden
	}

	// BR-DSN-03 (Validasi BAP): Sesi perkuliahan tidak dapat ditutup secara permanen
	// jika dosen belum mengisi ringkasan materi/BAP (bap_topic) minimal 10 karakter.
	if req.BAPTopic == nil || len(strings.TrimSpace(*req.BAPTopic)) < 10 {
		return &domain.DomainError{
			Code:    400,
			Message: "Ringkasan materi perkuliahan (BAP) wajib diisi minimal 10 karakter sebelum sesi dapat ditutup.",
		}
	}

	// Stop rolling QR ticker
	uc.mu.Lock()
	if ch, ok := uc.stopChans[req.SessionID]; ok {
		close(ch)
		delete(uc.stopChans, req.SessionID)
	}
	uc.mu.Unlock()

	// Close the session in DB
	if err := uc.sessionRepo.Close(ctx, req.SessionID, req.BAPTopic); err != nil {
		return fmt.Errorf("failed to close session: %w", err)
	}

	// Automatically mark all enrolled students who didn't attend or get permission as alpa
	_ = uc.attendanceRepo.AutoMarkAlpa(ctx, req.SessionID, session.ScheduleID)

	// Clean up Redis cache
	_ = uc.qrCache.DeleteSeed(ctx, req.SessionID)
	_ = uc.sessionCache.DeleteActiveSession(ctx, session.ScheduleID)

	// Broadcast session closed
	if uc.broadcaster != nil {
		uc.broadcaster.BroadcastSessionClosed(req.SessionID, req.SessionID)
		uc.broadcaster.BroadcastSessionClosed(session.ScheduleID, req.SessionID)
	}

	if uc.notifUC != nil {
		if enrolled, err := uc.studyPlanRepo.FindEnrolledStudentsByScheduleID(ctx, session.ScheduleID); err == nil && len(enrolled) > 0 {
			studentIDs := make([]uuid.UUID, 0, len(enrolled))
			for _, st := range enrolled {
				studentIDs = append(studentIDs, st.StudentID)
			}
			uc.notifUC.NotifyUsers(
				ctx,
				studentIDs,
				fmt.Sprintf("Sesi Presensi Ditutup: %s", schedule.CourseName),
				fmt.Sprintf("Pertemuan ke-%d (%s) telah ditutup oleh dosen.", session.MeetingNo, schedule.CourseCode),
				"session_closed",
				map[string]interface{}{
					"schedule_id": schedule.ID.String(),
					"session_id":  session.ID.String(),
					"meeting_no":  session.MeetingNo,
				},
			)
		}
	}

	return nil
}

// GetDosenSchedules returns all schedules taught by a lecturer with details.
func (uc *SessionUseCase) GetDosenSchedules(ctx context.Context, lecturerID uuid.UUID) ([]*domain.ClassScheduleDetail, error) {
	return uc.scheduleRepo.FindByLecturerWithDetails(ctx, lecturerID)
}

// GetMahasiswaSchedules returns all enrolled schedules for a mahasiswa (student) with details.
func (uc *SessionUseCase) GetMahasiswaSchedules(ctx context.Context, studentID uuid.UUID) ([]*domain.ClassScheduleDetail, error) {
	return uc.scheduleRepo.FindByStudentWithDetails(ctx, studentID)
}

// GetStudentAttendanceHistory returns recent attendance history records for a student.
func (uc *SessionUseCase) GetStudentAttendanceHistory(ctx context.Context, studentID uuid.UUID) ([]*domain.StudentAttendanceHistoryItem, error) {
	return uc.attendanceRepo.FindHistoryByStudentID(ctx, studentID)
}

// GetEnrolledStudents returns all students enrolled in a class schedule.
func (uc *SessionUseCase) GetEnrolledStudents(ctx context.Context, scheduleID uuid.UUID) ([]*domain.EnrolledStudent, error) {
	return uc.studyPlanRepo.FindEnrolledStudentsByScheduleID(ctx, scheduleID)
}

// GetScheduleSessions returns all sessions for a schedule and next recommended meeting number.
func (uc *SessionUseCase) GetScheduleSessions(ctx context.Context, scheduleID uuid.UUID) ([]*domain.MeetingSessionItem, int, error) {
	sessions, err := uc.sessionRepo.FindByScheduleID(ctx, scheduleID)
	if err != nil {
		return nil, 1, err
	}

	maxMeetingNo := 0
	var items []*domain.MeetingSessionItem
	for _, s := range sessions {
		if s.MeetingNo > maxMeetingNo {
			maxMeetingNo = s.MeetingNo
		}
		attendees, _ := uc.attendanceRepo.GetAttendeesBySessionID(ctx, s.ID)
		items = append(items, &domain.MeetingSessionItem{
			SessionID:      s.ID,
			MeetingNo:      s.MeetingNo,
			SessionDate:    s.SessionDate,
			IsOpen:         s.IsOpen,
			OpenedAt:       s.OpenedAt,
			ClosedAt:       s.ClosedAt,
			BAPTopic:       s.BAPTopic,
			AttendeesCount: len(attendees),
		})
	}
	nextMeeting := maxMeetingNo + 1
	if nextMeeting > 16 {
		nextMeeting = 16
	}

	return items, nextMeeting, nil
}

// GetClassRecap returns full attendance recap for a schedule.
func (uc *SessionUseCase) GetClassRecap(ctx context.Context, scheduleID uuid.UUID) (*domain.ClassAttendanceRecap, error) {
	return uc.attendanceRepo.GetClassRecap(ctx, scheduleID)
}

// MarkPermission marks or corrects a student's attendance status (hadir, izin, sakit, alpa)
// for either an open or closed session, with lecturer ownership check and audit trail.
func (uc *SessionUseCase) MarkPermission(ctx context.Context, sessionID, studentID, lecturerID uuid.UUID, status domain.AttendanceStatus, notes string) error {
	if status != domain.StatusIzin && status != domain.StatusSakit && status != domain.StatusAlpa && status != domain.StatusHadir {
		return &domain.DomainError{Code: 400, Message: fmt.Sprintf("status presensi tidak valid: %s", status)}
	}

	session, err := uc.sessionRepo.FindByID(ctx, sessionID)
	if err != nil {
		return fmt.Errorf("sesi perkuliahan tidak ditemukan: %w", err)
	}
	if session == nil {
		return domain.ErrNotFound
	}

	var sched *domain.ClassSchedule
	if s, schedErr := uc.scheduleRepo.FindByID(ctx, session.ScheduleID); schedErr == nil && s != nil {
		sched = s
		if sched.LecturerID != uuid.Nil && sched.LecturerID != lecturerID {
			return domain.ErrForbidden
		}
	}

	if err := uc.attendanceRepo.MarkPermission(ctx, sessionID, studentID, lecturerID, status, notes); err != nil {
		return err
	}

	if uc.broadcaster != nil && session.IsOpen {
		notesCopy := notes
		now := time.Now()
		_ = uc.broadcaster.PublishAttendanceRecorded(session.ID, &domain.Attendance{
			SessionID: session.ID,
			StudentID: studentID,
			Status:    status,
			Notes:     &notesCopy,
			ScannedAt: &now,
		})
	}

	if uc.notifUC != nil {
		courseName := "Perkuliahan"
		if sched != nil && sched.CourseName != "" {
			courseName = sched.CourseName
		}
		uc.notifUC.NotifyUser(
			ctx,
			studentID,
			fmt.Sprintf("Status Presensi Diperbarui: %s", courseName),
			fmt.Sprintf("Dosen menandai kehadiran Anda pada Pertemuan ke-%d sebagai %s.", session.MeetingNo, strings.ToUpper(string(status))),
			"attendance_updated",
			map[string]interface{}{
				"session_id": session.ID.String(),
				"meeting_no": session.MeetingNo,
				"status":     string(status),
			},
		)
	}

	return nil
}

// GetPermissionsByLecturer retrieves permission submissions for a lecturer's classes.
func (uc *SessionUseCase) GetPermissionsByLecturer(ctx context.Context, lecturerID uuid.UUID, pendingOnly bool) ([]*domain.PermissionApprovalItem, error) {
	return uc.attendanceRepo.GetPermissionsByLecturer(ctx, lecturerID, pendingOnly)
}

// ApprovePermission approves or rejects a student's permission request.
func (uc *SessionUseCase) ApprovePermission(ctx context.Context, attendanceID, lecturerID uuid.UUID, approved bool, notes string) error {
	return uc.attendanceRepo.ApprovePermission(ctx, attendanceID, lecturerID, approved, notes)
}

// SubmitStudentPermission handles permission application submitted by student with doctor/dispensation attachment.
func (uc *SessionUseCase) SubmitStudentPermission(ctx context.Context, sessionID, studentID uuid.UUID, status domain.AttendanceStatus, notes string, attachmentURL *string) (*domain.Attendance, error) {
	if status != domain.StatusIzin && status != domain.StatusSakit {
		return nil, &domain.DomainError{Code: 400, Message: "status permohonan harus izin atau sakit"}
	}
	return uc.attendanceRepo.SubmitPermissionRequest(ctx, sessionID, studentID, status, notes, attachmentURL)
}

// GetSessionDetails retrieves session details.
func (uc *SessionUseCase) GetSessionDetails(ctx context.Context, sessionID uuid.UUID) (*domain.ClassSession, error) {
	return uc.sessionRepo.FindByID(ctx, sessionID)
}

// GetAttendees retrieves the enriched list of attendees for a session.
func (uc *SessionUseCase) GetAttendees(ctx context.Context, sessionID uuid.UUID) ([]*domain.AttendeeDetail, error) {
	return uc.attendanceRepo.GetAttendeesBySessionID(ctx, sessionID)
}

// GetCurrentQR generates the current rolling TOTP token on-demand for a session.
func (uc *SessionUseCase) GetCurrentQR(ctx context.Context, sessionID uuid.UUID) (string, int64, error) {
	session, err := uc.sessionRepo.FindByID(ctx, sessionID)
	if err != nil {
		return "", 0, err
	}
	if !session.IsOpen {
		return "", 0, domain.ErrSessionClosed
	}

	// Ensure rolling QR ticker is running for open session
	uc.mu.Lock()
	if _, ok := uc.stopChans[sessionID]; !ok {
		uc.mu.Unlock()
		uc.startRollingQR(session.ID, session.ScheduleID)
	} else {
		uc.mu.Unlock()
	}

	token, remaining, err := uc.qrCache.GenerateCurrentToken(ctx, sessionID)
	if err != nil && session.QRSeed != "" {
		_ = uc.qrCache.SetSeed(ctx, session.ID, session.QRSeed)
		token, remaining, err = uc.qrCache.GenerateCurrentToken(ctx, sessionID)
	}
	return token, remaining, err
}

// GetActiveSessionBySchedule retrieves the currently open session for a schedule, if any.
func (uc *SessionUseCase) GetActiveSessionBySchedule(ctx context.Context, scheduleID uuid.UUID) (*domain.ClassSession, string, int64, error) {
	session, err := uc.sessionRepo.FindActiveByScheduleID(ctx, scheduleID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, "", 0, nil
		}
		return nil, "", 0, err
	}
	if session == nil {
		return nil, "", 0, nil
	}

	token, remaining, err := uc.qrCache.GenerateCurrentToken(ctx, session.ID)
	if err != nil && session.QRSeed != "" {
		_ = uc.qrCache.SetSeed(ctx, session.ID, session.QRSeed)
		token, remaining, _ = uc.qrCache.GenerateCurrentToken(ctx, session.ID)
	}
	return session, token, remaining, nil
}

// generateQRSeed creates a cryptographically secure 32-byte random seed encoded as hex.
func generateQRSeed() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// AutoCloseExpiredSessions queries all open sessions whose expires_at is past, closes them,
// marks absent enrolled students as alpa, and cleans up active session state.
func (uc *SessionUseCase) AutoCloseExpiredSessions(ctx context.Context) (int, error) {
	expiredSessions, err := uc.sessionRepo.FindExpiredOpenSessions(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to query expired sessions: %w", err)
	}

	closedCount := 0
	defaultBAP := "Sesi perkuliahan ditutup secara otomatis oleh sistem karena telah melewati batas waktu."

	for _, session := range expiredSessions {
		// Stop rolling QR ticker if running
		uc.mu.Lock()
		if ch, ok := uc.stopChans[session.ID]; ok {
			close(ch)
			delete(uc.stopChans, session.ID)
		}
		uc.mu.Unlock()

		bap := defaultBAP
		if session.BAPTopic != nil && *session.BAPTopic != "" {
			bap = *session.BAPTopic
		}

		if err := uc.sessionRepo.Close(ctx, session.ID, &bap); err != nil {
			continue
		}

		// Automatically mark absent enrolled students as alpa
		_ = uc.attendanceRepo.AutoMarkAlpa(ctx, session.ID, session.ScheduleID)

		// Clean up Redis cache
		_ = uc.qrCache.DeleteSeed(ctx, session.ID)
		_ = uc.sessionCache.DeleteActiveSession(ctx, session.ScheduleID)

		// Broadcast session closed
		if uc.broadcaster != nil {
			uc.broadcaster.BroadcastSessionClosed(session.ID, session.ID)
			uc.broadcaster.BroadcastSessionClosed(session.ScheduleID, session.ID)
		}

		closedCount++
	}

	return closedCount, nil
}

// StartAutoCloseWorker starts a background periodic ticker to auto-close expired sessions.
func (uc *SessionUseCase) StartAutoCloseWorker(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _ = uc.AutoCloseExpiredSessions(ctx)
			}
		}
	}()
}

// AuthorizeScheduleAccess verifies whether a user has permission to access the schedule resource.
// - Admin/Prodi: full access.
// - Dosen: allowed only if user is the assigned lecturer for this schedule.
// - Mahasiswa: allowed only if allowEnrolledStudent is true AND user is enrolled in this schedule.
func (uc *SessionUseCase) AuthorizeScheduleAccess(ctx context.Context, scheduleID, userID uuid.UUID, role domain.UserRole, allowEnrolledStudent bool) error {
	if role == domain.RoleSuperadmin || role == domain.RoleAdminProdi {
		return nil
	}

	if role == domain.RoleDosen {
		schedule, err := uc.scheduleRepo.FindByID(ctx, scheduleID)
		if err != nil {
			return err
		}
		if schedule.LecturerID != userID {
			return domain.ErrForbidden
		}
		return nil
	}

	if role == domain.RoleMahasiswa {
		if !allowEnrolledStudent {
			return domain.ErrForbidden
		}
		enrolled, err := uc.studyPlanRepo.IsEnrolled(ctx, userID, scheduleID)
		if err != nil {
			return err
		}
		if !enrolled {
			return domain.ErrForbidden
		}
		return nil
	}

	return domain.ErrForbidden
}

