package hub

import (
	"archive/zip"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// serveExport writes a ZIP file with all the data that the user can see now.
// A hidden chat is in the file only when it is unlocked. No key and no
// password is in the file.
func (h *Hub) serveExport(w http.ResponseWriter, r *http.Request) {
	ctx := context.WithValue(r.Context(), tokenKey{}, r.Header.Get(UnlockHeader))
	ctx = everywhere(ctx)
	unseen, err := h.unseen(ctx)
	if err != nil {
		httpError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="tutti-`+time.Now().Format("2006-01-02")+`.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	z := zip.NewWriter(w)
	if err := h.export(ctx, z, unseen); err != nil {
		// The answer started already. A cut connection tells the client that
		// the file is not complete.
		slog.Error("export", "error", err)
		panic(http.ErrAbortHandler)
	}
}

func (h *Hub) export(ctx context.Context, z *zip.Writer, unseen unseen) error {
	settings, err := h.GetSettings(ctx, &tuttiv1.GetSettingsRequest{})
	if err != nil {
		return err
	}
	chats, err := h.ListChats(ctx, &tuttiv1.ListChatsRequest{})
	if err != nil {
		return err
	}
	workflows, err := h.ListWorkflows(ctx, &tuttiv1.ListWorkflowsRequest{})
	if err != nil {
		return err
	}
	people, err := h.ListContacts(ctx, &tuttiv1.ListContactsRequest{})
	if err != nil {
		return err
	}
	for name, m := range map[string]proto.Message{
		"settings.json": settings.Settings, "chats.json": chats, "workflows.json": workflows, "contacts.json": people,
	} {
		text, err := protojson.MarshalOptions{Multiline: true}.Marshal(m)
		if err != nil {
			return err
		}
		if err := writeZip(z, name, text); err != nil {
			return err
		}
	}
	files, err := h.exportMessages(ctx, z, unseen)
	if err != nil {
		return err
	}
	for _, f := range files {
		a, err := h.q.GetAttachment(ctx, db.GetAttachmentParams{OwnerID: h.ownerID, ID: f})
		if err != nil {
			return err
		}
		if a.BlobID == nil {
			continue // Tutti never downloaded this file. messages.json has its name.
		}
		data, err := h.q.GetBlob(ctx, *a.BlobID)
		if err != nil {
			return err
		}
		if err := writeZip(z, "files/"+a.ID+"/"+a.Name, data); err != nil {
			return err
		}
	}
	return z.Close()
}

func writeZip(z *zip.Writer, name string, data []byte) error {
	f, err := z.Create(name)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return err
}

// exportMessages writes messages.json in parts, and returns the files.
func (h *Hub) exportMessages(ctx context.Context, z *zip.Writer, unseen unseen) (files []string, err error) {
	out, err := z.Create("messages.json")
	if err != nil {
		return nil, err
	}
	after, separator := "", "[\n"
	for {
		rows, err := h.q.ListExportMessages(ctx, db.ListExportMessagesParams{OwnerID: h.ownerID, AfterID: after, Hidden: unseen.list(), Closed: unseen.closed})
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			break
		}
		persons, ids := map[string]string{}, make([]string, len(rows))
		for i, r := range rows {
			persons[r.ID], ids[i], after = r.PersonID, r.ID, r.ID
		}
		messages, err := h.loadMessages(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, m := range messages {
			text, err := protojson.Marshal(m)
			if err != nil {
				return nil, err
			}
			line, err := json.Marshal(map[string]any{"personId": persons[m.Id], "message": json.RawMessage(text)})
			if err != nil {
				return nil, err
			}
			if _, err := io.WriteString(out, separator+string(line)); err != nil {
				return nil, err
			}
			separator = ",\n"
			for _, a := range m.Attachments {
				files = append(files, a.Id)
			}
		}
	}
	if separator == "[\n" {
		_, err = io.WriteString(out, "[]\n")
		return files, err
	}
	_, err = io.WriteString(out, "\n]\n")
	return files, err
}
