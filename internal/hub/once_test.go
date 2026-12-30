package hub_test

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func oncePicture(data string) *v1.ReceiveRequest {
	r := &v1.ReceiveRequest{Network: "instagram", FromAddress: "1001", FromName: "Ines"}
	r.Files = []*v1.FakeFile{{Name: "picture.jpg", MediaType: "image/jpeg", Data: []byte(data), Once: true}}
	return r
}

// openFile asks for the content of a file that opens one time.
func openFile(t *testing.T, e *Env, id, token string) (string, int, http.Header) {
	t.Helper()
	q := Must(http.NewRequestWithContext(t.Context(), http.MethodPost, e.URL+"/files/"+id+"/open", nil))(t)
	if token != "" {
		q.Header.Set("Tutti-Unlock", token)
	}
	r, err := e.HTTP.Do(q)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Body.Close() }()
	return string(Must(io.ReadAll(r.Body))(t)), r.StatusCode, r.Header
}

func TestFileForOneTime(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	m, _ := receive(t, e, oncePicture("the secret picture"))
	person := personOf(t, e, "Ines")
	file := last(t, e, person).Attachments[0]
	if !file.Once || file.Opened || file.OnlyThere || file.Size != 0 {
		t.Fatalf("the new file = %v", file)
	}
	copies := func() (n int) {
		t.Helper()
		if err := e.Pool.QueryRow(ctx, "SELECT count(*) FROM blob").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// No other way gives the content, and no way keeps it.
	if data, status, _ := download(t, e, file.Id, ""); status == http.StatusOK || strings.Contains(data, "secret") {
		t.Errorf("a normal download = %d %q", status, data)
	}
	_, err := e.ForwardMessage(ctx, &v1.ForwardMessageRequest{MessageId: m, Targets: []*v1.ForwardTarget{{PersonId: person, Network: "instagram"}}})
	wantCode(t, err, connect.CodeFailedPrecondition)
	setLLM(t, e, e.URL+"/fake/llm/v1", "sk-test")
	_, err = e.AskAboutFile(ctx, &v1.AskAboutFileRequest{Files: []*v1.FileToRead{{FileId: file.Id}}, Question: "What is it?"})
	if err == nil {
		t.Error("the model got a file that opens one time")
	}
	export := func() string {
		t.Helper()
		var out bytes.Buffer
		if err := e.Hub.Export(ctx, &out, nil); err != nil {
			t.Fatal(err)
		}
		all := ""
		for _, f := range Must(zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len())))(t).File {
			all += f.Name + "\n" + string(Must(io.ReadAll(Must(f.Open())(t)))(t)) + "\n"
		}
		return all
	}
	if got := export(); strings.Contains(got, "the secret picture") || strings.Contains(got, "files/"+file.Id) {
		t.Errorf("the export has the file: %s", got)
	}
	if len(e.Sent()) != 0 || copies() != 0 {
		t.Fatalf("sent %v, copies %d", e.Sent(), copies())
	}

	// Each event of the chat notes what a device reads at this moment.
	stream := Must(e.Subscribe(ctx, &v1.SubscribeRequest{}))(t)
	stream.Receive()
	var mu sync.Mutex
	var seen []bool
	go func() {
		for stream.Receive() {
			if stream.Msg().PersonId != person {
				continue
			}
			chat, err := e.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: person})
			if err != nil {
				return // The test ended.
			}
			mu.Lock()
			seen = append(seen, chat.Messages[len(chat.Messages)-1].Attachments[0].Opened)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() { _ = stream.Close() })
	// told finds an event that showed the file open, and then one that showed
	// it not open when back is true.
	told := func(back bool) func() bool {
		return func() bool {
			mu.Lock()
			defer mu.Unlock()
			at := slices.Index(seen, true)
			return at >= 0 && (!back || slices.Contains(seen[at:], false))
		}
	}

	// A download that fails does not use the one time.
	started, release := e.Nets["instagram"].HoldDownloads()
	stopped, cancel := context.WithCancel(ctx)
	done := make(chan error)
	go func() {
		_, err := e.Hub.OpenOnce(stopped, file.Id)
		done <- err
	}()
	e.Eventually("the download started", func() bool { return started() == 1 })
	// A second device asks during the download, and gets nothing.
	if _, status, _ := openFile(t, e, file.Id, ""); status != http.StatusGone {
		t.Errorf("a second request during the download = %d", status)
	}
	// The other devices know that the file is taken, without a new load.
	e.Eventually("an event tells that the file is taken", told(false))
	if file := last(t, e, person).Attachments[0]; !file.Opened || file.OnlyThere {
		t.Errorf("during the download = %v", file)
	}
	cancel()
	release()
	if err := <-done; err == nil {
		t.Fatal("a download that stopped gave the file")
	}
	// They also know that the file is back.
	e.Eventually("an event tells that the file is back", told(true))
	if file := last(t, e, person).Attachments[0]; file.Opened || file.OnlyThere {
		t.Errorf("after a download that failed = %v", file)
	}

	data, status, header := openFile(t, e, file.Id, "")
	if data != "the secret picture" || status != http.StatusOK || header.Get("Content-Type") != "image/jpeg" || header.Get("Cache-Control") != "no-store" {
		t.Errorf("the open = %d %q %v", status, data, header)
	}
	if file := last(t, e, person).Attachments[0]; !file.Once || !file.Opened || file.OnlyThere {
		t.Errorf("after the open = %v", file)
	}
	if data, status, _ := openFile(t, e, file.Id, ""); status != http.StatusGone || strings.Contains(data, "secret") {
		t.Errorf("the second open = %d %q", status, data)
	}
	var remote string
	if err := e.Pool.QueryRow(ctx, "SELECT remote FROM attachment WHERE id = $1", file.Id).Scan(&remote); err != nil || remote != "" || copies() != 0 {
		t.Errorf("after the open: place %q, copies %d, %v", remote, copies(), err)
	}
	if got := export(); strings.Contains(got, "the secret picture") {
		t.Errorf("the export has the file after the open: %s", got)
	}
}

func TestFileForOneTimeProblems(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	if _, status, _ := openFile(t, e, "nothing", ""); status != http.StatusNotFound {
		t.Errorf("an unknown file = %d", status)
	}
	// A visitor without a session gets nothing.
	q := Must(http.NewRequestWithContext(ctx, http.MethodPost, e.URL+"/files/nothing/open", nil))(t)
	r, err := http.DefaultClient.Do(q)
	if err != nil {
		t.Fatal(err)
	}
	if _ = r.Body.Close(); r.StatusCode != http.StatusUnauthorized {
		t.Errorf("without a session = %d", r.StatusCode)
	}
	// A normal file does not open this way.
	in := alice("")
	in.Files = []*v1.FakeFile{{Name: "a.png", MediaType: "image/png", Data: []byte("png")}}
	receive(t, e, in)
	if _, status, _ := openFile(t, e, last(t, e, personOf(t, e, "Alice")).Attachments[0].Id, ""); status != http.StatusBadGateway {
		t.Errorf("a normal file = %d", status)
	}
	// The network gives no content: the file opens only there.
	receive(t, e, &v1.ReceiveRequest{Network: "instagram", FromAddress: "1002", FromName: "Noor", Files: []*v1.FakeFile{{Name: "video.mp4", MediaType: "video/mp4", Once: true}}})
	there := last(t, e, personOf(t, e, "Noor")).Attachments[0]
	if !there.Once || there.Opened || !there.OnlyThere {
		t.Errorf("a file without content = %v", there)
	}
	if _, status, _ := openFile(t, e, there.Id, ""); status != http.StatusGone {
		t.Errorf("the open of a file without content = %d", status)
	}
	// A hidden chat stays closed.
	receive(t, e, oncePicture("veiled picture"))
	person := personOf(t, e, "Ines")
	file := last(t, e, person).Attachments[0]
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: person}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	if data, status, _ := openFile(t, e, file.Id, ""); status == http.StatusOK || strings.Contains(data, "veiled") {
		t.Errorf("a file of a hidden chat is open: %d %q", status, data)
	}
	token := Must(e.Unlock(ctx, &v1.UnlockRequest{Passphrase: "open sesame"}))(t).Token
	if data, status, _ := openFile(t, e, file.Id, token); status != http.StatusOK || data != "veiled picture" {
		t.Errorf("with the token = %d %q", status, data)
	}
}

func TestFileForOneTimeWithFaults(t *testing.T) {
	t.Parallel()
	e := Start(t)
	EachFault(t, func() func(context.Context) error {
		m, _ := receive(t, e, oncePicture("x"))
		var id string
		if err := e.Pool.QueryRow(t.Context(), "SELECT id FROM attachment WHERE message_id = $1", m).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return func(ctx context.Context) error {
			_, err := e.Hub.OpenOnce(ctx, id)
			return err
		}
	}, "GetMessageTarget")
	// The file is not on the network now. The place stays, for a new try.
	m, _ := receive(t, e, oncePicture("x"))
	if _, err := e.Pool.Exec(t.Context(), "UPDATE attachment SET remote = 'gone' WHERE message_id = $1", m); err != nil {
		t.Fatal(err)
	}
	file := last(t, e, personOf(t, e, "Ines")).Attachments[0]
	if _, status, _ := openFile(t, e, file.Id, ""); status != http.StatusBadGateway {
		t.Errorf("a file that is not on the network = %d", status)
	}
	if file := last(t, e, personOf(t, e, "Ines")).Attachments[0]; file.Opened || file.OnlyThere {
		t.Errorf("after the problem = %v", file)
	}
	// A fault at any place gives an error, also when the place is lost.
	for at := 1; at < 12; at++ {
		if _, err := e.Hub.OpenOnce(WithFault(t.Context(), at), file.Id); err == nil {
			t.Errorf("fault %d: a file that is not on the network opened", at)
		}
	}
}

// A hub that stops during the download leaves the file taken, with its place.
func TestFileForOneTimeAfterAStop(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	receive(t, e, oncePicture("the kept picture"))
	person := personOf(t, e, "Ines")
	file := last(t, e, person).Attachments[0]
	started, release := e.Nets["instagram"].HoldDownloads()
	stopped, cancel := context.WithCancel(ctx)
	done := make(chan error)
	go func() {
		_, err := e.Hub.OpenOnce(stopped, file.Id)
		done <- err
	}()
	e.Eventually("the download started", func() bool { return started() == 1 })
	// The place is in the database during the download: a stop loses nothing.
	var remote string
	if err := e.Pool.QueryRow(ctx, "SELECT remote FROM attachment WHERE id = $1 AND opened_at IS NOT NULL", file.Id).Scan(&remote); err != nil || remote == "" {
		t.Fatalf("during the download: place %q, %v", remote, err)
	}
	cancel()
	release()
	if err := <-done; err == nil {
		t.Fatal("a download that stopped gave the file")
	}
	// The state that a stop leaves: taken a moment ago, and nothing gives it back.
	taken := func(ago string) {
		t.Helper()
		if _, err := e.Pool.Exec(ctx, "UPDATE attachment SET opened_at = now() - $2::interval WHERE id = $1", file.Id, ago); err != nil {
			t.Fatal(err)
		}
	}
	taken("1 minute")
	if got := last(t, e, person).Attachments[0]; !got.Opened {
		t.Errorf("a download can run still, and the file = %v", got)
	}
	if _, status, _ := openFile(t, e, file.Id, ""); status != http.StatusGone {
		t.Errorf("the open during a download that can run still = %d", status)
	}
	// No download is that long: the file is free again, with its button.
	taken("3 minutes")
	if got := last(t, e, person).Attachments[0]; got.Opened || got.OnlyThere {
		t.Errorf("after the stop = %v", got)
	}
	if data, status, _ := openFile(t, e, file.Id, ""); status != http.StatusOK || data != "the kept picture" {
		t.Errorf("the open after the stop = %d %q", status, data)
	}
	// The open that ended is for ever, also a long time after.
	taken("3 minutes")
	if got := last(t, e, person).Attachments[0]; !got.Opened {
		t.Errorf("a long time after the open = %v", got)
	}
	if _, status, _ := openFile(t, e, file.Id, ""); status != http.StatusGone {
		t.Errorf("the second open = %d", status)
	}
}
