package session

import "testing"

func TestSessionLifecycleAndIsolation(t *testing.T) {
	Delete("plc.M1")
	Reset("plc.M1", &Session{Operator: "ALICE"})
	if got := Get("plc.M1"); got == nil || got.Operator != "ALICE" || got.LoginAt.IsZero() {
		t.Fatalf("session=%+v", got)
	}
	Update("plc.M1", func(s *Session) { s.OBD = "OBD-1" })
	if Get("plc.M1").OBD != "OBD-1" {
		t.Fatal("update was not applied")
	}
	Set("plc.M1", &Session{Operator: "BOB"})
	if Get("plc.M1").Operator != "ALICE" {
		t.Fatal("Set replaced existing session")
	}
	Reset("plc.M2", &Session{Operator: "BOB"})
	if len(Keys()) < 2 {
		t.Fatalf("keys=%v", Keys())
	}
	copy := Sessions()
	copy["plc.M1"].OBD = "changed-copy"
	if Get("plc.M1").OBD == "changed-copy" {
		t.Fatal("Sessions did not return copies")
	}
	Delete("plc.M1")
	Delete("plc.M2")
	if Get("plc.M1") != nil {
		t.Fatal("session was not deleted")
	}
}
