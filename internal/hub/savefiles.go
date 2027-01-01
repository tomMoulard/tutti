package hub

import (
	"context"
	"slices"
	"time"

	"connectrpc.com/connect"
	"github.com/riverqueue/river"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const (
	// newAge is the age of a message whose files arrive by themselves. After a
	// login, a network gives many older messages. A download of all their files
	// is much work for it.
	newAge = 48 * time.Hour
	// fileQueue is apart, so that slow downloads never stop the other jobs.
	fileQueue = "files"
	// fileTries is the number of downloads of one file, in about 6 minutes.
	fileTries = 5
	// rollDays is the time in which a phone gets a photo for its photos.
	rollDays = 7
	// maxRollDays is the longest delay of the user before that time.
	maxRollDays = 30
)

type fileArgs struct {
	FileID string `json:"file_id"`
}

func (fileArgs) Kind() string { return "file" }

type fileWorker struct {
	river.WorkerDefaults[fileArgs]
	hub *Hub
}

// Work gets a file from its network. The hub keeps it, as when the user opens it.
func (w *fileWorker) Work(ctx context.Context, job *river.Job[fileArgs]) error {
	_, err := w.hub.fileData(ctx, job.Args.FileID)
	if connect.CodeOf(err) == connect.CodeNotFound {
		return nil // The message is gone.
	}
	return err
}

// fileRules has the options that decide about the files of a message. A nil
// value says no to each file.
type fileRules struct {
	options *tuttiv1.Settings
	flags   map[string]db.ChatFlag
	hidden  map[string]bool
}

func (h *Hub) fileRules(ctx context.Context) (*fileRules, error) {
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	flags, err := h.chatFlags(ctx)
	if err != nil {
		return nil, err
	}
	hidden, err := h.allHidden(ctx)
	if err != nil {
		return nil, err
	}
	// A new group with the same people is the same chat, so it has its options.
	dir, err := h.loadTeams(ctx)
	if err != nil {
		return nil, err
	}
	for _, chat := range dir.chats {
		for _, id := range chat {
			flags[id] = flags[chat[0]]
		}
	}
	return &fileRules{options: s, flags: flags, hidden: hidden}, nil
}

// get tells if the hub gets a file by itself. The chat is a person or a team.
func (r *fileRules) get(network, chatID string, f connector.File) bool {
	// The network gives a small file together with its message. Tutti never keeps
	// a file that opens one time.
	if r == nil || f.Data != nil || f.Once {
		return false
	}
	mediaType := cleanType(f.MediaType, f.Name)
	// Some networks remove a photo before the end of the delay.
	if r.options.CameraRollAfterDays > 0 && slices.Contains(core.CameraTypes, mediaType) && r.roll(network, chatID) {
		return true
	}
	chat, err := readChatOptions(r.flags[chatID])
	return err == nil && core.SavesFile(mediaType, f.Size, core.SaveFiles(r.options.SaveFiles),
		core.SaveFiles(r.options.NetworkRules[network].GetSaveFiles()), core.SaveFiles(chat.SaveFiles))
}

// roll tells if a photo of a chat goes to the photos of a phone.
func (r *fileRules) roll(network, chatID string) bool {
	if r == nil {
		return false
	}
	chat, err := readChatOptions(r.flags[chatID])
	if err != nil {
		return false
	}
	roll := core.Roll{Settings: r.options.CameraRoll, Chat: chat.CameraRoll, Hidden: r.hidden[chatID], Open: r.options.HiddenCameraRoll}
	if rule := r.options.NetworkRules[network]; rule != nil {
		roll.Network = rule.CameraRoll
	}
	return roll.Saves(network)
}

// joinFiles adds the choices of a chat to the ones of the chat that it joins.
// The hub gets the most files of the two, and a chat that keeps its photos in
// Tutti still does so.
func joinFiles(to, from *tuttiv1.ChatOptions) {
	to.SaveFiles = max(to.SaveFiles, from.SaveFiles)
	if to.CameraRoll == nil || from.CameraRoll != nil && !*from.CameraRoll {
		to.CameraRoll = from.CameraRoll
	}
}

// ListCameraRoll implements the API.
func (h *Hub) ListCameraRoll(ctx context.Context, req *tuttiv1.ListCameraRollRequest) (*tuttiv1.ListCameraRollResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.ListCameraRollResponse, error) {
		rules, err := h.fileRules(ctx)
		if err != nil {
			return nil, err
		}
		unseen, err := h.unseen(ctx)
		if err != nil {
			return nil, err
		}
		now := time.Now()
		ready := now.AddDate(0, 0, -int(rules.options.CameraRollAfterDays))
		days := rollDays
		if req.LongMemory {
			// The same for each delay, so a shorter one loses no photo that waits.
			days += maxRollDays
		}
		rows, err := h.q.ListNewPhotos(ctx, db.ListNewPhotosParams{OwnerID: h.ownerID, After: now.AddDate(0, 0, -days), MediaTypes: core.CameraTypes, Closed: unseen.closed})
		if err != nil {
			return nil, err
		}
		res := &tuttiv1.ListCameraRollResponse{}
		for _, r := range rows {
			if unseen.chats[r.ChatID] || r.CreatedAt.After(ready) {
				continue
			}
			res.Photos = append(res.Photos, &tuttiv1.CameraRollPhoto{
				AttachmentId: r.ID, Name: r.Name, MediaType: r.MediaType, ReceivedAt: timestamppb.New(r.CreatedAt),
				Save: r.CameraRoll && rules.roll(r.Network, r.ChatID),
			})
		}
		return res, nil
	})
}
