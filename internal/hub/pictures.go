package hub

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"connectrpc.com/connect"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
)

var errNoDevice = errors.New("no other device with this picture is online")

const (
	maxPicture  = 8 << 20
	maxWaiting  = 100
	pictureWait = 25 * time.Second
)

// pictures passes the pictures of the user from one device to a different
// device. It holds the devices that wait, and never a picture.
type pictures struct {
	mu      sync.Mutex
	waiting map[chan []byte]string
}

// wait adds a device that wants a picture. False means that too many wait.
func (p *pictures) wait(id string) (chan []byte, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.waiting) >= maxWaiting {
		return nil, false
	}
	if p.waiting == nil {
		p.waiting = map[chan []byte]string{}
	}
	ch := make(chan []byte, 1)
	p.waiting[ch] = id
	return ch, true
}

func (p *pictures) stop(ch chan []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.waiting, ch)
}

// give answers all the devices that want the picture.
func (p *pictures) give(id string, data []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for ch, wanted := range p.waiting {
		if wanted == id {
			ch <- data // The channel has one place, and gets one picture.
			delete(p.waiting, ch)
		}
	}
}

// wanted returns the pictures that a device waits for.
func (p *pictures) wanted() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	seen := map[string]bool{}
	var ids []string
	for _, id := range p.waiting {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

// GetPicture implements the API.
func (h *Hub) GetPicture(ctx context.Context, r *tuttiv1.GetPictureRequest) (*tuttiv1.GetPictureResponse, error) {
	if !pictureID.MatchString(r.PictureId) {
		return nil, invalid("the picture has a wrong ID")
	}
	ch, ok := h.pictures.wait(r.PictureId)
	if !ok {
		return nil, precondition("too many devices wait for a picture")
	}
	defer h.pictures.stop(ch)
	h.bus.publish(&tuttiv1.SubscribeResponse{PictureWanted: r.PictureId})
	timer := time.NewTimer(pictureWait)
	defer timer.Stop()
	select {
	case data := <-ch:
		return &tuttiv1.GetPictureResponse{Data: data}, nil
	case <-timer.C:
		return nil, connect.NewError(connect.CodeNotFound, errNoDevice)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// GivePicture implements the API.
func (h *Hub) GivePicture(_ context.Context, r *tuttiv1.GivePictureRequest) (*tuttiv1.GivePictureResponse, error) {
	if len(r.Data) > maxPicture {
		return nil, invalid("the picture is larger than 8 MB")
	}
	switch http.DetectContentType(r.Data) {
	case "image/png", "image/jpeg", "image/webp":
	default:
		return nil, invalid("this is not a PNG, JPEG, or WebP picture")
	}
	h.pictures.give(r.PictureId, r.Data)
	return &tuttiv1.GivePictureResponse{}, nil
}
