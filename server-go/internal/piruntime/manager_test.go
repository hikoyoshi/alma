package piruntime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func writeFakePi(t *testing.T, script string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "fake-pi")
	if err := os.WriteFile(p, []byte("#!/usr/bin/env bash\nset -euo pipefail\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRunTurnStreamingToolsAndReuse(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pids.log")
	fakePi := writeFakePi(t, `
echo "$$" >> "`+pidFile+`"
while IFS= read -r line; do
  if [[ "$line" == *'"type":"prompt"'* ]]; then
    printf '%s\n' '{"type":"response","command":"prompt","success":true}'
    printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"thinking_delta","delta":"planning..."}}'
    printf '%s\n' '{"type":"tool_execution_start","toolCallId":"tc-1","toolName":"bash","args":{"command":"ls"}}'
    printf '%s\n' '{"type":"tool_execution_end","toolCallId":"tc-1","toolName":"bash","result":{"output":"ok"},"isError":false}'
    printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"Hello "}}'
    printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"from pi!"}}'
    printf '%s\n' '{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"Hello from pi!"}]}}'
    printf '%s\n' '{"type":"agent_end","messages":[]}'
  fi
done
`)

	mgr := NewManager(t.TempDir())
	defer mgr.Close()

	var deltas, thoughts []string
	var toolsStarted, toolsEnded []ToolCall

	res, err := mgr.RunTurn(context.Background(), TurnRequest{
		ThreadID: "room-lane-1",
		BotID:    "pi-bot",
		Prompt:   "say hi",
		Config:   Config{Binary: fakePi, Cwd: t.TempDir()},
		OnTextDelta: func(d string) {
			deltas = append(deltas, d)
		},
		OnThinkingDelta: func(d string) {
			thoughts = append(thoughts, d)
		},
		OnToolStart: func(tc ToolCall) {
			toolsStarted = append(toolsStarted, tc)
		},
		OnToolEnd: func(tc ToolCall) {
			toolsEnded = append(toolsEnded, tc)
		},
	})
	if err != nil {
		t.Fatalf("RunTurn 1 failed: %v", err)
	}
	if res.Text != "Hello from pi!" {
		t.Fatalf("text = %q, want %q", res.Text, "Hello from pi!")
	}
	if res.Thinking != "planning..." {
		t.Fatalf("thinking = %q, want %q", res.Thinking, "planning...")
	}
	if strings.Join(deltas, "") != "Hello from pi!" {
		t.Fatalf("deltas = %v", deltas)
	}
	if len(toolsStarted) != 1 || len(toolsEnded) != 1 || toolsEnded[0].Name != "bash" {
		t.Fatalf("tools = start:%+v end:%+v", toolsStarted, toolsEnded)
	}

	// Second turn with identical config must reuse the running RPC subprocess.
	cwd := t.TempDir()
	res2, err := mgr.RunTurn(context.Background(), TurnRequest{
		ThreadID: "room-lane-1",
		BotID:    "pi-bot",
		Prompt:   "turn 2",
		Config:   Config{Binary: fakePi, Cwd: cwd},
	})
	if err != nil || res2.Text != "Hello from pi!" {
		t.Fatalf("RunTurn 2 = %+v, err=%v", res2, err)
	}
	res3, err := mgr.RunTurn(context.Background(), TurnRequest{
		ThreadID: "room-lane-1",
		BotID:    "pi-bot",
		Prompt:   "turn 3",
		Config:   Config{Binary: fakePi, Cwd: cwd},
	})
	if err != nil || res3.Text != "Hello from pi!" {
		t.Fatalf("RunTurn 3 = %+v, err=%v", res3, err)
	}

	rawPids, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pids := strings.Fields(string(rawPids))
	// Turn 1 used cwd1, Turn 2 switched to cwd2 (respawn), Turn 3 reused Turn 2's process.
	if len(pids) != 2 {
		t.Fatalf("expected 2 spawns across 3 turns (1 respawn on cwd change, 1 reuse), got %v", pids)
	}
}

func TestRunTurnStopSendsAbort(t *testing.T) {
	fakePi := writeFakePi(t, `
while IFS= read -r line; do
  if [[ "$line" == *'"type":"prompt"'* ]]; then
    printf '%s\n' '{"type":"response","command":"prompt","success":true}'
    printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"working..."}}'
  elif [[ "$line" == *'"type":"abort"'* ]]; then
    printf '%s\n' '{"type":"agent_end","messages":[]}'
  fi
done
`)

	mgr := NewManager(t.TempDir())
	defer mgr.Close()

	started := make(chan struct{})
	var once sync.Once
	done := make(chan TurnResult, 1)
	errs := make(chan error, 1)

	go func() {
		res, err := mgr.RunTurn(context.Background(), TurnRequest{
			ThreadID: "dm-pi",
			BotID:    "pi-bot",
			Prompt:   "long task",
			Config:   Config{Binary: fakePi},
			OnTextDelta: func(string) {
				once.Do(func() { close(started) })
			},
		})
		done <- res
		errs <- err
	}()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for first delta")
	}

	if !mgr.IsGenerating("dm-pi") {
		t.Fatal("expected IsGenerating=true while turn is active")
	}
	if !mgr.Stop("dm-pi") {
		t.Fatal("expected Stop to return true")
	}

	select {
	case res := <-done:
		if err := <-errs; err != nil {
			t.Fatalf("unexpected error on abort: %v", err)
		}
		if !res.Stopped {
			t.Fatalf("expected Stopped=true, got %+v", res)
		}
		if res.Text != "working..." {
			t.Fatalf("expected partial text preserved, got %q", res.Text)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for aborted turn to finish")
	}
}

func TestRunTurnMissingBinaryReturnsHelpfulError(t *testing.T) {
	mgr := NewManager(t.TempDir())
	defer mgr.Close()

	_, err := mgr.RunTurn(context.Background(), TurnRequest{
		ThreadID: "t-missing",
		Prompt:   "hello",
		Config:   Config{Binary: "definitely-not-a-real-pi-binary-12345"},
	})
	if err == nil || !strings.Contains(err.Error(), "not found in PATH") {
		t.Fatalf("expected helpful PATH error, got %v", err)
	}
}
