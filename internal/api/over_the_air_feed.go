package api

import (
	"context"
	"io"
	"log/slog"
	"net/netip"
	"sync"
	"time"
)

type overTheAirStation struct {
	tuner   netip.Addr
	channel string
}

type overTheAirFeeds struct {
	mu     sync.Mutex
	active map[overTheAirStation]*overTheAirFeed
}

type overTheAirFeed struct {
	ready, done chan struct{}
	cancel      context.CancelFunc
	openErr     error
	viewers     map[chan []byte]struct{}
}

type overTheAirViewer struct {
	ctx     context.Context
	chunks  chan []byte
	pending []byte
	release func()
}

func (v *overTheAirViewer) Read(p []byte) (int, error) {
	if err := v.ctx.Err(); err != nil {
		return 0, err
	}
	if len(v.pending) == 0 {
		select {
		case <-v.ctx.Done():
			return 0, v.ctx.Err()
		case data, open := <-v.chunks:
			if !open {
				return 0, io.EOF
			}
			v.pending = data
		}
	}
	n := copy(p, v.pending)
	v.pending = v.pending[n:]
	return n, nil
}

func (h *overTheAirFeeds) subscribe(ctx context.Context, station overTheAirStation, open func(context.Context) (io.ReadCloser, error)) (*overTheAirViewer, error) {
	for ctx.Err() == nil {
		h.mu.Lock()
		feed := h.active[station]
		if feed != nil && len(feed.viewers) == 0 {
			// Wait until the old tuner connection closes before starting another.
			h.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-feed.done:
				continue
			}
		}
		if feed == nil {
			var sourceCtx context.Context
			feed = &overTheAirFeed{
				ready: make(chan struct{}), done: make(chan struct{}),
				viewers: make(map[chan []byte]struct{}),
			}
			sourceCtx, feed.cancel = context.WithCancel(context.Background())
			if h.active == nil {
				h.active = make(map[overTheAirStation]*overTheAirFeed)
			}
			h.active[station] = feed
			go h.run(sourceCtx, station, feed, open)
		}
		// A native console's transcoder can pause input while its video output
		// drains. Give that viewer several seconds of tuner data to catch up.
		chunks := make(chan []byte, 512)
		feed.viewers[chunks] = struct{}{}
		h.mu.Unlock()

		viewer := &overTheAirViewer{ctx: ctx, chunks: chunks, release: func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			if _, exists := feed.viewers[chunks]; exists {
				delete(feed.viewers, chunks)
				close(chunks)
				if len(feed.viewers) == 0 {
					feed.cancel()
				}
			}
		}}
		select {
		case <-ctx.Done():
			viewer.release()
			return nil, ctx.Err()
		case <-feed.ready:
			if feed.openErr != nil {
				viewer.release()
				return nil, feed.openErr
			}
			return viewer, nil
		}
	}
	return nil, ctx.Err()
}

func (h *overTheAirFeeds) run(ctx context.Context, station overTheAirStation, feed *overTheAirFeed, open func(context.Context) (io.ReadCloser, error)) {
	defer func() {
		feed.cancel()
		h.mu.Lock()
		defer h.mu.Unlock()
		for viewer := range feed.viewers {
			close(viewer)
			delete(feed.viewers, viewer)
		}
		delete(h.active, station)
		close(feed.done)
	}()
	body, err := open(ctx)
	feed.openErr = err
	close(feed.ready)
	if err != nil {
		return
	}
	defer body.Close()

	const readTimeout = 15 * time.Second
	watchdog := time.AfterFunc(readTimeout, func() {
		if ctx.Err() == nil {
			slog.Warn("Over The Air tuner stopped sending data", "tuner", station.tuner,
				"channel", station.channel, "timeout", readTimeout)
			feed.cancel()
		}
	})
	defer watchdog.Stop()
	var received int64
	for ctx.Err() == nil {
		// MPEG-TS packets are 188 bytes. A small batch keeps joining viewers
		// close to the live edge without making the source wait on their clocks.
		data := make([]byte, 188*64)
		n, err := io.ReadFull(body, data)
		if n != 0 {
			received += int64(n)
			watchdog.Reset(readTimeout)
			h.mu.Lock()
			for viewer := range feed.viewers {
				select {
				case viewer <- data[:n]:
				default:
					// A stalled viewer cannot hold up the other players.
					slog.Warn("Over The Air viewer fell behind tuner feed", "tuner", station.tuner,
						"channel", station.channel, "buffered_chunks", cap(viewer))
					close(viewer)
					delete(feed.viewers, viewer)
				}
			}
			if len(feed.viewers) == 0 {
				feed.cancel()
			}
			h.mu.Unlock()
		}
		if err != nil {
			if ctx.Err() == nil {
				slog.Warn("Over The Air tuner feed ended", "tuner", station.tuner,
					"channel", station.channel, "bytes", received, "error", err)
			}
			return
		}
	}
}
