package httpserver

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pflege-de-labs/teamster/internal/models"
)

// A route can lose its target while an event is open. The close still has to
// reach what the open left, or the sender retries into the same 502 for good.
func TestCloseReachesAChatNoRouteNamesAnyMore(t *testing.T) {
	t.Parallel()

	botClient := &fakeBotClient{}
	st, handler := chatServer(t, botClient, nil)
	if rec := postWebhook(t, handler, "/webhook/universal", "token", `{"state":"open","labels":{},"key":"fp-1"}`); rec.Code != http.StatusOK {
		t.Fatalf("open POST = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}

	st.destinations["dest"] = models.Destination{ID: "dest", TeamID: "team", ChannelID: "channel"}
	st.routes["route"] = models.Route{ID: "route", TemplateID: "tmpl", DestinationID: "dest", IsDefault: true}

	if rec := postWebhook(t, handler, "/webhook/universal", "token", `{"state":"closed","labels":{},"key":"fp-1"}`); rec.Code != http.StatusOK {
		t.Fatalf("closed POST = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if len(botClient.sent) != 2 {
		t.Fatalf("sent %d messages, want the open and its resolution", len(botClient.sent))
	}
	if got := botClient.sent[1].msg.Text; !strings.Contains(got, "closed") {
		t.Errorf("resolution text = %q, want it to say the event closed", got)
	}
	if _, ok := chatRow(t, st, "fp-1", "person"); ok {
		t.Error("row still stored, want it forgotten once closed")
	}
}

func TestCloseReachesAnAddressedPersonNoRouteNamesAnyMore(t *testing.T) {
	t.Parallel()

	f := newAddressedFixture(t, nil)
	if rec := postWebhook(t, f.handler, "/webhook/universal", senderToken, `{"state":"open","key":"pw-1","labels":{"kind":"password"},"recipients":["alice@corp.example"]}`); rec.Code != http.StatusOK {
		t.Fatalf("open = %d %s", rec.Code, rec.Body.String())
	}

	f.store.destinations["dest"] = models.Destination{ID: "dest", TeamID: "team", ChannelID: "channel"}
	f.store.routes["pw"] = models.Route{ID: "pw", Name: "Passwords", TemplateID: "reminder", DestinationID: "dest", IsDefault: true}

	if rec := postWebhook(t, f.handler, "/webhook/universal", senderToken, `{"state":"closed","key":"pw-1","labels":{"kind":"password"}}`); rec.Code != http.StatusOK {
		t.Fatalf("close = %d %s", rec.Code, rec.Body.String())
	}
	if got := f.sentTo(); len(got) != 2 || !strings.HasPrefix(got[0], "a:alice") || !strings.HasPrefix(got[1], "a:alice") {
		t.Errorf("sent = %v, want the open and its resolution, both to Alice", got)
	}
	if len(f.store.activeChats) != 0 {
		t.Errorf("claim rows left after the close: %v", f.store.activeChats)
	}
}

func TestCloseReachesAChannelNoRouteNamesAnyMore(t *testing.T) {
	t.Parallel()

	msg := &fakeMessenger{}
	st, handler := seededServer(t, msg)
	st.activeEvents[activeEventKey("fp-1", "team", "channel")] = models.ActiveEvent{
		Key: "fp-1", TeamID: "team", ChannelID: "channel", MessageID: "graph-1", ConversationID: "conversation-graph-1", PostedAt: testPostedAt,
	}
	st.routes["route"] = models.Route{ID: "route", TemplateID: "tmpl", RecipientID: "person", IsDefault: true}

	if rec := postWebhook(t, handler, "/webhook/universal", "token", `{"state":"closed","labels":{},"key":"fp-1"}`); rec.Code != http.StatusOK {
		t.Fatalf("POST = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if len(msg.updates) != 1 {
		t.Errorf("updates = %d, want the card edited to its closed state", len(msg.updates))
	}
	if _, ok := st.activeEvents[activeEventKey("fp-1", "team", "channel")]; ok {
		t.Error("active event still stored, want it deleted once closed")
	}
}
