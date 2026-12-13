package main

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/sokinpui/coder/internal/rpc"
)

func TestCoderRPCSubprocess(t *testing.T) {
	binPath := filepath.Join(t.TempDir(), "coder")
	buildCmd := exec.Command("go", "build", "-o", binPath, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build coder binary: %v\n%s", err, string(out))
	}

	workspace := t.TempDir()
	sampleFile := filepath.Join(workspace, "hello.go")
	if err := os.WriteFile(sampleFile, []byte("package main\nfunc main() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(binPath, "--rpc", "--dir", workspace)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start coder --rpc: %v", err)
	}

	reader := bufio.NewReader(stdout)
	call := func(id int, method string, params any, dst any) {
		t.Helper()
		rawParams, _ := json.Marshal(params)
		req := rpc.Request{
			JSONRPC: rpc.Version,
			ID:      json.RawMessage(mustJSON(t, id)),
			Method:  method,
			Params:  rawParams,
		}
		line, _ := json.Marshal(req)
		line = append(line, '\n')
		if _, err := stdin.Write(line); err != nil {
			t.Fatalf("write %s failed: %v", method, err)
		}

		respLine, err := reader.ReadBytes('\n')
		if err != nil {
			t.Fatalf("read %s response failed: %v", method, err)
		}
		var resp rpc.Response
		if err := json.Unmarshal(respLine, &resp); err != nil {
			t.Fatalf("unmarshal %s response failed: %v (line=%q)", method, err, string(respLine))
		}
		if resp.Error != nil {
			t.Fatalf("%s returned rpc error: %+v", method, resp.Error)
		}
		if dst != nil {
			raw, _ := json.Marshal(resp.Result)
			if err := json.Unmarshal(raw, dst); err != nil {
				t.Fatalf("decode %s result failed: %v", method, err)
			}
		}
	}

	var initRes rpc.InitializeResult
	call(1, "initialize", rpc.InitializeParams{}, &initRes)
	resolvedWorkspace, _ := filepath.EvalSymlinks(workspace)
	resolvedCwd, _ := filepath.EvalSymlinks(initRes.Cwd)
	if resolvedCwd != resolvedWorkspace {
		t.Fatalf("expected cwd %s, got %s", resolvedWorkspace, resolvedCwd)
	}

	var coderSess rpc.SessionSnapshot
	call(2, "session.new", rpc.SessionNewParams{Mode: "coder"}, &coderSess)
	if coderSess.Mode != "coder" {
		t.Fatalf("expected coder mode, got %s", coderSess.Mode)
	}

	var agentSess rpc.SessionSnapshot
	call(3, "session.new", rpc.SessionNewParams{Mode: "agent"}, &agentSess)
	if agentSess.Mode != "agent" {
		t.Fatalf("expected agent mode, got %s", agentSess.Mode)
	}

	var ctxClearRes rpc.ContextResult
	call(4, "context.clear", rpc.SessionIDParams{
		SessionID: coderSess.SessionID,
	}, &ctxClearRes)
	if len(ctxClearRes.Files) != 0 {
		t.Fatalf("expected empty context after clear, got %v", ctxClearRes.Files)
	}

	var ctxAddRes rpc.ContextResult
	call(5, "context.add", rpc.ContextPathsParams{
		SessionID: coderSess.SessionID,
		Paths:     []string{"hello.go"},
	}, &ctxAddRes)

	var ctxListRes rpc.ContextResult
	call(6, "context.list", rpc.SessionIDParams{
		SessionID: coderSess.SessionID,
	}, &ctxListRes)
	if len(ctxListRes.Files) != 1 || ctxListRes.Files[0] != "hello.go" {
		t.Fatalf("expected [hello.go], got %v", ctxListRes.Files)
	}

	var listRes rpc.SessionListResult
	call(7, "session.list", rpc.SessionListParams{}, &listRes)
	if len(listRes.Active) != 2 {
		t.Fatalf("expected 2 active sessions, got %d", len(listRes.Active))
	}

	_ = stdin.Close()
	_ = stderr.Close()

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("coder --rpc exited with error: %v", err)
		}
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("coder --rpc did not exit after stdin closed")
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
