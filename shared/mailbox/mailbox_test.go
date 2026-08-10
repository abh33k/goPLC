package mailbox

import "testing"

func TestIPCConnectionStatusTagIsPartOfContract(t *testing.T) {
	def, ok := TagsByName[StIPCConnected]
	if !ok || def.Type != TypeBool {
		t.Fatalf("St_IPCConnected definition = %+v, found=%v", def, ok)
	}
}
