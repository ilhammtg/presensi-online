// Handler for attendance scanning and management
package handler

import (
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/ilham/presensi-online/backend/internal/app"
	"github.com/ilham/presensi-online/backend/internal/domain"
	authmw "github.com/ilham/presensi-online/backend/internal/middleware/auth"
)

// AttendanceHandler handles HTTP requests related to attendance.
type AttendanceHandler struct {
	attendanceUC *app.AttendanceUseCase
}

// NewAttendanceHandler creates a new AttendanceHandler.
func NewAttendanceHandler(attendanceUC *app.AttendanceUseCase) *AttendanceHandler {
	return &AttendanceHandler{
		attendanceUC: attendanceUC,
	}
}

// ScanRequest is the JSON body for the scan endpoint.
type ScanRequest struct {
	SessionID string   `json:"session_id"`
	QRToken   string   `json:"qr_token" binding:"required"`
	DeviceID  string   `json:"device_id" binding:"required"`
	Latitude  *float64 `json:"latitude" binding:"required"`
	Longitude *float64 `json:"longitude" binding:"required"`
	Accuracy  *float64 `json:"accuracy"`
}

// ScanAttendance handles POST /v1/attendance/scan
// Hot path: executed by every student scanning the dynamic QR code.
func (h *AttendanceHandler) ScanAttendance(c *gin.Context) {
	var req ScanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		log.Printf("[SCAN_REJECTED] error_code=QR_INVALID reason=\"%s\"\n", err.Error())
		c.JSON(http.StatusBadRequest, gin.H{
			"error":      "invalid request body: " + err.Error(),
			"error_code": "QR_INVALID",
		})
		return
	}

	studentID, ok := authmw.GetUserID(c)
	if !ok {
		log.Printf("[SCAN_REJECTED] session_id=%s error_code=UNAUTHENTICATED reason=\"missing user ID in token\"\n", req.SessionID)
		c.JSON(http.StatusUnauthorized, gin.H{
			"error":      "missing user ID in token",
			"error_code": "UNAUTHENTICATED",
		})
		return
	}

	var sessionID uuid.UUID
	if req.SessionID != "" {
		var err error
		sessionID, err = uuid.Parse(req.SessionID)
		if err != nil {
			log.Printf("[SCAN_REJECTED] student_id=%s error_code=QR_INVALID reason=\"invalid session_id: %s\"\n", studentID, req.SessionID)
			c.JSON(http.StatusBadRequest, gin.H{
				"error":      "invalid session_id",
				"error_code": "QR_INVALID",
			})
			return
		}
	}

	ucReq := app.ScanAttendanceRequest{
		SessionID: sessionID,
		StudentID: studentID,
		QRToken:   req.QRToken,
		DeviceID:  req.DeviceID,
		Latitude:  *req.Latitude,
		Longitude: *req.Longitude,
		Accuracy:  req.Accuracy,
	}

	result, err := h.attendanceUC.ScanAttendance(c.Request.Context(), ucReq)
	if err != nil {
		if domainErr, ok := err.(*domain.DomainError); ok {
			errCode := domainErr.ErrCode
			if errCode == "" {
				errCode = "SERVER_ERROR"
			}
			log.Printf("[SCAN_REJECTED] session_id=%s student_id=%s error_code=%s reason=\"%s\"\n",
				sessionID, studentID, errCode, domainErr.Message)
			c.JSON(domainErr.Code, gin.H{
				"error":      domainErr.Message,
				"error_code": errCode,
			})
			return
		}
		log.Printf("[SCAN_REJECTED] session_id=%s student_id=%s error_code=SERVER_ERROR reason=\"%s\"\n",
			sessionID, studentID, err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":      err.Error(),
			"error_code": "SERVER_ERROR",
		})
		return
	}

	log.Printf("[SCAN_SUCCESS] session_id=%s student_id=%s status=%s distance=%.1fm\n",
		result.SessionID, studentID, result.Status, result.Distance)

	c.JSON(http.StatusOK, gin.H{
		"message":         "presensi berhasil dicatat",
		"attendance_id":   result.AttendanceID,
		"session_id":      result.SessionID,
		"status":          result.Status,
		"scanned_at":      result.ScannedAt,
		"distance_meters": result.Distance,
		"schedule_id":     result.ScheduleID,
		"course_code":      result.CourseCode,
		"course_name":      result.CourseName,
		"room_name":        result.RoomName,
		"matched_location": result.MatchedLocation,
		"meeting_no":       result.MeetingNo,
	})
}

// OverrideRequest is the JSON body for lecturer manual override.
type OverrideRequest struct {
	Status domain.AttendanceStatus `json:"status" binding:"required"`
	Notes  *string                 `json:"notes"`
}

// OverrideAttendance handles PATCH /v1/attendances/:id (Dosen only).
func (h *AttendanceHandler) OverrideAttendance(c *gin.Context) {
	idStr := c.Param("id")
	attID, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid attendance id"})
		return
	}

	lecturerID, ok := authmw.GetUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "missing user ID in token"})
		return
	}

	var req OverrideRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body: " + err.Error()})
		return
	}

	if err := h.attendanceUC.OverrideAttendance(c.Request.Context(), app.OverrideAttendanceRequest{
		AttendanceID: attID,
		LecturerID:   lecturerID,
		Status:       req.Status,
		Notes:        req.Notes,
	}); err != nil {
		if domainErr, ok := err.(*domain.DomainError); ok {
			c.JSON(domainErr.Code, gin.H{"error": domainErr.Message})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "status presensi berhasil diperbarui"})
}
