package core

import (
	"strings"
	"testing"
)

func TestConversationKey(t *testing.T) {
	msg := func(role, text string) Message {
		return Message{Role: role, Content: []Content{{Type: "text", Text: text}}}
	}
	p := &ChatRequest{System: "s", Messages: []Message{msg("user", "ilk")}}
	k := ConversationKey(p)
	if !strings.HasPrefix(k, "auto-") || len(k) != 29 {
		t.Fatalf("anahtar %q", k)
	}
	p.Messages = append(p.Messages, msg("assistant", "yanıt"), msg("user", "ikinci"))
	if ConversationKey(p) != k {
		t.Fatal("konuşma uzayınca anahtar değişti")
	}
	p.UserID = "u"
	if ConversationKey(p) != k {
		t.Fatal("sabit UserID sohbetleri birleştirmemeli")
	}
	if ConversationKey(&ChatRequest{UserID: "u"}) != "u" {
		t.Fatal("özet kurulamayınca UserID kullanılmalı")
	}
	p.SessionHint = "h"
	if ConversationKey(p) != "h" {
		t.Fatal("SessionHint önce gelmeli")
	}
	if k := ConversationKey(&ChatRequest{}); k != "" {
		t.Fatalf("boş istek: %q", k)
	}
}
