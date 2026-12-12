package hub

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/kanson1996/neutrino/internal/auth"
	"github.com/kanson1996/neutrino/internal/config"
	"github.com/kanson1996/neutrino/internal/i18n"
	"github.com/kanson1996/neutrino/internal/protocol"
	"github.com/kanson1996/neutrino/internal/store"
)

type Pusher struct {
	cfg    *config.HubConfig
	st     *store.Store
	client *http.Client
}

func NewPusher(cfg *config.HubConfig, st *store.Store) *Pusher {
	return &Pusher{cfg: cfg, st: st, client: &http.Client{Timeout: 6 * time.Second}}
}

type pushPayload struct {
	Title     string `json:"title"`
	Body      string `json:"body"`
	URL       string `json:"url"`
	Tag       string `json:"tag,omitempty"`
	Kind      string `json:"kind,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	NodeID    string `json:"node_id,omitempty"`
}

func (p *Pusher) Notify(n protocol.Notification) {
	if p.cfg.VAPIDPublicKey == "" || p.cfg.VAPIDPrivateKey == "" {
		return
	}
	title := n.NodeName
	if title == "" {
		title = "neutrino"
	}
	if n.SessionTitle != "" {
		title += " · " + n.SessionTitle
	}
	if len([]rune(title)) > 80 {
		title = string([]rune(title)[:80])
	}
	body := n.Body
	if len([]rune(body)) > 160 {
		body = string([]rune(body)[:160])
	}
	base := strings.TrimRight(p.cfg.PublicURL, "/")
	link := "/#/s/" + url.PathEscape(n.NodeID) + "/" + url.PathEscape(n.SessionID)
	if base != "" {
		link = base + link
	}
	payload, _ := json.Marshal(pushPayload{
		Title: title, Body: body, URL: link,
		Tag:  n.NodeID + "/" + n.SessionID + "/" + n.Kind,
		Kind: n.Kind, SessionID: n.SessionID, NodeID: n.NodeID,
	})
	subs, err := p.st.ListPushSubscriptions()
	if err == nil {
		for _, sub := range subs {
			// Re-check at send time so subscriptions stored by an older build
			// cannot turn the hub into an SSRF client.
			if err := validatePushEndpoint(sub.Endpoint); err != nil {
				log.Printf("web push: skipping invalid endpoint: %v", err)
				continue
			}
			wpSub := &webpush.Subscription{
				Endpoint: sub.Endpoint,
				Keys:     webpush.Keys{Auth: sub.Auth, P256dh: sub.P256DH},
			}
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			resp, err := webpush.SendNotificationWithContext(ctx, payload, wpSub, &webpush.Options{
				HTTPClient: p.client, Subscriber: "mailto:neutrino@localhost",
				VAPIDPublicKey: p.cfg.VAPIDPublicKey, VAPIDPrivateKey: p.cfg.VAPIDPrivateKey,
				TTL: 300, Urgency: webpush.UrgencyNormal,
			})
			cancel()
			if err != nil {
				log.Printf("web push: %v", err)
				continue
			}
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
				_ = p.st.DeletePushSubscription(sub.ID)
			}
		}
	}
	if p.cfg.BarkURL != "" {
		go p.bark(title, body, link)
	}
}

func (p *Pusher) bark(title, body, link string) {
	base := strings.TrimRight(p.cfg.BarkURL, "/")
	u := base + "/" + url.PathEscape(title) + "/" + url.PathEscape(body)
	if link != "" {
		u += "?url=" + url.QueryEscape(link)
	}
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return
	}
	resp, err := p.client.Do(req)
	if err != nil {
		log.Printf("bark: %v", err)
		return
	}
	_ = resp.Body.Close()
}

func (s *Server) handlePushKey(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"public_key": s.cfg.VAPIDPublicKey})
}

// validatePushEndpoint rejects non-HTTPS and internal addresses. Push
// endpoints are supplied by the browser, but the hub still POSTs to them, so
// an authenticated user (or a compromised account) must not be able to make
// the hub reach loopback, private networks, or cloud metadata services.
func validatePushEndpoint(raw string) error {
	return validatePushEndpointLang(raw, i18n.EN)
}

func validatePushEndpointLang(raw, lang string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return errors.New(i18n.T(lang, "hub.push.bad_url"))
	}
	if u.Scheme != "https" {
		return errors.New(i18n.T(lang, "hub.push.https"))
	}
	if u.User != nil {
		return errors.New(i18n.T(lang, "hub.push.credentials"))
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" {
		return errors.New(i18n.T(lang, "hub.push.no_host"))
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
			ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
			return errors.New(i18n.T(lang, "hub.push.private"))
		}
		return nil
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return errors.New(i18n.T(lang, "hub.push.private"))
	}
	return nil
}

func (s *Server) handlePushSubscribe(w http.ResponseWriter, r *http.Request) {
	lang := s.requestLang(r)
	var body struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256DH string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
	}
	if err := decodeJSON(r, &body); err != nil || body.Endpoint == "" || body.Keys.P256DH == "" || body.Keys.Auth == "" {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.err.invalid_subscription"))
		return
	}
	if err := validatePushEndpointLang(body.Endpoint, lang); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sub := store.PushSubscription{
		ID: auth.HashToken(body.Endpoint), Endpoint: body.Endpoint,
		P256DH: body.Keys.P256DH, Auth: body.Keys.Auth,
		CreatedAt: protocol.NowMillis(),
	}
	if err := s.st.SavePushSubscription(sub); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
