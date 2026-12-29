package bots

import (
	"context"
	"testing"
	"time"
)

func TestPiBotMentionOnlyInMultiBotRoom(t *testing.T) {
	orch := NewOrchestrator(nil)
	room := &BotRoomSummary{
		ThreadID: "room_1",
		Title:    "Dev & Assistant",
		Members: []BotRoomMemberView{
			{BotID: "alma", Slug: "alma", Name: "Alma"},
			{BotID: "pi", Slug: "pi-agent", Name: "Pi Agent"},
		},
	}
	piBot := &BotProfile{
		ID:      "pi",
		Slug:    "pi-agent",
		Name:    "Pi Agent",
		Runtime: RuntimePi,
		Enabled: true,
	}

	ctx := context.Background()

	// 1. Casual human message with no @pi mention: Pi stays quiet (0 tokens).
	unreadCasual := []RoomLine{{ID: "m1", Kind: "human", Text: "幫我整理今天的行事曆跟未讀郵件"}}
	wake, _, why := orch.roomTriageGate(ctx, nil, room, piBot, unreadCasual, unreadCasual, nil, time.Now(), "")
	if wake || why != "pi-mention-only" {
		t.Fatalf("expected Pi to stay quiet on casual human chat, got wake=%v why=%q", wake, why)
	}

	// 2. Peer bot message with no @pi mention: Pi stays quiet (0 tokens).
	unreadPeer := []RoomLine{{ID: "m2", Kind: "bot", BotID: "alma", Name: "Alma", Slug: "alma", Text: "今天有 3 封未讀郵件和 2 場會議。"}}
	wake, _, why = orch.roomTriageGate(ctx, nil, room, piBot, unreadPeer, unreadPeer, nil, time.Now(), "")
	if wake || why != "pi-mention-only" {
		t.Fatalf("expected Pi to stay quiet on unmentioned peer chat, got wake=%v why=%q", wake, why)
	}

	// 3. Human explicitly @mentions Pi: wakes immediately.
	unreadHumanMention := []RoomLine{{ID: "m3", Kind: "human", Text: "@pi-agent 幫我修正 build script 並跑測試"}}
	wake, _, why = orch.roomTriageGate(ctx, nil, room, piBot, unreadHumanMention, unreadHumanMention, nil, time.Now(), "")
	if !wake || why != "pi-human-mention" {
		t.Fatalf("expected Pi to wake on human @mention, got wake=%v why=%q", wake, why)
	}

	// 4. Peer bot (@alma) explicitly @mentions Pi to delegate work: wakes immediately.
	unreadPeerMention := []RoomLine{{ID: "m4", Kind: "bot", BotID: "alma", Name: "Alma", Slug: "alma", Text: "@pi-agent 請修改 API route 並確認 go test 通過後回報摘要"}}
	wake, _, why = orch.roomTriageGate(ctx, nil, room, piBot, unreadPeerMention, unreadPeerMention, nil, time.Now(), "")
	if !wake || why != "called by Alma (@alma)" {
		t.Fatalf("expected Pi to wake on peer @mention, got wake=%v why=%q", wake, why)
	}

	// 5. Solo Pi room (only 1 member): responds normally to human messages.
	soloRoom := &BotRoomSummary{
		ThreadID: "room_solo",
		Members:  []BotRoomMemberView{{BotID: "pi", Slug: "pi-agent", Name: "Pi Agent"}},
	}
	wake, _, why = orch.roomTriageGate(ctx, nil, soloRoom, piBot, unreadCasual, unreadCasual, nil, time.Now(), "")
	if !wake || why != "human" {
		t.Fatalf("expected solo Pi room to wake on human message, got wake=%v why=%q", wake, why)
	}
}
