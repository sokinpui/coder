package rpc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime/debug"
	"sync"
	"sync/atomic"
)

type RequestHandler func(ctx context.Context, req Request) (any, *RPCError)

type Transport struct {
	reader *bufio.Reader
	writer io.Writer

	writeMu sync.Mutex

	pendingMu sync.Mutex
	pending   map[string]chan Response
	nextID    atomic.Int64

	closedOnce sync.Once
	closedCh   chan struct{}
}

func NewTransport(r io.Reader, w io.Writer) *Transport {
	return &Transport{
		reader:   bufio.NewReaderSize(r, 64*1024),
		writer:   w,
		pending:  make(map[string]chan Response),
		closedCh: make(chan struct{}),
	}
}

func (t *Transport) close() {
	t.closedOnce.Do(func() {
		close(t.closedCh)
		t.pendingMu.Lock()
		for id, ch := range t.pending {
			close(ch)
			delete(t.pending, id)
		}
		t.pendingMu.Unlock()
	})
}

func (t *Transport) writeJSON(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	data = append(data, '\n')

	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	_, err = t.writer.Write(data)
	return err
}

func (t *Transport) SendResponse(id json.RawMessage, result any, rpcErr *RPCError) error {
	if len(id) == 0 {
		return nil
	}
	resp := Response{
		JSONRPC: Version,
		ID:      id,
		Result:  result,
		Error:   rpcErr,
	}
	return t.writeJSON(resp)
}

func (t *Transport) Notify(method string, params any) error {
	return t.writeJSON(Notification{
		JSONRPC: Version,
		Method:  method,
		Params:  params,
	})
}

func (t *Transport) Call(ctx context.Context, method string, params any, out any) error {
	idNum := t.nextID.Add(1)
	idBytes, err := json.Marshal(idNum)
	if err != nil {
		return err
	}
	idKey := canonicalID(idBytes)

	var rawParams json.RawMessage
	if params != nil {
		rawParams, err = json.Marshal(params)
		if err != nil {
			return err
		}
	}

	respCh := make(chan Response, 1)
	t.pendingMu.Lock()
	select {
	case <-t.closedCh:
		t.pendingMu.Unlock()
		return errors.New("rpc transport closed")
	default:
		t.pending[idKey] = respCh
	}
	t.pendingMu.Unlock()

	defer func() {
		t.pendingMu.Lock()
		delete(t.pending, idKey)
		t.pendingMu.Unlock()
	}()

	req := Request{
		JSONRPC: Version,
		ID:      json.RawMessage(idBytes),
		Method:  method,
		Params:  rawParams,
	}
	if err := t.writeJSON(req); err != nil {
		return err
	}

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.closedCh:
		return errors.New("rpc transport closed")
	case resp, ok := <-respCh:
		if !ok {
			return errors.New("rpc transport closed")
		}
		if resp.Error != nil {
			return resp.Error
		}
		if out != nil && resp.Result != nil {
			if raw, ok := resp.Result.(json.RawMessage); ok {
				if len(raw) == 0 {
					return nil
				}
				return json.Unmarshal(raw, out)
			}
			raw, err := json.Marshal(resp.Result)
			if err != nil {
				return err
			}
			return json.Unmarshal(raw, out)
		}
		return nil
	}
}

type incomingEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

func (t *Transport) Serve(ctx context.Context, handler RequestHandler) error {
	var wg sync.WaitGroup
	defer wg.Wait()
	defer t.close()

	type readResult struct {
		line []byte
		err  error
	}
	lines := make(chan readResult, 16)
	go func() {
		for {
			line, err := t.reader.ReadBytes('\n')
			select {
			case lines <- readResult{line: line, err: err}:
			case <-t.closedCh:
				return
			}
			if err != nil {
				return
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case res := <-lines:
			trimmed := bytes.TrimSpace(res.line)
			if len(trimmed) > 0 {
				t.dispatchLine(ctx, &wg, trimmed, handler)
			}
			if res.err != nil {
				if errors.Is(res.err, io.EOF) {
					return nil
				}
				return res.err
			}
		}
	}
}

func (t *Transport) dispatchLine(ctx context.Context, wg *sync.WaitGroup, line []byte, handler RequestHandler) {
	var env incomingEnvelope
	if err := json.Unmarshal(line, &env); err != nil {
		_ = t.SendResponse(json.RawMessage("null"), nil, &RPCError{
			Code:    ErrParse,
			Message: fmt.Sprintf("parse error: %v", err),
		})
		return
	}

	if env.Method == "" {
		if len(env.ID) == 0 {
			_ = t.SendResponse(json.RawMessage("null"), nil, &RPCError{
				Code:    ErrInvalidRequest,
				Message: "invalid JSON-RPC message: missing method and id",
			})
			return
		}
		t.deliverResponse(env)
		return
	}

	if env.JSONRPC != "" && env.JSONRPC != Version {
		_ = t.SendResponse(env.ID, nil, &RPCError{
			Code:    ErrInvalidRequest,
			Message: "unsupported jsonrpc version",
		})
		return
	}

	req := Request{
		JSONRPC: Version,
		ID:      env.ID,
		Method:  env.Method,
		Params:  env.Params,
	}

	wg.Go(func() {
		defer func() {
			if r := recover(); r != nil {
				_ = t.SendResponse(req.ID, nil, &RPCError{
					Code:    ErrInternal,
					Message: fmt.Sprintf("internal panic: %v\n%s", r, string(debug.Stack())),
				})
			}
		}()

		result, rpcErr := handler(ctx, req)
		if len(req.ID) == 0 || bytes.Equal(bytes.TrimSpace(req.ID), []byte("null")) {
			return
		}
		_ = t.SendResponse(req.ID, result, rpcErr)
	})
}

func (t *Transport) deliverResponse(env incomingEnvelope) {
	key := canonicalID(env.ID)
	t.pendingMu.Lock()
	ch, ok := t.pending[key]
	if ok {
		delete(t.pending, key)
	}
	t.pendingMu.Unlock()
	if !ok {
		return
	}

	var decodedResult any
	if len(env.Result) > 0 {
		decodedResult = env.Result
	}
	ch <- Response{
		JSONRPC: Version,
		ID:      env.ID,
		Result:  decodedResult,
		Error:   env.Error,
	}
	close(ch)
}

func canonicalID(id json.RawMessage) string {
	var v any
	if err := json.Unmarshal(id, &v); err != nil {
		return string(bytes.TrimSpace(id))
	}
	norm, err := json.Marshal(v)
	if err != nil {
		return string(bytes.TrimSpace(id))
	}
	return string(norm)
}
