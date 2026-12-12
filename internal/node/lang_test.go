package node

import (
	"strings"
	"testing"

	"github.com/kanson1996/neutrino/internal/i18n"
	"github.com/kanson1996/neutrino/internal/protocol"
)

func TestHookNotificationLanguage(t *testing.T) {
	m := testNodeManager(t, t.TempDir())

	m.SetLang(i18n.EN)
	note := m.HandleHook(HookInput{
		HookEventName: "Notification", SessionID: "s1",
		Message: "Claude needs your permission to use Bash",
	})
	if note == nil || note.Kind != "permission" ||
		note.Title != i18n.T(i18n.EN, "node.hook.permission_title") ||
		note.Body != i18n.T(i18n.EN, "node.hook.permission_body") {
		t.Fatalf("English notification = %+v", note)
	}
	done := m.HandleHook(HookInput{HookEventName: "Stop", SessionID: "s1"})
	if done == nil || done.Title != i18n.T(i18n.EN, "node.hook.done_title") || done.Body != i18n.T(i18n.EN, "node.hook.done_body") {
		t.Fatalf("English done notification = %+v", done)
	}

	m.SetLang(i18n.ZH)
	note = m.HandleHook(HookInput{
		HookEventName: "Notification", SessionID: "s1",
		Message: "Claude needs your permission to use Bash",
	})
	if note == nil || note.Title != i18n.T(i18n.ZH, "node.hook.permission_title") || note.Body != i18n.T(i18n.ZH, "node.hook.permission_body") {
		t.Fatalf("Chinese notification = %+v", note)
	}
	done = m.HandleHook(HookInput{HookEventName: "Stop", SessionID: "s1"})
	if done == nil || done.Title != i18n.T(i18n.ZH, "node.hook.done_title") || done.Body != i18n.T(i18n.ZH, "node.hook.done_body") {
		t.Fatalf("Chinese done notification = %+v", done)
	}
}

func TestManagerErrorLanguage(t *testing.T) {
	m := testNodeManager(t, t.TempDir())
	missing := "00000000-0000-4000-8000-000000000000"

	m.SetLang(i18n.EN)
	if _, err := m.Resume(missing); err == nil || !strings.Contains(err.Error(), "has no transcript") {
		t.Fatalf("English missing-transcript error = %v", err)
	}
	if got := m.terminalNotReadyError().Error(); got != i18n.T(i18n.EN, "node.session.terminal_not_ready") {
		t.Fatalf("English terminal error = %q", got)
	}
	if _, err := m.Report(protocol.ReportParams{}); err == nil || !strings.Contains(err.Error(), "report prompt is empty") {
		t.Fatalf("English empty-prompt error = %v", err)
	}

	m.SetLang(i18n.ZH)
	if _, err := m.Resume(missing); err == nil || !strings.Contains(err.Error(), "没有对话记录") {
		t.Fatalf("Chinese missing-transcript error = %v", err)
	}
	if got := m.terminalNotReadyError().Error(); got != i18n.T(i18n.ZH, "node.session.terminal_not_ready") {
		t.Fatalf("Chinese terminal error = %q", got)
	}
	if _, err := m.Report(protocol.ReportParams{}); err == nil || !strings.Contains(err.Error(), "报告提示词为空") {
		t.Fatalf("Chinese empty-prompt error = %v", err)
	}
}
