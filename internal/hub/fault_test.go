package hub_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/hub"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// world has one example of each thing, for the calls of the fault tests.
type world struct {
	*Env
	t *testing.T
	// sam has SMS and WhatsApp. team is a relay, and group is a native group.
	sam, alice, team, group      string
	question, groupMessage       string
	topic, section, model        string
	calendar, workflow, waits    string
	photo, file                  string
	aliceConv, groupConv, carolP string
}

// mention gives a call that asks who a name in a message is.
func (w *world) mention(name *v1.FakeMention) func() func(context.Context) error {
	return func() func(context.Context) error {
		id, _ := receive(w.t, w.Env, &v1.ReceiveRequest{Network: "slack", FromAddress: "U0CAROL", GroupId: w.groupConv, Body: "@x", Mentions: []*v1.FakeMention{name}})
		// The group has a person whom Tutti does not know yet.
		w.exec("DELETE FROM team_member WHERE identity_id IN (SELECT id FROM identity WHERE address = 'U0ERIN')")
		w.exec("DELETE FROM identity WHERE address = 'U0ERIN'")
		return run1(w.Hub.GetMention, &v1.GetMentionRequest{MessageId: id})
	}
}

func newWorld(t *testing.T) *world {
	t.Helper()
	e, ctx := Start(t), t.Context()
	w := &world{Env: e, t: t}
	w.sam = mergedFriend(t, e)
	team, aliceID, _ := relayTeam(t, e)
	w.team, w.alice, w.aliceConv = team.Id, aliceID, "direct:+33600000002"
	w.carolP = personOf(t, e, "Carol")
	w.groupConv = Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "slack", Title: "Office", Members: []*v1.FakeContact{{Address: "U0CAROL", Name: "Carol"}, {Address: "U0ERIN", Name: "Erin"}}}))(t).GroupId
	w.groupMessage, _ = receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: "U0CAROL", GroupId: w.groupConv, Body: "Hello Tom"})
	w.group = chatOf(t, e, "Office").GetTeamId()
	w.question, _ = receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000001", Body: "Look: " + e.URL + "/fake/page", Files: []*v1.FakeFile{{Name: "a.txt", MediaType: "text/plain", Data: []byte("a")}}})
	setLLM(t, e, e.URL+"/fake/llm/v1", "sk-test")
	w.model = Must(e.ListModels(ctx, &v1.ListModelsRequest{}))(t).Models[0].Id
	w.topic = Must(e.CreateTopic(ctx, &v1.CreateTopicRequest{Name: "Trip"}))(t).Topic.Id
	Must(e.SetTopicRule(ctx, &v1.SetTopicRuleRequest{PersonId: w.sam, Network: "sms", TopicId: w.topic}))(t)
	w.section = Must(e.SaveSection(ctx, &v1.SaveSectionRequest{Section: &v1.Section{Name: "Friends"}}))(t).Section.Id
	w.calendar = Must(e.AddCalendar(ctx, &v1.AddCalendarRequest{Name: "Work", Url: e.URL + "/fake/calendar.ics"}))(t).Calendar.Id
	changeSettings(t, e, func(s *v1.Settings) {
		s.Assistant = &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT, ReadCalendar: true}
		s.ReadReceipts, s.TypingSignal = true, true
	})
	w.file, _ = upload(t, e, "map.png", string(picture(t, 9)))
	w.workflow = w.newWorkflow(false)
	w.waits = w.newRun()
	Must(e.SetPhoto(ctx, &v1.SetPhotoRequest{PersonId: w.sam, Photo: &v1.SetPhotoRequest_Data{Data: picture(t, 9)}}))(t)
	Must(e.AddFont(ctx, &v1.AddFontRequest{Name: "Mine", Data: []byte("OTTO")}))(t)
	w.photo = Must(e.ListPhotoChoices(ctx, &v1.ListPhotoChoicesRequest{PersonId: w.sam}))(t).Choices[0].PhotoId
	return w
}

func (w *world) newWorkflow(auto bool) string {
	x := workflow(w.sam, auto, "say hi")
	x.WindowStartMinute, x.WindowEndMinute = 0, 24*60
	return Must(w.SaveWorkflow(w.t.Context(), &v1.SaveWorkflowRequest{Workflow: x}))(w.t).Workflow.Id
}

func (w *world) newRun() string {
	return Must(w.RunWorkflow(w.t.Context(), &v1.RunWorkflowRequest{WorkflowId: w.workflow}))(w.t).Run.Id
}

func (w *world) id(sql string, args ...any) (id string) {
	w.t.Helper()
	if err := w.Pool.QueryRow(w.t.Context(), sql, args...).Scan(&id); err != nil {
		w.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (w *world) exec(sql string, args ...any) {
	w.t.Helper()
	if _, err := w.Pool.Exec(w.t.Context(), sql, args...); err != nil {
		w.t.Fatal(err)
	}
}

// later is a scheduled message with a file and a question.
func (w *world) later(team bool) string {
	in := timestamppb.New(time.Now().Add(time.Hour))
	if team {
		return Must(w.SendTeamMessage(w.t.Context(), &v1.SendTeamMessageRequest{TeamId: w.team, Body: "later", SendAt: in}))(w.t).MessageId
	}
	file, _ := upload(w.t, w.Env, "b.txt", "b")
	return Must(w.SendMessage(w.t.Context(), &v1.SendMessageRequest{
		PersonId: w.sam, Network: "whatsapp", Body: "later", SendAt: in, AttachmentIds: []string{file}, ReplyTo: w.question,
	}))(w.t).MessageId
}

// failed returns a delivery that failed.
func (w *world) failed(files bool) string {
	set := func(problem string) {
		Must(w.Fake.SetBehavior(w.t.Context(), &v1.SetBehaviorRequest{Network: "whatsapp", SendError: problem}))(w.t)
	}
	set("no network")
	defer set("")
	r := &v1.SendMessageRequest{PersonId: w.sam, Network: "whatsapp", Body: "fails", TopicId: w.topic}
	if files {
		file, _ := upload(w.t, w.Env, "c.txt", "c")
		r.AttachmentIds = []string{file}
	}
	m := Must(w.SendMessage(w.t.Context(), r))(w.t).MessageId
	var id string
	w.Eventually("a failed delivery", func() bool {
		return w.Pool.QueryRow(w.t.Context(), "SELECT id FROM delivery WHERE message_id = $1 AND status = 'failed'", m).Scan(&id) == nil
	})
	return id
}

// run1 makes a call that has no result to look at.
func run1[Req, Res any](method func(context.Context, *Req) (*Res, error), r *Req) func(context.Context) error {
	return func(ctx context.Context) error {
		_, err := method(ctx, r)
		return err
	}
}

// A database problem must reach the user. Nothing can look saved when it is
// not, and nothing can leave two times.
func TestEachMethodTellsADatabaseProblem(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	h := w.Hub
	always := func(call func(context.Context) error) func() func(context.Context) error {
		return func() func(context.Context) error { return call }
	}
	soon := timestamppb.New(time.Now().Add(time.Hour))
	here, gina := &v1.Place{Latitude: 48.865, Longitude: 2.378}, w.Receive("telegram", "@gina", "Gina", "where?")
	poll := sendCard(t, w.Env, gina, "telegram", lunch(false)).Id
	share := func() string {
		return left(t, w.Env, Must(w.SendMessage(t.Context(), &v1.SendMessageRequest{PersonId: gina, Network: "telegram", Place: here, LiveMinutes: 60}))(t).MessageId).Id
	}
	inSMS := w.id("SELECT m.id FROM message m JOIN conversation c ON c.id = m.conversation_id JOIN identity i ON i.id = m.sender_identity_id WHERE i.person_id = $1 AND c.network = 'sms' LIMIT 1", w.sam)
	askFor(t, w.Env, &v1.AskAssistantRequest{Body: "Tell Alice I am late"})
	reads := map[string]func(context.Context) error{
		"ListLive":                       run1(h.ListLive, &v1.ListLiveRequest{}),
		"ListAccounts":                   run1(h.ListAccounts, &v1.ListAccountsRequest{}),
		"ListImports":                    run1(h.ListImports, &v1.ListImportsRequest{}),
		"ListChats":                      run1(h.ListChats, &v1.ListChatsRequest{}),
		"GetPersonChat":                  run1(h.GetPersonChat, &v1.GetPersonChatRequest{PersonId: w.sam, TopicId: w.topic}),
		"GetTeamChat":                    run1(h.GetTeamChat, &v1.GetTeamChatRequest{TeamId: w.team}),
		"GetChatFacts":                   run1(h.GetChatFacts, &v1.GetChatFactsRequest{PersonId: w.sam}),
		"ListThreads of a chat":          run1(h.ListThreads, &v1.ListThreadsRequest{TeamId: w.team}),
		"SearchMessages: chat":           run1(h.SearchMessages, &v1.SearchMessagesRequest{Query: "Hello", TeamId: w.team}),
		"GetThread":                      run1(h.GetThread, &v1.GetThreadRequest{MessageId: w.groupMessage}),
		"ListThreads":                    run1(h.ListThreads, &v1.ListThreadsRequest{}),
		"SearchMessages":                 run1(h.SearchMessages, &v1.SearchMessagesRequest{Query: "Hello"}),
		"SearchMessages: none":           run1(h.SearchMessages, &v1.SearchMessagesRequest{Query: "ze"}),
		"SearchMessages: none in a chat": run1(h.SearchMessages, &v1.SearchMessagesRequest{Query: "ze", TeamId: w.team}),
		"ListActivity":                   run1(h.ListActivity, &v1.ListActivityRequest{}),
		"ListStarredMessages":            run1(h.ListStarredMessages, &v1.ListStarredMessagesRequest{}),
		"ListPersonTopics":               run1(h.ListPersonTopics, &v1.ListPersonTopicsRequest{PersonId: w.sam}),
		"ListBlocked":                    run1(h.ListBlocked, &v1.ListBlockedRequest{}),
		"GetPresence":                    run1(h.GetPresence, &v1.GetPresenceRequest{PersonId: w.sam}),
		"ListTopics":                     run1(h.ListTopics, &v1.ListTopicsRequest{}),
		"ListMergeSuggestions":           run1(h.ListMergeSuggestions, &v1.ListMergeSuggestionsRequest{}),
		"PreviewMerge":                   run1(h.PreviewMerge, &v1.PreviewMergeRequest{KeepPersonId: w.sam, PersonIds: []string{w.alice}}),
		"ListMerges":                     run1(h.ListMerges, &v1.ListMergesRequest{}),
		"GetContacts":                    run1(h.GetContacts, &v1.GetContactsRequest{}),
		"ListPhotos":                     run1(h.ListPhotos, &v1.ListPhotosRequest{}),
		"ListCameraRoll":                 run1(h.ListCameraRoll, &v1.ListCameraRollRequest{}),
		"GetPhotos":                      run1(h.GetPhotos, &v1.GetPhotosRequest{PhotoIds: []string{w.photo}}),
		"ListFonts":                      run1(h.ListFonts, &v1.ListFontsRequest{}),
		"ListPhotoChoices":               run1(h.ListPhotoChoices, &v1.ListPhotoChoicesRequest{PersonId: w.sam}),
		"ListContacts":                   run1(h.ListContacts, &v1.ListContactsRequest{}),
		"PreviewTeam":                    run1(h.PreviewTeam, &v1.PreviewTeamRequest{Name: "New", Members: []*v1.TeamMemberInput{{PersonId: w.sam}, {PersonId: w.carolP}}}),
		"ListCalls":                      run1(h.ListCalls, &v1.ListCallsRequest{}),
		"ListActiveCalls":                run1(h.ListActiveCalls, &v1.ListActiveCallsRequest{}),
		"ListModels":                     run1(h.ListModels, &v1.ListModelsRequest{}),
		"ListLocalModels":                run1(h.ListLocalModels, &v1.ListLocalModelsRequest{}),
		"TestModel":                      run1(h.TestModel, &v1.TestModelRequest{ModelId: w.model}),
		"ListCalendars":                  run1(h.ListCalendars, &v1.ListCalendarsRequest{}),
		"ListEvents":                     run1(h.ListEvents, &v1.ListEventsRequest{}),
		"AnalyzeChat":                    run1(h.AnalyzeChat, &v1.AnalyzeChatRequest{Target: &v1.AnalyzeChatRequest_PersonId{PersonId: w.sam}}),
		"AnalyzeChat of a team":          run1(h.AnalyzeChat, &v1.AnalyzeChatRequest{Target: &v1.AnalyzeChatRequest_TeamId{TeamId: w.group}}),
		"GetDigest":                      run1(h.GetDigest, &v1.GetDigestRequest{Period: v1.DigestPeriod_DIGEST_PERIOD_WEEK}),
		"AskAboutFile":                   run1(h.AskAboutFile, &v1.AskAboutFileRequest{Files: []*v1.FileToRead{{FileId: w.id("SELECT id FROM attachment WHERE message_id = $1", w.question)}}, Question: "What is it?"}),
		"ListFiles":                      run1(h.ListFiles, &v1.ListFilesRequest{PersonId: w.sam}),
		"DraftReply":                     run1(h.DraftReply, &v1.DraftReplyRequest{Target: &v1.DraftReplyRequest_PersonId{PersonId: w.sam}, Network: "sms"}),
		"ListAssistantMessages":          run1(h.ListAssistantMessages, &v1.ListAssistantMessagesRequest{}),
		"ListRuns":                       run1(h.ListRuns, &v1.ListRunsRequest{}),
		"ListPushDevices":                run1(h.ListPushDevices, &v1.ListPushDevicesRequest{}),
		"ListChats with files":           run1(h.ListChats, &v1.ListChatsRequest{Files: true}),
		"ListWorkflows":                  run1(h.ListWorkflows, &v1.ListWorkflowsRequest{}),
		"ListTestMessages":               run1(h.ListTestMessages, &v1.ListTestMessagesRequest{Workflow: workflow(w.sam, false, "say hi")}),
		"TestWorkflow": func(ctx context.Context) error {
			r, err := h.TestWorkflow(ctx, &v1.TestWorkflowRequest{Workflow: workflow(w.sam, false, "say hi"), MessageId: inSMS})
			if problem := r.GetRun().GetError(); problem != "" {
				return errors.New(problem) // The result shows a problem of the steps.
			}
			return err
		},
		"DraftWorkflow":    run1(h.DraftWorkflow, &v1.DraftWorkflowRequest{Talk: []*v1.AssistantMessage{{FromMe: true, Body: "a workflow for Sam"}}}),
		"GetSettings":      run1(h.GetSettings, &v1.GetSettingsRequest{}),
		"ListSections":     run1(h.ListSections, &v1.ListSectionsRequest{}),
		"ListPasskeys":     run1(h.ListPasskeys, &v1.ListPasskeysRequest{}),
		"the export":       func(ctx context.Context) error { return h.Export(ctx, io.Discard) },
		"TranslateMessage": run1(h.TranslateMessage, &v1.TranslateMessageRequest{MessageId: w.question}),
	}
	onDevice := func(call func(context.Context) error) func(context.Context) error {
		return func(ctx context.Context) error { return call(hub.WithSession(ctx, w.Token)) }
	}
	// These can run again with the same values.
	changes := map[string]func(context.Context) error{
		"SetTopicRule":           run1(h.SetTopicRule, &v1.SetTopicRuleRequest{PersonId: w.sam, Network: "whatsapp", TopicId: w.topic}),
		"SetTopicRule removes":   run1(h.SetTopicRule, &v1.SetTopicRuleRequest{PersonId: w.sam, Network: "whatsapp"}),
		"SetMessageTopic":        run1(h.SetMessageTopic, &v1.SetMessageTopicRequest{MessageId: w.question, TopicId: w.topic}),
		"RenameTopic":            run1(h.RenameTopic, &v1.RenameTopicRequest{TopicId: w.topic, Name: "Trip"}),
		"SetTimeZone":            run1(h.SetTimeZone, &v1.SetTimeZoneRequest{TimeZone: "Europe/Paris"}),
		"SavePush":               onDevice(run1(h.SavePush, &v1.SavePushRequest{Asked: true, Endpoint: "https://push.example/1", Auth: make([]byte, 16), Key: Must(h.GetPushKey(t.Context(), &v1.GetPushKeyRequest{}))(t).Key})),
		"RemovePush":             onDevice(run1(h.RemovePush, &v1.RemovePushRequest{})),
		"SetChatFlags":           run1(h.SetChatFlags, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: w.sam}, Flags: &v1.ChatFlags{Pinned: true}}),
		"SetChatOptions":         run1(h.SetChatOptions, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_TeamId{TeamId: w.team}, Options: &v1.ChatOptions{AlwaysNotify: true}}),
		"SetChatSection":         run1(h.SetChatSection, &v1.SetChatSectionRequest{Target: &v1.SetChatSectionRequest_PersonId{PersonId: w.sam}, SectionId: w.section}),
		"SaveSection":            run1(h.SaveSection, &v1.SaveSectionRequest{Section: &v1.Section{Id: w.section, Name: "Friends"}}),
		"OrderSections":          run1(h.OrderSections, &v1.OrderSectionsRequest{SectionIds: []string{w.section}}),
		"SaveModel":              run1(h.SaveModel, &v1.SaveModelRequest{Model: &v1.Model{Id: w.model, Name: "Fake", BaseUrl: w.URL + "/fake/llm/v1", Model: "fake"}}),
		"UseModel":               run1(h.UseModel, &v1.UseModelRequest{ModelId: w.model}),
		"SetReminder":            run1(h.SetReminder, &v1.SetReminderRequest{MessageId: w.question, At: soon}),
		"FollowThread":           run1(h.FollowThread, &v1.FollowThreadRequest{MessageId: w.groupMessage, Follow: true}),
		"StarMessage":            run1(h.StarMessage, &v1.StarMessageRequest{MessageId: w.question, Starred: true}),
		"ListReceipts":           run1(h.ListReceipts, &v1.ListReceiptsRequest{MessageId: w.question}),
		"PinMessage":             run1(h.PinMessage, &v1.PinMessageRequest{MessageId: w.question, Pinned: true}),
		"MarkUnread":             run1(h.MarkUnread, &v1.MarkUnreadRequest{MessageId: w.question}),
		"MarkUnread in a group":  run1(h.MarkUnread, &v1.MarkUnreadRequest{MessageId: w.groupMessage}),
		"SetReminder removes":    run1(h.SetReminder, &v1.SetReminderRequest{MessageId: w.question}),
		"SetReaction":            run1(h.SetReaction, &v1.SetReactionRequest{MessageId: w.question, Emoji: "👍"}),
		"MarkActivityRead":       run1(h.MarkActivityRead, &v1.MarkActivityReadRequest{}),
		"ImportContacts":         run1(h.ImportContacts, &v1.ImportContactsRequest{}),
		"ImportContactPhotos":    run1(h.ImportContactPhotos, &v1.ImportContactPhotosRequest{}),
		"SaveContact":            run1(h.SaveContact, &v1.SaveContactRequest{Contact: contact("Sam", "", "+33600000001"), PersonId: w.sam}),
		"AddFont":                run1(h.AddFont, &v1.AddFontRequest{Name: "New", Data: []byte("OTTO")}),
		"DeleteFont":             run1(h.DeleteFont, &v1.DeleteFontRequest{Name: "Mine"}),
		"SetPhoto":               run1(h.SetPhoto, &v1.SetPhotoRequest{PersonId: w.sam, Photo: &v1.SetPhotoRequest_ChoiceId{ChoiceId: "own"}}),
		"DeleteContacts":         run1(h.DeleteContacts, &v1.DeleteContactsRequest{}),
		"ClearAssistantMessages": run1(h.ClearAssistantMessages, &v1.ClearAssistantMessagesRequest{}),
		"AskAssistant":           run1(h.AskAssistant, &v1.AskAssistantRequest{Body: "Hello", FileId: w.file}),
		"SaveWorkflow": run1(h.SaveWorkflow, &v1.SaveWorkflowRequest{Workflow: func() *v1.Workflow {
			x := workflow(w.sam, false, "say hi")
			x.Id, x.Plan = w.newWorkflow(false), &v1.WorkflowPlan{ModelId: w.model, Steps: []*v1.WorkflowStep{{Kind: sendPicture, FileId: w.file}}}
			return x
		}()}),
		"TakeDraft":            run1(h.TakeDraft, &v1.TakeDraftRequest{Target: &v1.TakeDraftRequest_PersonId{PersonId: w.sam}}),
		"StopWorkflows":        run1(h.StopWorkflows, &v1.StopWorkflowsRequest{}),
		"SetTimer":             run1(h.SetTimer, &v1.SetTimerRequest{PersonId: w.sam, AccountId: accountOf(t, w.Env, "whatsapp", ""), Network: "whatsapp", Seconds: 86400}),
		"SetBlocked":           run1(h.SetBlocked, &v1.SetBlockedRequest{Network: "signal", Address: "+33600000099", Blocked: true}),
		"SetTyping":            run1(h.SetTyping, &v1.SetTypingRequest{PersonId: w.sam, Network: "whatsapp"}),
		"SetTyping in a group": run1(h.SetTyping, &v1.SetTypingRequest{TeamId: w.group}),
	}
	for _, calls := range []map[string]func(context.Context) error{reads, changes} {
		for name, call := range calls {
			t.Run(name, func(t *testing.T) {
				hidden := []string{"GetMessageTarget"} // It only tells the clients to load the chat again.
				if name == "AskAssistant" {
					// The answer tells the problem of a workflow in its text.
					hidden = append(hidden, "GetPerson")
				}
				EachFault(t, always(call), hidden...)
			})
		}
	}
	if s := w.Sent(); len(s) != 4 { // The notices of the relay team, and the poll.
		t.Errorf("a call without a message sent %v", s)
	}

	// The others need new data for each try.
	ctx := t.Context()
	// joins makes a person who is not in the relay team, also after a try that worked.
	joins := func(network, address string) (person, identity string) {
		person = w.Receive(network, address, "New", "new")
		identity = w.id("SELECT id FROM identity WHERE address = $1", address)
		w.exec("DELETE FROM team_member WHERE identity_id = $1", identity)
		w.exec("DELETE FROM team_leg WHERE conversation_id IN (SELECT id FROM conversation WHERE identity_id = $1)", identity)
		w.exec("UPDATE message SET scheduled_at = NULL WHERE team_id = $1", w.team)
		return person, identity
	}
	addNew := func(person string) *v1.ChangeTeamRequest {
		return &v1.ChangeTeamRequest{TeamId: w.team, Change: &v1.ChangeTeamRequest_Add{Add: &v1.TeamMemberInput{PersonId: person}}, AcceptRelay: true}
	}
	steps := map[string]func() func(context.Context) error{
		"GetLinkPreview": func() func(context.Context) error {
			w.exec("DELETE FROM link_preview")
			m := Must(h.SendMessage(ctx, &v1.SendMessageRequest{PersonId: w.sam, Network: "sms", Body: w.URL + "/fake/page"}))(t).MessageId
			return run1(h.GetLinkPreview, &v1.GetLinkPreviewRequest{MessageId: m})
		},
		"LoadOlderMessages": func() func(context.Context) error {
			older(t, w.Env, "+33600000001", "very old", 60)
			w.exec("UPDATE conversation SET older_at = NULL, older_id = NULL, older_done = false")
			return run1(h.LoadOlderMessages, &v1.LoadOlderMessagesRequest{PersonId: w.sam, Networks: []string{"sms"}})
		},
		"LoadOlderMessages of a team": func() func(context.Context) error {
			w.exec("UPDATE conversation SET older_at = NULL, older_id = NULL, older_done = false")
			return run1(h.LoadOlderMessages, &v1.LoadOlderMessagesRequest{TeamId: w.group})
		},
		"UpdateAccount": func() func(context.Context) error {
			name := "Work"
			return run1(h.UpdateAccount, &v1.UpdateAccountRequest{AccountId: accountOf(t, w.Env, "sms", ""), Name: &name, NewChats: true})
		},
		"MarkRead": func() func(context.Context) error {
			m, _ := receive(t, w.Env, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000001", Body: "unread"})
			return run1(h.MarkRead, &v1.MarkReadRequest{Target: &v1.MarkReadRequest_PersonId{PersonId: w.sam}, LastMessageId: m})
		},
		"MarkChatsRead": func() func(context.Context) error {
			receive(t, w.Env, alice("news"))
			return run1(h.MarkChatsRead, &v1.MarkChatsReadRequest{PersonIds: []string{w.alice}, TeamIds: []string{w.group}, Until: timestamppb.Now()})
		},
		"MarkRead of a team": func() func(context.Context) error {
			m, _ := receive(t, w.Env, &v1.ReceiveRequest{Network: "slack", FromAddress: "U0CAROL", GroupId: w.groupConv, Body: "unread"})
			return run1(h.MarkRead, &v1.MarkReadRequest{Target: &v1.MarkReadRequest_TeamId{TeamId: w.group}, LastMessageId: m})
		},
		"MarkRead of a thread": func() func(context.Context) error {
			return run1(h.MarkRead, &v1.MarkReadRequest{Target: &v1.MarkReadRequest_ThreadId{ThreadId: w.groupMessage}, LastMessageId: w.groupMessage})
		},
		"SendMessage": func() func(context.Context) error {
			file, _ := upload(t, w.Env, "d.txt", "d")
			return run1(h.SendMessage, &v1.SendMessageRequest{PersonId: w.sam, Network: "whatsapp", Body: "x", AttachmentIds: []string{file}, ReplyTo: w.question, TopicId: w.topic})
		},
		"SendMessage later": func() func(context.Context) error {
			return run1(h.SendMessage, &v1.SendMessageRequest{PersonId: w.sam, Network: "sms", Body: "x", SendAt: soon, TopicId: w.topic})
		},
		"SendTeamMessage": func() func(context.Context) error {
			file, _ := upload(t, w.Env, "e.txt", "e")
			mentions := []*v1.Mention{{Length: 6, IdentityId: w.id("SELECT id FROM identity WHERE address = 'U0CAROL'")}}
			return run1(h.SendTeamMessage, &v1.SendTeamMessageRequest{TeamId: w.group, Body: "@Carol", AttachmentIds: []string{file}, ReplyTo: w.groupMessage, Mentions: mentions})
		},
		"ForwardMessage": func() func(context.Context) error {
			return run1(h.ForwardMessage, &v1.ForwardMessageRequest{
				MessageId: w.question, SayAuthor: true, Comment: "see", ClientId: "",
				Targets: []*v1.ForwardTarget{{PersonId: w.alice, Network: "whatsapp"}, {TeamId: w.group}},
			})
		},
		"UpdateScheduled": func() func(context.Context) error {
			return run1(h.UpdateScheduled, &v1.UpdateScheduledRequest{MessageId: w.later(false), Body: "new", SendAt: timestamppb.New(time.Now().Add(2 * time.Hour))})
		},
		"UpdateScheduled now": func() func(context.Context) error {
			return run1(h.UpdateScheduled, &v1.UpdateScheduledRequest{MessageId: w.later(true), Body: "new", SendNow: true})
		},
		"EditMessage": func() func(context.Context) error {
			return run1(h.EditMessage, &v1.EditMessageRequest{MessageId: w.office(), Body: "new"})
		},
		"DeleteMessage": func() func(context.Context) error {
			return run1(h.DeleteMessage, &v1.DeleteMessageRequest{MessageId: w.office(), ForEveryone: true})
		},
		"DeleteMessage of a deleted message": func() func(context.Context) error {
			m := w.office()
			w.exec("UPDATE message SET deleted_at = now() WHERE id = $1", m)
			return run1(h.DeleteMessage, &v1.DeleteMessageRequest{MessageId: m})
		},
		"UndoDelete": func() func(context.Context) error {
			m := w.office()
			w.exec("UPDATE message SET deleted_at = now(), delete_due = now() + interval '1 hour' WHERE id = $1", m)
			return run1(h.UndoDelete, &v1.UndoDeleteRequest{MessageId: m})
		},
		"CancelScheduled": func() func(context.Context) error {
			return run1(h.CancelScheduled, &v1.CancelScheduledRequest{MessageId: w.later(false)})
		},
		"DropWaiting": func() func(context.Context) error {
			id := w.later(false)
			if _, err := w.Pool.Exec(w.t.Context(), "UPDATE delivery SET waits_since = now() WHERE message_id = $1", id); err != nil {
				w.t.Fatal(err)
			}
			return run1(h.DropWaiting, &v1.DropWaitingRequest{MessageId: id})
		},
		"DecideBatch": func() func(context.Context) error {
			m := askFor(t, w.Env, &v1.AskAssistantRequest{Body: "Tell Alice I am late"})
			return run1(h.DecideBatch, &v1.DecideBatchRequest{AssistantMessageId: m.Id, State: v1.BatchState_BATCH_STATE_KEPT, Messages: m.Batch.Messages})
		},
		"RetryBatchMessage": func() func(context.Context) error {
			Must(w.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "whatsapp", SendError: "no network"}))(t)
			defer func() { Must(w.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "whatsapp"}))(t) }()
			m := askFor(t, w.Env, &v1.AskAssistantRequest{Body: "Tell Alice I am late"})
			Must(w.DecideBatch(ctx, &v1.DecideBatchRequest{AssistantMessageId: m.Id, State: v1.BatchState_BATCH_STATE_SENT, Messages: m.Batch.Messages}))(t)
			failed := false
			w.Eventually("a failed message", func() bool {
				return w.Pool.QueryRow(ctx, "SELECT d.status = 'failed' FROM delivery d JOIN message m ON m.id = d.message_id WHERE m.client_id = $1",
					"batch-"+m.Id+"-"+w.alice).Scan(&failed) == nil && failed
			})
			return run1(h.RetryBatchMessage, &v1.RetryBatchMessageRequest{AssistantMessageId: m.Id, ChatId: w.alice})
		},
		"RetryDelivery": func() func(context.Context) error {
			return run1(h.RetryDelivery, &v1.RetryDeliveryRequest{DeliveryId: w.failed(false)})
		},
		"ResendDelivery": func() func(context.Context) error {
			return run1(h.ResendDelivery, &v1.ResendDeliveryRequest{DeliveryId: w.failed(false), Network: "sms"})
		},
		"CreateTopic": func() func(context.Context) error {
			return run1(h.CreateTopic, &v1.CreateTopicRequest{Name: time.Now().String()})
		},
		"RenameTopic of a person": func() func(context.Context) error {
			return run1(h.RenameTopic, &v1.RenameTopicRequest{TopicId: w.ownTopic(), Name: time.Now().String()})
		},
		"RenameTopic to the name of a topic without messages": func() func(context.Context) error {
			return run1(h.RenameTopic, &v1.RenameTopicRequest{TopicId: w.ownTopic(), Name: w.ownTopic()})
		},
		"MergeTopics": func() func(context.Context) error {
			return run1(h.MergeTopics, &v1.MergeTopicsRequest{PersonId: w.sam, TopicId: w.ownTopic(), IntoTopicId: w.topic})
		},
		"MergeTopics into nothing": func() func(context.Context) error {
			return run1(h.MergeTopics, &v1.MergeTopicsRequest{PersonId: w.sam, TopicId: w.ownTopic()})
		},
		"SortTopics": func() func(context.Context) error {
			for _, body := range []string{"the flat", "the flat again"} {
				receive(t, w.Env, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000001", Body: body})
			}
			w.exec("UPDATE message SET topic_id = NULL, topic_sorted = false WHERE NOT topic_is_manual")
			w.exec("DELETE FROM topic WHERE name = 'Flat visit'")
			return run1(h.SortTopics, &v1.SortTopicsRequest{PersonId: w.sam})
		},
		"GetMention of a person": w.mention(&v1.FakeMention{Address: "U0CAROL", Length: 2}),
		"GetMention of everyone": w.mention(&v1.FakeMention{Everyone: true, Length: 2}),
		"GetMention of a group":  w.mention(&v1.FakeMention{GroupId: w.groupConv, Length: 2}),
		"CreateTeam": func() func(context.Context) error {
			return run1(h.CreateTeam, &v1.CreateTeamRequest{Name: "New", Members: []*v1.TeamMemberInput{{PersonId: w.sam}, {PersonId: w.carolP}}, AcceptRelay: true})
		},
		"CreateTeam again": func() func(context.Context) error {
			r := &v1.CreateTeamRequest{Name: "Again", Members: []*v1.TeamMemberInput{{PersonId: w.sam}, {PersonId: w.alice}}, ClientId: time.Now().String()}
			Must(h.CreateTeam(ctx, r))(t)
			return run1(h.CreateTeam, r)
		},
		"CreateTeam as a group": func() func(context.Context) error {
			return run1(h.CreateTeam, &v1.CreateTeamRequest{Name: "Group", Members: []*v1.TeamMemberInput{{PersonId: w.sam}, {PersonId: w.alice}}})
		},
		"StartChat": func() func(context.Context) error {
			w.exec("DELETE FROM identity WHERE phone = '+33600000078'")
			return run1(h.StartChat, &v1.StartChatRequest{Phone: "+33600000078", Network: "sms"})
		},
		"StartChat with a new network": func() func(context.Context) error {
			w.exec("DELETE FROM identity WHERE network = 'signal'")
			return run1(h.StartChat, &v1.StartChatRequest{Phone: "+33600000001", Network: "signal"})
		},
		"StartChat with a contact": func() func(context.Context) error {
			w.exec("DELETE FROM identity WHERE network = 'signal'")
			Must(h.SaveContact(ctx, &v1.SaveContactRequest{Contact: contact("Sam", "", "+33600000079"), PersonId: w.sam}))(t)
			return run1(h.StartChat, &v1.StartChatRequest{Phone: "+33600000079", Network: "signal"})
		},
		"DeleteContact": func() func(context.Context) error {
			c := Must(h.SaveContact(ctx, &v1.SaveContactRequest{Contact: contact("Old", "", "+33600000080")}))(t).Contact.Id
			return run1(h.DeleteContact, &v1.DeleteContactRequest{ContactId: c})
		},
		"MergePersons": func() func(context.Context) error {
			a := w.Receive("telegram", "@a"+time.Now().String(), "A", "a")
			b := w.Receive("telegram", "@b"+time.Now().String(), "B", "b")
			return run1(h.MergePersons, &v1.MergePersonsRequest{KeepPersonId: a, MergePersonId: b})
		},
		"UndoMerge": func() func(context.Context) error {
			a := w.Receive("telegram", "@c"+time.Now().String(), "C", "c")
			b := w.Receive("telegram", "@d"+time.Now().String(), "D", "d")
			Must(h.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: a, MergePersonId: b}))(t)
			return run1(h.UndoMerge, &v1.UndoMergeRequest{MergeId: w.id("SELECT id FROM person_merge WHERE merged_person_id = $1", b)})
		},
		"SplitPerson": func() func(context.Context) error {
			a := w.Receive("telegram", "@e"+time.Now().String(), "E", "e")
			b := w.Receive("telegram", "@f"+time.Now().String(), "+33", "f")
			c := w.Receive("telegram", "@g"+time.Now().String(), "+33", "g")
			one := w.id("SELECT id FROM identity WHERE person_id = $1", a)
			Must(h.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: a, MergePersonId: b, MorePersonIds: []string{c}}))(t)
			return run1(h.SplitPerson, &v1.SplitPersonRequest{PersonId: a, IdentityId: one})
		},
		"SplitPerson of a merge": func() func(context.Context) error {
			a := w.Receive("telegram", "@h"+time.Now().String(), "H", "h")
			b := w.Receive("telegram", "@i"+time.Now().String(), "I", "i")
			one := w.id("SELECT id FROM identity WHERE person_id = $1", b)
			Must(h.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: a, MergePersonId: b}))(t)
			return run1(h.SplitPerson, &v1.SplitPersonRequest{PersonId: a, IdentityId: one})
		},
		"ChangeTeam with a new member": func() func(context.Context) error {
			p, _ := joins("sms", "+33600000081")
			return run1(h.ChangeTeam, addNew(p))
		},
		"ChangeTeam with a new member of a group": func() func(context.Context) error {
			p, _ := joins("slack", "U0NEW")
			return run1(h.ChangeTeam, addNew(p))
		},
		"ChangeTeam without a member": func() func(context.Context) error {
			p, id := joins("sms", "+33600000081")
			Must(h.ChangeTeam(ctx, addNew(p)))(t)
			return run1(h.ChangeTeam, &v1.ChangeTeamRequest{TeamId: w.team, Change: &v1.ChangeTeamRequest_RemoveIdentityId{RemoveIdentityId: id}})
		},
		"ChangeTeam to stop": func() func(context.Context) error {
			team := Must(h.CreateTeam(ctx, &v1.CreateTeamRequest{Name: "Old", Members: []*v1.TeamMemberInput{{PersonId: w.sam}, {PersonId: w.carolP}}, AcceptRelay: true}))(t).Team.Id
			return run1(h.ChangeTeam, &v1.ChangeTeamRequest{TeamId: team, Change: &v1.ChangeTeamRequest_Leave{Leave: true}, AcceptRelay: true})
		},
		"ChangeTeam of a group": func() func(context.Context) error {
			team := Must(h.CreateTeam(ctx, &v1.CreateTeamRequest{Name: "Old", Members: []*v1.TeamMemberInput{{PersonId: w.sam}, {PersonId: w.alice}}}))(t).Team.Id
			return run1(h.ChangeTeam, &v1.ChangeTeamRequest{TeamId: team, Change: &v1.ChangeTeamRequest_Name{Name: "New"}})
		},
		"DismissMergeSuggestion": func() func(context.Context) error {
			return run1(h.DismissMergeSuggestion, &v1.DismissMergeSuggestionRequest{PersonId: w.sam, OtherPersonId: w.alice})
		},
		"StartCall": func() func(context.Context) error {
			w.exec("UPDATE call SET state = 'ended'") // Only one call at a time.
			return run1(h.StartCall, &v1.StartCallRequest{PersonId: w.sam, Network: "whatsapp"})
		},
		"AnswerCall": func() func(context.Context) error { return run1(h.AnswerCall, &v1.AnswerCallRequest{CallId: w.call()}) },
		"EndCall":    func() func(context.Context) error { return run1(h.EndCall, &v1.EndCallRequest{CallId: w.call()}) },
		"UpdateCall": func() func(context.Context) error {
			id := w.call()
			w.exec("UPDATE call SET state = 'connected' WHERE state = 'ringing'")
			muted := true
			return run1(h.UpdateCall, &v1.UpdateCallRequest{CallId: id, Muted: &muted})
		},
		"GetCall": func() func(context.Context) error { return run1(h.GetCall, &v1.GetCallRequest{CallId: w.call()}) },
		"DeleteModel": func() func(context.Context) error {
			m := Must(h.SaveModel(ctx, &v1.SaveModelRequest{Model: &v1.Model{Name: "Old", BaseUrl: "http://localhost:1/v1", Model: "old"}}))(t).Model.Id
			return run1(h.DeleteModel, &v1.DeleteModelRequest{ModelId: m})
		},
		"AddCalendar": func() func(context.Context) error {
			return run1(h.AddCalendar, &v1.AddCalendarRequest{Name: "Other", Url: w.URL + "/fake/calendar.ics"})
		},
		"DeleteCalendar": func() func(context.Context) error {
			c := Must(h.AddCalendar(ctx, &v1.AddCalendarRequest{Name: "Other", Url: w.URL + "/fake/calendar.ics"}))(t).Calendar.Id
			return run1(h.DeleteCalendar, &v1.DeleteCalendarRequest{CalendarId: c})
		},
		"DeleteSection": func() func(context.Context) error {
			s := Must(h.SaveSection(ctx, &v1.SaveSectionRequest{Section: &v1.Section{Name: "Old"}}))(t).Section.Id
			return run1(h.DeleteSection, &v1.DeleteSectionRequest{SectionId: s})
		},
		"DeleteWorkflow": func() func(context.Context) error {
			return run1(h.DeleteWorkflow, &v1.DeleteWorkflowRequest{WorkflowId: w.newWorkflow(false)})
		},
		"ApproveRun": func() func(context.Context) error {
			return run1(h.ApproveRun, &v1.ApproveRunRequest{RunId: w.newRun(), Body: "Yes"})
		},
		"ApproveRun with a picture": func() func(context.Context) error {
			x := workflow(w.alice, false, "say hi")
			x.Network, x.Plan = "whatsapp", &v1.WorkflowPlan{Steps: []*v1.WorkflowStep{{Kind: sendPicture, FileId: w.file}}}
			return run1(h.ApproveRun, &v1.ApproveRunRequest{RunId: runNow(t, w.Env, x).Id})
		},
		"DismissRun": func() func(context.Context) error {
			return run1(h.DismissRun, &v1.DismissRunRequest{RunId: w.newRun()})
		},
		"StopRun": func() func(context.Context) error { return run1(h.StopRun, &v1.StopRunRequest{RunId: w.newRun()}) },
		"RetryRun": func() func(context.Context) error {
			run := w.newRun()
			w.exec(`UPDATE workflow_run SET status = 'failed', state = '{"plan": {}, "instructions": "say hi", "started": true}' WHERE id = $1`, run)
			return run1(h.RetryRun, &v1.RetryRunRequest{RunId: run})
		},
		"SetPassphrase": func() func(context.Context) error {
			w.exec("UPDATE settings SET passphrase_hash = NULL")
			return run1(h.SetPassphrase, &v1.SetPassphraseRequest{New: "correct horse"})
		},
		"Unlock": func() func(context.Context) error {
			w.exec("UPDATE settings SET passphrase_hash = NULL")
			Must(h.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "correct horse"}))(t)
			return run1(h.Unlock, &v1.UnlockRequest{Passphrase: "correct horse"})
		},
		"the content of a file": func() func(context.Context) error {
			m, _ := receive(t, w.Env, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000001", Body: "file", Files: []*v1.FakeFile{{Name: "x.txt", MediaType: "text/plain", Data: []byte("x")}}})
			id := w.id("SELECT id FROM attachment WHERE message_id = $1", m)
			return func(ctx context.Context) error { _, err := h.FileData(ctx, id); return err }
		},
		"SendMessage with a live location": always(run1(h.SendMessage, &v1.SendMessageRequest{PersonId: gina, Network: "telegram", Place: here, LiveMinutes: 60})),
		"MoveLive": func() func(context.Context) error {
			return run1(h.MoveLive, &v1.MoveLiveRequest{MessageId: share(), Place: here})
		},
		"SendMessage with an event": always(run1(h.SendMessage, &v1.SendMessageRequest{PersonId: gina, Network: "telegram", Card: dinner()})),
		"AnswerCard":                always(run1(h.AnswerCard, &v1.AnswerCardRequest{MessageId: poll, Choices: []int32{0}})),
		"StopLive":                  func() func(context.Context) error { return run1(h.StopLive, &v1.StopLiveRequest{MessageId: share()}) },
		"UpdateSettings": func() func(context.Context) error {
			s := Must(h.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings
			return run1(h.UpdateSettings, &v1.UpdateSettingsRequest{Settings: s})
		},
	}
	for name, prepare := range steps {
		t.Run(name, func(t *testing.T) {
			hidden := []string{"GetMessageTarget"}
			if strings.HasPrefix(name, "MarkRead") || name == "MarkChatsRead" {
				hidden = append(hidden, "GetSettings", "ListReadPlaces") // Only the receipt is missing.
			}
			EachFault(t, prepare, hidden...)
		})
	}
	t.Run("RunWorkflow", func(t *testing.T) {
		// A run that fails is in the log of the workflow, with its reason.
		EachFault(t, always(run1(h.RunWorkflow, &v1.RunWorkflowRequest{WorkflowId: w.workflow})),
			"GetModel", "GetSettings", "ResolvePerson", "ListPersonMessages", "GetMessages", "ListDeliveries", "ListAttachments", "ListReactions", "ListUnnamedReactions", "ListThreadSummaries", "ListReceivers", "ListLives", "ListChatFlags", "ListClosedAccounts",
			"ListChatAccounts", "ListPersonAccounts", "begin", "LockWorkflow", "ListOpenRuns", "CreateRun", "commit")
	})
}

// Some options ask the database a question of their own.
func TestAnOptionTellsADatabaseProblem(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	setOptions(t.Context(), t, w.Env, func(s *v1.Settings) {
		s.ReplyBy, s.ActivityDotByAnswer = v1.ReplyBy_REPLY_BY_MOST_USED, true
	})
	for name, call := range map[string]func(context.Context) error{
		"GetPersonChat": run1(w.Hub.GetPersonChat, &v1.GetPersonChatRequest{PersonId: w.sam}),
		"ListActivity":  run1(w.Hub.ListActivity, &v1.ListActivityRequest{}),
	} {
		t.Run(name, func(t *testing.T) { EachFault(t, func() func(context.Context) error { return call }) })
	}
}

// ownTopic is a topic of one person only.
func (w *world) ownTopic() string {
	id := time.Now().Format(time.RFC3339Nano)
	w.exec("INSERT INTO topic (id, owner_id, name, person_id) VALUES ($1, 'me', $1, $2)", id, w.sam)
	return id
}

// office is a message that left to a group.
func (w *world) office() string {
	return left(w.t, w.Env, Must(w.SendTeamMessage(w.t.Context(), &v1.SendTeamMessageRequest{TeamId: w.group, Body: "hello"}))(w.t).MessageId).Id
}

func (w *world) call() string {
	id := Must(w.Fake.ReceiveCall(w.t.Context(), &v1.ReceiveCallRequest{Network: "whatsapp", FromAddress: "+33600000001"}))(w.t).CallId
	w.Eventually("a call", func() bool {
		_, err := w.GetCall(w.t.Context(), &v1.GetCallRequest{CallId: id})
		return err == nil
	})
	return id
}

// A network delivers an event again after an error. Thus an event with a
// database problem gives an error, and the second try stores it one time.
func TestEachEventTellsADatabaseProblem(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	setAssistant(t, w.Env, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_ASK})
	trigger := workflow(w.alice, false, "say hi")
	trigger.Network, trigger.Plan = "whatsapp", &v1.WorkflowPlan{Trigger: v1.TriggerKind_TRIGGER_KIND_MESSAGE}
	Must(w.SaveWorkflow(t.Context(), &v1.SaveWorkflowRequest{Workflow: trigger}))(t)
	people := []connector.Contact{{Address: "U0CAROL", Name: "Carol"}, {Address: "U0ERIN", Name: "Erin"}}
	mentions := []connector.Mention{{Part: core.Part{Start: 4, Length: 2}, Address: "U0CAROL"}}
	peer := &connector.Contact{Address: "+33600000002", Name: "Alice"}
	direct := connector.Conversation{ID: w.aliceConv, Peer: peer}
	office := connector.Conversation{ID: w.groupConv, Title: "Office", Members: people}
	n := 0
	unique := func(prefix string) string { n++; return prefix + time.Now().Format("150405.000000000") }
	external := func(message string) string { return w.id("SELECT external_id FROM message WHERE id = $1", message) }
	first, _ := receive(t, w.Env, alice("first"))
	own := unique("own")
	if err := w.Hub.Ingest(t.Context(), "whatsapp", connector.MessageReceived{Conversation: direct, ExternalID: own, Body: "from my phone", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	groupFirst := external(w.groupMessage)
	events := map[string]struct {
		network string
		event   func() connector.Event
		hidden  []string
	}{
		"a new person": {network: "telegram", event: func() connector.Event {
			c := &connector.Contact{Address: unique("@"), Name: "New"}
			return connector.MessageReceived{Conversation: connector.Conversation{ID: "direct:" + c.Address, Peer: c}, Sender: c, ExternalID: unique("m"), Body: "hi", At: time.Now(), Files: []connector.File{{Name: "x.txt", Data: []byte("x")}}}
		}},
		"a person without a name": {network: "sms", event: func() connector.Event {
			c := &connector.Contact{Address: fmt.Sprintf("+336%08d", time.Now().UnixNano()%1e8)}
			return connector.MessageReceived{Conversation: connector.Conversation{ID: "direct:" + c.Address, Peer: c}, Sender: c, ExternalID: unique("m"), Body: "hi", At: time.Now()}
		}},
		"an answer of a person": {network: "whatsapp", event: func() connector.Event {
			return connector.MessageReceived{Conversation: direct, Sender: peer, ExternalID: unique("m"), Body: "hi", At: time.Now(), ReplyTo: external(first)}
		}},
		"a message for the relay": {network: "whatsapp", event: func() connector.Event {
			return connector.MessageReceived{Conversation: direct, Sender: peer, ExternalID: unique("m"), Body: "#trip hi", At: time.Now()}
		}},
		"a message from my phone": {network: "whatsapp", event: func() connector.Event {
			return connector.MessageReceived{Conversation: direct, ExternalID: unique("m"), Body: "me", At: time.Now()}
		}},
		"a new group": {network: "slack", event: func() connector.Event {
			return connector.MessageReceived{Conversation: connector.Conversation{ID: unique("group:"), Members: people}, Sender: &people[0], ExternalID: unique("m"), Body: "hi", At: time.Now()}
		}},
		"an answer in a group": {network: "slack", event: func() connector.Event {
			return connector.MessageReceived{Conversation: office, Sender: &people[1], ExternalID: unique("m"), Body: "yes @1", At: time.Now(), ReplyTo: groupFirst, Mentions: mentions}
		}},
		"a change": {network: "whatsapp", event: func() connector.Event {
			return connector.MessageEdited{ConversationID: w.aliceConv, ExternalID: external(first), Body: "yes @1", At: time.Now(), Mentions: mentions}
		}},
		"a deletion": {network: "whatsapp", event: func() connector.Event {
			m, _ := receive(t, w.Env, alice("gone"))
			return connector.MessageDeleted{ConversationID: w.aliceConv, ExternalID: external(m), At: time.Now()}
		}},
		"a deletion of a message that stays": {network: "telegram", event: func() connector.Event {
			r := &v1.ReceiveRequest{Network: "telegram", FromAddress: "@keeper", FromName: "Keeper", Body: "gone"}
			m, at := receive(t, w.Env, r)
			keeps := true
			Must(w.SetChatOptions(t.Context(), &v1.SetChatOptionsRequest{
				Target: &v1.SetChatOptionsRequest_PersonId{PersonId: personOf(t, w.Env, "Keeper")}, Options: &v1.ChatOptions{KeepDeleted: &keeps},
			}))(t)
			return connector.MessageDeleted{ConversationID: at.ConversationId, ExternalID: external(m), At: time.Now()}
		}},
		"a deletion of my message": {network: "slack", event: func() connector.Event {
			sent := w.id("SELECT external_id FROM delivery WHERE message_id = $1", w.office())
			return connector.MessageDeleted{ConversationID: w.groupConv, ExternalID: sent, At: time.Now()}
		}},
		"a reaction": {network: "whatsapp", event: func() connector.Event {
			return connector.ReactionChanged{ConversationID: w.aliceConv, ExternalID: own, From: peer, Emoji: unique("🎉"), At: time.Now()}
		}},
		"a reaction that ends": {network: "whatsapp", event: func() connector.Event {
			return connector.ReactionChanged{ConversationID: w.aliceConv, ExternalID: own, From: peer, Emoji: unique("🎉"), Removed: true, At: time.Now()}
		}},
		"the number of the reactions": {network: "whatsapp", event: func() connector.Event {
			return connector.ReactionsCounted{ConversationID: w.aliceConv, ExternalID: own, Counts: map[string]int{"🎉": 3}}
		}},
		"a receipt": {network: "whatsapp", event: func() connector.Event {
			return connector.MessagesRead{ConversationID: w.aliceConv, ExternalID: own, At: time.Now()}
		}},
		"a receipt in a group": {network: "slack", event: func() connector.Event {
			sent := w.id("SELECT external_id FROM delivery WHERE message_id = $1", w.office())
			return connector.MessagesArrived{ConversationID: w.groupConv, ExternalID: sent, From: &people[0], At: time.Now()}
		}},
		"read on my phone": {network: "whatsapp", event: func() connector.Event {
			m, _ := receive(t, w.Env, alice("unread"))
			return connector.MessagesRead{ConversationID: w.aliceConv, ExternalID: external(m), ByOwner: true}
		}},
		"read a new group name on my phone": {network: "whatsapp", event: func() connector.Event {
			receive(t, w.Env, alice("unread"))
			return connector.MessagesRead{ConversationID: w.aliceConv, ExternalID: "not in Tutti", SentAt: time.Now(), ByOwner: true}
		}},
		"a live location": {network: "whatsapp", event: func() connector.Event {
			return connector.MessageReceived{Conversation: direct, Sender: peer, ExternalID: unique("m"), Place: &core.Place{Latitude: 1}, At: time.Now(), LiveUntil: time.Now().Add(time.Hour)}
		}},
		"a new position": {network: "whatsapp", event: func() connector.Event {
			return connector.PositionChanged{ConversationID: w.aliceConv, ExternalID: external(first), Place: core.Place{Latitude: 2}, At: time.Now()}
		}},
		"the end of a live location": {network: "whatsapp", event: func() connector.Event {
			return connector.PositionChanged{ConversationID: w.aliceConv, ExternalID: external(first), Ended: true, At: time.Now()}
		}},
		"typing": {network: "whatsapp", event: func() connector.Event {
			return connector.Typing{ConversationID: w.aliceConv, From: *peer}
		}, hidden: []string{"FindConversation", "FindIdentity", "ListChatFlags", "GetSettings", "ListClosedAccounts"}}, // Not important enough for a second try.
		"typing in a group": {network: "slack", event: func() connector.Event {
			return connector.Typing{ConversationID: w.groupConv, From: people[0]}
		}, hidden: []string{"FindConversation", "FindIdentity", "ListTeamsOfConversation", "ListChatFlags", "GetSettings", "ListClosedAccounts"}},
		"a call": {network: "whatsapp", event: func() connector.Event {
			return connector.CallReceived{CallID: unique("call"), From: *peer}
		}},
		"a missed call": {network: "whatsapp", event: func() connector.Event {
			id := unique("call")
			if err := w.Hub.Ingest(t.Context(), "whatsapp", connector.CallReceived{CallID: id, From: *peer}); err != nil {
				t.Fatal(err)
			}
			return connector.CallChanged{CallID: id, State: "ended", At: time.Now()}
		}, hidden: []string{"GetSettings", "ListChatFlags", "ListSections", "ListPushDevices", "ListClosedAccounts", "ListSpaces"}}, // Only the notification is missing.
	}
	for name, x := range events {
		t.Run(name, func(t *testing.T) {
			EachFault(t, func() func(context.Context) error {
				e := x.event()
				return func(ctx context.Context) error {
					err := w.Hub.Ingest(ctx, x.network, e)
					if err != nil {
						// The second try works.
						if err := w.Hub.Ingest(t.Context(), x.network, e); err != nil {
							t.Errorf("second try: %v", err)
						}
					}
					return err
				}
			}, x.hidden...)
		})
	}
	var double int
	err := w.Pool.QueryRow(t.Context(), "SELECT count(*) FROM (SELECT 1 FROM message WHERE external_id IS NOT NULL GROUP BY conversation_id, external_id HAVING count(*) > 1) x").Scan(&double)
	if err != nil || double > 0 {
		t.Errorf("%d messages are there two times (%v)", double, err)
	}
}

// A job runs again after an error. It must finish then, and it must never send
// a message two times.
func TestEachJobTellsADatabaseProblem(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	ctx := t.Context()
	t.Run("send", func(t *testing.T) {
		EachFault(t, func() func(context.Context) error {
			body := "job " + time.Now().String()
			// The queue does not see this message, so only this test sends it.
			m := Must(w.SendMessage(ctx, &v1.SendMessageRequest{PersonId: w.sam, Network: "whatsapp", Body: body, SendAt: timestamppb.New(time.Now().Add(time.Hour)), ReplyTo: w.question}))(t).MessageId
			d := w.id("SELECT id FROM delivery WHERE message_id = $1", m)
			w.exec("UPDATE message SET scheduled_at = NULL WHERE id = $1", m)
			return func(ctx context.Context) error {
				err := w.Hub.WorkSend(ctx, d, 1)
				if err == nil {
					return nil
				}
				if err := w.Hub.WorkSend(t.Context(), d, 2); err != nil {
					t.Errorf("second try: %v", err)
				}
				status := w.id("SELECT status FROM delivery WHERE id = $1", d)
				times := 0
				for _, s := range w.Sent() {
					if s == "whatsapp:"+body {
						times++
					}
				}
				if times > 1 || status == "sending" || (status == "sent" && times == 0) {
					t.Errorf("sent %d times, and the state is %q", times, status)
				}
				return err
			}
		}, "GetSettings", "ListAttachments", "ListExternalIDs", "GetMessageTarget") // The message has the error, or the message left.
	})
	t.Run("deletion", func(t *testing.T) {
		EachFault(t, func() func(context.Context) error {
			w.exec("UPDATE message SET deleted_at = now(), delete_due = now() WHERE id = $1", w.office())
			return w.Hub.DeleteDue
		}, "GetMessageTarget")
	})
	t.Run("release", func(t *testing.T) {
		EachFault(t, func() func(context.Context) error {
			m, at := w.later(true), time.Now().Add(-time.Second).Truncate(time.Millisecond)
			w.exec("UPDATE message SET scheduled_at = $2 WHERE id = $1", m, at)
			return func(ctx context.Context) error { return w.Hub.WorkRelease(ctx, m, at) }
		})
	})
	t.Run("release too late", func(t *testing.T) {
		EachFault(t, func() func(context.Context) error {
			m, at := w.later(false), time.Now().Add(-48*time.Hour).Truncate(time.Millisecond)
			w.exec("UPDATE message SET scheduled_at = $2 WHERE id = $1", m, at)
			return func(ctx context.Context) error { return w.Hub.WorkRelease(ctx, m, at) }
		})
	})
	t.Run("remind", func(t *testing.T) {
		EachFault(t, func() func(context.Context) error {
			at := time.Now().Add(-time.Second).Truncate(time.Millisecond)
			w.exec("UPDATE message SET remind_at = $2 WHERE id = $1", w.question, at)
			return func(ctx context.Context) error { return w.Hub.WorkRemind(ctx, w.question, at) }
		})
	})
	auto := w.newWorkflow(true)
	t.Run("workflow", func(t *testing.T) {
		EachFault(t, func() func(context.Context) error {
			at := time.Now().Add(-time.Second).Truncate(time.Millisecond)
			w.exec("UPDATE workflow SET next_run_at = $2 WHERE id = $1", auto, at)
			return func(ctx context.Context) error { return w.Hub.WorkWorkflow(ctx, auto, at) }
		})
	})
	t.Run("trigger", func(t *testing.T) {
		// After the start of the run, its log has the problem.
		x := workflow(w.sam, false, "say hi")
		x.WindowStartMinute, x.WindowEndMinute = 0, 24*60
		x.Plan = &v1.WorkflowPlan{Trigger: v1.TriggerKind_TRIGGER_KIND_NO_ANSWER, NoAnswerAfter: durationpb.New(time.Hour), About: "lunch"}
		id := Must(w.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: x}))(t).Workflow.Id
		m, _ := receive(t, w.Env, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000001", Body: "lunch?"})
		if err := w.Hub.WorkTrigger(ctx, id, m); err != nil {
			t.Error(err)
		}
		failed := 0
		for at := 1; at < 4; at++ {
			if err := w.Hub.WorkTrigger(WithFault(ctx, at), id, m); err != nil {
				failed++
			}
		}
		if failed != 3 {
			t.Errorf("%d of the first three queries gave an error", failed)
		}
	})
	t.Run("answer", func(t *testing.T) {
		setAssistant(t, w.Env, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_ALONE})
		m, _ := receive(t, w.Env, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000001", Body: "dinner?"})
		if err := w.Hub.Answer(ctx, m); err != nil {
			t.Error(err)
		}
		for at := 1; at < 6; at++ {
			before := len(w.Sent())
			if err := w.Hub.Answer(WithFault(ctx, at), m); err == nil && len(w.Sent()) > before {
				t.Errorf("query %d failed, and the answer left", at)
			}
		}
	})
}
