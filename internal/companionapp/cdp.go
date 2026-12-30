package companionapp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Real CDP transports: the pieces cmd/companion wires into
// ChromeDeps on Windows. The DevTools endpoint is loopback-only —
// every URL built anywhere in this package points at 127.0.0.1.

// HTTPJSONRequest GETs a loopback DevTools endpoint and decodes
// its JSON object body (10 s timeout, as 0.8.x's httpJsonRequest).
func HTTPJSONRequest(rawURL string) (map[string]any, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(rawURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("DevTools HTTP response did not parse: %w", err)
	}
	return out, nil
}

type gorillaSocket struct {
	conn      *websocket.Conn
	writeMu   sync.Mutex
	onMessage func(string)
	onClose   func()
	closeOnce sync.Once
}

// ConnectWebSocket dials a DevTools WebSocket and starts its read
// pump.
func ConnectWebSocket(url string) (WSSocket, error) {
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		return nil, err
	}
	s := &gorillaSocket{conn: conn}
	go s.pump()
	return s, nil
}

func (s *gorillaSocket) pump() {
	for {
		_, data, err := s.conn.ReadMessage()
		if err != nil {
			s.fireClose()
			return
		}
		if s.onMessage != nil {
			s.onMessage(string(data))
		}
	}
}

func (s *gorillaSocket) fireClose() {
	s.closeOnce.Do(func() {
		if s.onClose != nil {
			s.onClose()
		}
	})
}

func (s *gorillaSocket) Send(text string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.conn.WriteMessage(websocket.TextMessage, []byte(text))
}

func (s *gorillaSocket) OnMessage(fn func(string)) { s.onMessage = fn }
func (s *gorillaSocket) OnClose(fn func())         { s.onClose = fn }

func (s *gorillaSocket) Close() error {
	err := s.conn.Close()
	s.fireClose()
	return err
}
