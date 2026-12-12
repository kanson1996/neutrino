package node

import (
	"strings"
	"testing"

	"github.com/kanson1996/neutrino/internal/i18n"
)

func TestHookNotificationBodyPrivacy(t *testing.T) {
	claudeDir := t.TempDir()
	secret := "SECRET_CODE=/home/me/private.go"
	writeNodeTranscript(t, claudeDir, "sess-private",
		`{"type":"user","sessionId":"sess-private","cwd":"/work/demo","timestamp":"2026-12-05T10:00:00Z","uuid":"u1","message":{"role":"user","content":"fix it"}}`,
		`{"type":"assistant","sessionId":"sess-private","cwd":"/work/demo","timestamp":"2026-12-05T10:00:01Z","uuid":"a1","message":{"id":"m1","role":"assistant","content":[{"type":"text","text":"`+secret+`"}]}}`,
	)
	writeNodeTranscript(t, claudeDir, "sess-empty",
		`{"type":"user","sessionId":"sess-empty","cwd":"/work/demo","timestamp":"2026-12-05T10:00:00Z","uuid":"u2","message":{"role":"user","content":"only a prompt"}}`,
	)
	m := testNodeManager(t, claudeDir)

	done := m.HandleHook(HookInput{HookEventName: "Stop", SessionID: "sess-private"})
	if done == nil || done.Body != i18n.T(i18n.EN, "node.hook.done_body") {
		t.Fatalf("default Stop body = %+v", done)
	}
	if strings.Contains(done.Body, "SECRET_CODE") {
		t.Fatalf("assistant text leaked into default body: %q", done.Body)
	}

	permissionMessage := "Claude needs your permission to use Bash on /home/me/private.go"
	perm := m.HandleHook(HookInput{HookEventName: "Notification", SessionID: "sess-private", Message: permissionMessage})
	if perm == nil || perm.Kind != "permission" || perm.Body != i18n.T(i18n.EN, "node.hook.permission_body") {
		t.Fatalf("default permission body = %+v", perm)
	}
	if strings.Contains(perm.Body, "Bash") || strings.Contains(perm.Body, "/home/me") {
		t.Fatalf("hook message leaked into default body: %q", perm.Body)
	}

	idleMessage := "Please come back when you can"
	idle := m.HandleHook(HookInput{HookEventName: "Notification", SessionID: "sess-private", Message: idleMessage})
	if idle == nil || idle.Kind != "idle" || idle.Body != i18n.T(i18n.EN, "node.hook.idle_body") {
		t.Fatalf("default idle body = %+v", idle)
	}

	// Explicit node-side opt-in is the only way content enters the body.
	m.cfg.NotifyIncludeSummary = true
	if n := m.HandleHook(HookInput{HookEventName: "Stop", SessionID: "sess-private"}); n == nil || !strings.Contains(n.Body, secret) {
		t.Fatalf("opt-in Stop body = %+v", n)
	}
	if n := m.HandleHook(HookInput{HookEventName: "Notification", SessionID: "sess-private", Message: permissionMessage}); n == nil || n.Body != permissionMessage {
		t.Fatalf("opt-in permission body = %+v", n)
	}
	if n := m.HandleHook(HookInput{HookEventName: "Notification", SessionID: "sess-private", Message: idleMessage}); n == nil || n.Body != idleMessage {
		t.Fatalf("opt-in idle body = %+v", n)
	}

	// Opted in, but there is no assistant text to include: keep the generic
	// body instead of sending an empty payload.
	if n := m.HandleHook(HookInput{HookEventName: "Stop", SessionID: "sess-empty"}); n == nil || n.Body != i18n.T(i18n.EN, "node.hook.done_body") {
		t.Fatalf("empty-summary fallback = %+v", n)
	}
}
