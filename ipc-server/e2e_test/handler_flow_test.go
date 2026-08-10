package e2e_test

import (
	"net/http"
	"testing"

	"github.com/abheek/goPLC/ipc-server/internal/bridge"
	"github.com/abheek/goPLC/ipc-server/internal/ipccore"
	"github.com/abheek/goPLC/ipc-server/internal/session"
	"github.com/abheek/goPLC/shared/config"
	"github.com/abheek/goPLC/tests/mock"
)

func TestIPCBusinessFlowAcrossLoftwareAndLedger(t *testing.T) {
	remote := mock.NewFakeLoftware(t)
	remote.SetLabels("/labels/", "CODE-1\n", map[string]string{"label-1.prn": "^XA^XZ"})
	remote.SetResponse("JnJLogin", http.StatusOK, map[string]interface{}{"success": true})
	remote.SetResponse("JnJSearchOBD", http.StatusOK, map[string]interface{}{"success": true})
	remote.SetResponse("JnJConfirmClearance", http.StatusOK, map[string]interface{}{"success": true, "clear_id": "CLEAR"})
	remote.SetResponse("JnJGenerateLabels", http.StatusOK, map[string]interface{}{"success": true, "bcid": "BCID", "MAT": "MAT", "LOT": "LOT"})
	root := t.TempDir()
	bridge.Configure(&config.IPCConfig{RemoteServer: config.RemoteServerConfig{URL: remote.APIURL()}, Labels: config.LabelConfig{Root: root}})
	session.Delete("plc.M1")
	t.Cleanup(func() { session.Delete("plc.M1") })
	c := ipccore.New()
	if !c.Login(ipccore.Request{PLCID: "plc.M1", User: "op", Password: "pw"}).Success {
		t.Fatal("login failed")
	}
	if !c.SelectOBD(ipccore.Request{PLCID: "plc.M1", OBD: "OBD", WKST: "51"}).Success {
		t.Fatal("select failed")
	}
	if res := c.PreparePrint(ipccore.Request{PLCID: "plc.M1", MAT: "MAT", LOT: "LOT", QTY: "1"}); !res.Success {
		t.Fatalf("prepare=%+v", res)
	}
	if res := c.PrintRequest(ipccore.Request{PLCID: "plc.M1", Flag: 1}); !res.Success {
		t.Fatalf("print=%+v", res)
	}
	if res := c.LabelApplied(ipccore.Request{PLCID: "plc.M1"}); !res.Success {
		t.Fatalf("apply=%+v", res)
	}
	if res := c.VerifyLabel(ipccore.Request{PLCID: "plc.M1", BC2D: "CODE-1"}); !res.Success {
		t.Fatalf("verify=%+v", res)
	}
	if remote.RequestCount("JnJGenerateLabels") != 1 {
		t.Fatal("Loftware did not receive generate request")
	}
}
