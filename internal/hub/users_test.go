package hub_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/gen/tutti/v1/tuttiv1connect"
	"github.com/tomMoulard/tutti/internal/hub"
	. "github.com/tomMoulard/tutti/internal/hubtest"
	"github.com/tomMoulard/tutti/internal/secret"
)

const password = "Long-password-1"

// browser returns a device with its own cookies.
func browser(t *testing.T, e *Env) (*http.Client, tuttiv1connect.UserServiceClient) {
	t.Helper()
	c := &http.Client{Jar: Must(cookiejar.New(nil))(t), Transport: &http.Transport{}}
	t.Cleanup(c.CloseIdleConnections)
	return c, tuttiv1connect.NewUserServiceClient(c, e.URL)
}

// setUp creates the first account and a second user, each on a device.
func setUp(t *testing.T, e *Env) (first, second tuttiv1connect.UserServiceClient, id string) {
	t.Helper()
	ctx := t.Context()
	_, first = browser(t, e)
	Must(first.SetUp(ctx, &v1.SetUpRequest{Name: " Tom ", Password: password}))(t)
	id = Must(first.AddUser(ctx, &v1.AddUserRequest{Name: "Ana", Password: password}))(t).User.Id
	_, second = browser(t, e)
	Must(second.LogIn(ctx, &v1.LogInRequest{Name: "ANA", Password: password}))(t)
	return first, second, id
}

// status reads an address, with a token when it is not empty.
func status(t *testing.T, c *http.Client, url, token string) int {
	t.Helper()
	r := Must(http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil))(t)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := c.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func TestFirstAccountKeepsTheData(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	e.Receive("sms", "+33600000001", "Sam", "from before the accounts")
	c, users := browser(t, e)
	s := Must(users.GetSession(ctx, &v1.GetSessionRequest{}))(t)
	if !s.NeedsSetUp || s.User != nil {
		t.Errorf("session = %v", s)
	}
	for _, r := range []*v1.SetUpRequest{
		{Name: "Tom", Password: "short"},
		{Name: " ", Password: password},
		{Name: "a\nb", Password: password},
		{Name: strings.Repeat("a", 65), Password: password},
	} {
		_, err := users.SetUp(ctx, r)
		wantCode(t, err, connect.CodeInvalidArgument)
	}
	u := Must(users.SetUp(ctx, &v1.SetUpRequest{Name: "Thomas", Password: password}))(t).User
	if !u.Admin || u.Name != "Thomas" {
		t.Errorf("user = %v", u)
	}
	_, err := users.SetUp(ctx, &v1.SetUpRequest{Name: "Eve", Password: password})
	wantCode(t, err, connect.CodeFailedPrecondition)

	s = Must(users.GetSession(ctx, &v1.GetSessionRequest{}))(t)
	if s.NeedsSetUp || s.User.GetName() != "Thomas" {
		t.Errorf("session = %v", s)
	}
	api := tuttiv1connect.NewTuttiServiceClient(c, e.URL)
	if chats := Must(api.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats; len(chats) != 1 {
		t.Errorf("chats = %v", chats)
	}
	// The new name is in the notice of a relay team.
	sam := e.Receive("sms", "+33600000002", "Bob", "hi")
	dan := e.Receive("telegram", "@dan", "Dan", "hi")
	p := Must(api.PreviewTeam(ctx, &v1.PreviewTeamRequest{Name: "Trip", Members: []*v1.TeamMemberInput{{PersonId: sam}, {PersonId: dan}}}))(t)
	if !strings.Contains(p.String(), "Thomas") {
		t.Errorf("preview = %v", p)
	}
}

func TestNothingWithoutASession(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	_, api := browser(t, e)
	_, err := tuttiv1connect.NewTuttiServiceClient(http.DefaultClient, e.URL).ListChats(ctx, &v1.ListChatsRequest{})
	wantCode(t, err, connect.CodeUnauthenticated)
	_, err = tuttiv1connect.NewFakeServiceClient(http.DefaultClient, e.URL).ListSent(ctx, &v1.ListSentRequest{})
	wantCode(t, err, connect.CodeUnauthenticated)
	stream := Must(tuttiv1connect.NewTuttiServiceClient(http.DefaultClient, e.URL).Subscribe(ctx, &v1.SubscribeRequest{}))(t)
	if stream.Receive() {
		t.Error("a visitor gets the events")
	}
	wantCode(t, stream.Err(), connect.CodeUnauthenticated)
	for name, call := range map[string]func() error{
		"ChangeName":      func() error { _, err := api.ChangeName(ctx, &v1.ChangeNameRequest{Name: "x"}); return err },
		"ChangePassword":  func() error { _, err := api.ChangePassword(ctx, &v1.ChangePasswordRequest{}); return err },
		"DeleteMyData":    func() error { _, err := api.DeleteMyData(ctx, &v1.DeleteMyDataRequest{}); return err },
		"DisconnectLogin": func() error { _, err := api.DisconnectLogin(ctx, &v1.DisconnectLoginRequest{}); return err },
		"ListUsers":       func() error { _, err := api.ListUsers(ctx, &v1.ListUsersRequest{}); return err },
		"ListDevices":     func() error { _, err := api.ListDevices(ctx, &v1.ListDevicesRequest{}); return err },
		"LogOutDevice":    func() error { _, err := api.LogOutDevice(ctx, &v1.LogOutDeviceRequest{}); return err },
		"RemoveUser":      func() error { _, err := api.RemoveUser(ctx, &v1.RemoveUserRequest{}); return err },
		"SetSignUp":       func() error { _, err := api.SetSignUp(ctx, &v1.SetSignUpRequest{}); return err },
		"AddUser":         func() error { _, err := api.AddUser(ctx, &v1.AddUserRequest{}); return err },
		"ResetPassword":   func() error { _, err := api.ResetPassword(ctx, &v1.ResetPasswordRequest{}); return err },
	} {
		if err := call(); connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Errorf("%s = %v", name, err)
		}
	}
	for _, path := range []string{"/export", "/files/x", "/device/x", "/fonts/regular/Lora", "/map/1/0/0"} {
		for token, want := range map[string]int{"": http.StatusUnauthorized, "wrong": http.StatusUnauthorized} {
			if got := status(t, http.DefaultClient, e.URL+path, token); got != want {
				t.Errorf("%s with %q = %d", path, token, got)
			}
		}
	}
	// An old session has no effect.
	if _, err := e.Pool.Exec(ctx, "UPDATE session SET created_at = now() - interval '366 days'"); err != nil {
		t.Fatal(err)
	}
	_, err = e.ListChats(ctx, &v1.ListChatsRequest{})
	wantCode(t, err, connect.CodeUnauthenticated)
}

func TestUsersAreSeparate(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	_, _, id := setUp(t, e)
	ana := e.As(id)

	sam := e.Receive("sms", "+33600000001", "Sam", "a secret of Tom")
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: sam, Network: "sms", Body: "yes"}))(t)
	e.Eventually("the send of Tom", func() bool { return len(Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages) == 1 })
	if n := len(Must(ana.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages); n != 0 {
		t.Errorf("the networks of Ana sent %d messages of Tom", n)
	}

	// The same person writes to the two users.
	Must(ana.Fake.Receive(ctx, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000001", FromName: "Sam", Body: "for Ana"}))(t)
	var chats []*v1.Chat
	ana.Eventually("the message for Ana", func() bool {
		chats = Must(ana.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats
		return len(chats) == 1
	})
	if own := chats[0].GetPersonId(); own == sam || strings.Contains(chats[0].String(), "Tom") {
		t.Errorf("chat of Ana = %v", chats[0])
	}
	// The jobs of a user that was added after the start work too.
	Must(ana.SendMessage(ctx, &v1.SendMessageRequest{PersonId: chats[0].GetPersonId(), Network: "sms", Body: "from Ana"}))(t)
	ana.Eventually("the send of Ana", func() bool {
		return len(Must(ana.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages) == 1
	})
	if n := len(Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages); n != 1 {
		t.Errorf("the networks of Tom sent %d messages", n)
	}

	// Ana knows the IDs of Tom, and gets nothing with them.
	m := Must(e.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: sam}))(t).Messages[0]
	Must(e.StarMessage(ctx, &v1.StarMessageRequest{MessageId: m.Id, Starred: true}))(t)
	file, _ := upload(t, e, "a.txt", "a file of Tom")
	topic := Must(e.CreateTopic(ctx, &v1.CreateTopicRequest{Name: "Work"}))(t).Topic.Id
	model := Must(e.SaveModel(ctx, &v1.SaveModelRequest{ApiKey: "sk-tom", Model: &v1.Model{Name: "Tom", BaseUrl: e.URL + "/fake/llm/v1", Model: "fake"}}))(t).Model
	call := Must(e.StartCall(ctx, &v1.StartCallRequest{PersonId: sam, Network: "sms"}))(t).Call.Id
	Must(e.EndCall(ctx, &v1.EndCallRequest{CallId: call}))(t)
	if c := Must(ana.ListCalls(ctx, &v1.ListCallsRequest{}))(t).Calls; len(c) != 0 {
		t.Errorf("Ana sees the calls of Tom: %v", c)
	}
	here := &v1.Place{Latitude: 48.865, Longitude: 2.378}
	gina := e.Receive("telegram", "@gina", "Gina", "where?")
	live := left(t, e, Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: gina, Network: "telegram", Place: here, LiveMinutes: 60}))(t).MessageId).Id
	poll := sendCard(t, e, gina, "telegram", lunch(false)).Id
	Must(ana.StopLive(ctx, &v1.StopLiveRequest{MessageId: live}))(t) // It stops nothing of Tom.
	if own, other := Must(e.ListLive(ctx, &v1.ListLiveRequest{}))(t).Shares, Must(ana.ListLive(ctx, &v1.ListLiveRequest{}))(t).Shares; len(own) != 1 || len(other) != 0 {
		t.Errorf("Tom shares %v, and Ana sees %v", own, other)
	}
	own, account := chats[0].GetPersonId(), accountOf(t, e, "sms", "")
	Must(ana.LoadOlderMessages(ctx, &v1.LoadOlderMessagesRequest{PersonId: sam}))(t) // It finds no chat.
	card := Must(e.SaveContact(ctx, &v1.SaveContactRequest{Contact: &v1.Contact{FirstName: "Work", Note: "secret", Phones: []string{"+33600000001"}}}))(t).Contact
	Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{Source: v1.ContactSource_CONTACT_SOURCE_PHONE, Contacts: []*v1.ImportedContact{{Name: "Work", Phones: []string{"+33600000002"}}}}))(t)
	Must(ana.ImportContacts(ctx, &v1.ImportContactsRequest{Source: v1.ContactSource_CONTACT_SOURCE_PHONE, Contacts: []*v1.ImportedContact{{Name: "Ana", Phones: []string{"+33600000002"}}}}))(t) // It replaces nothing of Tom.
	Must(ana.DeleteContacts(ctx, &v1.DeleteContactsRequest{}))(t)
	if n := len(Must(e.ListContacts(ctx, &v1.ListContactsRequest{}))(t).Contacts); n != 2 {
		t.Errorf("Tom has %d contacts", n)
	}
	if name := Must(ana.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: own}))(t).Person.Name; name != "Sam" {
		t.Errorf("a contact of Tom names a person of Ana %q", name)
	}
	space := saveSpace(ctx, t, e, &v1.Space{Name: "Work", AccountIds: []string{account}})
	if n := len(spaces(ctx, t, ana).Spaces); n != 0 {
		t.Errorf("Ana sees %d spaces of Tom", n)
	}
	flow := Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: answerTo(sam)}))(t).Workflow
	run := Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: flow.Id}))(t).Run.Id
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
	batch := askFor(t, e, &v1.AskAssistantRequest{Body: "Tell Work I am late"})
	setLLM(t, ana, e.URL+"/fake/llm/v1", "") // Without a model, each workflow fails.
	profile := Must(e.SaveProfile(ctx, &v1.SaveProfileRequest{Profile: &v1.Profile{Name: "Holidays"}}))(t).Profile.Id
	webhook := Must(e.SaveWebhook(ctx, &v1.SaveWebhookRequest{Webhook: &v1.Webhook{Url: "https://example.com/tom"}}))(t).Webhook.Id
	agent := Must(e.AddAgent(ctx, &v1.AddAgentRequest{Name: "Tom's agent"}))(t).Agent.Id
	if n := len(Must(ana.ListProfiles(ctx, &v1.ListProfilesRequest{}))(t).Profiles) + len(Must(ana.ListWebhooks(ctx, &v1.ListWebhooksRequest{}))(t).Webhooks) + len(Must(ana.ListAgents(ctx, &v1.ListAgentsRequest{}))(t).Agents) + len(Must(ana.ListSettingsVersions(ctx, &v1.ListSettingsVersionsRequest{}))(t).Versions); n != 0 {
		t.Errorf("Ana sees %d profiles, webhooks, agents, and versions of Tom", n)
	}
	for name, err := range map[string]error{
		"SaveProfile":      run1(ana.SaveProfile, &v1.SaveProfileRequest{Profile: &v1.Profile{Id: profile, Name: "x"}})(ctx),
		"SaveProfile in":   run1(ana.SaveProfile, &v1.SaveProfileRequest{Profile: &v1.Profile{Name: "x", SpaceId: space.Id}})(ctx),
		"UseProfile":       run1(ana.UseProfile, &v1.UseProfileRequest{ProfileId: profile})(ctx),
		"DeleteProfile":    run1(ana.DeleteProfile, &v1.DeleteProfileRequest{ProfileId: profile})(ctx),
		"SaveWebhook":      run1(ana.SaveWebhook, &v1.SaveWebhookRequest{Webhook: &v1.Webhook{Id: webhook, Url: "https://example.com"}})(ctx),
		"DeleteWebhook":    run1(ana.DeleteWebhook, &v1.DeleteWebhookRequest{WebhookId: webhook})(ctx),
		"RemoveAgent":      run1(ana.RemoveAgent, &v1.RemoveAgentRequest{AgentId: agent})(ctx),
		"ListLogs":         run1(ana.ListLogs, &v1.ListLogsRequest{})(ctx),
		"DecideBatch":      run1(ana.DecideBatch, decision(batch))(ctx),
		"RetryBatch":       run1(ana.RetryBatchMessage, retryOf(batch, batch.Batch.Messages[0]))(ctx),
		"OpenSpace":        run1(ana.OpenSpace, &v1.OpenSpaceRequest{SpaceId: space.Id})(ctx),
		"DeleteSpace":      run1(ana.DeleteSpace, &v1.DeleteSpaceRequest{SpaceId: space.Id})(ctx),
		"SaveSpace":        run1(ana.SaveSpace, &v1.SaveSpaceRequest{Space: &v1.Space{Id: space.Id, Name: "x"}})(ctx),
		"SaveSpace with":   run1(ana.SaveSpace, &v1.SaveSpaceRequest{Space: &v1.Space{Name: "x", AccountIds: []string{account}}})(ctx),
		"GetPersonChat":    run1(ana.GetPersonChat, &v1.GetPersonChatRequest{PersonId: sam})(ctx),
		"SendMessage":      run1(ana.SendMessage, &v1.SendMessageRequest{PersonId: sam, Network: "sms", Body: "x"})(ctx),
		"SendMessage file": run1(ana.SendMessage, &v1.SendMessageRequest{PersonId: own, Network: "email", Body: "x", AttachmentIds: []string{file}})(ctx),
		"reply":            run1(ana.SendMessage, &v1.SendMessageRequest{PersonId: own, Network: "sms", Body: "x", ReplyTo: m.Id})(ctx),
		"GetThread":        run1(ana.GetThread, &v1.GetThreadRequest{MessageId: m.Id})(ctx),
		"SetReaction":      run1(ana.SetReaction, &v1.SetReactionRequest{MessageId: m.Id, Emoji: "👍"})(ctx),
		"AnswerCard":       run1(ana.AnswerCard, &v1.AnswerCardRequest{MessageId: poll, Choices: []int32{0}})(ctx),
		"ForwardMessage":   run1(ana.ForwardMessage, &v1.ForwardMessageRequest{MessageId: m.Id, Targets: []*v1.ForwardTarget{{PersonId: own, Network: "sms"}}})(ctx),
		"TranscribeFile":   run1(ana.TranscribeFile, &v1.TranscribeFileRequest{FileId: file})(ctx),
		"AskAboutFile":     run1(ana.AskAboutFile, &v1.AskAboutFileRequest{Files: []*v1.FileToRead{{FileId: file}}, Question: "x"})(ctx),
		"ListFiles":        run1(ana.ListFiles, &v1.ListFilesRequest{PersonId: sam})(ctx),
		"GetChatFacts":     run1(ana.GetChatFacts, &v1.GetChatFactsRequest{PersonId: sam})(ctx),
		"SearchMessages":   run1(ana.SearchMessages, &v1.SearchMessagesRequest{Query: "x", PersonId: sam})(ctx),
		"ListThreads":      run1(ana.ListThreads, &v1.ListThreadsRequest{PersonId: sam})(ctx),
		"GetMention":       run1(ana.GetMention, &v1.GetMentionRequest{MessageId: m.Id})(ctx),
		"ListReceipts":     run1(ana.ListReceipts, &v1.ListReceiptsRequest{MessageId: m.Id})(ctx),
		"PinMessage":       run1(ana.PinMessage, &v1.PinMessageRequest{MessageId: m.Id, Pinned: true})(ctx),
		"FollowThread":     run1(ana.FollowThread, &v1.FollowThreadRequest{MessageId: m.Id, Follow: true})(ctx),
		"StarMessage":      run1(ana.StarMessage, &v1.StarMessageRequest{MessageId: m.Id, Starred: true})(ctx),
		"EditMessage":      run1(ana.EditMessage, &v1.EditMessageRequest{MessageId: m.Id, Body: "x"})(ctx),
		"DeleteMessage":    run1(ana.DeleteMessage, &v1.DeleteMessageRequest{MessageId: m.Id})(ctx),
		"UndoDelete":       run1(ana.UndoDelete, &v1.UndoDeleteRequest{MessageId: m.Id})(ctx),
		"MarkChatsRead":    run1(ana.MarkChatsRead, &v1.MarkChatsReadRequest{PersonIds: []string{sam}, Until: timestamppb.Now()})(ctx),
		"MarkUnread":       run1(ana.MarkUnread, &v1.MarkUnreadRequest{MessageId: m.Id})(ctx),
		"MergePersons":     run1(ana.MergePersons, &v1.MergePersonsRequest{KeepPersonId: own, MergePersonId: sam})(ctx),
		"MergePersons 2":   run1(ana.MergePersons, &v1.MergePersonsRequest{KeepPersonId: sam, MergePersonId: own})(ctx),
		"PreviewMerge":     run1(ana.PreviewMerge, &v1.PreviewMergeRequest{KeepPersonId: own, PersonIds: []string{sam}})(ctx),
		"SplitPerson":      run1(ana.SplitPerson, &v1.SplitPersonRequest{PersonId: sam, IdentityId: m.Id})(ctx),
		"SuggestionsOf":    run1(ana.ListMergeSuggestions, &v1.ListMergeSuggestionsRequest{PersonId: sam})(ctx),
		"Dismiss":          run1(ana.DismissMergeSuggestion, &v1.DismissMergeSuggestionRequest{PersonId: own, OtherPersonId: sam})(ctx),
		"ListPhotoChoices": run1(ana.ListPhotoChoices, &v1.ListPhotoChoicesRequest{PersonId: sam})(ctx),
		"SetPhoto":         run1(ana.SetPhoto, &v1.SetPhotoRequest{PersonId: sam, Photo: &v1.SetPhotoRequest_Initials{Initials: true}})(ctx),
		"SaveContact":      run1(ana.SaveContact, &v1.SaveContactRequest{Contact: card})(ctx),
		"SaveContact for":  run1(ana.SaveContact, &v1.SaveContactRequest{Contact: &v1.Contact{FirstName: "x"}, PersonId: sam})(ctx),
		"DeleteContact":    run1(ana.DeleteContact, &v1.DeleteContactRequest{ContactId: card.Id})(ctx),
		"SetTopicRule":     run1(ana.SetTopicRule, &v1.SetTopicRuleRequest{PersonId: own, Network: "sms", TopicId: topic})(ctx),
		"ListPersonTopics": run1(ana.ListPersonTopics, &v1.ListPersonTopicsRequest{PersonId: sam})(ctx),
		"SortTopics":       run1(ana.SortTopics, &v1.SortTopicsRequest{PersonId: sam})(ctx),
		"RenameTopic":      run1(ana.RenameTopic, &v1.RenameTopicRequest{TopicId: topic, Name: "x"})(ctx),
		"MergeTopics":      run1(ana.MergeTopics, &v1.MergeTopicsRequest{PersonId: own, TopicId: topic})(ctx),
		"MergeTopics of":   run1(ana.MergeTopics, &v1.MergeTopicsRequest{PersonId: sam, TopicId: topic})(ctx),
		"SetChatFlags":     run1(ana.SetChatFlags, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: sam}, Flags: &v1.ChatFlags{Pinned: true}})(ctx),
		"SaveModel":        run1(ana.SaveModel, &v1.SaveModelRequest{Model: model})(ctx),
		"UseModel":         run1(ana.UseModel, &v1.UseModelRequest{ModelId: model.Id})(ctx),
		"DeleteModel":      run1(ana.DeleteModel, &v1.DeleteModelRequest{ModelId: model.Id})(ctx),
		"DownloadModel":    run1(ana.DownloadLocalModel, &v1.DownloadLocalModelRequest{LocalModelId: "llama3.2:3b"})(ctx),
		"StopDownload":     run1(ana.StopLocalModelDownload, &v1.StopLocalModelDownloadRequest{})(ctx),
		"UpdateScheduled":  run1(ana.UpdateScheduled, &v1.UpdateScheduledRequest{MessageId: m.Id, Body: "x"})(ctx),
		"StartCall":        run1(ana.StartCall, &v1.StartCallRequest{PersonId: sam, Network: "sms"})(ctx),
		"UpdateAccount":    run1(ana.UpdateAccount, &v1.UpdateAccountRequest{AccountId: account, NewChats: true})(ctx),
		"RetryAccount":     run1(ana.RetryAccount, &v1.RetryAccountRequest{AccountId: account})(ctx),
		"MoveLive":         run1(ana.MoveLive, &v1.MoveLiveRequest{MessageId: live, Place: here})(ctx),
		"TestWorkflow":     run1(ana.TestWorkflow, &v1.TestWorkflowRequest{Workflow: flow, MessageId: m.Id})(ctx),
		"ListTestMessages": run1(ana.ListTestMessages, &v1.ListTestMessagesRequest{Workflow: flow})(ctx),
		"StopRun":          run1(ana.StopRun, &v1.StopRunRequest{RunId: run})(ctx),
		"RetryRun":         run1(ana.RetryRun, &v1.RetryRunRequest{RunId: run})(ctx),
		"UpdateCall":       run1(ana.UpdateCall, &v1.UpdateCallRequest{CallId: call})(ctx),
	} {
		if err == nil {
			t.Errorf("%s works with an ID of a different user", name)
		}
	}
	if got := status(t, ana.HTTP, e.URL+"/files/"+file, ""); got != http.StatusNotFound {
		t.Errorf("a file of Tom for Ana = %d", got)
	}
	Must(e.SetPhoto(ctx, &v1.SetPhotoRequest{PersonId: sam, Photo: &v1.SetPhotoRequest_Data{Data: picture(t, 9)}}))(t)
	photo := Must(e.ListPhotoChoices(ctx, &v1.ListPhotoChoicesRequest{PersonId: sam}))(t).Choices[0].PhotoId
	if got := Must(ana.GetPhotos(ctx, &v1.GetPhotosRequest{PhotoIds: []string{photo}}))(t).Photos; len(got) != 0 {
		t.Error("Ana has a photo of Tom")
	}
	receive(t, e, withFile(alice("for Tom"), "secret.png", "image/png", 9))
	permitDrafts(t, ana)
	if d := digest(t, ana, 0); d.MessageCount != 2 || d.ChatCount != 1 { // Her own two messages.
		t.Errorf("digest of Ana = %v", d)
	}
	for name, got := range map[string]string{
		"search":   fmt.Sprint(Must(ana.SearchMessages(ctx, &v1.SearchMessagesRequest{Query: "secret"}))(t).Messages),
		"files":    fmt.Sprint(Must(ana.SearchMessages(ctx, &v1.SearchMessagesRequest{Query: "secret"}))(t).Files),
		"starred":  Must(ana.ListStarredMessages(ctx, &v1.ListStarredMessagesRequest{}))(t).String(),
		"activity": Must(ana.ListActivity(ctx, &v1.ListActivityRequest{}))(t).String(),
		"topics":   Must(ana.ListTopics(ctx, &v1.ListTopicsRequest{}))(t).String(),
		"contacts": Must(ana.ListContacts(ctx, &v1.ListContactsRequest{}))(t).String(),
		"roll":     Must(ana.ListCameraRoll(ctx, &v1.ListCameraRollRequest{}))(t).String(),
		"imports":  Must(ana.ListImports(ctx, &v1.ListImportsRequest{}))(t).String(),
		"models":   Must(ana.ListModels(ctx, &v1.ListModelsRequest{}))(t).String(),
	} {
		if strings.Contains(got, "secret") || strings.Contains(got, "Work") || strings.Contains(got, model.Id) {
			t.Errorf("%s of Ana = %s", name, got)
		}
	}
}

func TestEachPersonCanSignUp(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	c, users := browser(t, e)
	_, err := users.SignUp(ctx, &v1.SignUpRequest{Name: "Eve", Password: password})
	wantCode(t, err, connect.CodeFailedPrecondition) // The data needs its owner first.
	setUp(t, e)
	_, err = users.SignUp(ctx, &v1.SignUpRequest{Name: "ana", Password: password})
	wantCode(t, err, connect.CodeAlreadyExists)
	u := Must(users.SignUp(ctx, &v1.SignUpRequest{Name: "Eve", Password: password}))(t).User
	if u.Admin || u.Name != "Eve" {
		t.Errorf("user = %v", u)
	}
	api := tuttiv1connect.NewTuttiServiceClient(c, e.URL)
	if chats := Must(api.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats; len(chats) != 0 {
		t.Errorf("chats = %v", chats)
	}
}

func TestLogIn(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	first, second, id := setUp(t, e)

	_, err := first.AddUser(ctx, &v1.AddUserRequest{Name: "ana", Password: password})
	wantCode(t, err, connect.CodeAlreadyExists)
	_, err = first.AddUser(ctx, &v1.AddUserRequest{Name: "Bob", Password: "short"})
	wantCode(t, err, connect.CodeInvalidArgument)
	_, err = first.AddUser(ctx, &v1.AddUserRequest{Password: password})
	wantCode(t, err, connect.CodeInvalidArgument)
	if users := Must(first.ListUsers(ctx, &v1.ListUsersRequest{}))(t).Users; len(users) != 2 || users[0].Name != "Ana" || users[0].Admin {
		t.Errorf("users = %v", users)
	}
	for _, err := range []error{
		run1(second.ListUsers, &v1.ListUsersRequest{})(ctx),
		run1(second.AddUser, &v1.AddUserRequest{Name: "Eve", Password: password})(ctx),
		run1(second.ResetPassword, &v1.ResetPasswordRequest{UserId: hub.FirstUser, Password: password})(ctx),
		run1(second.RemoveUser, &v1.RemoveUserRequest{UserId: hub.FirstUser})(ctx),
		run1(second.SetSignUp, &v1.SetSignUpRequest{Closed: true})(ctx),
	} {
		wantCode(t, err, connect.CodePermissionDenied)
	}

	// The events of a device end with its session.
	phone, users := browser(t, e)
	if got := Must(users.LogIn(ctx, &v1.LogInRequest{Name: "Ana", Password: password}))(t); got.Token != "" || got.User.Id != id {
		t.Errorf("login = %v", got)
	}
	stream := Must(tuttiv1connect.NewTuttiServiceClient(phone, e.URL).Subscribe(ctx, &v1.SubscribeRequest{}))(t)
	if !stream.Receive() {
		t.Fatal(stream.Err())
	}
	_, err = second.ChangePassword(ctx, &v1.ChangePasswordRequest{Current: "wrong password", New: "New-password-2"})
	wantCode(t, err, connect.CodePermissionDenied)
	_, err = second.ChangePassword(ctx, &v1.ChangePasswordRequest{Current: password, New: "short"})
	wantCode(t, err, connect.CodeInvalidArgument)
	Must(second.ChangePassword(ctx, &v1.ChangePasswordRequest{Current: password, New: "New-password-2"}))(t)
	for stream.Receive() { //nolint:revive // The events before the end.
	}
	if Must(users.GetSession(ctx, &v1.GetSessionRequest{}))(t).User != nil {
		t.Error("the other device is logged in after a new password")
	}
	if Must(second.GetSession(ctx, &v1.GetSessionRequest{}))(t).User == nil {
		t.Error("the device that changed the password is logged out")
	}

	Must(first.ResetPassword(ctx, &v1.ResetPasswordRequest{UserId: id, Password: "Reset-password-3"}))(t)
	if Must(second.GetSession(ctx, &v1.GetSessionRequest{}))(t).User != nil {
		t.Error("the user is logged in after a reset")
	}
	_, err = first.ResetPassword(ctx, &v1.ResetPasswordRequest{UserId: hub.FirstUser, Password: password})
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = first.ResetPassword(ctx, &v1.ResetPasswordRequest{UserId: "nobody", Password: password})
	wantCode(t, err, connect.CodeNotFound)

	token := Must(second.LogIn(ctx, &v1.LogInRequest{Name: "Ana", Password: "Reset-password-3", WantToken: true}))(t).Token
	if token == "" {
		t.Error("a program gets no token")
	}
	Must(second.LogOut(ctx, &v1.LogOutRequest{}))(t)
	if Must(second.GetSession(ctx, &v1.GetSessionRequest{}))(t).User != nil {
		t.Error("the session is open after LogOut")
	}

	for range 5 {
		_, err := second.LogIn(ctx, &v1.LogInRequest{Name: "nobody", Password: password})
		wantCode(t, err, connect.CodePermissionDenied)
	}
	_, err = second.LogIn(ctx, &v1.LogInRequest{Name: "Tom", Password: password})
	wantCode(t, err, connect.CodeResourceExhausted)

	// The person who controls the computer gets the first account back.
	if err := hub.ForgetFirstPassword(ctx, e.Pool); err != nil {
		t.Fatal(err)
	}
	if s := Must(first.GetSession(ctx, &v1.GetSessionRequest{}))(t); !s.NeedsSetUp || s.User != nil {
		t.Errorf("session = %v", s)
	}
	_, err = first.SetUp(ctx, &v1.SetUpRequest{Name: "Ana", Password: password})
	wantCode(t, err, connect.CodeAlreadyExists)
	Must(first.SetUp(ctx, &v1.SetUpRequest{Name: "Tom", Password: password}))(t)
}

// A person with an account gets no more tries for the account of a different
// person: a right password ends the count of its own account only.
func TestRightPasswordEndsItsOwnCountOnly(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	_, second, _ := setUp(t, e)
	logIn := func(name, password string) error {
		_, err := second.LogIn(ctx, &v1.LogInRequest{Name: name, Password: password})
		return err
	}
	// A person who types badly starts again after the right password.
	for range 2 {
		for range 4 {
			wantCode(t, logIn("Ana", "a wrong password"), connect.CodePermissionDenied)
		}
		if err := logIn("Ana", password); err != nil {
			t.Fatalf("the right password after 4 wrong ones = %v", err)
		}
	}
	for range 5 {
		if err := logIn("Ana", password); err != nil {
			t.Fatalf("the own account = %v", err)
		}
		wantCode(t, logIn("Tom", "a wrong password"), connect.CodePermissionDenied)
	}
	wantCode(t, logIn("Tom", password), connect.CodeResourceExhausted)
}

func TestUserLimit(t *testing.T) {
	t.Parallel()
	e, ctx := StartReal(t), t.Context()
	first, _, _ := setUp(t, e)
	if _, err := e.Pool.Exec(ctx, "INSERT INTO owner (id, name) SELECT 'u' || n, 'u' || n FROM generate_series(1, 48) n"); err != nil {
		t.Fatal(err)
	}
	_, err := first.AddUser(ctx, &v1.AddUserRequest{Name: "Bob", Password: password})
	wantCode(t, err, connect.CodeFailedPrecondition)
}

// The accounts tell a problem of the database, and do not hide it.
func TestUsersWithADatabaseProblem(t *testing.T) {
	t.Parallel()
	e, ctx := StartReal(t), t.Context()
	first, _, id := setUp(t, e)
	token := func(name string) string {
		return Must(first.LogIn(ctx, &v1.LogInRequest{Name: name, Password: password, WantToken: true}))(t).Token
	}
	api := e.Server.Users()
	n := 0
	for name, prepare := range map[string]func() func(context.Context) error{
		"GetSession": func() func(context.Context) error { return run1(api.GetSession, &v1.GetSessionRequest{}) },
		"LogIn": func() func(context.Context) error {
			return run1(api.LogIn, &v1.LogInRequest{Name: "Tom", Password: password})
		},
		"LogOut":    func() func(context.Context) error { return run1(api.LogOut, &v1.LogOutRequest{}) },
		"ListUsers": func() func(context.Context) error { return run1(api.ListUsers, &v1.ListUsersRequest{}) },
		"ChangeName": func() func(context.Context) error {
			return run1(api.ChangeName, &v1.ChangeNameRequest{Name: "Tom"})
		},
		"ChangePassword": func() func(context.Context) error {
			return run1(api.ChangePassword, &v1.ChangePasswordRequest{Current: password, New: password})
		},
		"ResetPassword": func() func(context.Context) error {
			return run1(api.ResetPassword, &v1.ResetPasswordRequest{UserId: id, Password: password})
		},
		"SignUp": func() func(context.Context) error {
			n++
			return run1(api.SignUp, &v1.SignUpRequest{Name: strings.Repeat("x", n), Password: password})
		},
		"AddUser": func() func(context.Context) error {
			n++
			return run1(api.AddUser, &v1.AddUserRequest{Name: strings.Repeat("x", n), Password: password})
		},
		"ListDevices": func() func(context.Context) error { return run1(api.ListDevices, &v1.ListDevicesRequest{}) },
		"LogOutDevice": func() func(context.Context) error {
			token("Tom")
			return run1(api.LogOutDevice, &v1.LogOutDeviceRequest{DeviceId: newestDevice(t, e, hub.FirstUser)})
		},
		"SetSignUp": func() func(context.Context) error { return run1(api.SetSignUp, &v1.SetSignUpRequest{}) },
	} {
		t.Run(name, func(t *testing.T) {
			EachFault(t, func() func(context.Context) error {
				call, session := prepare(), token("Tom")
				return func(ctx context.Context) error { return call(hub.WithSession(ctx, session)) }
			})
		})
	}
	t.Run("DeleteMyData", func(t *testing.T) {
		// The later queries are those of Erase. A hash of the password for each one is slow.
		for at := 1; at <= 3; at++ {
			ctx := WithFault(hub.WithSession(ctx, token("Tom")), at)
			if _, err := api.DeleteMyData(ctx, &v1.DeleteMyDataRequest{Password: password}); err == nil {
				t.Errorf("query %d failed, and the call gave no error", at)
			}
		}
	})
	t.Run("Erase", func(t *testing.T) {
		EachFault(t, func() func(context.Context) error {
			return func(ctx context.Context) error { return e.Server.Erase(ctx, id) }
		})
	})
	t.Run("RemoveUser", func(t *testing.T) {
		last := ""
		EachFault(t, func() func(context.Context) error {
			// A second try removes the user, so the server never has too many.
			if last != "" {
				if _, err := first.RemoveUser(ctx, &v1.RemoveUserRequest{UserId: last}); err != nil && connect.CodeOf(err) != connect.CodeNotFound {
					t.Errorf("the second try: %v", err)
				}
			}
			n++
			u := Must(first.AddUser(ctx, &v1.AddUserRequest{Name: fmt.Sprintf("y%d", n), Password: password}))(t).User
			last = u.Id
			session := token("Tom")
			return func(ctx context.Context) error {
				return run1(api.RemoveUser, &v1.RemoveUserRequest{UserId: u.Id})(hub.WithSession(ctx, session))
			}
		})
	})
	t.Run("the time of a session", func(t *testing.T) {
		session := token("Tom")
		if _, err := e.Pool.Exec(ctx, "UPDATE session SET seen_at = now() - interval '1 hour'"); err != nil {
			t.Fatal(err)
		}
		if _, err := api.GetSession(WithFault(hub.WithSession(ctx, session), 2), &v1.GetSessionRequest{}); err == nil {
			t.Error("the call gave no error")
		}
	})
	t.Run("GetSession of a visitor", func(t *testing.T) {
		EachFault(t, func() func(context.Context) error { return run1(api.GetSession, &v1.GetSessionRequest{}) })
	})
	t.Run("SetUp", func(t *testing.T) {
		EachFault(t, func() func(context.Context) error {
			if err := hub.ForgetFirstPassword(t.Context(), e.Pool); err != nil {
				t.Fatal(err)
			}
			return run1(api.SetUp, &v1.SetUpRequest{Name: "Tom", Password: password})
		})
	})
	t.Run("ForgetFirstPassword", func(t *testing.T) {
		EachFault(t, func() func(context.Context) error {
			return func(ctx context.Context) error { return hub.ForgetFirstPassword(ctx, e.Pool) }
		})
	})
}

func TestServerTellsAProblem(t *testing.T) {
	t.Parallel()
	e := StartReal(t)
	setUp(t, e)
	cfg := hub.ServerConfig{Pool: e.Pool, Secrets: Must(secret.NewBox(make([]byte, 32)))(t), Networks: func(string, string) hub.Networks { return hub.Networks{} }}
	EachFault(t, func() func(context.Context) error {
		return func(ctx context.Context) error { _, err := hub.NewServer(ctx, cfg); return err }
	})
	s := Must(hub.NewServer(t.Context(), cfg))(t)
	for at := 1; at < 4; at++ {
		if err := s.Run(WithFault(t.Context(), at)); err == nil {
			t.Errorf("the server works without query %d", at)
		}
	}
	ctx, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stop()
	if err := s.Run(ctx); err != nil {
		t.Errorf("a normal stop = %v", err)
	}
	if _, err := s.Hub(t.Context(), "late"); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Errorf("a new user after the end = %v", err)
	}
	if err := s.Run(ctx); err != nil {
		t.Errorf("a stop before the start = %v", err)
	}
}

// A query without the owner can read the data of a different user. The queries
// in this list get their ID from a query with the owner, or from a job.
func TestEachQueryHasAnOwner(t *testing.T) {
	t.Parallel()
	internal := map[string]bool{}
	for _, name := range strings.Fields(`
		CreateBlob GetBlob DeleteOldUploads DeleteUnusedBlobs SetAttachmentBlob DeleteAttachments GetLinkPreview SaveLinkPreview
		CreateContactPoints SetNextRun SetRunSteps LockDueWorkflow HasNewerMessage ListReached ListReachedByAll MarkDeliveriesReached MarkNativeReached ListReadPlaces
		GetDelivery ClaimDelivery FinishDelivery FailUnfinishedDelivery LockScheduled UpdateScheduled ReleaseScheduled HoldDelivery TryDeliveryLater AskAboutDelivery
		DeleteBlobs SetDeliveryBody FailMessageDeliveries ListQueuedDeliveries DropDeliveries DropMessage ForgetPushAddress FindDirectDevice FindLiveBySecret FindFileBySecret`) {
		internal[name] = true
	}
	files := Must(filepath.Glob("../store/queries/*.sql"))(t)
	owner := regexp.MustCompile(`(?i)owner_id\s*(=|,)|\(owner_id\)`)
	for _, f := range files {
		if filepath.Base(f) == "users.sql" {
			continue
		}
		for _, q := range strings.Split(string(Must(os.ReadFile(f))(t)), "-- name: ")[1:] { //nolint:gosec // A file of the repository.
			name, _, _ := strings.Cut(q, " ")
			if owner.MatchString(q) == internal[name] {
				t.Errorf("%s: has the owner = %v, in the list = %v", name, !internal[name], internal[name])
			}
		}
	}
}

func TestNewPasswordFollowsTheRule(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	_, visitor := browser(t, e)
	// 12 characters or more, a small letter, a capital letter, a digit, and one other character.
	weak := map[string]string{
		"Short-1":         "the password needs 12 characters or more",
		"LONG-PASSWORD-1": "the password needs one small letter",
		"long-password-1": "the password needs one capital letter",
		"Long-password-x": "the password needs one digit",
		"Longpassword12":  "the password needs one other character, for example &",
		"a long password": "the password needs one capital letter, one digit",
	}
	refused := func(what, want string, err error) {
		t.Helper()
		wantCode(t, err, connect.CodeInvalidArgument)
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", what, err, want)
		}
	}
	for p, want := range weak {
		_, err := visitor.SetUp(ctx, &v1.SetUpRequest{Name: "Tom", Password: p})
		refused("SetUp "+p, want, err)
	}
	first, second, id := setUp(t, e)
	for p, want := range weak {
		_, err := visitor.SignUp(ctx, &v1.SignUpRequest{Name: "Eve", Password: p})
		refused("SignUp "+p, want, err)
		_, err = first.AddUser(ctx, &v1.AddUserRequest{Name: "Bob", Password: p})
		refused("AddUser "+p, want, err)
		_, err = first.ResetPassword(ctx, &v1.ResetPasswordRequest{UserId: id, Password: p})
		refused("ResetPassword "+p, want, err)
		_, err = second.ChangePassword(ctx, &v1.ChangePasswordRequest{Current: password, New: p})
		refused("ChangePassword "+p, want, err)
	}
	// No refused password made an account or changed one.
	if users := Must(first.ListUsers(ctx, &v1.ListUsersRequest{}))(t).Users; len(users) != 2 {
		t.Errorf("users = %v", users)
	}
	Must(visitor.LogIn(ctx, &v1.LogInRequest{Name: "Ana", Password: password}))(t)
}

func TestPasswordFromBeforeTheRuleLogsIn(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	_, second, id := setUp(t, e)
	const old = "password"
	salt := []byte("0123456789abcdef")
	if _, err := e.Pool.Exec(ctx, "UPDATE owner SET password_salt = $2, password_hash = $3 WHERE id = $1", id, salt, hub.HashPassword(old, salt)); err != nil {
		t.Fatal(err)
	}
	_, device := browser(t, e)
	if got := Must(device.LogIn(ctx, &v1.LogInRequest{Name: "Ana", Password: old}))(t); got.User.Id != id {
		t.Errorf("log in = %v", got)
	}
	// The old password is also the proof for a change, and the new one follows the rule.
	_, err := second.ChangePassword(ctx, &v1.ChangePasswordRequest{Current: old, New: old + "2"})
	wantCode(t, err, connect.CodeInvalidArgument)
	Must(second.ChangePassword(ctx, &v1.ChangePasswordRequest{Current: old, New: "New-password-2"}))(t)
	_, other := browser(t, e)
	Must(other.LogIn(ctx, &v1.LogInRequest{Name: "Ana", Password: "New-password-2"}))(t)
}
