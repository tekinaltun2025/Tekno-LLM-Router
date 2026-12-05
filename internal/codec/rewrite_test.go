package codec

import "testing"

func TestRewrite(t *testing.T) {
	b := []byte(`{"model":"auto","messages":[{"role":"user","content":"hello"}],"stream":false}`)
	out, err := RewriteModel(b, "fake-cheap")
	if err != nil {
		t.Fatal(err)
	}
	t.Log(string(out))
}
