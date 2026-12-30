package agent

import (
	"strings"
	"testing"
)

func TestWorkerSystemCTFAttemptOmitsPentestRules(t *testing.T) {
	legacy := workerSystem("", "", "/data", "/data", false)
	if !strings.Contains(legacy, "落马优先") || !strings.Contains(legacy, "会话登记铁律") {
		t.Fatalf("legacy worker prompt lost pentest rules")
	}
	ctf := workerSystem("", "", "/data", "/data", false, true)
	if strings.Contains(ctf, "落马优先") || strings.Contains(ctf, "会话登记铁律") {
		t.Fatalf("CTF worker prompt still contains pentest foothold rules")
	}
	if strings.Contains(ctf, "generate_webshell") || strings.Contains(ctf, "register_session") {
		t.Fatalf("CTF worker prompt still references unbound pentest tools")
	}
}
