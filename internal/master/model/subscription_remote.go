package model

// SubscriptionRemote exposes only metadata. Both the source and the snapshot contain credentials.
type SubscriptionRemote struct {
	ID             uint          `json:"id" gorm:"primaryKey;autoIncrement"`
	Name           string        `json:"name" gorm:"uniqueIndex;size:64;not null"`
	URL            string        `json:"-" gorm:"not null"`
	Entries        []RemoteEntry `json:"-" gorm:"serializer:json;type:text;not null"`
	Count          int           `json:"count" gorm:"not null"`
	UpdatedAt      int64         `json:"updatedAt" gorm:"autoUpdateTime:false;not null"`
	RefreshMinutes int           `json:"refreshMinutes" gorm:"not null;default:0"`
	NotifyFailures bool          `json:"notifyFailures" gorm:"not null;default:false"`
	NextRefreshAt  int64         `json:"nextRefreshAt" gorm:"index;not null;default:0"`
	LastAttemptAt  int64         `json:"lastAttemptAt" gorm:"not null;default:0"`
	LastResult     string        `json:"lastResult"`
	Failures       int           `json:"failures" gorm:"not null;default:0"`
	Skipped        int           `json:"skipped" gorm:"not null;default:0"`
	Retained       int           `json:"retained" gorm:"not null;default:0"`
}

// History belongs to one source URL. Changing the URL clears its history.
type SubscriptionRemoteSnapshot struct {
	ID         uint          `json:"id" gorm:"primaryKey;autoIncrement"`
	RemoteID   uint          `json:"-" gorm:"index;not null"`
	CapturedAt int64         `json:"capturedAt" gorm:"not null"`
	Count      int           `json:"count" gorm:"not null"`
	Entries    []RemoteEntry `json:"-" gorm:"serializer:json;type:text;not null"`
}

type RemoteEntry struct {
	Name     string         `json:"name"`
	Protocol string         `json:"protocol"`
	Link     string         `json:"link,omitempty"`
	Clash    map[string]any `json:"clash,omitempty"`
}
