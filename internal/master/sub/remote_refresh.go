package sub

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/crypto"
	"gorm.io/gorm"
)

var (
	ErrRemoteBusy    = errors.New("remote refresh in progress; retry later")
	ErrRemoteGuard   = errors.New("remote node count dropped by at least half; preview and confirm manually")
	ErrRemotePreview = errors.New("remote preview expired or superseded; preview again")
)

type remoteCandidate struct {
	old, next model.SubscriptionRemote
	diff      RemotePreview
	expires   time.Time
}

type remoteJobs struct {
	notify  func(string, string, string)
	busy    sync.Map
	mu      sync.Mutex
	pending map[uint]*remoteCandidate
}

// SetRemoteNotifier is configured once before serving requests or starting jobs.
func (s *Service) SetRemoteNotifier(notify func(string, string, string)) {
	s.remoteJobs.notify = notify
}

func (j *remoteJobs) acquire(id uint) bool {
	_, loaded := j.busy.LoadOrStore(id, true)
	return !loaded
}

func (j *remoteJobs) prune(now time.Time) {
	for id, c := range j.pending {
		if !now.Before(c.expires) {
			delete(j.pending, id)
		}
	}
}

func (s *Service) SaveRemote(ctx context.Context, row *model.SubscriptionRemote) error {
	if row.ID != 0 {
		if !s.remoteJobs.acquire(row.ID) {
			return ErrRemoteBusy
		}
		defer s.remoteJobs.busy.Delete(row.ID)
	}
	return s.syncRemote(ctx, row, false, remoteTransport)
}

func (s *Service) RefreshRemote(ctx context.Context, id uint) (model.SubscriptionRemote, error) {
	if !s.remoteJobs.acquire(id) {
		return model.SubscriptionRemote{}, ErrRemoteBusy
	}
	defer s.remoteJobs.busy.Delete(id)
	row := model.SubscriptionRemote{ID: id}
	err := s.syncRemote(ctx, &row, true, remoteTransport)
	return row, err
}

func (s *Service) syncRemote(ctx context.Context, row *model.SubscriptionRemote, refresh bool, transport http.RoundTripper) error {
	c, err := s.prepareRemote(ctx, *row, refresh, transport, 0)
	if err != nil {
		if refresh && c != nil {
			s.recordRemoteFailure(ctx, c.old, err)
		}
		return err
	}
	if c.diff.Guarded {
		if refresh {
			s.recordRemoteFailure(ctx, c.old, ErrRemoteGuard)
		}
		return ErrRemoteGuard
	}
	if err := s.commitRemote(ctx, c, false); err != nil {
		return err
	}
	*row = c.next
	return nil
}

// Network requests never run under a database transaction. A scheduled job
// must still be due when it gets its turn, not merely when the queue was read.
func (s *Service) prepareRemote(ctx context.Context, input model.SubscriptionRemote, refresh bool, transport http.RoundTripper, due int64) (*remoteCandidate, error) {
	var old model.SubscriptionRemote
	if input.ID != 0 {
		if err := s.db.WithContext(ctx).First(&old, input.ID).Error; err != nil {
			return nil, err
		}
	}
	if due != 0 && (old.RefreshMinutes == 0 || old.NextRefreshAt != due) {
		return nil, ErrRemoteChanged
	}
	if refresh {
		input.Name, input.URL = old.Name, old.URL
	}
	name, source := strings.TrimSpace(input.Name), strings.TrimSpace(input.URL)
	if err := validateCatalogName(name); err != nil {
		return nil, err
	}
	if source == "" {
		source = old.URL
	}
	var parser remoteParser
	entries, err := parser.fetch(ctx, transport, source)
	if err != nil {
		return &remoteCandidate{old: old}, err
	}
	// An edited URL is a different trust boundary: never carry credentials
	// across it, even when only some nodes parsed successfully.
	if old.ID != 0 && old.URL != source && parser.skipped > 0 {
		return nil, errRemoteData
	}
	entries, diff, err := compareRemote(old.Entries, entries, parser.skipped)
	if err != nil {
		return &remoteCandidate{old: old}, err
	}
	next := old
	next.Name, next.URL, next.Entries, next.Count = name, source, entries, len(entries)
	return &remoteCandidate{old: old, next: next, diff: diff}, nil
}

func (s *Service) PreviewRemote(ctx context.Context, input model.SubscriptionRemote, edit bool) (RemotePreview, error) {
	return s.previewRemote(ctx, input, edit, remoteTransport)
}

func (s *Service) previewRemote(ctx context.Context, input model.SubscriptionRemote, edit bool, transport http.RoundTripper) (RemotePreview, error) {
	j := &s.remoteJobs
	if !j.acquire(input.ID) {
		return RemotePreview{}, ErrRemoteBusy
	}
	defer j.busy.Delete(input.ID)
	c, err := s.prepareRemote(ctx, input, !edit, transport, 0)
	if err != nil {
		return RemotePreview{}, err
	}
	c.diff.Token, err = crypto.RandomHex(24)
	if err != nil {
		return RemotePreview{}, err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.prune(time.Now())
	if j.pending == nil {
		j.pending = make(map[uint]*remoteCandidate)
	}
	if len(j.pending) >= 8 && j.pending[input.ID] == nil {
		return RemotePreview{}, ErrRemoteBusy
	}
	c.expires = time.Now().Add(5 * time.Minute)
	j.pending[input.ID] = c
	return c.diff, nil
}

func (s *Service) ApplyRemote(ctx context.Context, id uint, token string, acceptDrop bool) error {
	j := &s.remoteJobs
	if !j.acquire(id) {
		return ErrRemoteBusy
	}
	defer j.busy.Delete(id)
	j.mu.Lock()
	j.prune(time.Now())
	c := j.pending[id]
	if c == nil || c.diff.Token != token {
		j.mu.Unlock()
		return ErrRemotePreview
	}
	if c.diff.Guarded && !acceptDrop {
		j.mu.Unlock()
		return ErrRemoteGuard
	}
	delete(j.pending, id)
	j.mu.Unlock()
	return s.commitRemote(ctx, c, false)
}

func sameRemoteEntries(a, b []model.RemoteEntry) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if remoteDigest(a[i]) != remoteDigest(b[i]) {
			return false
		}
	}
	return true
}

func remoteNext(minutes int, now int64) int64 {
	if minutes == 0 {
		return 0
	}
	return now + int64(minutes)*60000
}

func (s *Service) commitRemote(ctx context.Context, c *remoteCandidate, rollback bool) error {
	return s.catalogWrite(ctx, func(tx *gorm.DB) error {
		row := &c.next
		row.UpdatedAt = max(time.Now().UnixMilli(), c.old.UpdatedAt+1)
		row.LastAttemptAt, row.LastResult, row.Failures = row.UpdatedAt, "success", 0
		row.Skipped, row.Retained = c.diff.Skipped, c.diff.Retained
		if row.Skipped > 0 {
			row.LastResult = "partial"
		}
		if row.ID == 0 {
			return tx.Create(row).Error
		}
		// Re-read scheduling fields so a concurrent pause is never undone.
		var current model.SubscriptionRemote
		if err := tx.First(&current, row.ID).Error; err != nil {
			return err
		}
		if current.UpdatedAt != c.old.UpdatedAt || current.URL != c.old.URL {
			return ErrRemoteChanged
		}
		row.RefreshMinutes, row.NotifyFailures = current.RefreshMinutes, current.NotifyFailures
		if rollback {
			row.RefreshMinutes, row.LastResult = 0, "rollback"
			row.LastAttemptAt = current.LastAttemptAt
		}
		row.NextRefreshAt = remoteNext(row.RefreshMinutes, row.UpdatedAt)
		if row.URL != current.URL {
			if err := tx.Where("remote_id = ?", row.ID).Delete(&model.SubscriptionRemoteSnapshot{}).Error; err != nil {
				return err
			}
		} else if !sameRemoteEntries(current.Entries, row.Entries) {
			snapshot := model.SubscriptionRemoteSnapshot{RemoteID: row.ID, CapturedAt: current.UpdatedAt, Count: current.Count, Entries: current.Entries}
			if err := tx.Create(&snapshot).Error; err != nil {
				return err
			}
			if err := tx.Exec(`DELETE FROM subscription_remote_snapshots WHERE remote_id = ? AND id NOT IN
				(SELECT id FROM subscription_remote_snapshots WHERE remote_id = ? ORDER BY id DESC LIMIT 5)`, row.ID, row.ID).Error; err != nil {
				return err
			}
		}
		return catalogChange(tx.Select("*").Omit("ID").Where("id = ?", row.ID).Updates(row))
	})
}

func (s *Service) RemoteHistory(ctx context.Context, id uint) ([]model.SubscriptionRemoteSnapshot, error) {
	var rows []model.SubscriptionRemoteSnapshot
	err := s.db.WithContext(ctx).Omit("Entries").Where("remote_id = ?", id).Order("id DESC").Find(&rows).Error
	return rows, err
}

func (s *Service) RestoreRemote(ctx context.Context, id, snapshotID uint, updatedAt int64) error {
	if !s.remoteJobs.acquire(id) {
		return ErrRemoteBusy
	}
	defer s.remoteJobs.busy.Delete(id)
	var row model.SubscriptionRemote
	var snapshot model.SubscriptionRemoteSnapshot
	db := s.db.WithContext(ctx)
	if err := db.First(&row, id).Error; err != nil {
		return err
	}
	if row.UpdatedAt != updatedAt {
		return ErrRemoteChanged
	}
	if err := db.Where("remote_id = ? AND id = ?", id, snapshotID).First(&snapshot).Error; err != nil {
		return err
	}
	if len(snapshot.Entries) == 0 || len(snapshot.Entries) > maxRemoteNodes {
		return errRemoteData
	}
	next := row
	next.Entries, next.Count = snapshot.Entries, len(snapshot.Entries)
	return s.commitRemote(ctx, &remoteCandidate{old: row, next: next}, true)
}
