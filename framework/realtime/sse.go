package realtime

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

var sseDroppedTotal atomic.Int64

// SSEDroppedCount returns the total number of SSE messages dropped due to slow clients.
func SSEDroppedCount() int64 {
	return sseDroppedTotal.Load()
}

type sseClient struct {
	id      string
	msgChan chan Message
	mu      sync.Mutex
	closed  bool
	dropped atomic.Int64
}

func newSSEClient() *sseClient {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return &sseClient{
		id:      hex.EncodeToString(b),
		msgChan: make(chan Message, 64),
	}
}

func (c *sseClient) ID() string {
	return c.id
}

func (c *sseClient) Send(msg Message) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	select {
	case c.msgChan <- msg:
	default:
		c.dropped.Add(1)
		sseDroppedTotal.Add(1)
	}
	return nil
}

func (c *sseClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		c.closed = true
		close(c.msgChan)
	}
	return nil
}

// SSEHandler returns a standard http.HandlerFunc that streams real-time Server-Sent Events from the Hub.
func SSEHandler(hub Hub, channel string, heartbeatInterval ...time.Duration) http.HandlerFunc {
	hbDuration := 15 * time.Second
	if len(heartbeatInterval) > 0 && heartbeatInterval[0] > 0 {
		hbDuration = heartbeatInterval[0]
	}

	return func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "realtime: streaming unsupported", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		flusher.Flush()

		client := newSSEClient()
		unsub, err := hub.Subscribe(r.Context(), channel, client)
		if err != nil {
			return
		}
		defer unsub()
		defer func() { _ = client.Close() }()

		writeMsg := func(msg Message) {
			dataBytes, err := json.Marshal(msg.Data)
			if err != nil {
				return
			}
			if msg.ID != "" {
				_, _ = fmt.Fprintf(w, "id: %s\n", msg.ID)
			}
			if msg.Event != "" {
				_, _ = fmt.Fprintf(w, "event: %s\n", msg.Event)
			}
			_, _ = fmt.Fprintf(w, "data: %s\n\n", string(dataBytes))
			flusher.Flush()
		}

		if lastID := r.Header.Get("Last-Event-ID"); lastID != "" {
			if rp, ok := hub.(ReplayProvider); ok {
				for _, msg := range rp.ReplaySince(channel, lastID) {
					writeMsg(msg)
				}
			}
		}

		ticker := time.NewTicker(hbDuration)
		defer ticker.Stop()

		for {
			select {
			case <-r.Context().Done():
				return
			case <-ticker.C:
				_, _ = fmt.Fprint(w, ": keep-alive\n\n")
				flusher.Flush()
			case msg, ok := <-client.msgChan:
				if !ok {
					return
				}
				writeMsg(msg)
			}
		}
	}
}

// NewHTTP2Server constructs a net/http Server with HTTP/1.1, HTTP/2, and unencrypted HTTP/2 (h2c) enabled
// for dedicated real-time SSE/streaming traffic.
func NewHTTP2Server(addr string, handler http.Handler) *http.Server {
	p := new(http.Protocols)
	p.SetHTTP1(true)
	p.SetHTTP2(true)
	p.SetUnencryptedHTTP2(true)
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		Protocols:         p,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
}
