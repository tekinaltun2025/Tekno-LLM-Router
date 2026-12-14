package codec

import (
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/core"
)

func needsOf(t *testing.T, format, raw string) *core.ChatRequest {
	t.Helper()
	p, err := Parse(format, []byte(raw), nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func hasNeed(p *core.ChatRequest, c string) bool {
	for _, n := range p.Needs {
		if n == c {
			return true
		}
	}
	return false
}

func TestParseDerivesMediaNeeds(t *testing.T) {
	cases := []struct {
		name, format, raw, want string
	}{
		{"openai input_audio", core.FormatOpenAI, `{"model":"x","messages":[{"role":"user","content":[{"type":"input_audio","input_audio":{"data":"AA","format":"wav"}}]}]}`, core.CapAudio},
		{"openai video_url", core.FormatOpenAI, `{"model":"x","messages":[{"role":"user","content":[{"type":"video_url","video_url":{"url":"https://e.com/a.mp4"}}]}]}`, core.CapVideo},
		{"openai file", core.FormatOpenAI, `{"model":"x","messages":[{"role":"user","content":[{"type":"file","file":{"file_data":"data:application/pdf;base64,AA"}}]}]}`, core.CapPDF},
		{"anthropic document", core.FormatAnthropic, `{"model":"x","max_tokens":5,"messages":[{"role":"user","content":[{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"AA"}}]}]}`, core.CapPDF},
		{"responses input_file", core.FormatResponses, `{"model":"x","input":[{"role":"user","content":[{"type":"input_file","file_data":"AA"}]}]}`, core.CapPDF},
		{"gemini audio", core.FormatGemini, `{"contents":[{"role":"user","parts":[{"inlineData":{"mimeType":"audio/mp3","data":"AA"}}]}]}`, core.CapAudio},
		{"gemini video", core.FormatGemini, `{"contents":[{"role":"user","parts":[{"fileData":{"mimeType":"video/mp4","fileUri":"https://e.com/a.mp4"}}]}]}`, core.CapVideo},
		{"gemini pdf", core.FormatGemini, `{"contents":[{"role":"user","parts":[{"inlineData":{"mimeType":"application/pdf","data":"AA"}}]}]}`, core.CapPDF},
	}
	for _, c := range cases {
		p := needsOf(t, c.format, c.raw)
		if !hasNeed(p, c.want) {
			t.Errorf("%s: Needs=%v, %s bekleniyordu", c.name, p.Needs, c.want)
		}
		if p.ImageCount != 0 || hasNeed(p, core.CapVision) {
			t.Errorf("%s: ses/video/belge görsel sayıldı (ImageCount=%d Needs=%v)", c.name, p.ImageCount, p.Needs)
		}
	}
}

func TestParseGeminiImageStaysVisionAndPlainTextNeedsNothing(t *testing.T) {
	img := needsOf(t, core.FormatGemini, `{"contents":[{"role":"user","parts":[{"inlineData":{"mimeType":"image/png","data":"AA"}}]}]}`)
	if img.ImageCount != 1 || !hasNeed(img, core.CapVision) {
		t.Fatalf("görsel: ImageCount=%d Needs=%v", img.ImageCount, img.Needs)
	}
	noMime := needsOf(t, core.FormatGemini, `{"contents":[{"role":"user","parts":[{"inlineData":{"data":"AA"}}]}]}`)
	if noMime.ImageCount != 1 {
		t.Fatalf("MIME'siz inlineData görsel sayılmalı (önceki davranış), ImageCount=%d", noMime.ImageCount)
	}
	txt := needsOf(t, core.FormatOpenAI, `{"model":"x","messages":[{"role":"user","content":"merhaba"}]}`)
	for _, c := range core.MediaCaps {
		if hasNeed(txt, c) {
			t.Fatalf("düz metin %s gerektirmemeli: %v", c, txt.Needs)
		}
	}
}

func TestParseMediaNeedAddedOncePerKind(t *testing.T) {
	p := needsOf(t, core.FormatOpenAI, `{"model":"x","messages":[{"role":"user","content":[{"type":"input_audio","input_audio":{"data":"A","format":"wav"}},{"type":"input_audio","input_audio":{"data":"B","format":"wav"}}]}]}`)
	n := 0
	for _, x := range p.Needs {
		if x == core.CapAudio {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("audio %d kez eklendi: %v", n, p.Needs)
	}
}

func TestToUpstreamWarnsWhenCrossFormatDropsMedia(t *testing.T) {
	cases := []struct{ name, format, raw, up, kind string }{
		{"openai ses -> anthropic", core.FormatOpenAI, `{"model":"x","messages":[{"role":"user","content":[{"type":"text","text":"a"},{"type":"input_audio","input_audio":{"data":"ZZ","format":"wav"}}]}]}`, core.FormatAnthropic, "audio"},
		{"openai video -> anthropic", core.FormatOpenAI, `{"model":"x","messages":[{"role":"user","content":[{"type":"text","text":"a"},{"type":"video_url","video_url":{"url":"https://e.com/ZZ.mp4"}}]}]}`, core.FormatAnthropic, "video"},
		{"anthropic pdf -> openai", core.FormatAnthropic, `{"model":"x","max_tokens":5,"messages":[{"role":"user","content":[{"type":"text","text":"a"},{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"ZZ"}}]}]}`, core.FormatOpenAI, "pdf"},
		{"gemini ses -> openai", core.FormatGemini, `{"contents":[{"role":"user","parts":[{"text":"a"},{"inlineData":{"mimeType":"audio/mp3","data":"ZZ"}}]}]}`, core.FormatOpenAI, "audio"},
	}
	for _, c := range cases {
		p := needsOf(t, c.format, c.raw)
		body, warns, err := ToUpstream(p, c.up, "m")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if strings.Contains(string(body), "ZZ") {
			t.Fatalf("%s: parça taşınmış görünüyor, uyarı gerekmeyebilir: %s", c.name, body)
		}
		found := false
		for _, w := range warns {
			if strings.HasPrefix(w, c.kind+" content was dropped") {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: düşen %s için uyarı yok: %v", c.name, c.kind, warns)
		}
	}
}

func TestToUpstreamSameFormatKeepsMediaWithoutWarning(t *testing.T) {
	raw := `{"model":"x","messages":[{"role":"user","content":[{"type":"input_audio","input_audio":{"data":"ZZ","format":"wav"}}]}]}`
	p := needsOf(t, core.FormatOpenAI, raw)
	body, warns, err := ToUpstream(p, core.FormatOpenAI, "m")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "ZZ") || len(warns) != 0 {
		t.Fatalf("aynı biçimde ses korunmalı ve uyarı olmamalı: warns=%v body=%s", warns, body)
	}
}

func TestToUpstreamNoMediaWarningForTextOnlyRequest(t *testing.T) {
	p := needsOf(t, core.FormatOpenAI, `{"model":"x","messages":[{"role":"user","content":"merhaba"}]}`)
	_, warns, err := ToUpstream(p, core.FormatAnthropic, "m")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range warns {
		if strings.Contains(w, "content was dropped") {
			t.Fatalf("metin isteğinde medya uyarısı olmamalı: %v", warns)
		}
	}
}
