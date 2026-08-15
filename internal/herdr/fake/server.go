// Package fake provides an in-process Herdr Unix-socket server for tests. It
// dispatches JSON Lines requests to a Handler and can delay, error, stream
// events, or drop connections to exercise client behavior.
package fake

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/kowloonzh/agenthub/internal/herdr"
)

// Request is a decoded request line.
type Request struct {
	ID     string          `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

// Response controls how the server replies to a request.
type Response struct {
	// Result is marshaled into the "result" field (set to produce success).
	Result any
	// Error is marshaled into the "error" field (set to produce an error).
	Error *herdr.Error
	// Delay holds the response before writing (for out-of-order tests).
	Delay time.Duration
	// Events are raw JSON Lines event records written after the response.
	Events []string
	// Close closes the connection instead of writing a response.
	Close bool
}

// Handler produces a response for each request.
type Handler func(req Request) Response

// Server is a fake Herdr socket server.
type Server struct {
	path    string
	handler Handler

	mu     sync.Mutex
	ln     net.Listener
	conns  map[net.Conn]struct{}
	closed bool
	wg     sync.WaitGroup
}

// New creates a server on a fresh socket path without listening yet.
func New(handler Handler) (*Server, error) {
	dir, err := os.MkdirTemp("", "agenthub-fake-")
	if err != nil {
		return nil, err
	}
	return &Server{
		path:    filepath.Join(dir, "herdr.sock"),
		handler: handler,
		conns:   make(map[net.Conn]struct{}),
	}, nil
}

// Start begins listening and accepting connections.
func (s *Server) Start() error {
	ln, err := net.Listen("unix", s.path)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.ln = ln
	s.mu.Unlock()
	s.wg.Add(1)
	go s.acceptLoop()
	return nil
}

// Path returns the socket path to connect to.
func (s *Server) Path() string { return s.path }

func (s *Server) acceptLoop() {
	defer s.wg.Done()
	for {
		nc, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.conns[nc] = struct{}{}
		s.mu.Unlock()
		s.wg.Add(1)
		go s.handleConn(nc)
	}
}

func (s *Server) handleConn(nc net.Conn) {
	defer s.wg.Done()
	defer func() {
		nc.Close()
		s.mu.Lock()
		delete(s.conns, nc)
		s.mu.Unlock()
	}()

	// The real Herdr server is connection-per-request: read one request, write
	// one response, then close (except subscriptions, which stream).
	scanner := bufio.NewScanner(nc)
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
	if !scanner.Scan() {
		return
	}
	var req Request
	if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
		return
	}

	resp := s.handler(req)
	if resp.Delay > 0 {
		time.Sleep(resp.Delay)
	}
	if resp.Close {
		return
	}
	if resp.Error != nil {
		writeJSON(nc, map[string]any{"id": req.ID, "error": resp.Error})
		return
	}
	writeJSON(nc, map[string]any{"id": req.ID, "result": resp.Result})
	for _, e := range resp.Events {
		nc.Write(append([]byte(e), '\n'))
	}
	if len(resp.Events) > 0 {
		// Subscription: keep the connection open and stream until the client
		// closes it.
		io.Copy(io.Discard, nc)
	}
}

func writeJSON(nc net.Conn, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	nc.Write(append(b, '\n'))
}

// Close shuts down the listener and all open connections.
func (s *Server) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	if s.ln != nil {
		s.ln.Close()
	}
	for nc := range s.conns {
		nc.Close()
	}
	s.mu.Unlock()
	s.wg.Wait()
	os.RemoveAll(filepath.Dir(s.path))
}
