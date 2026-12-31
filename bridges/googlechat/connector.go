package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Deniel9204/mautrix-googlechat/pkg/gchatmeow"
	pb "github.com/Deniel9204/mautrix-googlechat/pkg/gchatmeow/proto"
	"go.mau.fi/util/variationselector"
	"google.golang.org/protobuf/proto"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
)

type googleChat struct {
	connector.Period
	*client

	me string

	people   sync.Map // The person of each ID.
	chats    sync.Map // The connector.Conversation of each chat.
	direct   sync.Map // The direct chat of each person.
	messages sync.Map // The place of each message.
	arrived  sync.Map // The time of the last change of each chat that the hub has.
}

var (
	_ connector.Connector    = (*googleChat)(nil)
	_ connector.Editor       = (*googleChat)(nil)
	_ connector.GroupEditor  = (*googleChat)(nil)
	_ connector.Photographer = (*googleChat)(nil)
)

func newConnector(me string, c *client) *googleChat { return &googleChat{me: me, client: c} }

func (*googleChat) Network() string { return "googlechat" }

// Capabilities are the same as in bridge.Known.
func (*googleChat) Capabilities() connector.Capabilities { return bridge.Capabilities("googlechat") }

func (*googleChat) PlaceCall(context.Context, string, string) error { return connector.ErrUnsupported }

func (*googleChat) AnswerCall(context.Context, string) error { return connector.ErrUnsupported }

func (*googleChat) EndCall(context.Context, string) error { return connector.ErrUnsupported }

// Google Chat has two kinds of chats: a direct message, also with more than one
// person, and a space.
const directKind, spaceKind = "dm:", "space:"

func chatID(g *pb.GroupId) string {
	id, isDirect, _ := gchatmeow.GroupIDToParts(g)
	switch {
	case id == "":
		return ""
	case isDirect:
		return directKind + id
	}
	return spaceKind + id
}

func groupID(chat string) *pb.GroupId {
	id, isDirect := strings.CutPrefix(chat, directKind)
	return gchatmeow.PartsToGroupID(strings.TrimPrefix(id, spaceKind), isDirect)
}

// place is where a message is. A topic is a thread, and its first message has
// the same ID.
type place struct {
	topic string
	at    int64 // In microseconds, or zero.
}

func topicOf(id *pb.MessageId) string { return id.GetParentId().GetTopicId().GetTopicId() }

// known returns the external ID of a message, and remembers its place. For a
// message in an unknown topic, it returns the ID of a first message.
func (g *googleChat) known(id *pb.MessageId, at int64) string {
	message := id.GetMessageId()
	p := place{topicOf(id), at}
	if old, ok := g.messages.Load(message); ok {
		old := old.(place) //nolint:forcetypeassert // It has only places.
		p = place{cmp.Or(p.topic, old.topic), cmp.Or(at, old.at)}
	}
	if p.topic == "" {
		return message + "/" + message
	}
	g.messages.Store(message, p)
	return p.topic + "/" + message
}

// changed returns the external ID of a message that an event changes. The event
// does not always tell the topic, so Tutti then looks for the message in its
// chat.
func (g *googleChat) changed(ctx context.Context, chat string, id *pb.MessageId) (string, error) {
	if _, ok := g.messages.Load(id.GetMessageId()); !ok && topicOf(id) == "" {
		if _, err := g.newest(ctx, chat); err != nil {
			return "", err
		}
	}
	return g.known(id, 0), nil
}

func messageID(chat, externalID string) *pb.MessageId {
	topic, message, _ := strings.Cut(externalID, "/")
	return &pb.MessageId{MessageId: proto.String(message), ParentId: parentOf(chat, topic)}
}

func parentOf(chat, topic string) *pb.MessageParentId {
	return &pb.MessageParentId{Parent: &pb.MessageParentId_TopicId{TopicId: &pb.TopicId{GroupId: groupID(chat), TopicId: proto.String(topic)}}}
}

// find gets a message again.
func (g *googleChat) find(ctx context.Context, chat, externalID string) (*pb.Message, error) {
	id := messageID(chat, externalID)
	var res pb.ListMessagesResponse
	if err := g.call(ctx, "list_messages", &pb.ListMessagesRequest{ParentId: id.GetParentId(), PageSize: proto.Int32(200)}, &res); err != nil {
		return nil, err
	}
	for _, m := range res.GetMessages() {
		if m.GetId().GetMessageId() == id.GetMessageId() {
			return m, nil
		}
	}
	return nil, errors.New("this message is not on Google Chat now")
}

// sentAt returns the time of a message in microseconds.
func (g *googleChat) sentAt(ctx context.Context, chat, externalID string) (int64, error) {
	_, message, _ := strings.Cut(externalID, "/")
	if p, ok := g.messages.Load(message); ok && p.(place).at > 0 {
		return p.(place).at, nil
	}
	m, err := g.find(ctx, chat, externalID)
	return m.GetCreateTime(), err
}

// person is a user as Google Chat shows them.
type person struct {
	connector.Contact

	photo   string
	refused bool // Google did not answer, so a later request can give the name.
}

func newPerson(u *pb.User) person {
	photo := u.GetAvatarUrl()
	if strings.HasPrefix(photo, "//") {
		photo = "https:" + photo
	}
	return person{Contact: connector.Contact{
		Address: u.GetUserId().GetId(), Name: cmp.Or(u.GetName(), u.GetEmail(), "Google Chat user"), Email: u.GetEmail(),
	}, photo: photo}
}

// peoplePage is how many people one request asks for.
const peoplePage = 100

// persons returns the people of these IDs, in the same order.
func (g *googleChat) persons(ctx context.Context, ids ...string) ([]person, error) {
	var unknown []*pb.MemberId
	for _, id := range ids {
		if _, ok := g.people.Load(id); !ok {
			unknown = append(unknown, gchatmeow.UserMemberID(id))
		}
	}
	for page := range slices.Chunk(unknown, peoplePage) {
		var res pb.GetMembersResponse
		err := g.call(ctx, "get_members", &pb.GetMembersRequest{MemberIds: page}, &res)
		if gone(err) != nil {
			return nil, err
		}
		if err != nil {
			continue
		}
		for _, m := range res.GetMembers() {
			g.people.Store(m.GetUser().GetUserId().GetId(), newPerson(m.GetUser()))
		}
		for _, id := range page { // Google does not show each person.
			g.people.LoadOrStore(id.GetUserId().GetId(), newPerson(&pb.User{UserId: id.GetUserId()}))
		}
	}
	out := make([]person, len(ids))
	for i, id := range ids {
		if p, ok := g.people.Load(id); ok {
			out[i] = p.(person) //nolint:forcetypeassert // It has only persons.
			continue
		}
		out[i] = newPerson(&pb.User{UserId: &pb.UserId{Id: &id}})
		out[i].refused = true
	}
	return out, nil
}

func (g *googleChat) contact(ctx context.Context, id string) (*connector.Contact, error) {
	all, err := g.persons(ctx, id)
	if err != nil {
		return nil, err
	}
	return &all[0].Contact, nil
}

// conversation describes a chat. After a complete answer, it asks Google again
// only when the chat changes.
func (g *googleChat) conversation(ctx context.Context, chat string) (connector.Conversation, error) {
	if c, ok := g.chats.Load(chat); ok {
		return c.(connector.Conversation), nil //nolint:forcetypeassert // It has only conversations.
	}
	out := connector.Conversation{ID: chat}
	var res pb.GetGroupResponse
	err := g.call(ctx, "get_group", &pb.GetGroupRequest{
		GroupId: groupID(chat), IncludeInviteDms: proto.Bool(true),
		FetchOptions: []pb.GetGroupRequest_FetchOptions{pb.GetGroupRequest_MEMBERS, pb.GetGroupRequest_INCLUDE_DYNAMIC_GROUP_NAME},
	}, &res)
	if err != nil {
		return out, err
	}
	var ids []string
	for _, m := range res.GetMemberships() {
		if id := m.GetId().GetMemberId().GetUserId().GetId(); id != "" && id != g.me && m.GetMembershipState() != pb.MembershipState_MEMBER_NOT_A_MEMBER {
			ids = append(ids, id)
		}
	}
	all, err := g.persons(ctx, ids...)
	if err != nil {
		return out, err
	}
	var names []string
	for _, p := range all {
		out.Members = append(out.Members, p.Contact)
		names = append(names, p.Name)
	}
	if strings.HasPrefix(chat, directKind) && len(all) == 1 {
		out.Peer, out.Members = &out.Members[0], nil
		g.direct.Store(out.Peer.Address, chat)
	} else {
		x := res.GetGroup()
		out.Title = cmp.Or(x.GetName(), x.GetNameUsers().GetGroupName(), strings.Join(names, ", "), "Google Chat group")
	}
	if !slices.ContainsFunc(all, func(p person) bool { return p.refused }) {
		g.chats.Store(chat, out)
	}
	return out, nil
}

// OpenDirect implements connector.Connector. Two persons have one direct chat
// only, so Google gives the one that exists.
func (g *googleChat) OpenDirect(ctx context.Context, address string) (string, error) {
	if chat, ok := g.direct.Load(address); ok {
		return chat.(string), nil //nolint:forcetypeassert // It has only IDs.
	}
	var res pb.CreateDmResponse
	if err := g.call(ctx, "create_dm", &pb.CreateDmRequest{Members: []*pb.UserId{{Id: proto.String(address)}}}, &res); err != nil {
		return "", explain(err)
	}
	chat := chatID(res.GetDm().GetGroupId())
	if chat == "" {
		return "", errors.New("no chat with this person opens on Google Chat")
	}
	g.direct.Store(address, chat)
	return chat, nil
}

// refPrefix marks the messages of Tutti, because each message has the ID of the
// program that wrote it.
const refPrefix = "tutti/"

// Send implements connector.Connector. An answer to a message of a thread stays
// in this thread. The others start a topic, as the page of Google Chat does.
func (g *googleChat) Send(ctx context.Context, m connector.Outgoing) (string, error) {
	text, notes, err := g.write(ctx, m.Body, m.Mentions)
	if err != nil {
		return "", err
	}
	info := &pb.MessageInfo{AcceptFormatAnnotations: proto.Bool(true)}
	topic, question, _ := strings.Cut(m.ReplyTo, "/")
	if m.ReplyTo != "" {
		at, err := g.sentAt(ctx, m.ConversationID, m.ReplyTo)
		if err != nil {
			return "", err
		}
		info.ReplyTo = &pb.SendReplyTarget{Id: messageID(m.ConversationID, m.ReplyTo), CreateTime: proto.Int64(at)}
	}
	for _, f := range m.Files {
		id, _, _ := gchatmeow.GroupIDToParts(groupID(m.ConversationID))
		u, err := g.upload(ctx, id, f)
		if err != nil {
			return "", err
		}
		notes = append(notes, &pb.Annotation{
			Type: pb.AnnotationType_UPLOAD_METADATA.Enum(), ChipRenderType: pb.Annotation_RENDER.Enum(), Metadata: &pb.Annotation_UploadMetadata{UploadMetadata: u},
		})
	}
	ref := proto.String(refPrefix + m.Ref)
	if topic != question {
		var res pb.CreateMessageResponse
		err := g.call(ctx, "create_message", &pb.CreateMessageRequest{
			ParentId: parentOf(m.ConversationID, topic), LocalId: ref, TextBody: proto.String(text), Annotations: notes, MessageInfo: info,
		}, &res)
		return g.sent(err, res.GetMessage().GetId(), res.GetMessage().GetCreateTime())
	}
	var res pb.CreateTopicResponse
	err = g.call(ctx, "create_topic", &pb.CreateTopicRequest{
		GroupId: groupID(m.ConversationID), LocalId: ref, TextBody: proto.String(text), Annotations: notes, MessageInfo: info, HistoryV2: proto.Bool(true),
	}, &res)
	first := res.GetTopic().GetId().GetTopicId()
	return g.sent(err, messageID(m.ConversationID, first+"/"+first), res.GetTopic().GetCreateTimeUsec())
}

// sent returns the external ID of a new message.
func (g *googleChat) sent(err error, id *pb.MessageId, at int64) (string, error) {
	if err != nil {
		return "", explain(err)
	}
	if id.GetMessageId() == "" {
		return "", errLost
	}
	return g.known(id, at), nil
}

var errLost = errors.New("no answer tells if the message left: look at Google Chat before you send it again")

// explain separates a request that Google refused from a lost answer.
func explain(err error) error {
	var r *refused
	switch {
	case errors.Is(err, connector.ErrLogin):
		return err
	case errors.As(err, &r) && r.status < http.StatusInternalServerError:
		return fmt.Errorf("the server of Google Chat does not permit this: %w", err)
	}
	return fmt.Errorf("%w (%w)", errLost, err)
}

// write returns a text for Google Chat, with the names that Google has.
func (g *googleChat) write(ctx context.Context, body string, mentions []connector.Mention) (string, []*pb.Annotation, error) {
	names := map[string]string{}
	for _, m := range mentions {
		if m.Address == "" {
			continue
		}
		who, err := g.contact(ctx, m.Address)
		if err != nil {
			return "", nil, err
		}
		names[m.Address] = who.Name
	}
	text, notes := writeText(body, mentions, names)
	return text, notes, nil
}

// Edit implements connector.Editor. Google removes the files that the new text
// does not have, so it gets them again.
func (g *googleChat) Edit(ctx context.Context, e connector.Edit) error {
	text, notes, err := g.write(ctx, e.Body, e.Mentions)
	if err != nil {
		return err
	}
	old, err := g.find(ctx, e.ConversationID, e.ExternalID)
	if err != nil {
		return err
	}
	for _, a := range old.GetAnnotations() {
		if a.GetUploadMetadata() != nil {
			notes = append(notes, a)
		}
	}
	return g.call(ctx, "edit_message", &pb.EditMessageRequest{
		MessageId: messageID(e.ConversationID, e.ExternalID), TextBody: proto.String(text), Annotations: notes,
		MessageInfo: &pb.MessageInfo{AcceptFormatAnnotations: proto.Bool(true)},
	}, &pb.EditMessageResponse{})
}

// Delete implements connector.Editor.
func (g *googleChat) Delete(ctx context.Context, chat, externalID string) error {
	err := g.call(ctx, "delete_message", &pb.DeleteMessageRequest{MessageId: messageID(chat, externalID)}, &pb.DeleteMessageResponse{})
	if is(err, http.StatusNotFound) {
		return nil
	}
	return err
}

// React implements connector.Connector. Google does not know an emoji with the
// mark for its colored form.
func (g *googleChat) React(ctx context.Context, r connector.Reaction) error {
	kind := pb.UpdateReactionRequest_ADD
	if r.Remove {
		kind = pb.UpdateReactionRequest_REMOVE
	}
	return g.call(ctx, "update_reaction", &pb.UpdateReactionRequest{
		MessageId: messageID(r.ConversationID, r.ExternalID), Type: kind.Enum(),
		Emoji: &pb.Emoji{Content: &pb.Emoji_Unicode{Unicode: variationselector.Remove(r.Emoji)}},
	}, &pb.UpdateReactionResponse{})
}

// MarkRead implements connector.Connector.
func (g *googleChat) MarkRead(ctx context.Context, chat, externalID string) error {
	at, err := g.sentAt(ctx, chat, externalID)
	if err != nil {
		return err
	}
	return g.call(ctx, "mark_group_readstate", &pb.MarkGroupReadstateRequest{Id: groupID(chat), LastReadTime: proto.Int64(at)}, &pb.MarkGroupReadstateResponse{})
}

// Typing implements connector.Connector.
func (g *googleChat) Typing(ctx context.Context, chat string) error {
	return g.call(ctx, "set_typing_state", &pb.SetTypingStateRequest{
		State: pb.TypingState_TYPING.Enum(), Context: &pb.TypingContext{Context: &pb.TypingContext_GroupId{GroupId: groupID(chat)}},
	}, &pb.SetTypingStateResponse{})
}

// Download implements connector.Connector.
func (g *googleChat) Download(ctx context.Context, remote string) ([]byte, error) {
	data, err := g.download(ctx, remote)
	if err != nil {
		return nil, fmt.Errorf("the server of Google Chat does not give the file: %w", err)
	}
	return data, nil
}

// Photo implements connector.Photographer. The address of a photo changes with
// the photo.
func (g *googleChat) Photo(ctx context.Context, r connector.PhotoRequest) (connector.Photo, error) {
	if r.Address == "" {
		return connector.Photo{}, nil
	}
	all, err := g.persons(ctx, r.Address)
	if err != nil {
		return connector.Photo{}, err
	}
	u, err := url.Parse(all[0].photo)
	if err != nil || u.Path == "" {
		return connector.Photo{}, nil //nolint:nilerr // A person without a photo.
	}
	p := connector.Photo{Version: u.Path}
	if p.Version != r.Version {
		p.Data, err = g.download(ctx, all[0].photo)
	}
	return p, err
}

// CreateGroup makes a space, and then invites the people.
func (g *googleChat) CreateGroup(ctx context.Context, title string, addresses []string) (string, error) {
	var res pb.CreateGroupResponse
	err := g.call(ctx, "create_group", &pb.CreateGroupRequest{
		CreationInfo: &pb.CreateGroupRequest_Space{Space: &pb.SpaceCreationInfo{
			Name: proto.String(title), AttributeCheckerGroupType: pb.SharedAttributeCheckerGroupType_FLAT_ROOM.Enum(),
		}},
		LocalId: proto.String(fmt.Sprintf("%011x", time.Now().UnixMilli())), ShouldFindExistingSpace: proto.Bool(false),
	}, &res)
	if err != nil {
		return "", explain(err)
	}
	chat := chatID(res.GetGroup().GetGroupId())
	if chat == "" {
		return "", errLost
	}
	if err := g.invite(ctx, chat, addresses...); err != nil {
		return "", fmt.Errorf("the space is on Google Chat, but without the people: %w", err)
	}
	return chat, nil
}

func (g *googleChat) invite(ctx context.Context, chat string, addresses ...string) error {
	var all []*pb.InviteeMemberInfo
	for _, a := range addresses {
		all = append(all, gchatmeow.UserInviteeMemberInfo(a))
	}
	return g.call(ctx, "create_membership", &pb.CreateMembershipRequest{GroupId: groupID(chat), InviteeMemberInfos: all}, &pb.CreateMembershipResponse{})
}

// ChangeGroup implements connector.GroupEditor. The people of a direct message
// do not change.
func (g *googleChat) ChangeGroup(ctx context.Context, x connector.GroupChange) error {
	space, isSpace := strings.CutPrefix(x.ConversationID, spaceKind)
	if !isSpace {
		return errors.New("this is a direct message with many people, and Google Chat changes only a space")
	}
	defer g.chats.Delete(x.ConversationID)
	switch {
	case x.Rename != "":
		return g.call(ctx, "update_group", &pb.UpdateGroupRequest{
			SpaceId: gchatmeow.SpaceID(space), Name: proto.String(x.Rename), UpdateMasks: []pb.UpdateGroupRequest_UpdateMask{pb.UpdateGroupRequest_NAME},
		}, &pb.UpdateGroupResponse{})
	case x.Add != "":
		return g.invite(ctx, x.ConversationID, x.Add)
	}
	who := x.Remove
	if x.Leave {
		who = g.me
	}
	return g.call(ctx, "remove_memberships", &pb.RemoveMembershipsRequest{
		GroupId: groupID(x.ConversationID), MemberIds: []*pb.MemberId{gchatmeow.UserMemberID(who)}, MembershipState: pb.MembershipState_MEMBER_INVITED.Enum(),
	}, &pb.RemoveMembershipsResponse{})
}
