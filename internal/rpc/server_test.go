package rpc

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sokinpui/coder/internal/config"
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/project"
)

type testRPCClient struct {
	writer *io.PipeWriter
	reader *bufio.Reader

	writeMu sync.Mutex
	nextID  int64

	mu      sync.Mutex
	pending map[string]chan Response
	notifs  chan Notification
	reqs    chan Request
	done    chan struct{}
}

func newTestRPCClient(inW *io.PipeWriter, outR *io.PipeReader) *testRPCClient {
	c := &testRPCClient{
		writer:  inW,
		reader:  bufio.NewReader(outR),
		pending: make(map[string]chan Response),
		notifs:  make(chan Notification, 100),
		reqs:    make(chan Request, 20),
		done:    make(chan struct{}),
	}
	go c.readLoop()
	return c
}

func (c *testRPCClient) readLoop() {
	defer close(c.done)
	for {
		line, err := c.reader.ReadBytes('\n')
		if len(line) > 0 {
			var env incomingEnvelope
			if json.Unmarshal(line, &env) == nil {
				if env.Method == "" && len(env.ID) > 0 {
					key := canonicalID(env.ID)
					c.mu.Lock()
					ch := c.pending[key]
					delete(c.pending, key)
					c.mu.Unlock()
					if ch != nil {
						ch <- Response{
							JSONRPC: env.JSONRPC,
							ID:      env.ID,
							Result:  env.Result,
							Error:   env.Error,
						}
						close(ch)
					}
				} else if env.Method != "" && len(env.ID) > 0 {
					c.reqs <- Request{
						JSONRPC: env.JSONRPC,
						ID:      env.ID,
						Method:  env.Method,
						Params:  env.Params,
					}
				} else if env.Method != "" {
					var p any
					if len(env.Params) > 0 {
						p = env.Params
					}
					c.notifs <- Notification{
						JSONRPC: env.JSONRPC,
						Method:  env.Method,
						Params:  p,
					}
				}
			}
		}
		if err != nil {
			return
		}
	}
}

func (c *testRPCClient) call(method string, params any, out any) error {
	c.nextID++
	idBytes, _ := json.Marshal(c.nextID)
	key := canonicalID(idBytes)

	var rawParams json.RawMessage
	if params != nil {
		rawParams, _ = json.Marshal(params)
	}

	ch := make(chan Response, 1)
	c.mu.Lock()
	c.pending[key] = ch
	c.mu.Unlock()

	req := Request{
		JSONRPC: Version,
		ID:      idBytes,
		Method:  method,
		Params:  rawParams,
	}
	data, _ := json.Marshal(req)
	data = append(data, '\n')

	c.writeMu.Lock()
	_, err := c.writer.Write(data)
	c.writeMu.Unlock()
	if err != nil {
		return err
	}

	select {
	case resp := <-ch:
		if resp.Error != nil {
			return resp.Error
		}
		if out != nil && resp.Result != nil {
			raw, _ := json.Marshal(resp.Result)
			return json.Unmarshal(raw, out)
		}
		return nil
	case <-time.After(5 * time.Second):
		return context.DeadlineExceeded
	}
}

func (c *testRPCClient) reply(id json.RawMessage, result any) error {
	resp := Response{
		JSONRPC: Version,
		ID:      id,
		Result:  result,
	}
	data, _ := json.Marshal(resp)
	data = append(data, '\n')
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err := c.writer.Write(data)
	return err
}

func newMockOpenAIServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request, turn int)) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	turn := 0
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/chat/completions" {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if stream, _ := body["stream"].(bool); !stream {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"Test Session Title"}}]}`))
				return
			}
			mu.Lock()
			turn++
			cur := turn
			mu.Unlock()
			handler(w, r, cur)
			return
		}
		http.NotFound(w, r)
	}))
}

func setupRPCServerTest(t *testing.T, apiURL string, toolsCfg map[string]any) (*Server, *testRPCClient, *io.PipeWriter, <-chan error) {
	t.Helper()
	tmpDir := t.TempDir()
	origWD, _ := os.Getwd()
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	project.ResetRoot()
	t.Cleanup(func() {
		_ = os.Chdir(origWD)
		project.ResetRoot()
	})

	cfg := config.DefaultConfig()
	cfg.Server.URL = apiURL
	cfg.Server.Protocol = "chat"
	cfg.Agent.Tools = toolsCfg

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()

	srv := NewServer(inR, outW, &cfg, Options{})
	serveErr := make(chan error, 1)
	go func() {
		err := srv.Serve(context.Background())
		srv.Shutdown()
		_ = outW.Close()
		serveErr <- err
	}()

	client := newTestRPCClient(inW, outR)
	return srv, client, inW, serveErr
}

func TestRPCInitializeAndToolConfirmRoundTrip(t *testing.T) {
	mockAPI := newMockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request, turn int) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		if turn == 1 {
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"function\":{\"name\":\"bash\",\"arguments\":\"{\\\"command\\\":\\\"echo hello-rpc\\\"}\"}}]}}]}\n\n"))
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
			flusher.Flush()
			return
		}
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"Done running command.\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
		flusher.Flush()
	})
	defer mockAPI.Close()

	_, client, inW, serveErr := setupRPCServerTest(t, mockAPI.URL, map[string]any{
		"bash": map[string]any{
			"enabled":    true,
			"permission": "ask",
		},
	})

	var initRes InitializeResult
	if err := client.call("initialize", InitializeParams{}, &initRes); err != nil {
		t.Fatalf("initialize failed: %v", err)
	}
	if len(initRes.Modes) != 2 {
		t.Fatalf("expected 2 modes, got %v", initRes.Modes)
	}

	var sess SessionSnapshot
	if err := client.call("session.new", SessionNewParams{Mode: engine.ModeAgent}, &sess); err != nil {
		t.Fatalf("session.new failed: %v", err)
	}

	var accepted SessionAcceptedResult
	if err := client.call("session.submit", SessionSubmitParams{
		SessionID: sess.SessionID,
		Input:     "run echo",
	}, &accepted); err != nil {
		t.Fatalf("session.submit failed: %v", err)
	}
	if !accepted.Accepted {
		t.Fatalf("expected accepted=true")
	}

	select {
	case req := <-client.reqs:
		if req.Method != "tool.confirm" {
			t.Fatalf("expected tool.confirm request, got %s", req.Method)
		}
		var cp ToolConfirmParams
		if err := json.Unmarshal(req.Params, &cp); err != nil {
			t.Fatal(err)
		}
		if cp.ToolName != "bash" {
			t.Fatalf("expected bash tool, got %s", cp.ToolName)
		}
		if err := client.reply(req.ID, ToolConfirmResult{Approved: true, AlwaysAllow: true}); err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for tool.confirm")
	}

	sawComplete := false
	sawToolResult := false
	deadline := time.After(5 * time.Second)
	for !sawComplete {
		select {
		case n := <-client.notifs:
			if n.Method != "session.event" {
				continue
			}
			raw, _ := json.Marshal(n.Params)
			var ev SessionEventNotification
			_ = json.Unmarshal(raw, &ev)
			if ev.Kind == "tool_result" && strings.Contains(ev.ToolOutput, "hello-rpc") {
				sawToolResult = true
			}
			if ev.Kind == "complete" {
				sawComplete = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for completion notification")
		}
	}
	if !sawToolResult {
		t.Fatal("expected tool_result containing hello-rpc")
	}

	_ = inW.Close()
	if err := <-serveErr; err != nil {
		t.Fatalf("server shutdown error: %v", err)
	}
}

func TestRPCCancelWhileBlockedOnToolConfirmAndEOF(t *testing.T) {
	mockAPI := newMockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request, turn int) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_block\",\"function\":{\"name\":\"bash\",\"arguments\":\"{\\\"command\\\":\\\"sleep 5\\\"}\"}}]}}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
		flusher.Flush()
	})
	defer mockAPI.Close()

	_, client, inW, serveErr := setupRPCServerTest(t, mockAPI.URL, map[string]any{
		"bash": map[string]any{
			"enabled":    true,
			"permission": "ask",
		},
	})

	var initRes InitializeResult
	if err := client.call("initialize", InitializeParams{}, &initRes); err != nil {
		t.Fatal(err)
	}

	var sess SessionSnapshot
	if err := client.call("session.new", SessionNewParams{Mode: engine.ModeAgent}, &sess); err != nil {
		t.Fatal(err)
	}

	var accepted SessionAcceptedResult
	if err := client.call("session.submit", SessionSubmitParams{
		SessionID: sess.SessionID,
		Input:     "sleep",
	}, &accepted); err != nil {
		t.Fatal(err)
	}

	select {
	case req := <-client.reqs:
		if req.Method != "tool.confirm" {
			t.Fatalf("expected tool.confirm, got %s", req.Method)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for tool.confirm")
	}

	var cancelRes map[string]bool
	if err := client.call("session.cancel", SessionIDParams{SessionID: sess.SessionID}, &cancelRes); err != nil {
		t.Fatalf("session.cancel failed: %v", err)
	}
	if !cancelRes["cancelled"] {
		t.Fatalf("expected cancelled=true")
	}

	sawError := false
	deadline := time.After(5 * time.Second)
	for !sawError {
		select {
		case n := <-client.notifs:
			if n.Method != "session.event" {
				continue
			}
			raw, _ := json.Marshal(n.Params)
			var ev SessionEventNotification
			_ = json.Unmarshal(raw, &ev)
			if ev.Kind == "error" {
				sawError = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for error event after cancel")
		}
	}

	var got SessionSnapshot
	if err := client.call("session.get", SessionIDParams{SessionID: sess.SessionID}, &got); err != nil {
		t.Fatal(err)
	}
	if got.IsStreaming {
		t.Fatal("expected IsStreaming=false after cancel")
	}

	_ = inW.Close()
	if err := <-serveErr; err != nil {
		t.Fatalf("server shutdown error: %v", err)
	}

	if _, err := os.Stat(filepath.Join(".coder", "history.db")); err != nil {
		t.Fatalf("expected history.db to be saved on EOF: %v", err)
	}
}

func TestRPCServeExitsOnContextCancelWithOpenStdin(t *testing.T) {
	inR, inW := io.Pipe()
	defer inW.Close()
	_, outW := io.Pipe()
	defer outW.Close()

	cfg := config.DefaultConfig()
	srv := NewServer(inR, outW, &cfg, Options{})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- srv.Serve(ctx)
	}()

	cancel()
	select {
	case err := <-done:
		if err != context.Canceled {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not exit promptly after context cancel")
	}
}
