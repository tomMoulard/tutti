package hub

import (
	"archive/zip"
	"context"
	"io"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/gen/tutti/v1/tuttiv1connect"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/store/db"
)

func init() {
	importPause, importWait, importEnd = time.Millisecond, 20*time.Millisecond, 200*time.Millisecond
	undoDelete = time.Second
}

// Ingest gives an event to the hub, as a network does.
func (h *Hub) Ingest(ctx context.Context, network string, e connector.Event) error {
	return h.ingest(ctx, h.links.first(network), e)
}

func job[A river.JobArgs](attempt int, args A) *river.Job[A] {
	return &river.Job[A]{JobRow: &rivertype.JobRow{Attempt: attempt}, Args: args}
}

// The jobs of the queue, for a test that calls them with a fault.

func (h *Hub) WorkSend(ctx context.Context, delivery string, attempt int) error {
	return (&sendWorker{hub: h}).Work(ctx, job(attempt, sendArgs{delivery}))
}

func (h *Hub) WorkRelease(ctx context.Context, message string, at time.Time) error {
	return (&releaseWorker{hub: h}).Work(ctx, job(1, releaseArgs{message, at}))
}

func (h *Hub) WorkRemind(ctx context.Context, message string, at time.Time) error {
	return (&remindWorker{hub: h}).Work(ctx, job(1, remindArgs{message, at}))
}

func (h *Hub) WorkWorkflow(ctx context.Context, workflow string, at time.Time) error {
	return (&workflowWorker{hub: h}).Work(ctx, job(1, workflowArgs{workflow, at}))
}

func (h *Hub) WorkTrigger(ctx context.Context, workflow, message string) error {
	return (&triggerWorker{hub: h}).Work(ctx, job(1, triggerArgs{workflow, message}))
}

// WorkResume does the job at the end of a wait.
func (h *Hub) WorkResume(ctx context.Context, run string, at time.Time) error {
	return (&resumeWorker{hub: h}).Work(ctx, job(1, resumeArgs{RunID: run, At: at}))
}

// WorkResumeEarly does the job of an answer.
func (h *Hub) WorkResumeEarly(ctx context.Context, run string, at time.Time, message string) error {
	return (&resumeWorker{hub: h}).Work(ctx, job(1, resumeArgs{RunID: run, At: at, Early: true, MessageID: message}))
}

func (h *Hub) Answer(ctx context.Context, message string) error { return h.answer(ctx, message) }

// Export writes the file of all the messages.
func (h *Hub) Export(ctx context.Context, out io.Writer) error {
	return h.export(ctx, zip.NewWriter(out), unseen{closed: []string{}})
}

// FileData returns the content of a file.
func (h *Hub) FileData(ctx context.Context, id string) ([]byte, error) { return h.fileData(ctx, id) }

// OpenOnce returns the content of a file that opens one time.
func (h *Hub) OpenOnce(ctx context.Context, id string) ([]byte, error) {
	_, data, err := h.openOnce(ctx, id)
	return data, err
}

// WorkAnswer does the job of the assistant.
func (h *Hub) WorkAnswer(ctx context.Context, message string) error {
	return (&answerWorker{hub: h}).Work(ctx, job(1, answerArgs{message}))
}

// Users returns the API of the accounts, for a call with a fault.
func (s *Server) Users() tuttiv1connect.UserServiceHandler { return accounts{s} }

// WithSession adds the token of a user to a direct call.
func WithSession(ctx context.Context, token string) context.Context {
	return context.WithValue(ctx, visitorKey{}, visitor{token: token, host: "localhost"})
}

// WithVisit adds the key of a login with Google or Apple, and the token of a
// user, to a direct call.
func WithVisit(ctx context.Context, key, token string) context.Context {
	return context.WithValue(ctx, visitorKey{}, visitor{visit: key, token: token, host: "localhost"})
}

// FillVisits opens as many logins with Google or Apple as the hub keeps for the
// visitors.
func (s *Server) FillVisits() error {
	for n := range maxVisits {
		if _, err := s.visits.add(&visit{trip: newTrip(), from: strconv.Itoa(n)}, ""); err != nil {
			return err
		}
	}
	return nil
}

// EndVisits makes all the logins with Google or Apple too old.
func (s *Server) EndVisits() {
	s.visits.mu.Lock()
	defer s.visits.mu.Unlock()
	for _, x := range s.visits.open {
		x.ends = time.Now()
	}
	for k := range s.visits.confirmed {
		s.visits.confirmed[k] = time.Now()
	}
}

// DeleteOld deletes the messages that are older than the user wants.
func (h *Hub) DeleteOld(ctx context.Context) error { return h.deleteOld(ctx) }

// Erase deletes the data of a user, without the password.
func (s *Server) Erase(ctx context.Context, ownerID string) error {
	return s.erase(ctx, ownerID, false)
}

// OwnedTables are the tables that Erase makes empty.
func OwnedTables() []string { return ownedTables }

// ReadPage loads the address of a workflow step.
func (h *Hub) ReadPage(ctx context.Context, address string) (string, error) {
	return h.readPage(ctx, address)
}

// Within limits the time for the body of a request.
var Within = within

// FindPhotos asks the networks for the photos that are missing or old.
func (h *Hub) FindPhotos(ctx context.Context) error { return h.getPhotos(ctx, map[string]int{}) }

// InTx runs statements in one transaction.
func (h *Hub) InTx(ctx context.Context, fn func(tx pgx.Tx, q *db.Queries) error) error {
	return h.inTx(ctx, fn)
}

// KeptCalendars counts the calendars in the memory.
func (h *Hub) KeptCalendars() int {
	h.calendars.mu.Lock()
	defer h.calendars.mu.Unlock()
	return len(h.calendars.data) + len(h.calendars.slow)
}

// SendTimeout is the time that the queue gives to one delivery.
func SendTimeout() time.Duration { return (&sendWorker{}).Timeout(nil) }

// TellChat tells the clients that a chat changed.
func (h *Hub) TellChat(personID string) { h.bus.chat(personID, "") }

// Tell sends one event to the clients.
func (h *Hub) Tell(e *tuttiv1.SubscribeResponse) { h.bus.publish(e) }

// EventPause is the time in which equal events become one.
const EventPause = eventPause

// KeepClean removes what no user needs, again and again until ctx ends.
func (s *Server) KeepClean(ctx context.Context, every time.Duration) { s.keepClean(ctx, every) }

// HashPassword makes the hash of a password without the rule for a new one, as
// an account from before the rule has it.
func HashPassword(password string, salt []byte) []byte { return hashPassphrase(password, salt) }

// ChatOptions returns the options of a person or of a team.
func (h *Hub) ChatOptions(ctx context.Context, chatID string) (*tuttiv1.ChatOptions, error) {
	return h.chatOptions(ctx, chatID)
}

// WorkEndLive removes the position of a live location at its end.
func (h *Hub) WorkEndLive(ctx context.Context, message string) error {
	return (&endLiveWorker{hub: h}).Work(ctx, job(1, endLiveArgs{message}))
}

// Unlink disconnects a network, as DisconnectAccount does for a real one.
func (h *Hub) Unlink(network string) {
	for _, x := range h.links.of(network) {
		h.links.set(x.accountID, nil)
	}
}

// DeleteDue does the deletions whose wait is over.
func (h *Hub) DeleteDue(ctx context.Context) error {
	_, err := h.deleteDue(ctx)
	return err
}
