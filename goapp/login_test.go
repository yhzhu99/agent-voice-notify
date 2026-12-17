//go:build darwin

package main

import "testing"

func TestParseBTMLoginStatusDetectsSameAndLegacyEntries(t *testing.T) {
	sample := `
 #4:
                 UUID: 91582499-92D0-4C62-BB0F-55CEE7E79509
                 Name: Agent Voice Notify
                 Type: app (0x2)
          Disposition: [enabled, allowed, notified] (0xb)
           Identifier: 2.io.yhzhu99.agent-voice-notify
                  URL: /Applications/Agent Voice Notify.app
    Bundle Identifier: io.yhzhu99.agent-voice-notify

 #5:
                 UUID: 0A48A7A8-628F-467B-B3A3-B5047DF13164
                 Name: ChatGPT
                 Type: app (0x2)
          Disposition: [disabled, allowed, notified] (0xa)
           Identifier: 2.com.openai.chat
                  URL: /Applications/ChatGPT.app
    Bundle Identifier: com.openai.chat
`
	same, other := parseBTMLoginStatus(sample, "/Applications/Agent Voice Notify.app", "io.yhzhu99.agent-voice-notify")
	if !same || other {
		t.Fatalf("expected same=true other=false, got same=%v other=%v", same, other)
	}

	legacySample := `
 #4:
                 Name: Agent Voice Notify
                 Type: app (0x2)
          Disposition: [enabled, allowed, notified] (0xb)
           Identifier: 2.ai.z1x.agent-voice-notify
                  URL: /Applications/Agent Voice Notify.app
    Bundle Identifier: ai.z1x.agent-voice-notify
`
	same, other = parseBTMLoginStatus(legacySample, "/Applications/Agent Voice Notify.app", "io.yhzhu99.agent-voice-notify")
	if same || !other {
		t.Fatalf("expected legacy same=false other=true, got same=%v other=%v", same, other)
	}

	disabledSample := `
 #4:
                 Name: Agent Voice Notify
                 Type: app (0x2)
          Disposition: [disabled, allowed, notified] (0xa)
           Identifier: 2.io.yhzhu99.agent-voice-notify
                  URL: /Applications/Agent Voice Notify.app
    Bundle Identifier: io.yhzhu99.agent-voice-notify
`
	same, other = parseBTMLoginStatus(disabledSample, "/Applications/Agent Voice Notify.app", "io.yhzhu99.agent-voice-notify")
	if same || other {
		t.Fatalf("expected disabled same=false other=false, got same=%v other=%v", same, other)
	}
}
