package hub_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/gen/tutti/v1/tuttiv1connect"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

const missing = "00000000-0000-0000-0000-000000000000"

// Each method must refuse a request that makes no sense, with a code that
// tells the client who must change something.
func TestEachMethodRefusesABadRequest(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	h := w.TuttiServiceClient
	const bad, unknown, notNow = connect.CodeInvalidArgument, connect.CodeNotFound, connect.CodeFailedPrecondition
	long := strings.Repeat("x", 400)
	settings := Must(h.GetSettings(t.Context(), &v1.GetSettingsRequest{}))(t).Settings
	set := func(change func(*v1.Settings)) func(context.Context) error {
		s := proto.CloneOf(settings)
		change(s)
		return run1(h.UpdateSettings, &v1.UpdateSettingsRequest{Settings: s})
	}
	wrong := int32(-1)
	chatOptions := func(o *v1.ChatOptions) func(context.Context) error {
		return run1(h.SetChatOptions, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: w.sam}, Options: o})
	}
	save := func(change func(*v1.Workflow)) func(context.Context) error {
		x := workflow(w.sam, false, "say hi")
		x.Plan = &v1.WorkflowPlan{}
		change(x)
		return run1(h.SaveWorkflow, &v1.SaveWorkflowRequest{Workflow: x})
	}
	step := func(kind v1.StepKind, text string) func(context.Context) error {
		return save(func(x *v1.Workflow) { x.Plan.Steps = []*v1.WorkflowStep{{Kind: kind, Text: text}} })
	}
	send := func(change func(*v1.SendMessageRequest)) func(context.Context) error {
		r := &v1.SendMessageRequest{PersonId: w.sam, Network: "whatsapp", Body: "x"}
		change(r)
		return run1(h.SendMessage, r)
	}
	forward := func(r *v1.ForwardMessageRequest) func(context.Context) error { return run1(h.ForwardMessage, r) }
	quiet := &v1.QuietHours{StartMinute: 5000}
	webhook := func(address string) func(context.Context) error {
		return run1(h.SaveWebhook, &v1.SaveWebhookRequest{Webhook: &v1.Webhook{Url: address}})
	}
	waiting := w.later(true)
	for name, x := range map[string]struct {
		code connect.Code
		call func(context.Context) error
	}{
		"live without a place": {bad, send(func(r *v1.SendMessageRequest) { r.Body, r.LiveMinutes = "", 60 })},
		"a place and a text":   {bad, send(func(r *v1.SendMessageRequest) { r.Place = &v1.Place{} })},
		"a place in the sky":   {bad, send(func(r *v1.SendMessageRequest) { r.Body, r.Place = "", &v1.Place{Latitude: 91} })},
		"live for two hours":   {bad, send(func(r *v1.SendMessageRequest) { r.Body, r.Place, r.LiveMinutes = "", &v1.Place{}, 120 })},
		"live for all time":    {notNow, send(func(r *v1.SendMessageRequest) { r.Body, r.Place, r.LiveMinutes = "", &v1.Place{}, -1 })},
		"live tomorrow": {bad, send(func(r *v1.SendMessageRequest) {
			r.Body, r.Place, r.LiveMinutes, r.SendAt = "", &v1.Place{}, 60, timestamppb.New(time.Now().Add(time.Hour))
		})},
		"live without a page":          {notNow, send(func(r *v1.SendMessageRequest) { r.Body, r.Place, r.LiveMinutes = "", &v1.Place{}, 60 })},
		"live in a team":               {notNow, run1(h.SendTeamMessage, &v1.SendTeamMessageRequest{TeamId: w.team, Place: &v1.Place{}, LiveMinutes: 60})},
		"a bad place in a team":        {bad, run1(h.SendTeamMessage, &v1.SendTeamMessageRequest{TeamId: w.team, Place: &v1.Place{Longitude: 181}})},
		"move nowhere":                 {bad, run1(h.MoveLive, &v1.MoveLiveRequest{MessageId: missing})},
		"move too far":                 {bad, run1(h.MoveLive, &v1.MoveLiveRequest{MessageId: missing, Place: &v1.Place{Latitude: 91}})},
		"move nothing":                 {notNow, run1(h.MoveLive, &v1.MoveLiveRequest{MessageId: missing, Place: &v1.Place{}})},
		"a poll without a card":        {bad, run1(h.SendMessage, &v1.SendMessageRequest{PersonId: w.sam, Network: "whatsapp", Card: &v1.Card{}})},
		"a card with a text":           {bad, send(func(r *v1.SendMessageRequest) { r.Card = lunch(false) })},
		"a poll in a team with a text": {bad, run1(h.SendTeamMessage, &v1.SendTeamMessageRequest{TeamId: w.team, Body: "x", Card: lunch(false)})},
		"answer nothing":               {unknown, run1(h.AnswerCard, &v1.AnswerCardRequest{MessageId: missing})},
		"answer a text":                {unknown, run1(h.AnswerCard, &v1.AnswerCardRequest{MessageId: w.question})},
		"no name of a place":           {bad, run1(h.FindPlaces, &v1.FindPlacesRequest{Query: " "})},
		"a long name":                  {bad, run1(h.FindPlaces, &v1.FindPlacesRequest{Query: long})},
		"look at the sky":              {bad, run1(h.LookAround, &v1.LookAroundRequest{Latitude: 91})},
		"few days":                     {bad, set(func(s *v1.Settings) { s.KeepDays = 3 })},
		"late photos":                  {bad, set(func(s *v1.Settings) { s.CameraRollAfterDays = 31 })},
		"many tries":                   {bad, set(func(s *v1.Settings) { s.SendTries = 6 })},
		"tries of a rule":              {bad, set(func(s *v1.Settings) { s.NetworkRules = map[string]*v1.NetworkRules{"sms": {SendTries: &wrong}} })},
		"DropWaiting":                  {unknown, run1(h.DropWaiting, &v1.DropWaitingRequest{MessageId: missing})},
		"DecideBatch nothing":          {bad, run1(h.DecideBatch, &v1.DecideBatchRequest{AssistantMessageId: missing})},
		"DecideBatch":                  {unknown, run1(h.DecideBatch, &v1.DecideBatchRequest{AssistantMessageId: missing, State: v1.BatchState_BATCH_STATE_DROPPED})},
		"RetryBatchMessage":            {unknown, run1(h.RetryBatchMessage, &v1.RetryBatchMessageRequest{AssistantMessageId: missing, BatchMessageId: missing})},
		"many empty sections":          {bad, set(func(s *v1.Settings) { s.EmptySections = make([]string, 201) })},
		"long lock":                    {bad, set(func(s *v1.Settings) { s.LockMinutes = 90 })},
		"undo time":                    {bad, set(func(s *v1.Settings) { s.UndoSendSeconds = 90 })},
		"time zone":                    {bad, set(func(s *v1.Settings) { s.TimeZone = "Moon/Base" })},
		"languages":                    {bad, set(func(s *v1.Settings) { s.Languages = make([]string, 21) })},
		"many reactions":               {bad, set(func(s *v1.Settings) { s.QuickReactions = make([]string, 6) })},
		"no reaction":                  {bad, set(func(s *v1.Settings) { s.QuickReactions = []string{"👍 👎"} })},
		"empty language":               {bad, set(func(s *v1.Settings) { s.Languages = []string{" "} })},
		"target":                       {bad, set(func(s *v1.Settings) { s.TranslateInto = "none" })},
		"old language":                 {bad, set(func(s *v1.Settings) { s.Language = long })},
		"long distance":                {bad, set(func(s *v1.Settings) { s.SwipeDistance = 101 })},
		"many tabs":                    {bad, set(func(s *v1.Settings) { s.ActivityTabs = make([]*v1.ActivityTab, 21) })},
		"empty tab":                    {bad, set(func(s *v1.Settings) { s.ActivityTabs = []*v1.ActivityTab{{}} })},
		"many filters":                 {bad, set(func(s *v1.Settings) { s.Views = make([]*v1.ChatView, 21) })},
		"empty filter":                 {bad, set(func(s *v1.Settings) { s.Views = []*v1.ChatView{{Name: "x"}} })},
		"quiet hours":                  {bad, set(func(s *v1.Settings) { s.Notifications = &v1.NotificationSettings{Quiet: quiet} })},
		"many words":                   {bad, set(func(s *v1.Settings) { s.Notifications = &v1.NotificationSettings{Words: make([]string, 51)} })},
		"notification": {bad, set(func(s *v1.Settings) {
			s.Notifications = &v1.NotificationSettings{Ways: map[string]*v1.NotifyWay{"x": {}}}
		})},
		"messages a day":  {bad, set(func(s *v1.Settings) { s.Assistant = &v1.AssistantSettings{MaxMessagesADay: -1} })},
		"network of rule": {bad, set(func(s *v1.Settings) { s.NetworkRules = map[string]*v1.NetworkRules{"fax": {}} })},
		"files of a rule": {bad, set(func(s *v1.Settings) { s.NetworkRules = map[string]*v1.NetworkRules{"sms": {SaveFiles: 99}} })},
		"files":           {bad, set(func(s *v1.Settings) { s.SaveFiles = 99 })},
		"rule":            {bad, set(func(s *v1.Settings) { s.NetworkRules = map[string]*v1.NetworkRules{"sms": {ReplyLanguage: long}} })},
		"language":        {bad, set(func(s *v1.Settings) { s.ReplyLanguage = long })},
		"signature": {bad, set(func(s *v1.Settings) {
			s.NetworkRules = map[string]*v1.NetworkRules{"sms": {Signature: strings.Repeat("é", 251)}}
		})},
		"import":                     {bad, set(func(s *v1.Settings) { s.NetworkRules = map[string]*v1.NetworkRules{"sms": {ImportDays: 7}} })},
		"order":                      {bad, set(func(s *v1.Settings) { s.NetworkOrder = []string{"fax"} })},
		"order twice":                {bad, set(func(s *v1.Settings) { s.NetworkOrder = []string{"sms", "sms"} })},
		"quiet of rule":              {bad, set(func(s *v1.Settings) { s.NetworkRules = map[string]*v1.NetworkRules{"sms": {Quiet: quiet}} })},
		"shortcut":                   {bad, set(func(s *v1.Settings) { s.Shortcuts = map[string]string{"": "a"} })},
		"RemovePush":                 {unknown, run1(h.RemovePush, &v1.RemovePushRequest{DeviceId: missing})},
		"TestPush":                   {unknown, run1(h.TestPush, &v1.TestPushRequest{DeviceId: missing})},
		"key set":                    {bad, set(func(s *v1.Settings) { s.KeySet = 99 })},
		"SavePush":                   {bad, run1(h.SavePush, &v1.SavePushRequest{Endpoint: "push"})},
		"phone address":              {bad, run1(h.SavePush, &v1.SavePushRequest{DirectAddress: "short"})},
		"CSS that loads":             {bad, set(func(s *v1.Settings) { s.Css = "a { background: url(https://example.com) }" })},
		"CSS that is long":           {bad, set(func(s *v1.Settings) { s.Css = strings.Repeat("x", 20_001) })},
		"SaveProfile":                {bad, run1(h.SaveProfile, &v1.SaveProfileRequest{})},
		"SaveProfile long":           {bad, run1(h.SaveProfile, &v1.SaveProfileRequest{Profile: &v1.Profile{Name: long}})},
		"SaveProfile missing":        {unknown, run1(h.SaveProfile, &v1.SaveProfileRequest{Profile: &v1.Profile{Id: missing, Name: "x"}})},
		"SaveProfile no space":       {unknown, run1(h.SaveProfile, &v1.SaveProfileRequest{Profile: &v1.Profile{SpaceId: missing, Name: "x"}})},
		"UseProfile":                 {unknown, run1(h.UseProfile, &v1.UseProfileRequest{ProfileId: missing})},
		"DeleteProfile":              {unknown, run1(h.DeleteProfile, &v1.DeleteProfileRequest{ProfileId: missing})},
		"SaveWebhook":                {bad, webhook("")},
		"SaveWebhook without a host": {bad, webhook("https://")},
		"SaveWebhook with a login":   {bad, webhook("https://tom:secret@example.com")},
		"SaveWebhook of a file":      {bad, webhook("file:///etc/passwd")},
		"SaveWebhook missing":        {unknown, run1(h.SaveWebhook, &v1.SaveWebhookRequest{Webhook: &v1.Webhook{Id: missing, Url: "https://example.com"}})},
		"DeleteWebhook":              {unknown, run1(h.DeleteWebhook, &v1.DeleteWebhookRequest{WebhookId: missing})},
		"AddAgent":                   {bad, run1(h.AddAgent, &v1.AddAgentRequest{Name: " "})},
		"RemoveAgent":                {unknown, run1(h.RemoveAgent, &v1.RemoveAgentRequest{AgentId: missing})},
		"SetTimeZone":                {bad, run1(h.SetTimeZone, &v1.SetTimeZoneRequest{TimeZone: "Local"})},
		"many shortcuts": {bad, set(func(s *v1.Settings) {
			s.Shortcuts = map[string]string{}
			for i := range 201 {
				s.Shortcuts[fmt.Sprint(i)] = "a"
			}
		})},
		"options":          {bad, run1(h.SetChatOptions, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: w.sam}})},
		"level of a team":  {bad, run1(h.SetChatOptions, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_TeamId{TeamId: w.team}, Options: &v1.ChatOptions{Assistant: v1.AssistantLevel_ASSISTANT_LEVEL_ALONE}})},
		"target of chat":   {bad, run1(h.SetChatOptions, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: w.sam}, Options: &v1.ChatOptions{TranslateInto: "device"}})},
		"text of a chat":   {bad, chatOptions(&v1.ChatOptions{TextPx: 99})},
		"undo of a chat":   {bad, chatOptions(&v1.ChatOptions{UndoSendSeconds: &wrong})},
		"words of a chat":  {bad, chatOptions(&v1.ChatOptions{ReplyLanguages: []string{" "}})},
		"days of a chat":   {bad, chatOptions(&v1.ChatOptions{KeepDays: &wrong})},
		"days of rule":     {bad, set(func(s *v1.Settings) { s.NetworkRules = map[string]*v1.NetworkRules{"sms": {KeepDays: &wrong}} })},
		"days to check":    {bad, run1(h.GetStorage, &v1.GetStorageRequest{Check: &v1.KeepRule{Days: &wrong}})},
		"chat to check":    {unknown, run1(h.GetStorage, &v1.GetStorageRequest{Check: &v1.KeepRule{PersonId: missing}})},
		"team as a VIP":    {bad, run1(h.SetChatOptions, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_TeamId{TeamId: w.team}, Options: &v1.ChatOptions{Vip: true}})},
		"read until":       {bad, run1(h.MarkChatsRead, &v1.MarkChatsReadRequest{PersonIds: []string{w.sam}})},
		"team to read":     {unknown, run1(h.MarkChatsRead, &v1.MarkChatsReadRequest{TeamIds: []string{missing}, Until: timestamppb.Now()})},
		"chat of options":  {unknown, run1(h.SetChatOptions, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_TeamId{TeamId: missing}, Options: &v1.ChatOptions{}})},
		"flags":            {bad, run1(h.SetChatFlags, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: w.sam}})},
		"network of group": {bad, run1(h.SaveSection, &v1.SaveSectionRequest{Section: &v1.Section{Name: "x", Networks: []string{"fax"}}})},
		"DeleteSection":    {unknown, run1(h.DeleteSection, &v1.DeleteSectionRequest{SectionId: missing})},

		"trigger":         {bad, save(func(x *v1.Workflow) { x.Plan.Trigger = 99 })},
		"many steps":      {bad, save(func(x *v1.Workflow) { x.Plan.Steps = make([]*v1.WorkflowStep, 21) })},
		"result":          {bad, save(func(x *v1.Workflow) { x.Plan.Result = 99 })},
		"no time":         {bad, save(func(x *v1.Workflow) { x.Plan.Trigger = atATime })},
		"wrong date":      {bad, save(func(x *v1.Workflow) { x.Plan.Trigger, x.Plan.At = atATime, &v1.SetTime{Month: 2, Day: 30} })},
		"network of plan": {bad, save(func(x *v1.Workflow) { x.Plan.Networks = []string{"fax"} })},
		"same network":    {bad, save(func(x *v1.Workflow) { x.Plan.Networks = []string{"sms", "sms"} })},
		"anyone, nowhere": {bad, save(func(x *v1.Workflow) { x.Target, x.Plan.Trigger, x.Plan.Sender = nil, onMessage, "an agent" })},
		"anyone, no kind": {bad, save(func(x *v1.Workflow) { x.Target, x.Plan.Trigger, x.Plan.Networks = nil, onMessage, []string{"sms"} })},
		"steps in steps": {bad, save(func(x *v1.Workflow) {
			x.Plan.Steps = []*v1.WorkflowStep{{Kind: condition, Text: "x", YesSteps: []*v1.WorkflowStep{{Kind: condition, Text: "x", YesSteps: []*v1.WorkflowStep{{Kind: condition, Text: "x", YesSteps: []*v1.WorkflowStep{{Kind: find, Text: "x"}}}}}}}}
		})},
		"message in a draft": {bad, save(func(x *v1.Workflow) {
			x.Plan.Result, x.Plan.Steps = toDraft, []*v1.WorkflowStep{{Kind: message, Text: "x"}}
		})},
		"short wait": {bad, step(wait, "")},
		"wait of many chats": {bad, save(func(x *v1.Workflow) {
			x.Target, x.Plan.Result, x.Plan.Steps = nil, toMe, []*v1.WorkflowStep{{Kind: wait, Wait: durationpb.New(time.Hour)}}
		})},
		"times":           {bad, step(repeat, "x")},
		"an empty repeat": {bad, save(func(x *v1.Workflow) { x.Plan.Steps = []*v1.WorkflowStep{{Kind: repeat, Text: "x", Times: 2}} })},
		"messages in a row": {bad, save(func(x *v1.Workflow) {
			x.Plan.Steps = []*v1.WorkflowStep{{Kind: repeat, Text: "x", Times: 2, Steps: []*v1.WorkflowStep{{Kind: message, Text: "x"}}}}
		})},
		"kind of step":      {bad, step(0, "x")},
		"empty step":        {bad, step(v1.StepKind_STEP_KIND_FIND, " ")},
		"address of a step": {bad, step(v1.StepKind_STEP_KIND_WEB, "file:///etc/passwd")},
		"name of workflow":  {bad, save(func(x *v1.Workflow) { x.Name = "" })},
		"interval":          {bad, save(func(x *v1.Workflow) { x.MinInterval = durationpb.New(time.Second) })},
		"window":            {bad, save(func(x *v1.Workflow) { x.WindowEndMinute = 1 })},
		"zone of workflow":  {bad, save(func(x *v1.Workflow) { x.TimeZone = "Local" })},
		"no target":         {bad, save(func(x *v1.Workflow) { x.Target = nil })},
		"unknown team":      {unknown, save(func(x *v1.Workflow) { x.Target = &v1.Workflow_TeamId{TeamId: missing} })},
		"DeleteWorkflow":    {unknown, run1(h.DeleteWorkflow, &v1.DeleteWorkflowRequest{WorkflowId: missing})},

		"empty message":       {bad, send(func(r *v1.SendMessageRequest) { r.Body = " " })},
		"long message":        {bad, send(func(r *v1.SendMessageRequest) { r.Body = strings.Repeat("x", 1<<20) })},
		"many files":          {bad, send(func(r *v1.SendMessageRequest) { r.AttachmentIds = make([]string, 11) })},
		"time to send":        {bad, send(func(r *v1.SendMessageRequest) { r.SendAt = &timestamppb.Timestamp{Seconds: 1, Nanos: -1} })},
		"question of others":  {bad, run1(h.SendTeamMessage, &v1.SendTeamMessageRequest{TeamId: w.team, Body: "x", ReplyTo: w.question})},
		"forward to nobody":   {bad, forward(&v1.ForwardMessageRequest{MessageId: w.question})},
		"forward of many":     {bad, forward(&v1.ForwardMessageRequest{MessageId: w.question, MoreMessageIds: make([]string, 50), Targets: []*v1.ForwardTarget{{TeamId: w.group}}})},
		"star of nothing":     {unknown, run1(h.StarMessage, &v1.StarMessageRequest{MessageId: missing, Starred: true})},
		"edit of nothing":     {unknown, run1(h.EditMessage, &v1.EditMessageRequest{MessageId: missing, Body: "x"})},
		"empty edit":          {bad, run1(h.EditMessage, &v1.EditMessageRequest{MessageId: w.question, Body: " "})},
		"edit of another":     {notNow, run1(h.EditMessage, &v1.EditMessageRequest{MessageId: w.question, Body: "x"})},
		"deletion of nothing": {unknown, run1(h.DeleteMessage, &v1.DeleteMessageRequest{MessageId: missing})},
		"deletion of another": {notNow, run1(h.DeleteMessage, &v1.DeleteMessageRequest{MessageId: w.question, ForEveryone: true})},
		"deletion too early":  {notNow, run1(h.DeleteMessage, &v1.DeleteMessageRequest{MessageId: waiting})},
		"undo of nothing":     {unknown, run1(h.UndoDelete, &v1.UndoDeleteRequest{MessageId: missing})},
		"undo without delete": {notNow, run1(h.UndoDelete, &v1.UndoDeleteRequest{MessageId: w.question})},
		"star too early":      {notNow, run1(h.StarMessage, &v1.StarMessageRequest{MessageId: waiting, Starred: true})},
		"pin of nothing":      {unknown, run1(h.PinMessage, &v1.PinMessageRequest{MessageId: missing, Pinned: true})},
		"receipts of nothing": {unknown, run1(h.ListReceipts, &v1.ListReceiptsRequest{MessageId: missing})},
		"mention in nothing":  {unknown, run1(h.GetMention, &v1.GetMentionRequest{MessageId: missing})},
		"mention of nobody":   {bad, run1(h.GetMention, &v1.GetMentionRequest{MessageId: w.question})},
		"unread of nothing":   {unknown, run1(h.MarkUnread, &v1.MarkUnreadRequest{MessageId: missing})},
		"forward of nothing":  {unknown, forward(&v1.ForwardMessageRequest{MessageId: missing, Targets: []*v1.ForwardTarget{{TeamId: w.group}}})},

		"topic":                     {bad, run1(h.CreateTopic, &v1.CreateTopicRequest{Name: " "})},
		"name of a topic":           {bad, run1(h.RenameTopic, &v1.RenameTopicRequest{TopicId: w.topic, Name: strings.Repeat("x", 101)})},
		"rename of nothing":         {unknown, run1(h.RenameTopic, &v1.RenameTopicRequest{TopicId: missing, Name: "x"})},
		"merge of a topic":          {bad, run1(h.MergeTopics, &v1.MergeTopicsRequest{PersonId: w.sam, TopicId: w.topic, IntoTopicId: w.topic})},
		"topics of no one":          {unknown, run1(h.MergeTopics, &v1.MergeTopicsRequest{PersonId: missing, TopicId: w.topic})},
		"merge of no topic":         {unknown, run1(h.MergeTopics, &v1.MergeTopicsRequest{PersonId: w.sam, TopicId: missing})},
		"merge into what":           {unknown, run1(h.MergeTopics, &v1.MergeTopicsRequest{PersonId: w.sam, TopicId: w.topic, IntoTopicId: missing})},
		"topics of nobody":          {unknown, run1(h.ListPersonTopics, &v1.ListPersonTopicsRequest{PersonId: missing})},
		"sort of nobody":            {unknown, run1(h.SortTopics, &v1.SortTopicsRequest{PersonId: missing})},
		"rule of nobody":            {unknown, run1(h.SetTopicRule, &v1.SetTopicRuleRequest{PersonId: missing, Network: "sms"})},
		"number":                    {bad, run1(h.StartChat, &v1.StartChatRequest{Phone: "0600000001", Network: "sms"})},
		"no number":                 {bad, run1(h.StartChat, &v1.StartChatRequest{Network: "sms"})},
		"email by SMS":              {notNow, run1(h.StartChat, &v1.StartChatRequest{Email: "a@b.example", Network: "sms"})},
		"email":                     {bad, run1(h.StartChat, &v1.StartChatRequest{Email: "bob", Network: "email"})},
		"contacts of what":          {bad, run1(h.ImportContacts, &v1.ImportContactsRequest{Source: 99})},
		"contacts of a long device": {bad, run1(h.ImportContacts, &v1.ImportContactsRequest{Device: strings.Repeat("a", 101)})},
		"many contacts":             {bad, run1(h.ImportContacts, &v1.ImportContactsRequest{Source: v1.ContactSource_CONTACT_SOURCE_ADDED, Contacts: make([]*v1.ImportedContact, 50_001)})},
		"many contact photos":       {bad, run1(h.ImportContactPhotos, &v1.ImportContactPhotosRequest{Photos: make([]*v1.ContactPhoto, 51)})},
		"no photos":                 {bad, run1(h.GetPhotos, &v1.GetPhotosRequest{})},
		"many photos":               {bad, run1(h.GetPhotos, &v1.GetPhotosRequest{PhotoIds: make([]string, 21)})},
		"photos of nobody":          {unknown, run1(h.ListPhotoChoices, &v1.ListPhotoChoicesRequest{PersonId: missing})},
		"a sign in a font":          {bad, set(func(s *v1.Settings) { s.CodeFont = "a\"; color: red" })},
		"font without a name":       {bad, run1(h.AddFont, &v1.AddFontRequest{Data: []byte("OTTO")})},
		"font with a sign":          {bad, run1(h.AddFont, &v1.AddFontRequest{Name: "a/b", Data: []byte("OTTO")})},
		"large font":                {bad, run1(h.AddFont, &v1.AddFontRequest{Name: "Mine", Data: make([]byte, 5<<20+1)})},
		"font of a text":            {bad, run1(h.AddFont, &v1.AddFontRequest{Name: "Mine", Data: []byte("text")})},
		"no font":                   {unknown, run1(h.DeleteFont, &v1.DeleteFontRequest{Name: "Nobody has it"})},
		"photo of nobody":           {unknown, run1(h.SetPhoto, &v1.SetPhotoRequest{PersonId: missing, Photo: &v1.SetPhotoRequest_Initials{Initials: true}})},
		"photo of nowhere":          {unknown, run1(h.SetPhoto, &v1.SetPhotoRequest{PersonId: w.sam, Photo: &v1.SetPhotoRequest_ChoiceId{ChoiceId: missing}})},
		"photo of a text":           {bad, run1(h.SetPhoto, &v1.SetPhotoRequest{PersonId: w.sam, Photo: &v1.SetPhotoRequest_Data{Data: []byte("text")}})},
		"no photo":                  {bad, run1(h.SetPhoto, &v1.SetPhotoRequest{PersonId: w.sam})},
		"contact":                   {bad, run1(h.SaveContact, &v1.SaveContactRequest{})},
		"contact address":           {bad, run1(h.SaveContact, &v1.SaveContactRequest{Contact: contact("Ana", "")})},
		"contact number":            {bad, run1(h.SaveContact, &v1.SaveContactRequest{Contact: contact("Ana", "", "12")})},
		"contact email":             {bad, run1(h.SaveContact, &v1.SaveContactRequest{Contact: contact("Ana", "", "ana@")})},
		"contact name":              {bad, run1(h.SaveContact, &v1.SaveContactRequest{Contact: contact(strings.Repeat("a", 201), "", "+33600000001")})},
		"contact note":              {bad, run1(h.SaveContact, &v1.SaveContactRequest{Contact: &v1.Contact{FirstName: "Ana", Note: strings.Repeat("a", 10_001)}})},
		"contact numbers":           {bad, run1(h.SaveContact, &v1.SaveContactRequest{Contact: contact("Ana", "", make([]string, 101)...)})},
		"contact missing":           {unknown, run1(h.SaveContact, &v1.SaveContactRequest{Contact: &v1.Contact{Id: missing, FirstName: "Ana"}})},
		"contact of nobody":         {unknown, run1(h.SaveContact, &v1.SaveContactRequest{Contact: contact("Ana", "", "+33600000001"), PersonId: missing})},
		"contact to delete":         {unknown, run1(h.DeleteContact, &v1.DeleteContactRequest{ContactId: missing})},
		"number elsewhere":          {notNow, run1(h.StartChat, &v1.StartChatRequest{Phone: "+33600000404", Network: "sms"})},
		"number by Slack":           {notNow, run1(h.StartChat, &v1.StartChatRequest{Phone: "+33600000001", Network: "slack"})},
		"number by fax":             {bad, run1(h.StartChat, &v1.StartChatRequest{Phone: "+33600000001", Network: "fax"})},
		"number from":               {notNow, run1(h.StartChat, &v1.StartChatRequest{Phone: "+33600000001", Network: "sms", AccountId: missing})},
		"merge of one":              {bad, run1(h.MergePersons, &v1.MergePersonsRequest{KeepPersonId: w.sam, MergePersonId: w.sam})},
		"merge of nobody":           {unknown, run1(h.MergePersons, &v1.MergePersonsRequest{KeepPersonId: w.sam, MergePersonId: missing})},
		"merge of two times":        {bad, run1(h.MergePersons, &v1.MergePersonsRequest{KeepPersonId: w.sam, MergePersonId: w.alice, MorePersonIds: []string{w.alice}})},
		"preview of nothing":        {bad, run1(h.PreviewMerge, &v1.PreviewMergeRequest{KeepPersonId: w.sam})},
		"preview of nobody":         {unknown, run1(h.PreviewMerge, &v1.PreviewMergeRequest{KeepPersonId: w.sam, PersonIds: []string{missing}})},
		"suggestions for nobody":    {unknown, run1(h.ListMergeSuggestions, &v1.ListMergeSuggestionsRequest{PersonId: missing})},
		"split of nobody":           {unknown, run1(h.SplitPerson, &v1.SplitPersonRequest{PersonId: missing})},
		"split of nothing":          {unknown, run1(h.SplitPerson, &v1.SplitPersonRequest{PersonId: w.sam, IdentityId: missing})},
		"change of no team":         {unknown, run1(h.ChangeTeam, &v1.ChangeTeamRequest{TeamId: missing})},
		"no change of a group":      {bad, run1(h.ChangeTeam, &v1.ChangeTeamRequest{TeamId: w.group})},
		"no change of a relay":      {bad, run1(h.ChangeTeam, &v1.ChangeTeamRequest{TeamId: w.team})},
		"empty name of a group":     {bad, run1(h.ChangeTeam, &v1.ChangeTeamRequest{TeamId: w.group, Change: &v1.ChangeTeamRequest_Name{Name: " "}})},
		"empty name of a relay":     {bad, run1(h.ChangeTeam, &v1.ChangeTeamRequest{TeamId: w.team, Change: &v1.ChangeTeamRequest_Name{Name: " "}})},
		"new member of nobody":      {unknown, run1(h.ChangeTeam, &v1.ChangeTeamRequest{TeamId: w.team, Change: &v1.ChangeTeamRequest_Add{Add: &v1.TeamMemberInput{PersonId: missing}}})},
		"the same member":           {bad, run1(h.ChangeTeam, &v1.ChangeTeamRequest{TeamId: w.team, Change: &v1.ChangeTeamRequest_Add{Add: &v1.TeamMemberInput{PersonId: w.alice}}})},
		"member on no network":      {notNow, run1(h.ChangeTeam, &v1.ChangeTeamRequest{TeamId: w.group, Change: &v1.ChangeTeamRequest_Add{Add: &v1.TeamMemberInput{PersonId: w.sam}}})},
		"member who is not there":   {bad, run1(h.ChangeTeam, &v1.ChangeTeamRequest{TeamId: w.group, Change: &v1.ChangeTeamRequest_RemoveIdentityId{RemoveIdentityId: missing}})},
		"member who is not there 2": {bad, run1(h.ChangeTeam, &v1.ChangeTeamRequest{TeamId: w.team, Change: &v1.ChangeTeamRequest_RemoveIdentityId{RemoveIdentityId: missing}})},
		"name of a team":            {bad, run1(h.PreviewTeam, &v1.PreviewTeamRequest{})},
		"empty team":                {bad, run1(h.PreviewTeam, &v1.PreviewTeamRequest{Name: "x"})},
		"calls by Slack":            {notNow, run1(h.StartCall, &v1.StartCallRequest{PersonId: w.carolP, Network: "slack"})},
		"call of nobody":            {unknown, run1(h.StartCall, &v1.StartCallRequest{PersonId: missing, Network: "whatsapp"})},
		"no such address":           {unknown, run1(h.StartCall, &v1.StartCallRequest{PersonId: w.sam, Network: "whatsapp", Address: "+33699999999"})},
		"video by SMS":              {notNow, run1(h.StartCall, &v1.StartCallRequest{PersonId: w.sam, Network: "sms", Video: true})},
		"mute of nothing":           {unknown, run1(h.UpdateCall, &v1.UpdateCallRequest{CallId: missing})},
		"unknown call":              {unknown, run1(h.EndCall, &v1.EndCallRequest{CallId: missing})},
		"days":                      {bad, run1(h.ListEvents, &v1.ListEventsRequest{Days: 5000})},
		"calendar":                  {bad, run1(h.AddCalendar, &v1.AddCalendarRequest{Name: "x", Url: "nothing"})},
		"address of model":          {bad, run1(h.SaveModel, &v1.SaveModelRequest{Model: &v1.Model{Name: "x", BaseUrl: "nothing", Model: "x"}})},
		"name of model":             {bad, run1(h.SaveModel, &v1.SaveModelRequest{Model: &v1.Model{Name: "x", BaseUrl: w.URL}})},
		"DeleteModel":               {unknown, run1(h.DeleteModel, &v1.DeleteModelRequest{ModelId: missing})},
		"UseModel":                  {unknown, run1(h.UseModel, &v1.UseModelRequest{ModelId: missing})},
		"DownloadLocalModel":        {connect.CodePermissionDenied, run1(h.DownloadLocalModel, &v1.DownloadLocalModelRequest{LocalModelId: missing})},
		"StopLocalModelDownload":    {connect.CodePermissionDenied, run1(h.StopLocalModelDownload, &v1.StopLocalModelDownloadRequest{})},
		"TestModel":                 {bad, run1(h.TestModel, &v1.TestModelRequest{})},
		"emoji":                     {bad, run1(h.SetReaction, &v1.SetReactionRequest{MessageId: w.question})},
		"other thread":              {bad, run1(h.MarkRead, &v1.MarkReadRequest{Target: &v1.MarkReadRequest_ThreadId{ThreadId: w.groupMessage}, LastMessageId: w.question})},
		"follow an unknown thread":  {unknown, run1(h.FollowThread, &v1.FollowThreadRequest{MessageId: missing})},
		"unknown thread":            {unknown, run1(h.GetThread, &v1.GetThreadRequest{MessageId: missing})},
		"unknown chat":              {unknown, run1(h.GetPersonChat, &v1.GetPersonChatRequest{PersonId: missing})},
		"unknown team chat":         {unknown, run1(h.GetTeamChat, &v1.GetTeamChatRequest{TeamId: missing})},
		"unknown file":              {unknown, run1(h.AskAboutFile, &v1.AskAboutFileRequest{Files: []*v1.FileToRead{{FileId: missing}}, Question: "x"})},
		"no question":               {bad, run1(h.AskAboutFile, &v1.AskAboutFileRequest{})},
		"facts of nobody":           {unknown, run1(h.GetChatFacts, &v1.GetChatFactsRequest{PersonId: missing})},
		"facts of no team":          {unknown, run1(h.GetChatFacts, &v1.GetChatFactsRequest{TeamId: missing})},
		"files of no team":          {unknown, run1(h.ListFiles, &v1.ListFilesRequest{TeamId: missing})},
		"threads of nobody":         {unknown, run1(h.ListThreads, &v1.ListThreadsRequest{PersonId: missing})},
		"search in no team":         {unknown, run1(h.SearchMessages, &v1.SearchMessagesRequest{Query: "x", TeamId: missing})},
		"files of nobody":           {unknown, run1(h.ListFiles, &v1.ListFilesRequest{PersonId: missing})},
		"digest of no period":       {bad, run1(h.GetDigest, &v1.GetDigestRequest{Period: 9})},
		"long search":               {bad, run1(h.SearchMessages, &v1.SearchMessagesRequest{Query: strings.Repeat("x", 5000)})},
		"short passphrase":          {bad, run1(h.SetPassphrase, &v1.SetPassphraseRequest{New: "x"})},
		"no passphrase":             {notNow, run1(h.Unlock, &v1.UnlockRequest{Passphrase: "open sesame"})},
		"DeletePasskey":             {unknown, run1(h.DeletePasskey, &v1.DeletePasskeyRequest{PasskeyId: missing})},
		"account name":              {bad, run1(h.UpdateAccount, &v1.UpdateAccountRequest{AccountId: missing, Name: &long})},
		"timer of nobody":           {bad, run1(h.SetTimer, &v1.SetTimerRequest{Network: "whatsapp"})},
		"timer of SMS":              {notNow, run1(h.SetTimer, &v1.SetTimerRequest{PersonId: w.sam, AccountId: accountOf(t, w.Env, "sms", ""), Network: "sms", Seconds: 86400})},
		"block of nobody":           {bad, run1(h.SetBlocked, &v1.SetBlockedRequest{Network: "whatsapp", Blocked: true})},
		"online of nobody":          {unknown, run1(h.GetPresence, &v1.GetPresenceRequest{PersonId: missing})},
		"profile of what":           {unknown, run1(h.GetProfile, &v1.GetProfileRequest{AccountId: missing})},
		"unknown account":           {unknown, run1(h.UpdateAccount, &v1.UpdateAccountRequest{AccountId: missing})},
		"retry":                     {unknown, run1(h.RetryAccount, &v1.RetryAccountRequest{AccountId: missing})},
		"older of nobody":           {bad, run1(h.LoadOlderMessages, &v1.LoadOlderMessagesRequest{})},
		"older of a team":           {unknown, run1(h.LoadOlderMessages, &v1.LoadOlderMessagesRequest{TeamId: missing})},
		"disconnect":                {notNow, run1(h.DisconnectAccount, &v1.DisconnectAccountRequest{Network: "sms"})},

		"fake message":    {bad, run1(w.Fake.Receive, &v1.ReceiveRequest{Network: "fax", FromAddress: "x"})},
		"no sender":       {bad, run1(w.Fake.Receive, &v1.ReceiveRequest{Network: "sms"})},
		"unknown group":   {bad, run1(w.Fake.Receive, &v1.ReceiveRequest{Network: "slack", FromAddress: "x", GroupId: "x"})},
		"fake group":      {bad, run1(w.Fake.CreateGroup, &v1.CreateGroupRequest{Network: "fax"})},
		"group by SMS":    {bad, run1(w.Fake.CreateGroup, &v1.CreateGroupRequest{Network: "sms"})},
		"fake edit":       {bad, run1(w.Fake.EditReceived, &v1.EditReceivedRequest{})},
		"fake deletion":   {bad, run1(w.Fake.DeleteReceived, &v1.DeleteReceivedRequest{})},
		"fake reaction":   {bad, run1(w.Fake.ReactReceived, &v1.ReactReceivedRequest{})},
		"fake receipt":    {bad, run1(w.Fake.ReadReceived, &v1.ReadReceivedRequest{})},
		"fake timer":      {bad, run1(w.Fake.SetPeerTimer, &v1.SetPeerTimerRequest{})},
		"fake block":      {bad, run1(w.Fake.BlockElsewhere, &v1.BlockElsewhereRequest{})},
		"fake presence":   {bad, run1(w.Fake.SetPresence, &v1.SetPresenceRequest{})},
		"fake typing":     {bad, run1(w.Fake.TypeReceived, &v1.TypeReceivedRequest{})},
		"fake lost call":  {bad, run1(w.Fake.MissCall, &v1.MissCallRequest{})},
		"fake behavior":   {bad, run1(w.Fake.SetBehavior, &v1.SetBehaviorRequest{})},
		"fake call":       {bad, run1(w.Fake.ReceiveCall, &v1.ReceiveCallRequest{})},
		"fake Slack call": {bad, run1(w.Fake.ReceiveCall, &v1.ReceiveCallRequest{Network: "slack", FromAddress: "x"})},
	} {
		t.Run(name, func(t *testing.T) { wantCode(t, x.call(t.Context()), x.code) })
	}
	if n := Must(h.SearchMessages(t.Context(), &v1.SearchMessagesRequest{Query: " "}))(t); len(n.Messages) != 0 {
		t.Errorf("an empty question finds %d messages", len(n.Messages))
	}
}

func TestPasskeyRefusesABadAnswer(t *testing.T) {
	t.Parallel()
	e := Start(t)
	// A passkey needs a name in the address, as in a browser.
	named := strings.Replace(e.URL, "127.0.0.1", "localhost", 1)
	e.TuttiServiceClient = tuttiv1connect.NewTuttiServiceClient(e.HTTP, named)
	Must(e.SetPassphrase(t.Context(), &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	token := Must(e.Unlock(t.Context(), &v1.UnlockRequest{Passphrase: "open sesame"}))(t).Token
	from := func(origin string) context.Context {
		ctx, info := connect.NewClientContext(t.Context())
		info.RequestHeader().Set("Tutti-Unlock", token)
		if origin != "" {
			info.RequestHeader().Set("Origin", origin)
		}
		return ctx
	}
	good := from(named)
	const bad, notNow = connect.CodeInvalidArgument, connect.CodeFailedPrecondition
	_, err := e.StartPasskey(from(""), &v1.StartPasskeyRequest{}) // No browser.
	wantCode(t, err, notNow)
	_, err = e.FinishPasskey(from(""), &v1.FinishPasskeyRequest{Name: "Mac"})
	wantCode(t, err, notNow)
	number := tuttiv1connect.NewTuttiServiceClient(e.HTTP, e.URL)
	_, err = number.StartPasskey(from(e.URL), &v1.StartPasskeyRequest{})
	wantCode(t, err, notNow)
	finish := func(name, session, answer string) error {
		_, err := e.FinishPasskey(good, &v1.FinishPasskeyRequest{Name: name, SessionId: session, AnswerJson: answer})
		return err
	}
	wantCode(t, finish("", "x", "{}"), bad)
	wantCode(t, finish("Mac", "x", "{}"), notNow)
	session := Must(e.StartPasskey(good, &v1.StartPasskeyRequest{}))(t).SessionId
	wantCode(t, finish("Mac", session, "{}"), bad)
	wantCode(t, finish("Mac", session, "{}"), notNow) // One time only.

	// A key that is in the database, and an answer that is not from it.
	if _, err := e.Pool.Exec(t.Context(), `INSERT INTO passkey (id, owner_id, name, credential) SELECT $1, owner_id, 'Old', '{"id": "YQ=="}' FROM settings`, missing); err != nil {
		t.Fatal(err)
	}
	if s := Must(e.StartPasskey(good, &v1.StartPasskeyRequest{}))(t); !strings.Contains(s.OptionsJson, "excludeCredentials") {
		t.Errorf("the device can add the same key again: %s", s.OptionsJson)
	}
	_, err = e.StartPasskeyUnlock(from(""), &v1.StartPasskeyUnlockRequest{})
	wantCode(t, err, notNow)
	unlock := func(session, answer string) error {
		_, err := e.FinishPasskeyUnlock(good, &v1.FinishPasskeyUnlockRequest{SessionId: session, AnswerJson: answer})
		return err
	}
	start := func() string {
		return Must(e.StartPasskeyUnlock(good, &v1.StartPasskeyUnlockRequest{}))(t).SessionId
	}
	wantCode(t, unlock("x", "{}"), notNow)
	wantCode(t, unlock(start(), "{}"), bad)
	client := "eyJ0eXBlIjoid2ViYXV0aG4uZ2V0IiwiY2hhbGxlbmdlIjoieCIsIm9yaWdpbiI6Imh0dHA6Ly94In0"
	data := strings.Repeat("A", 50) // 37 bytes without a check of the person.
	wantCode(t, unlock(start(), `{"id":"YQ","rawId":"YQ","type":"public-key","response":{"clientDataJSON":"`+client+`","authenticatorData":"`+data+`","signature":"YQ"}}`), connect.CodePermissionDenied)

	Must(e.DeletePasskey(good, &v1.DeletePasskeyRequest{PasskeyId: missing}))(t)
	if n := len(Must(e.ListPasskeys(good, &v1.ListPasskeysRequest{}))(t).Passkeys); n != 0 {
		t.Errorf("%d passkeys after the deletion", n)
	}
}

// model is an LLM that gives the answer of the test.
func model(t *testing.T, e *Env, answer *atomic.Value) {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		text := answer.Load().(string)
		if text == "" {
			http.Error(w, "broken", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": text}}}})
	}))
	t.Cleanup(s.Close)
	setLLM(t, e, s.URL, "")
}

func TestStepsOfAWorkflow(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	relay, _, _ := relayTeam(t, e)
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	run := func(plan *v1.WorkflowPlan, team bool) *v1.WorkflowRun {
		t.Helper()
		w := workflow(personOf(t, e, "Alice"), false, "say hi")
		w.Network, w.Plan = "whatsapp", plan
		if team {
			w.Target = &v1.Workflow_TeamId{TeamId: relay.Id}
		}
		id := Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
		if team && id.GetTeamId() != relay.Id {
			t.Errorf("target = %v", id.Target)
		}
		return Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: id.Id}))(t).Run
	}
	steps := func(s ...*v1.WorkflowStep) *v1.WorkflowPlan { return &v1.WorkflowPlan{Steps: s} }
	web := func(path string) *v1.WorkflowPlan {
		return steps(&v1.WorkflowStep{Kind: v1.StepKind_STEP_KIND_WEB, Text: e.URL + path})
	}
	yes := &v1.WorkflowStep{Kind: v1.StepKind_STEP_KIND_CONDITION, Text: "Is it good?"}

	r := run(web("/fake/page"), true)
	if r.Status != v1.RunStatus_RUN_STATUS_WAITING || len(r.Steps) < 2 || !strings.Contains(r.Steps[0].Detail, "Two rooms") {
		t.Errorf("a team with a web page: %v", r)
	}
	if r := run(steps(yes), false); r.Status != v1.RunStatus_RUN_STATUS_WAITING || r.Steps[0].Title != "Wrote the message" {
		t.Errorf("a condition: %v", r)
	}
	if r := run(web("/fake/nothing"), false); r.Status != v1.RunStatus_RUN_STATUS_FAILED {
		t.Errorf("a page that does not exist: %v", r)
	}
	if r := run(steps(&v1.WorkflowStep{Kind: v1.StepKind_STEP_KIND_WEB, Text: "http://127.0.0.1:1/"}), false); r.Status != v1.RunStatus_RUN_STATUS_FAILED {
		t.Errorf("a server that does not answer: %v", r)
	}
	var answer atomic.Value
	answer.Store("")
	model(t, e, &answer)
	for _, kind := range []v1.StepKind{v1.StepKind_STEP_KIND_FIND, v1.StepKind_STEP_KIND_CONDITION, v1.StepKind_STEP_KIND_CALENDAR} {
		if r := run(steps(&v1.WorkflowStep{Kind: kind, Text: "x"}), false); r.Status != v1.RunStatus_RUN_STATUS_FAILED {
			t.Errorf("%v with a broken model: %v", kind, r)
		}
	}

	runs := Must(e.ListRuns(ctx, &v1.ListRunsRequest{}))(t).Runs
	team := 0
	for _, x := range runs {
		if x.GetTeamId() == relay.Id && x.TargetName == relay.Name {
			team++
			sent := len(e.Sent())
			Must(e.ApproveRun(ctx, &v1.ApproveRunRequest{RunId: x.Id, Body: "Yes"}))(t)
			e.Eventually("the message to each member", func() bool { return len(e.Sent()) == sent+len(relay.Members) })
		}
	}
	if team != 1 {
		t.Errorf("%d runs for the team", team)
	}
}

func TestProposalOfTheAssistant(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	relayTeam(t, e)
	var answer atomic.Value
	answer.Store("")
	model(t, e, &answer)
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
	ask := func(text string) *v1.AssistantMessage {
		t.Helper()
		answer.Store(text)
		Must(e.AskAssistant(ctx, &v1.AskAssistantRequest{Body: "Hello"}))(t)
		list := Must(e.ListAssistantMessages(ctx, &v1.ListAssistantMessagesRequest{}))(t).Messages
		return list[len(list)-1]
	}
	for text, want := range map[string]string{
		"":                                 "The model has a problem now.",
		"Look.\n```workflow\nnothing\n```": "the block is not valid",
		"Look.\n```workflow\n{\"person\": \"Nobody\"}\n```": "there is no chat with",
		"Look.\n```workflow\n{\"person\": \"Alice\"}\n```":  "the name and the instructions are required",
	} {
		if m := ask(text); !strings.Contains(m.Body, want) || m.WorkflowId != "" {
			t.Errorf("answer %q = %v", text, m)
		}
	}
	before := len(Must(e.ListWorkflows(ctx, &v1.ListWorkflowsRequest{}))(t).Workflows)
	m := ask("Done.\n```workflow\n{\"person\": \"alice\", \"name\": \"Wait\", \"instructions\": \"ask again\", \"trigger\": \"no_answer\", \"no_answer_hours\": 3}\n```")
	list := Must(e.ListWorkflows(ctx, &v1.ListWorkflowsRequest{}))(t).Workflows
	if m.WorkflowId == "" || len(list) != before+1 || list[before].Enabled || list[before].AutoSend || list[before].Plan.NoAnswerAfter.AsDuration() != 3*time.Hour {
		t.Errorf("proposal = %v, %v", m, list)
	}
	setAssistant(t, e, &v1.AssistantSettings{})
	_, err := e.AskAssistant(ctx, &v1.AskAssistantRequest{Body: "Hello"})
	wantCode(t, err, connect.CodeFailedPrecondition)
}
