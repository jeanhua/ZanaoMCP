//go:build windows && (amd64 || arm64)

package zanao

import (
	"os"
	"strings"
	"testing"
)

func TestExtractWeChatTokens(t *testing.T) {
	token := strings.Repeat("A", 223) + "="
	data := []byte(`{"errno":0,"errmsg":"","data":{"user_token":"` + token + `","headimgurl":"https://x","nickname":"n","alias_name":"nju","mstl":"x"}}`)
	got := extractWeChatTokens(data)
	if len(got) != 1 {
		t.Fatalf("extractWeChatTokens returned %d tokens, want 1", len(got))
	}
	if got[0].Token != token || got[0].Alias != "nju" {
		t.Fatalf("unexpected token result: %+v", got[0])
	}
}

var scanSelfPayload = `{"errno":0,"errmsg":"","data":{"user_token":"` + strings.Repeat("B", 223) + `=","headimgurl":"https://x","nickname":"n","alias_name":"scu","mstl":"x"}}`

func TestScanWeChatProcessMemorySelf(t *testing.T) {
	tokens := scanPIDForWeChatTokens(uint32(os.Getpid()))
	want := strings.Repeat("B", 223) + "="
	for _, tok := range tokens {
		if tok.Token == want {
			if tok.Alias != "scu" {
				t.Fatalf("alias = %q, want scu", tok.Alias)
			}
			return
		}
	}
	t.Fatalf("payload token not found in own process memory (found %d tokens)", len(tokens))
}
