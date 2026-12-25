package server_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/sub"
	"github.com/hurried9326/mcui/pkg/proto"
)

func TestExternalCatalog(t *testing.T) {
	_, db, handler, admin, _ := setupPhase3TestServer(t)
	client := seedProfileClient(t, db)
	call := func(method, path string, input any, want int) string {
		t.Helper()
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "/api/subscriptions/externals"+path, strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer "+admin)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s: status %d, want %d", method, path, w.Code, want)
		}
		for _, secret := range []string{"private-pass", "trojan://", "fingerprint", "secret.example"} {
			if strings.Contains(w.Body.String(), secret) {
				t.Fatal("catalog leaked credential data")
			}
		}
		return w.Body.String()
	}
	const link = "trojan://private-pass@secret.example:443#First"
	const second = "trojan://other@secret.example:443#Second"
	call("POST", "", sub.ExternalInput{Text: link + "\nbroken"}, 400)
	call("POST", "", sub.ExternalInput{Text: link, Region: "invalid"}, 400)
	call("POST", "", sub.ExternalInput{Text: link, Tags: []string{"same", "same"}}, 400)
	payload := sub.ExternalInput{Text: base64.StdEncoding.EncodeToString([]byte(link + "\n" + second + "\n" + strings.Replace(link, "First", "Alias", 1))), Region: "jp", Tags: []string{"tag"}}
	if result := call("POST", "", payload, 201); !strings.Contains(result, `"created":2`) || !strings.Contains(result, `"duplicates":1`) {
		t.Fatal(result)
	}
	if result := call("POST", "", payload, 201); !strings.Contains(result, `"duplicates":3`) {
		t.Fatal(result)
	}
	var rows proto.APIEnvelope[[]model.SubscriptionExternal]
	if err := json.Unmarshal([]byte(call("GET", "", nil, 200)), &rows); err != nil || len(rows.Obj) != 2 || rows.Obj[0].Region != "JP" || rows.Obj[0].Format != "raw" || !rows.Obj[1].Enabled {
		t.Fatal("bad external node metadata")
	}
	call("PUT", "/1", sub.ExternalInput{Name: "Duplicate", Text: second}, 409)
	call("PUT", "/1", sub.ExternalInput{Name: "Invalid", Text: second + "\ninvalid"}, 400)
	call("PUT", "/1", sub.ExternalInput{Name: "Renamed", Region: "DE", Note: "private-note"}, 200)
	ctx := t.Context()
	svc := sub.NewService(db)
	p := model.SubscriptionProfile{Name: "External", ClientID: client.ID, Enabled: true, IsDefault: true, ExternalIDs: []uint{2, 1}}
	if err := svc.SaveProfile(ctx, &p); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{client.SubID, "p/" + p.ShareID} {
		b, err := svc.BuildDelivery(key, "raw", false)
		if err != nil || len(b.Links) != 2 || b.Links[0] != second || b.Links[1] != strings.Replace(link, "First", "Renamed", 1) {
			t.Fatal("wrong external-only output or credentials lost")
		}
	}
	batch := func(action string, ids []uint, status int) {
		t.Helper()
		call("POST", "/batch", map[string]any{"action": action, "ids": ids}, status)
	}
	batch("disable", []uint{1, 2}, 200)
	call("POST", "", payload, 201)
	if b, err := svc.BuildBySubID(client.SubID); err != nil || len(b.LinkItems) != 0 {
		t.Fatal("disabled nodes must not fall back to all local inbounds or reactivate on reimport")
	}
	batch("enable", []uint{1, 1}, 400)
	batch("enable", []uint{1, 2}, 200)
	p.ExternalIDs, p.Enabled = []uint{1}, false
	if err := svc.SaveProfile(ctx, &p); err != nil {
		t.Fatal(err)
	}
	batch("delete", []uint{2, 1}, 409)
	batch("delete", []uint{2}, 200)
	call("PUT", "/1", sub.ExternalInput{Name: "New", Text: second}, 200)
	if b, err := svc.BuildDraft(p); err != nil || len(b.Links) != 1 || !strings.Contains(b.Links[0], "other@secret.example:443#New") {
		t.Fatal("credential replacement did not preserve node ID")
	}
}

func TestExternalMixedProfile(t *testing.T) {
	_, db, _, _, _ := setupPhase3TestServer(t)
	client := seedProfileClient(t, db)
	svc := sub.NewService(db)
	ctx := t.Context()
	const clash = "proxies:\n  - {type: trojan, server: upstream.example, port: 443, password: abc, name: Kyoto, dialer-proxy: ignored}"
	for _, text := range []string{clash + "\n  - {name: broken}", clash + "\n---\nother: data", clash + "\n" + clash} {
		if _, err := svc.ImportExternals(ctx, sub.ExternalInput{Text: text}); err == nil {
			t.Fatal("invalid YAML import accepted")
		}
	}
	for _, text := range []string{clash, strings.Replace(clash, "Kyoto", "Alias", 1), "trojan://p@edge.example:443#Osaka"} {
		if _, err := svc.ImportExternals(ctx, sub.ExternalInput{Text: text, Region: "JP"}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := svc.ListExternals(ctx)
	if err != nil || len(rows) != 2 {
		t.Fatal("expected two distinct nodes")
	}
	p := model.SubscriptionProfile{Name: "Mixed", ClientID: client.ID, Enabled: true, ExternalIDs: []uint{rows[0].ID, rows[1].ID}, InboundIDs: []uint{3, 1}}
	b, err := svc.BuildDraft(p)
	if err != nil || len(b.Preview.Rows) != 3 || b.Preview.Rows[0].InboundID != 1 || b.Preview.Rows[1].ExternalID != 1 || b.Preview.Rows[1].Clash != "included" || b.Preview.Rows[2].Raw != "included" {
		t.Fatal("bad preview, deduplication or authorization")
	}
	p.Options = model.SubscriptionOptions{Regions: []string{"JP"}, AddFlag: true, Sort: "name", Prefix: "Sub-", ClashRouting: &model.ClashRouting{RegionGroups: true}}
	if err := svc.SaveProfile(ctx, &p); err != nil {
		t.Fatal(err)
	}
	b, err = svc.BuildDelivery("p/"+p.ShareID, "clash", false)
	if err != nil || len(b.Links) != 1 || !strings.HasSuffix(b.Links[0], url.PathEscape("🇯🇵 Sub-Osaka")) {
		t.Fatal("external filters or naming failed")
	}
	out := sub.BuildClashYAML(b, nil)
	if !strings.Contains(out, "Region JP") || !strings.Contains(out, "Sub-Kyoto") || strings.Contains(out, "ignored") || strings.Contains(out, "Osaka") {
		t.Fatal("wrong external Clash output")
	}
	for _, ids := range [][]uint{{999}, {1, 1}, make([]uint, 501)} {
		p.ExternalIDs = ids
		if _, err := svc.BuildDraft(p); err == nil {
			t.Fatal("invalid external IDs accepted")
		}
	}
	if err := db.Model(&client).Update("enable", false).Error; err != nil {
		t.Fatal(err)
	}
	if b, err := svc.BuildDelivery("p/"+p.ShareID, "raw", false); err != nil || len(b.LinkItems) != 0 {
		t.Fatal("disabled client received external credentials")
	}
}

func TestExternalLegacyEditAndInvalidReplacement(t *testing.T) {
	_, db, _, _, _ := setupPhase3TestServer(t)
	client := seedProfileClient(t, db)
	svc, ctx := sub.NewService(db), t.Context()
	const text = "proxies: [{name: valid, server: upstream.example, port: 443, type: trojan, password: sample}]"
	if _, err := svc.ImportExternals(ctx, sub.ExternalInput{Text: text}); err != nil {
		t.Fatal(err)
	}
	p := model.SubscriptionProfile{ClientID: client.ID, Name: "mixed", Enabled: true, ExternalIDs: []uint{1}, InboundIDs: []uint{1}}
	if err := svc.SaveProfile(ctx, &p); err != nil {
		t.Fatal(err)
	}
	bad := strings.Replace(text, ", password: sample", "", 1)
	if svc.UpdateExternal(ctx, 1, sub.ExternalInput{Name: "invalid", Text: bad}) == nil {
		t.Fatal("incomplete replacement accepted")
	}
	p.ExternalIDs = nil
	if err := svc.SaveProfile(ctx, &p); err != sub.ErrExternalIDsRequired {
		t.Fatalf("silent change to legacy profile: %v", err)
	}
	b, err := svc.BuildDelivery("p/"+p.ShareID, "clash", false)
	if err != nil || len(b.LinkItems) != 2 || !strings.Contains(b.LinkItems[1].ClashConfig, "sample") {
		t.Fatal("lost external authorization or credential")
	}
	p.ExternalIDs = []uint{}
	if err := svc.SaveProfile(ctx, &p); err != nil {
		t.Fatal(err)
	}
	b, err = svc.BuildDelivery("p/"+p.ShareID, "clash", false)
	if err != nil || len(b.LinkItems) != 1 {
		t.Fatal("explicit removal not applied")
	}
}
