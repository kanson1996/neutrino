package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/kanson1996/neutrino/internal/protocol"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestNodesAndSessions(t *testing.T) {
	s := openTest(t)
	node := &NodeRecord{ID: "n1", Name: "cloud-01", TokenHash: "h", CreatedAt: 1}
	if err := s.PutNode(node); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetNode("n1")
	if err != nil || got.Name != "cloud-01" {
		t.Fatalf("get node: %+v %v", got, err)
	}
	if found, _ := s.FindNodeByTokenHash("h"); found == nil || found.ID != "n1" {
		t.Fatal("find by token hash failed")
	}
	sess := protocol.SessionInfo{ID: "s1", NodeID: "n1", Title: "demo", Status: protocol.StatusRunning, LastActive: 10}
	if err := s.PutSession(sess); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListSessions("n1")
	if err != nil || len(list) != 1 || list[0].Title != "demo" {
		t.Fatalf("list sessions: %+v %v", list, err)
	}
	if err := s.DeleteNode("n1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetNode("n1"); err == nil {
		t.Fatal("node not deleted")
	}
	if list, _ := s.ListSessions("n1"); len(list) != 0 {
		t.Fatal("sessions not deleted with node")
	}
}

func TestNotificationsAndReports(t *testing.T) {
	s := openTest(t)
	n := &protocol.Notification{ID: "note1", NodeID: "n1", SessionID: "s1", Kind: "permission", Title: "需要确认", Body: "x"}
	if err := s.PutNotification(n); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListNotifications(10)
	if err != nil || len(list) != 1 {
		t.Fatalf("list notifications: %+v %v", list, err)
	}
	if unread, _ := s.UnreadCount(); unread != 1 {
		t.Fatalf("unread=%d", unread)
	}
	if err := s.MarkNotificationRead("note1"); err != nil {
		t.Fatal(err)
	}
	if unread, _ := s.UnreadCount(); unread != 0 {
		t.Fatalf("unread after read=%d", unread)
	}
	if recent, _ := s.RecentNotification("n1", "s1", "permission", time.Minute); !recent {
		t.Fatal("recent notification not found")
	}
	if err := s.SaveReport(Report{Date: "2026-12-05", Markdown: "# hi"}); err != nil {
		t.Fatal(err)
	}
	rep, err := s.GetReport("2026-12-05")
	if err != nil || rep.Markdown != "# hi" {
		t.Fatalf("report: %+v %v", rep, err)
	}
	if reports, _ := s.ListReports(10); len(reports) != 1 {
		t.Fatal("list reports failed")
	}
}

func TestEnrollCodeAndPush(t *testing.T) {
	s := openTest(t)
	hash := "codehash"
	if err := s.SaveEnrollCode(hash, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	ok, err := s.ConsumeEnrollCode(hash)
	if err != nil || !ok {
		t.Fatalf("consume valid: %v %v", ok, err)
	}
	ok, _ = s.ConsumeEnrollCode(hash)
	if ok {
		t.Fatal("code reused")
	}
	if err := s.SaveEnrollCode("expired", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.ConsumeEnrollCode("expired"); ok {
		t.Fatal("expired code accepted")
	}
	sub := PushSubscription{ID: "s1", Endpoint: "https://push/1", P256DH: "p", Auth: "a"}
	if err := s.SavePushSubscription(sub); err != nil {
		t.Fatal(err)
	}
	subs, _ := s.ListPushSubscriptions()
	if len(subs) != 1 {
		t.Fatal("push subscription missing")
	}
	if err := s.DeletePushSubscription("s1"); err != nil {
		t.Fatal(err)
	}
	subs, _ = s.ListPushSubscriptions()
	if len(subs) != 0 {
		t.Fatal("push subscription not deleted")
	}
}

func TestReportSettings(t *testing.T) {
	s := openTest(t)
	got, err := s.GetReportSettings()
	if err != nil {
		t.Fatal(err)
	}
	if got.Template != "" || got.NodeID != "" {
		t.Fatalf("expected empty defaults, got %+v", got)
	}
	want := ReportSettings{Template: "# 日报", Prompt: "突出风险", NodeID: "n1", Model: "sonnet"}
	if err := s.SaveReportSettings(want); err != nil {
		t.Fatal(err)
	}
	got, err = s.GetReportSettings()
	if err != nil {
		t.Fatal(err)
	}
	if got.Template != want.Template || got.Prompt != want.Prompt || got.NodeID != want.NodeID || got.Model != want.Model {
		t.Fatalf("settings roundtrip failed: %+v", got)
	}
	if got.UpdatedAt == 0 {
		t.Fatal("updated_at not set")
	}
}
