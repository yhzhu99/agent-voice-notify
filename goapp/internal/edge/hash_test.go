package edge_tts

import "testing"

func TestHashKnown(t *testing.T) {
	t.Log(HashSecMsGecV2("1234567890" + TRUSTED_CLIENT_TOKEN))
}
