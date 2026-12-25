package server_test

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/service"
)

func TestRemoteManagementAndTransferAPI(t *testing.T) {
	_, db, handler, admin, _ := setupPhase3TestServer(t)
	ro, err := service.NewAPITokenService(db).Create(service.CreateAPITokenInput{Name: "ro", Scope: "readonly"})
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body, token string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/subscriptions/"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want || rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(rec.Body.String(), "secret-value") {
			t.Fatalf("%s %s response %d, want %d (or leaked credentials/cache)", method, path, rec.Code, want)
		}
		return rec.Body.String()
	}
	for path, method := range map[string]string{"preview": "POST", "apply": "POST", "history": "GET", "restore": "POST", "schedule": "PUT"} {
		call(method, "remotes/1/"+path, "", ro.Plaintext, 403)
	}
	call("POST", "transfer/preview", "{}", ro.Plaintext, 403)
	feed := model.SubscriptionRemote{ID: 1, Name: "A", URL: "http://invalid.example/secret-value", UpdatedAt: 11, Entries: []model.RemoteEntry{{Name: "node", Link: "secret-value"}}, Count: 1}
	if err := db.Create(&feed).Error; err != nil {
		t.Fatal(err)
	}
	snap := model.SubscriptionRemoteSnapshot{RemoteID: 1, CapturedAt: 10, Count: 1, Entries: feed.Entries}
	if err := db.Create(&snap).Error; err != nil {
		t.Fatal(err)
	}
	call("POST", "remotes/1/preview", `{}`, admin, 400)
	call("POST", "remotes/1/apply", `{"token":"secret-value"}`, admin, 409)
	call("PUT", "remotes/1/schedule", `{}`, admin, 400)
	call("PUT", "remotes/1/schedule", `{"refreshMinutes":30,"notifyFailures":true}`, admin, 200)
	if data := call("GET", "remotes", "", admin, 200); !strings.Contains(data, `"refreshMinutes":30`) {
		t.Fatal("schedule metadata missing")
	}
	call("GET", "remotes/1/history", "", admin, 200)
	call("POST", "remotes/1/restore", `{"snapshotId":1,"updatedAt":11}`, admin, 200)
	const file = `{"version":1,"kind":"mcui-template","template":{"name":"Test","format":"clash","groupName":"Custom","mixedPort":7890,"intervalSeconds":60}}`
	const options = `{"version":1,"kind":"mcui-options","options":{"sort":"region","regions":["JP"],"clashRouting":{"preset":"acl-lite","regionGroups":true}}}`
	for _, format := range []string{"clash", "singbox"} {
		result := call("POST", "transfer/preview", strings.Replace(file, "clash", format, 1), admin, 200)
		if !strings.Contains(result, "generate_204") {
			t.Fatal("redacted test URL did not default")
		}
	}
	call("POST", "transfer/preview", options, admin, 200)
	for _, invalid := range []string{`null`, strings.Replace(file, `"version":1`, `"version":9`, 1), strings.Replace(file, `"name"`, `"id":1,"name"`, 1),
		strings.Replace(file, `"name"`, `"testUrl":"https://example.org/?secret-value","name"`, 1), strings.Replace(file, "7890", "-1", 1),
		strings.Replace(options, `"sort"`, `"clientId":1,"sort"`, 1), strings.Replace(options, "acl-lite", "unknown", 1), strings.Replace(options, "JP", "bad", 1), file + file} {
		call("POST", "transfer/preview", invalid, admin, 400)
	}
	for _, table := range []any{&model.SubscriptionTemplate{}, &model.SubscriptionProfile{}} {
		var n int64
		if err := db.Model(table).Count(&n).Error; err != nil || n != 0 {
			t.Fatal("import preview modified database")
		}
	}
}
