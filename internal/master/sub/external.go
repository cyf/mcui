package sub

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"unicode/utf8"

	"github.com/hurried9326/mcui/internal/master/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const maxExternals = 500

var (
	ErrExternalInUse     = errors.New("external node is assigned to a subscription profile; detach it before deleting")
	ErrExternalDuplicate = errors.New("external node already exists")
)

type ExternalInput struct {
	Text    string   `json:"text"`
	Name    string   `json:"name"`
	Region  string   `json:"region"`
	Tags    []string `json:"tags"`
	Note    string   `json:"note"`
	Enabled *bool    `json:"enabled"`
}

type ExternalImport struct {
	Created    int `json:"created"`
	Duplicates int `json:"duplicates"`
}

func (s *Service) ListExternals(ctx context.Context) ([]model.SubscriptionExternal, error) {
	var rows []model.SubscriptionExternal
	err := s.db.WithContext(ctx).Omit("Entry", "Fingerprint").Order("id").Find(&rows).Error
	return rows, err
}

// Ignore only the display name. Different credentials or transport settings
// at the same endpoint must remain distinct. remoteLink also handles VMess ps.
func setExternalEntry(row *model.SubscriptionExternal, entry model.RemoteEntry) error {
	row.Entry, row.Protocol = entry, entry.Protocol
	var key []byte
	if entry.Link != "" {
		row.Format = "raw"
		entry.Name = ""
		link := remoteLink(&entry, "node")
		if link == "" {
			return errRemoteData
		}
		key = []byte(link)
	} else {
		row.Format = "clash"
		fields := maps.Clone(entry.Clash)
		delete(fields, "name")
		var err error
		key, err = json.Marshal(fields)
		if err != nil {
			return errRemoteData
		}
	}
	row.Fingerprint = fmt.Sprintf("%x", sha256.Sum256(key))
	return nil
}

func (in *ExternalInput) normalize() error {
	in.Name = strings.TrimSpace(in.Name)
	in.Region = strings.ToUpper(strings.TrimSpace(in.Region))
	in.Note = strings.TrimSpace(in.Note)
	if in.Region != "" && !isRegionCode(in.Region) {
		return errors.New("region must be a two-letter country code")
	}
	if utf8.RuneCountInString(in.Note) > 256 || strings.IndexFunc(in.Note, profileControl) >= 0 {
		return errors.New("note must be a single line of at most 256 characters")
	}
	if len(in.Tags) > 16 {
		return errors.New("at most 16 tags per external node")
	}
	seen := map[string]bool{}
	for i, tag := range in.Tags {
		tag = strings.TrimSpace(tag)
		if validateCatalogName(tag) != nil || seen[tag] {
			return errors.New("tags must be unique and contain 1 to 64 characters")
		}
		seen[tag] = true
		in.Tags[i] = tag
	}
	return nil
}

func parseExternal(text string) ([]model.RemoteEntry, error) {
	entries, err := parseSubscriptionData([]byte(text), true)
	if err != nil || len(entries) > maxExternals {
		return nil, errors.New("expected 1–500 supported URI or Clash nodes (max 2 MiB); check every entry")
	}
	return entries, nil
}

func (s *Service) ImportExternals(ctx context.Context, in ExternalInput) (ExternalImport, error) {
	var result ExternalImport
	if err := in.normalize(); err != nil {
		return result, err
	}
	entries, err := parseExternal(in.Text)
	if err != nil {
		return result, err
	}
	if in.Name != "" && len(entries) != 1 {
		return result, errors.New("a custom name requires a single external node")
	}
	rows := make([]model.SubscriptionExternal, len(entries))
	for i, entry := range entries {
		name := in.Name
		if name == "" {
			name = strings.TrimSpace(profileText(entry.Name, maxProfileNameBytes))
		}
		if name == "" || len(name) > maxProfileNameBytes || strings.IndexFunc(name, profileControl) >= 0 {
			return result, errors.New("invalid external node name")
		}
		rows[i] = model.SubscriptionExternal{Name: name, Region: in.Region, Tags: in.Tags, Note: in.Note, Enabled: in.Enabled == nil || *in.Enabled}
		if err := setExternalEntry(&rows[i], entry); err != nil {
			return result, err
		}
	}
	// Do not overwrite metadata or re-enable existing nodes on reimport.
	insert := s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "fingerprint"}}, DoNothing: true,
	}).CreateInBatches(&rows, 50)
	if insert.Error != nil {
		return result, insert.Error
	}
	result.Created = int(insert.RowsAffected)
	result.Duplicates = len(entries) - result.Created
	return result, nil
}

func (s *Service) UpdateExternal(ctx context.Context, id uint, in ExternalInput) error {
	if err := in.normalize(); err != nil {
		return err
	}
	if in.Name == "" || len(in.Name) > maxProfileNameBytes || strings.IndexFunc(in.Name, profileControl) >= 0 {
		return errors.New("name must contain 1–512 bytes without controls")
	}
	row := model.SubscriptionExternal{ID: id, Name: in.Name, Region: in.Region, Tags: in.Tags, Note: in.Note}
	fields := []string{"Name", "Region", "Tags", "Note"}
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
		fields = append(fields, "Enabled")
	}
	if strings.TrimSpace(in.Text) != "" {
		entries, err := parseExternal(in.Text)
		if err != nil || len(entries) != 1 {
			return errors.New("replacement must contain exactly one supported node")
		}
		if err := setExternalEntry(&row, entries[0]); err != nil {
			return err
		}
		fields = append(fields, "Entry", "Fingerprint", "Protocol", "Format")
	}
	err := catalogChange(s.db.WithContext(ctx).Select(fields).Updates(&row))
	if err != nil && (errors.Is(err, gorm.ErrDuplicatedKey) || strings.Contains(err.Error(), "UNIQUE constraint failed: subscription_externals.fingerprint")) {
		return ErrExternalDuplicate
	}
	return err
}

func (s *Service) ChangeExternals(ctx context.Context, ids []uint, action string) error {
	if len(ids) > maxExternals {
		return errors.New("at most 500 external nodes per operation")
	}
	return s.catalogWrite(ctx, func(tx *gorm.DB) error {
		if err := validateCatalogIDs(tx, &model.SubscriptionExternal{}, "ids", ids); err != nil {
			return err
		}
		switch action {
		case "enable", "disable":
			return tx.Model(&model.SubscriptionExternal{}).Where("id IN ?", ids).Update("enabled", action == "enable").Error
		case "delete":
			var refs int64
			if err := tx.Model(&model.SubscriptionProfile{}).
				Where("EXISTS (SELECT 1 FROM json_each(NULLIF(external_ids, '')) WHERE value IN ?)", ids).
				Count(&refs).Error; err != nil {
				return err
			}
			if refs != 0 {
				return ErrExternalInUse
			}
			return tx.Delete(&model.SubscriptionExternal{}, ids).Error
		default:
			return errors.New("expected enable, disable or delete")
		}
	})
}

func (s *Service) loadExternals(ids []uint) ([]model.SubscriptionExternal, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var rows []model.SubscriptionExternal
	if err := s.db.Select("id", "name", "region", "entry").Where("id IN ? AND enabled = ?", ids, true).Find(&rows).Error; err != nil {
		return nil, err
	}
	byID := make(map[uint]model.SubscriptionExternal, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	ordered := make([]model.SubscriptionExternal, 0, len(rows))
	for _, id := range ids {
		if row, ok := byID[id]; ok {
			ordered = append(ordered, row)
		}
	}
	return ordered, nil
}
