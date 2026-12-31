package hub

import (
	"context"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/store/db"
)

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
		chats, err := h.chatIDs(ctx, r.PersonId, r.TeamId)
		if err != nil {
			return nil, err
		}
		return h.chatFacts(ctx, chats)
	})
}

func (h *Hub) chatFacts(ctx context.Context, chats []string) (*tuttiv1.GetChatFactsResponse, error) {
	settings, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	unseen, err := h.unseen(ctx)
	if err != nil {
		return nil, err
	}
	n, err := h.q.CountChat(ctx, db.CountChatParams{
		OwnerID: h.ownerID, Chats: chats, Replies: settings.RepliesInChat, Quotes: settings.QuotesInChat, HiddenTeams: unseen.list(), Closed: unseen.closed,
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
	networks, err := h.q.ListChatNetworks(ctx, db.ListChatNetworksParams{OwnerID: h.ownerID, Chats: chats, Closed: unseen.closed})
	for _, n := range networks {
		res.Spaces = append(res.Spaces, &tuttiv1.ChatSpace{Network: n.Network, SpaceName: n.SpaceName})
	}
	return res, err
}
