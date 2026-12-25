package sub

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"gorm.io/gorm"
)

func (s *Service) ScheduleRemote(ctx context.Context, id uint, minutes int, notify bool) error {
	if minutes != 0 && (minutes < 15 || minutes > 10080) {
		return errors.New("refreshMinutes must be zero or 15–10080")
	}
	if !s.remoteJobs.acquire(id) {
		return ErrRemoteBusy
	}
	defer s.remoteJobs.busy.Delete(id)
	return catalogChange(s.db.WithContext(ctx).Model(&model.SubscriptionRemote{}).Where("id = ?", id).Updates(map[string]any{
		"refresh_minutes": minutes, "notify_failures": notify, "next_refresh_at": remoteNext(minutes, time.Now().UnixMilli()), "failures": 0,
	}))
}

var errRemoteStorage = errors.New("cannot load or save remote snapshot")

func (s *Service) recordRemoteFailure(ctx context.Context, old model.SubscriptionRemote, reason error) {
	if ctx.Err() != nil || old.ID == 0 {
		return
	}
	code := "fetch_failed"
	switch {
	case errors.Is(reason, errRemoteStorage):
		code = "storage_failed"
	case errors.Is(reason, ErrRemoteGuard):
		code = "guarded"
	case errors.Is(reason, errRemoteData):
		code = "invalid"
	case errors.Is(reason, errRemoteLimit):
		code = "limit"
	}
	now := time.Now().UnixMilli()
	result := s.db.WithContext(ctx).Model(&model.SubscriptionRemote{}).
		Where("id = ? AND updated_at = ? AND next_refresh_at = ?", old.ID, old.UpdatedAt, old.NextRefreshAt).
		Updates(map[string]any{"last_attempt_at": now, "last_result": code, "failures": old.Failures + 1,
			"next_refresh_at": remoteNext(old.RefreshMinutes, now), "skipped": 0, "retained": 0})
	if result.Error != nil {
		slog.Warn("cannot persist remote failure", "remote_id", old.ID)
		return
	}
	// The legacy one-step refresh and the scheduler share a failure streak.
	if result.RowsAffected == 1 && old.Failures == 2 && old.NotifyFailures && s.remoteJobs.notify != nil {
		s.remoteJobs.notify("remote_refresh", "远程订阅连续刷新失败", fmt.Sprintf("远程订阅 #%d 已连续刷新失败 3 次，仍在使用原快照。请在订阅中心检查并预览变更。", old.ID))
	}
}

// Single worker, bounded queue and the same per-feed lock as interactive
// operations. A slow upstream cannot create a growing backlog of goroutines.
func (s *Service) RunRemoteRefresh(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		s.remoteJobs.mu.Lock()
		s.remoteJobs.prune(time.Now())
		s.remoteJobs.mu.Unlock()
		if err := s.refreshDue(ctx, remoteTransport); err != nil && ctx.Err() == nil {
			slog.Warn("could not scan remote subscription schedules")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) refreshDue(ctx context.Context, transport http.RoundTripper) error {
	var due []model.SubscriptionRemote
	if err := s.db.WithContext(ctx).Select("id", "next_refresh_at", "updated_at", "refresh_minutes", "notify_failures", "failures").
		Where("refresh_minutes BETWEEN 15 AND 10080 AND next_refresh_at > 0 AND next_refresh_at <= ?", time.Now().UnixMilli()).
		Order("next_refresh_at, id").Limit(32).Find(&due).Error; err != nil {
		return err
	}
	for _, job := range due {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !s.remoteJobs.acquire(job.ID) {
			continue
		}
		s.runScheduled(ctx, job, transport)
		s.remoteJobs.busy.Delete(job.ID)
	}
	return nil
}

func (s *Service) runScheduled(ctx context.Context, job model.SubscriptionRemote, transport http.RoundTripper) {
	c, err := s.prepareRemote(ctx, job, true, transport, job.NextRefreshAt)
	if c == nil {
		// Invalid stored JSON must not keep occupying the first 32 due slots.
		if !errors.Is(err, ErrRemoteChanged) && !errors.Is(err, gorm.ErrRecordNotFound) && ctx.Err() == nil {
			slog.Warn("cannot read scheduled subscription", "remote_id", job.ID)
			s.recordRemoteFailure(ctx, job, errRemoteStorage)
		}
		return
	}
	if err == nil {
		if c.diff.Guarded {
			err = ErrRemoteGuard
		} else if err = s.commitRemote(ctx, c, false); err != nil && !errors.Is(err, ErrRemoteChanged) {
			err = errRemoteStorage
		}
	}
	if err == nil || errors.Is(err, ErrRemoteChanged) {
		return
	}
	s.recordRemoteFailure(ctx, c.old, err)
}
