package service

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/hurried9326/mcui/internal/master/model"
)

func TestBackupSubscriptionCatalogRoundTrip(t *testing.T) {
	gdb, dir := openTestDB(t)
	svc := NewBackupService(gdb, dir)
	ctx := t.Context()
	groups := []model.SubscriptionGroup{
		{ID: 2, Name: "Tokyo", InboundIDs: []uint{8, 6}, Region: "JP"},
		{ID: 3, Name: "Other", InboundIDs: []uint{6}},
	}
	template := model.SubscriptionTemplate{
		ID: 4, Name: "Custom", Format: "clash", GroupName: "Choose", MixedPort: 7890,
		TestURL: "https://example.com/check", IntervalSeconds: 300,
	}
	remote := model.SubscriptionRemote{RefreshMinutes: 45, NextRefreshAt: 123, NotifyFailures: true, LastResult: "partial", Retained: 1, Skipped: 2, ID: 1, Name: "External", URL: "https://example.org/token", Count: 1, Entries: []model.RemoteEntry{{Name: "Edge", Link: "trojan://p@edge.example.org:443"}}}
	history := model.SubscriptionRemoteSnapshot{ID: 2, RemoteID: remote.ID, CapturedAt: 17, Count: 1, Entries: remote.Entries}
	external := model.SubscriptionExternal{ID: 2, Name: "Manual", Enabled: true, Tags: []string{"one"}, Fingerprint: "sample", Entry: remote.Entries[0]}
	profile := model.SubscriptionProfile{
		ExternalIDs: []uint{2},
		RemoteIDs:   []uint{1}, InboundIDs: []uint{8}, IsDefault: true,
		ID: 5, Name: "Mobile", ClientID: 7, GroupIDs: []uint{3, 2}, TemplateID: 4,
		Secret: strings.Repeat("ab", 24), Enabled: false,
		Options: model.SubscriptionOptions{Regions: []string{"JP"}, AddFlag: true, Sort: "region"},
	}
	for _, row := range []any{
		&model.Inbound{ID: 6, Tag: "https", Port: 443},
		&model.Inbound{ID: 8, Tag: "http", Port: 80},
		&model.Client{ID: 7, Email: "user", SubID: "original"},
		&groups, &template, &remote, &history, &external, &profile,
	} {
		if err := gdb.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	raw, _, err := svc.ExportSnapshot(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := gdb.Model(&model.SubscriptionProfile{}).Where("id = ?", profile.ID).Update("secret", "changed").Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Create(&model.SubscriptionGroup{Name: "stale", InboundIDs: []uint{6}}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RestoreSnapshot(ctx, raw, ""); err != nil {
		t.Fatal(err)
	}
	var restoredGroups []model.SubscriptionGroup
	var restoredTemplates []model.SubscriptionTemplate
	var restoredExternals []model.SubscriptionExternal
	var restoredHistory []model.SubscriptionRemoteSnapshot
	var restoredRemotes []model.SubscriptionRemote
	var restoredProfiles []model.SubscriptionProfile
	for _, rows := range []any{&restoredGroups, &restoredTemplates, &restoredRemotes, &restoredHistory, &restoredExternals, &restoredProfiles} {
		if err := gdb.Order("id").Find(rows).Error; err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(restoredGroups, groups) || !reflect.DeepEqual(restoredTemplates, []model.SubscriptionTemplate{template}) {
		t.Fatal("restore did not replace groups and templates with their snapshot versions")
	}
	if !reflect.DeepEqual(restoredRemotes, []model.SubscriptionRemote{remote}) {
		t.Fatal("lost remote snapshot")
	}
	if !reflect.DeepEqual(restoredExternals, []model.SubscriptionExternal{external}) {
		t.Fatal("lost external node or credentials")
	}
	if !reflect.DeepEqual(restoredHistory, []model.SubscriptionRemoteSnapshot{history}) {
		t.Fatal("lost remote history")
	}
	if !reflect.DeepEqual(restoredProfiles, []model.SubscriptionProfile{profile}) {
		t.Fatal("restore lost profile state, order, options or secret")
	}
}

func TestBackupPreCatalogSnapshotClearsSubscriptionData(t *testing.T) {
	gdb, dir := openTestDB(t)
	svc := NewBackupService(gdb, dir)
	ctx := t.Context()
	tables := []any{&model.SubscriptionGroup{}, &model.SubscriptionTemplate{}, &model.SubscriptionRemote{}, &model.SubscriptionRemoteSnapshot{}, &model.SubscriptionExternal{}, &model.SubscriptionProfile{}}
	if err := gdb.Migrator().DropTable(tables...); err != nil {
		t.Fatal(err)
	}
	raw, _, err := svc.ExportSnapshot(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := gdb.AutoMigrate(tables...); err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&model.SubscriptionGroup{ID: 1, Name: "later", InboundIDs: []uint{1}},
		&model.SubscriptionTemplate{ID: 1, Name: "later", Format: "clash"},
		&model.SubscriptionExternal{Name: "later", Fingerprint: "later"},
		&model.SubscriptionRemoteSnapshot{RemoteID: 1, Entries: []model.RemoteEntry{}},
		&model.SubscriptionRemote{Name: "later", Entries: []model.RemoteEntry{}},
		&model.SubscriptionProfile{ClientID: 1, Name: "later", GroupIDs: []uint{1}, TemplateID: 1, Secret: "later"},
	} {
		if err := gdb.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.RestoreSnapshot(ctx, raw, ""); err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		var count int64
		if err := gdb.Model(table).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("restoring pre-catalog backup left %d %T rows: %v", count, table, err)
		}
	}
}

func TestBackupExportRejectsUnrestorableSize(t *testing.T) {
	gdb, dir := openTestDB(t)
	svc := NewBackupService(gdb, dir)
	if err := os.MkdirAll(svc.acmeDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	// Sparse file fits on its own; the manifest and database push it over.
	file := filepath.Join(svc.acmeDir(), "size-test")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(file, maxRestoreBytes-1); err != nil {
		t.Fatal(err)
	}
	if raw, _, err := svc.ExportSnapshot(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "256 MiB") || len(raw) != 0 {
		t.Fatalf("oversized backup incorrectly exported: %v", err)
	}
}
