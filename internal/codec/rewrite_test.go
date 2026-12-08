package codec

import (
	"encoding/json"
	"testing"
)

func TestRewrite(t *testing.T) {
	b := []byte(`{"model":"auto","messages":[{"role":"user","content":"hello"}],"stream":false}`)
	out, err := RewriteModel(b, "fake-cheap")
	if err != nil {
		t.Fatal(err)
	}
	t.Log(string(out))
}

func TestAddEmptyReasoningContent(t *testing.T) {
	in := []byte(`{"model":"x","messages":[{"role":"user","content":"a"},{"role":"assistant","content":"b"},{"role":"assistant","content":"c","reasoning_content":"r"}]}`)
	out, ok := AddEmptyReasoningContent(in)
	if !ok {
		t.Fatal("değişiklik beklenirdi")
	}
	var v struct {
		Messages []map[string]any `json:"messages"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatal(err)
	}
	if _, has := v.Messages[0]["reasoning_content"]; has {
		t.Fatal("kullanıcı mesajına eklenmemeli")
	}
	if v.Messages[1]["reasoning_content"] != "" || v.Messages[2]["reasoning_content"] != "r" {
		t.Fatalf("beklenmeyen: %v", v.Messages)
	}
	if _, ok := AddEmptyReasoningContent(out); ok {
		t.Fatal("ikinci çağrı değişiklik yapmamalı")
	}
}
