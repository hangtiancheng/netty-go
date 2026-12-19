package ws

import (
	"fmt"
	"sync"

	"github.com/hangtiancheng/netty-go"
)

// newChannelHolder create a new ChannelHolder with initial capacity
func newChannelHolder(capacity int) netty.ChannelHolder {
	return &channelHolder{channels: make(map[int64]netty.Channel, capacity)}
}

type channelHolder struct {
	channels map[int64]netty.Channel
	mutex    sync.Mutex
}

func (c *channelHolder) HandleActive(ctx netty.ActiveContext) {
	if !c.addChannel(ctx.Channel()) {
		return
	}
	ctx.HandleActive()
}

func (c *channelHolder) HandleInactive(ctx netty.InactiveContext, ex netty.Exception) {
	c.delChannel(ctx.Channel())
	ctx.HandleInactive(ex)
}

func (c *channelHolder) CloseAll(err error) {
	c.mutex.Lock()
	channels := c.channels
	c.channels = make(map[int64]netty.Channel, 1024)
	c.mutex.Unlock()

	// close reason
	wse, ok := err.(ClosedError)

	for _, ch := range channels {
		if ok {
			_ = ch.Transport().(wsc).WriteClose(wse.Code, wse.Reason)
		}
		ch.Close(err)
	}
}

func (c *channelHolder) addChannel(ch netty.Channel) bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	// Close may have already delivered the inactive event during startup.
	if !ch.IsActive() {
		return false
	}
	id := ch.ID()
	if _, ok := c.channels[id]; ok {
		panic(fmt.Errorf("duplicate channel: %d", id))
	}
	c.channels[id] = ch
	return true
}

func (c *channelHolder) delChannel(ch netty.Channel) {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	if c.channels[ch.ID()] == ch {
		delete(c.channels, ch.ID())
	}
}
