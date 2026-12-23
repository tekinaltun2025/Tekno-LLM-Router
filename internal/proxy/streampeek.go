package proxy

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
)

// peekLimit, ilk anlamlı SSE olayını ararken okunacak en çok bayt sayısıdır.
const peekLimit = 64 << 10

// peekResult, peekFirstEvent'in sonucudur.
type peekResult struct {
	// Prefix, gövdeden okunmuş tüm baytlardır; akışa geri verilmelidir.
	Prefix []byte
	// Bad: ilk olay hata ya da hiç olay gelmeden akış bitti / okuma hatası.
	Bad bool
	// Msg, Bad iken sağlayıcının hata metni (ya da kısa açıklama).
	Msg string
	// ReadErr, io.EOF dışındaki okuma hatasıdır (istemci kesintisi ayrımı için).
	ReadErr error
}

// peekFirstEvent, akıştan ilk anlamlı SSE olayını okuyup hata olup olmadığına bakar.
// Yorum (":" ile başlayan) satırları ve boş olaylar atlanır. max baytta tam olay
// çıkmazsa sorun yok sayılır. Okunan bayt her durumda Prefix içinde döner.
func peekFirstEvent(body io.Reader, max int) peekResult {
	var buf []byte
	chunk := make([]byte, 4096)
	for {
		n := len(chunk)
		if room := max - len(buf); room < n {
			n = room
		}
		if n <= 0 {
			return peekResult{Prefix: buf}
		}
		got, err := body.Read(chunk[:n])
		buf = append(buf, chunk[:got]...)
		final := err == io.EOF
		if bad, msg, found := firstEventVerdict(buf, final); found {
			return peekResult{Prefix: buf, Bad: bad, Msg: msg}
		}
		if err == io.EOF {
			if isErrorBody200(buf) { // akış yerine düz JSON hata gövdesi
				return peekResult{Prefix: buf, Bad: true, Msg: providerErrorMessage(buf)}
			}
			return peekResult{Prefix: buf, Bad: true, Msg: "stream ended before the first event"}
		}
		if err != nil {
			return peekResult{Prefix: buf, Bad: true, Msg: "stream read failed before the first event: " + err.Error(), ReadErr: err}
		}
	}
}

// firstEventVerdict, tamponun ilk anlamlı olayını değerlendirir. final=true iken
// sondaki boş satırla kapanmamış olay da sayılır. found=false: henüz karar yok.
func firstEventVerdict(buf []byte, final bool) (bad bool, msg string, found bool) {
	text := strings.ReplaceAll(string(buf), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	// Son öğe, "\n" ile bitmemiş satırdır (tamamlanmamış olabilir).
	partial := lines[len(lines)-1]
	lines = lines[:len(lines)-1]
	if final && partial != "" {
		lines = append(lines, partial, "")
	}
	var event string
	var data []string
	meaningful := false
	for _, ln := range lines {
		if ln == "" {
			if meaningful {
				return eventIsError(event, strings.Join(data, "\n"))
			}
			event, data = "", nil
			continue
		}
		if strings.HasPrefix(ln, ":") {
			continue
		}
		field, val, _ := strings.Cut(ln, ":")
		val = strings.TrimPrefix(val, " ")
		switch field {
		case "event":
			event = val
			meaningful = true
		case "data":
			data = append(data, val)
			meaningful = true
		}
	}
	if final && meaningful {
		return eventIsError(event, strings.Join(data, "\n"))
	}
	return false, "", false
}

// eventIsError, tamamlanmış bir olayın sağlayıcı hatası olup olmadığını söyler.
func eventIsError(event, data string) (bad bool, msg string, found bool) {
	data = strings.TrimSpace(data)
	if strings.EqualFold(strings.TrimSpace(event), "error") {
		return true, errEventMessage(data), true
	}
	if !strings.HasPrefix(data, "{") {
		return false, "", true
	}
	var m map[string]json.RawMessage
	if json.Unmarshal([]byte(data), &m) != nil {
		return false, "", true
	}
	if e, ok := m["error"]; ok && len(e) > 0 && !bytes.Equal(bytes.TrimSpace(e), []byte("null")) {
		return true, errEventMessage(data), true
	}
	var typ string
	if t, ok := m["type"]; ok && json.Unmarshal(t, &typ) == nil && typ == "error" {
		return true, errEventMessage(data), true
	}
	return false, "", true
}

func errEventMessage(data string) string {
	if data == "" {
		return "upstream stream error"
	}
	return providerErrorMessage([]byte(data))
}
