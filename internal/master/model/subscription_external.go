package model

// SubscriptionExternal is a manually managed subscription source, not an Agent.
// Entry and its deduplication key must never appear in catalog responses.
type SubscriptionExternal struct {
	ID          uint        `json:"id" gorm:"primaryKey;autoIncrement"`
	Name        string      `json:"name" gorm:"not null"`
	Region      string      `json:"region" gorm:"size:2"`
	Tags        []string    `json:"tags" gorm:"serializer:json;type:text"`
	Note        string      `json:"note"`
	Enabled     bool        `json:"enabled" gorm:"not null"`
	Protocol    string      `json:"protocol" gorm:"not null"`
	Format      string      `json:"format" gorm:"not null"`
	Entry       RemoteEntry `json:"-" gorm:"serializer:json;type:text;not null"`
	Fingerprint string      `json:"-" gorm:"uniqueIndex;not null"`
}
