package hub

import (
	"context"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// oneChat is a person, or all the teams of a chat.
type oneChat struct {
	personID string
	teamIDs  []string
}

// aboutChat finds a chat that this request can see.
func (h *Hub) aboutChat(ctx context.Context, personID, teamID string) (oneChat, error) {
	ids, err := h.chatIDs(ctx, personID, teamID)
	if teamID == "" {
		return oneChat{personID: personID, teamIDs: []string{}}, err
	}
	return oneChat{teamIDs: ids}, err
}

// onlyChats returns the IDs that a list or a search keeps. No ID keeps all the
// chats.
func (h *Hub) onlyChats(ctx context.Context, personID, teamID string) ([]string, error) {
	if personID == "" && teamID == "" {
		return []string{}, nil
	}
	return h.chatIDs(ctx, personID, teamID)
}

// GetChatFacts implements the API.
func (h *Hub) GetChatFacts(ctx context.Context, r *tuttiv1.GetChatFactsRequest) (*tuttiv1.GetChatFactsResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.GetChatFactsResponse, error) {
		chat, err := h.aboutChat(ctx, r.PersonId, r.TeamId)
		if err != nil {
			return nil, err
		}
		return h.chatFacts(ctx, chat)
	})
}

func (h *Hub) chatFacts(ctx context.Context, chat oneChat) (*tuttiv1.GetChatFactsResponse, error) {
	settings, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	closed, err := h.closed(ctx)
	if err != nil {
		return nil, err
	}
	n, err := h.q.CountChat(ctx, db.CountChatParams{
		OwnerID: h.ownerID, PersonID: chat.personID, TeamIds: chat.teamIDs, Replies: settings.RepliesInChat, Closed: closed.accounts,
	})
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.GetChatFactsResponse{Messages: n.Messages, Files: n.Files, Threads: n.Threads}
	first, err := h.loadMessages(ctx, []string{n.FirstID})
	if err != nil {
		return nil, err
	}
	for _, m := range first {
		res.FirstAt, res.FirstNetwork, res.FirstSender = m.SentAt, m.Network, m.SenderName
	}
	spaces, err := h.q.ListChatSpaces(ctx, db.ListChatSpacesParams{
		OwnerID: h.ownerID, PersonID: chat.personID, TeamIds: chat.teamIDs, Closed: closed.accounts,
	})
	for _, s := range spaces {
		res.Spaces = append(res.Spaces, &tuttiv1.ChatSpace{Network: s.Network, SpaceName: s.Name})
	}
	return res, err
}
