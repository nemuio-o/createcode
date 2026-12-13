package server

import (
	"context"
	"time"

	"github.com/nemuio-o/createcode/internal/session"
)

const interruptedNoticePayload = "The run stopped before its result was saved. Check the thread before sending similar work; CreateCode will not resend it automatically."

const interruptedNoticeWindow = 7 * 24 * time.Hour

func (s *server) notifyInterruptedRuns(ctx context.Context) {
	s.interruptedNoticeMu.Lock()
	defer s.interruptedNoticeMu.Unlock()
	if s.ledger == nil || s.st == nil {
		return
	}
	since := time.Now().Add(-interruptedNoticeWindow).UnixMilli()
	unknown, err := s.ledger.ListUnknownSince(ctx, since)
	if err != nil {
		return
	}
	for _, item := range unknown {
		incidentID := "run:" + item.RunID
		exists, err := s.st.HasNotificationIncident(ctx, incidentID)
		if err != nil || exists {
			continue
		}
		now := time.Now().UnixMilli()
		noticeID, err := s.st.AddNotificationRecord(ctx, session.Notification{
			Session:    item.SessionID,
			Type:       "run.interrupted",
			Category:   session.NotificationCategoryRunFailure,
			Severity:   session.NotificationSeverityWarning,
			IncidentID: incidentID,
			OpenedAt:   now,
			CreatedAt:  now,
			Payload:    interruptedNoticePayload,
		})
		if err != nil {
			continue
		}
		s.emitSession(item.SessionID, "notice", map[string]any{"id": noticeID, "runID": item.RunID, "status": "interrupted"})
	}
}
