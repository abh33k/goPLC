package opcua

import (
	"testing"
	"time"

	"github.com/abheek/goPLC/plc-simulator/internal/engine"
	"github.com/abheek/goPLC/shared/mailbox"
)

func TestMailboxLoginRoundTripAndResponseData(t *testing.T) {
	eng := engine.NewEngine("PLC1", engine.EngineTypePLC1, 1)
	srv := NewServer(eng, Config{Port: 0, PLCID: mailbox.PlcM1ID})
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Stop)
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	go func() {
		seen := false
		for {
			select {
			case <-stop:
				return
			default:
			}
			strobe, _ := srv.GetTag(mailbox.ReqStrobe)
			if value, ok := strobe.(bool); ok && value && !seen {
				seen = true
				seq, _ := srv.GetTag(mailbox.ReqSeq)
				_ = srv.SetTag(mailbox.RespSeq, seq)
				_ = srv.SetTag(mailbox.RespSuccess, true)
				_ = srv.SetTag(mailbox.RespMessage, "accepted")
				_ = srv.SetTag(mailbox.RespBCID, "BCID-1")
				_ = srv.SetTag(mailbox.RespClearID, "CLEAR-1")
				_ = srv.SetTag(mailbox.RespLabelCode, "CODE-1")
				_ = srv.SetTag(mailbox.RespSeqNo, uint16(1))
				_ = srv.SetTag(mailbox.RespLabelsPrinted, uint32(1))
				_ = srv.SetTag(mailbox.RespLabelsTotal, uint32(2))
				_ = srv.SetTag(mailbox.RespComplete, false)
			}
			if value, ok := strobe.(bool); ok && !value {
				seen = false
			}
			time.Sleep(time.Millisecond)
		}
	}()

	provider := NewMailboxIPC(func(id string) *Server {
		if id == mailbox.PlcM1ID {
			return srv
		}
		return nil
	})
	result := provider.Login(mailbox.PlcM1ID, "alice", "secret")
	if !result.Success || result.Message != "accepted" || result.Data["bcid"] != "BCID-1" || result.Data["labelCode"] != "CODE-1" || result.Data["seq"] != 1 {
		t.Fatalf("result=%+v", result)
	}
}

func TestMailboxMissingServerFailsImmediately(t *testing.T) {
	result := NewMailboxIPC(func(string) *Server { return nil }).Logout(mailbox.PlcM1ID)
	if result.Success || result.Message == "" {
		t.Fatalf("result=%+v", result)
	}
}
