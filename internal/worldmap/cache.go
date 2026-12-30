package worldmap

import (
	"container/list"
	"sync"
	"time"
)

const (
	// keep is the time that OpenStreetMap asks for.
	keep = 7 * 24 * time.Hour
	// maxCache is the memory for all the answers.
	maxCache = 48 << 20
)

// cache keeps the answers in memory only. On a disk, the pictures of the map
// would tell where the users were.
type cache struct {
	mu    sync.Mutex
	lines map[string]*list.Element
	order list.List // The last use first.
	size  int
}

type line struct {
	address string
	data    []byte
	at      time.Time
}

func (c *cache) get(address string, now time.Time) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.lines[address]
	if e == nil {
		return nil
	}
	l := e.Value.(line)
	if now.Sub(l.at) > keep {
		c.drop(e)
		return nil
	}
	c.order.MoveToFront(e)
	return l.data
}

func (c *cache) add(address string, data []byte, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lines == nil {
		c.lines = map[string]*list.Element{}
	}
	if old := c.lines[address]; old != nil {
		c.drop(old)
	}
	c.lines[address] = c.order.PushFront(line{address, data, now})
	for c.size += len(data); c.size > maxCache; {
		c.drop(c.order.Back())
	}
}

func (c *cache) drop(e *list.Element) {
	l := c.order.Remove(e).(line)
	delete(c.lines, l.address)
	c.size -= len(l.data)
}
