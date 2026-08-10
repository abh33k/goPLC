package mailbox

import "testing"

func TestMailboxTagsHaveDefinitions(t *testing.T) {
	for _, name := range RequestTags {
		def, ok := TagsByName[name]
		if !ok || def.Name != name || def.Type == "" {
			t.Fatalf("missing request tag definition for %q", name)
		}
	}
	if len(TagsByName) < len(RequestTags) {
		t.Fatalf("tag map is unexpectedly short: %d", len(TagsByName))
	}
}

func TestMailboxCommandCodesAreUnique(t *testing.T) {
	codes := []uint16{OpLogin, OpLogout, OpSelectOBD, OpPrintSample, OpConfirmSample, OpClearLine, OpPreparePrint, OpPrintRequest, OpLabelApplied, OpVerifyLabel, OpCompleteBatch}
	seen := map[uint16]bool{}
	for _, code := range codes {
		if seen[code] {
			t.Fatalf("duplicate command code %d", code)
		}
		seen[code] = true
	}
}

func TestMailboxContractConstants(t *testing.T) {
	if NamespaceURI == "" || PlcM1ID == PlcM2ID {
		t.Fatal("invalid mailbox identity constants")
	}
	if ErrSuccess != 0 || ErrInvalid != 400 || ErrLogin != 401 || ErrUpstream != 502 {
		t.Fatal("unexpected mailbox error codes")
	}
}
