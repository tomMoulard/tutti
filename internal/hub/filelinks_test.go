package hub_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

var linkIn = regexp.MustCompile(regexp.QuoteMeta(appURL) + `(/shared/[\w-]{43})\b`)

// pathsIn returns the paths of the links in a text.
func pathsIn(text string) (paths []string) {
	for _, m := range linkIn.FindAllStringSubmatch(text, -1) {
		paths = append(paths, m[1])
	}
	return paths
}

func sendFiles(t *testing.T, e *Env, person, network, body string, names ...string) *v1.Message {
	t.Helper()
	r := &v1.SendMessageRequest{PersonId: person, Network: network, Body: body}
	for _, name := range names {
		id, _ := upload(t, e, name, "content of "+name)
		r.AttachmentIds = append(r.AttachmentIds, id)
	}
	return left(t, e, Must(e.SendMessage(t.Context(), r))(t).MessageId)
}

func TestFilesLeaveAsLinks(t *testing.T) {
	t.Parallel()
	e, ctx := withPublicAddress(t), t.Context()
	sam := mergedFriend(t, e)
	m := sendFiles(t, e, sam, "sms", "Look", "a.txt", "b.txt")
	body := sentMessages(t, e)[0].Body
	paths := pathsIn(body)
	if len(paths) != 2 || !strings.HasPrefix(body, "Look\na.txt: https://") || !strings.HasSuffix(body, "\nThe links work for 7 days.") {
		t.Fatalf("sent = %q", body)
	}
	for i, name := range []string{"a.txt", "b.txt"} {
		got := visit(t, e, paths[i])
		if got.status != http.StatusOK || got.body != "content of "+name || got.header.Get("Cache-Control") != "no-store" || got.header.Get("Referrer-Policy") != "no-referrer" || got.header.Get("X-Robots-Tag") == "" {
			t.Errorf("%s = %d, %q, %v", name, got.status, got.body, got.header)
		}
		if end := m.Attachments[i].LinkEndsAt.AsTime(); time.Until(end) < 6*24*time.Hour || time.Until(end) > 8*24*time.Hour {
			t.Errorf("the link ends at %v", end)
		}
	}
	// The ID of a file opens nothing, and there is no list.
	for _, path := range []string{"/shared/", "/shared/" + m.Attachments[0].Id, "/shared/none"} {
		if got := visit(t, e, path); got.status != http.StatusNotFound || strings.Contains(got.body, "a.txt") {
			t.Errorf("%s = %d, %q", path, got.status, got.body)
		}
	}
	if _, err := e.Pool.Exec(ctx, "UPDATE file_link SET ends_at = now() WHERE attachment_id = $1", m.Attachments[0].Id); err != nil {
		t.Fatal(err)
	}
	ended, unknown := visit(t, e, paths[0]), visit(t, e, "/shared/none")
	if ended.status != http.StatusNotFound || ended.body != unknown.body || visit(t, e, paths[1]).status != http.StatusOK {
		t.Errorf("after the end = %v", ended)
	}
	Must(e.DeleteMessage(ctx, &v1.DeleteMessageRequest{MessageId: m.Id}))(t)
	if got := visit(t, e, paths[1]).status; got != http.StatusNotFound {
		t.Errorf("after the deletion = %d", got)
	}
	if _, err := e.Pool.Exec(ctx, "ALTER TABLE file_link RENAME TO gone"); err != nil {
		t.Fatal(err)
	}
	if got := visit(t, e, paths[1]).status; got != http.StatusInternalServerError {
		t.Errorf("a database problem = %d", got)
	}
}

func TestNoLinkWithoutAPublicAddress(t *testing.T) {
	t.Parallel()
	e := Start(t)
	sam := mergedFriend(t, e)
	file, _ := upload(t, e, "a.txt", "a")
	_, err := e.SendMessage(t.Context(), &v1.SendMessageRequest{PersonId: sam, Network: "sms", AttachmentIds: []string{file}})
	wantCode(t, err, connect.CodeFailedPrecondition)
	if got := status(t, e.HTTP, e.URL+"/shared/none", ""); got == http.StatusInternalServerError {
		t.Errorf("a hub at home = %d", got)
	}
}

// A network can refuse a large file. The user then sends a link there.
func TestSendAsALinkAfterAFailure(t *testing.T) {
	t.Parallel()
	e, ctx := withPublicAddress(t), t.Context()
	sam := mergedFriend(t, e)
	failWith(t, e, "whatsapp", "this file is too large")
	m := sendFiles(t, e, sam, "whatsapp", "", "a.txt")
	failWith(t, e, "whatsapp", "")
	id := Must(e.ResendDelivery(ctx, &v1.ResendDeliveryRequest{DeliveryId: m.Deliveries[0].Id, Network: "whatsapp", AsLink: true}))(t).MessageId
	again := left(t, e, id)
	s := sentMessages(t, e)[0]
	paths := pathsIn(s.Body)
	if len(s.FileNames) != 0 || len(paths) != 1 || visit(t, e, paths[0]).status != http.StatusOK || again.Attachments[0].LinkEndsAt == nil {
		t.Errorf("sent = %v, message = %v", s, again)
	}
}

// The link opens nothing before the message leaves, and nothing when it fails.
func TestLinkOfAMessageThatDidNotLeave(t *testing.T) {
	t.Parallel()
	e, ctx := withPublicAddress(t), t.Context()
	sam := mergedFriend(t, e)
	secretOf := func(message string) string {
		return "/shared/" + mustID(t, e, "SELECT l.secret FROM file_link l JOIN attachment a ON a.id = l.attachment_id WHERE a.message_id = $1", message)
	}
	file, _ := upload(t, e, "later.txt", "later")
	planned := Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: sam, Network: "sms", AttachmentIds: []string{file}, SendAt: timestamppb.New(time.Now().Add(time.Hour))}))(t).MessageId
	if got := visit(t, e, secretOf(planned)).status; got != http.StatusNotFound {
		t.Errorf("before the send = %d", got)
	}
	// A new text keeps the link.
	Must(e.UpdateScheduled(ctx, &v1.UpdateScheduledRequest{MessageId: planned, Body: "Here"}))(t)
	Must(e.UpdateScheduled(ctx, &v1.UpdateScheduledRequest{MessageId: planned, SendNow: true}))(t)
	left(t, e, planned)
	if body := e.Sent()[0]; !strings.HasPrefix(body, "sms:Here\nlater.txt: ") || visit(t, e, pathsIn(body)[0]).status != http.StatusOK {
		t.Errorf("sent = %q", body)
	}
	failWith(t, e, "sms", "no network")
	failed := sendFiles(t, e, sam, "sms", "", "x.txt")
	old := secretOf(failed.Id)
	if got := visit(t, e, old).status; got != http.StatusNotFound {
		t.Errorf("after a failure = %d", got)
	}
	// The second try is a file, so no link stays.
	again := Must(e.ResendDelivery(ctx, &v1.ResendDeliveryRequest{DeliveryId: failed.Deliveries[0].Id, Network: "whatsapp"}))(t).MessageId
	if m := left(t, e, again); m.Attachments[0].LinkEndsAt != nil || visit(t, e, old).status != http.StatusNotFound {
		t.Errorf("the second try = %v", m)
	}
}

// In a team, only the networks without files get the link.
func TestFileInATeamAsALink(t *testing.T) {
	t.Parallel()
	e, ctx := withPublicAddress(t), t.Context()
	team, _, _ := relayTeam(t, e)
	before := len(sentMessages(t, e))
	file, _ := upload(t, e, "plan.txt", "plan")
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, AttachmentIds: []string{file}}))(t)
	e.Eventually("the file", func() bool { return len(sentMessages(t, e)) == before+3 })
	for _, s := range sentMessages(t, e)[before:] {
		asLink := s.Network == "sms"
		if paths := pathsIn(s.Body); (len(paths) == 1) != asLink || (len(s.FileNames) == 1) == asLink {
			t.Errorf("%s got %v", s.Network, s)
		}
	}
	for _, n := range Must(e.ListNetworks(ctx, &v1.ListNetworksRequest{}))(t).Networks {
		if want := map[string]int32{"sms": 7, "irc": 7, "bluesky": 7}[n.Id]; n.FileLinkDays != want {
			t.Errorf("%s = %d days", n.Id, n.FileLinkDays)
		}
	}
}

func mustID(t *testing.T, e *Env, sql string, args ...any) (id string) {
	t.Helper()
	if err := e.Pool.QueryRow(t.Context(), sql, args...).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
